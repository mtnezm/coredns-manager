package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/source"
	"github.com/mtnezm/coredns-manager/internal/zonefile"
)

// For sources the app delivers itself (local files, ConfigMap) there is no CI: after writing, the app
// watches the instances until each one reports the new config hash (reload plugin) and, for zone changes,
// the new SOA serial. If a reload fails (coredns_reload_failed_total grows) or nothing reloads before the
// deadline, the previous files are written back automatically.

type job struct {
	ID      int64
	Source  string
	Rev     string
	Title   string
	User    string
	Started time.Time
	Updated time.Time
	State   string // verifying | applied | failed | rolled-back | unverified
	Log     []string
}

func (j *job) run() source.Run {
	status, concl := "completed", ""
	switch j.State {
	case "verifying":
		status = "in_progress"
	case "applied":
		concl = "success"
	case "unverified":
		concl = "neutral"
	default:
		concl = "failure"
	}
	steps := make([]source.Step, 0, len(j.Log))
	for i, l := range j.Log {
		st := source.Step{Name: l, Status: "completed", Conclusion: "success"}
		if strings.HasPrefix(l, "FAIL") || strings.HasPrefix(l, "ROLLBACK") {
			st.Conclusion = "failure"
		}
		if i == len(j.Log)-1 && j.State == "verifying" {
			st.Status = "in_progress"
		}
		steps = append(steps, st)
	}
	return source.Run{ID: j.ID, Title: j.Title, Status: status, Conclusion: concl, Commit: j.Rev, Event: j.User, Started: j.Started, Updated: j.Updated,
		Jobs: []source.Job{{Name: "verify", Status: status, Conclusion: concl, Started: j.Started, Completed: j.Updated, Steps: steps}}}
}

type jobs struct {
	mu   sync.Mutex
	next int64
	m    map[string][]*job
}

func newJobs() *jobs { return &jobs{m: map[string][]*job{}, next: 1} }

func (js *jobs) add(j *job) {
	js.mu.Lock()
	defer js.mu.Unlock()
	j.ID = js.next
	js.next++
	l := append([]*job{j}, js.m[j.Source]...)
	if len(l) > 30 {
		l = l[:30]
	}
	js.m[j.Source] = l
}

func (js *jobs) update(j *job, state, line string) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if state != "" {
		j.State = state
	}
	if line != "" {
		j.Log = append(j.Log, line)
	}
	j.Updated = time.Now()
}

func (js *jobs) latest(src string) *job {
	js.mu.Lock()
	defer js.mu.Unlock()
	if l := js.m[src]; len(l) > 0 {
		c := *l[0]
		c.Log = append([]string{}, l[0].Log...)
		return &c
	}
	return nil
}

func (js *jobs) runs(src string) []source.Run {
	js.mu.Lock()
	defer js.mu.Unlock()
	out := []source.Run{}
	for _, j := range js.m[src] {
		out = append(out, j.run())
	}
	return out
}

func (s *Server) instancesOf(src string) []config.Instance {
	var out []config.Instance
	for _, in := range s.cfg.Instances {
		if in.Source == src {
			out = append(out, in)
		}
	}
	return out
}

func (s *Server) startVerify(src source.Source, p *Plan, rev, msg string, a source.Author) {
	c := src.Config()
	j := &job{Source: c.ID, Rev: rev, Title: strings.SplitN(msg, "\n", 2)[0], User: a.Username, Started: time.Now(), State: "verifying"}
	j.Updated = j.Started
	s.jobs.add(j)
	// baseline: reload failures per member before the change
	base := map[string]float64{}
	for _, in := range s.instancesOf(c.ID) {
		if st, ok := s.poller.Get(in.ID); ok {
			for _, m := range st.Members {
				base[in.ID+"/"+m.Name] = m.ReloadFailed
			}
		}
	}
	go s.verify(src, p, rev, j, base)
}

func (s *Server) verify(src source.Source, p *Plan, rev string, j *job, base map[string]float64) {
	c := src.Config()
	insts := s.instancesOf(c.ID)
	deadline := 60 * time.Second
	if src.Delivery() == "configmap" {
		deadline = 150 * time.Second // kubelet syncs ConfigMap volumes every ~60s + reload interval
	}
	log := func(f string, a ...any) { s.jobs.update(j, "", fmt.Sprintf(f, a...)) }
	log("written %s (%d file%s)", shortRev(rev), len(p.Changes), plural(len(p.Changes)))
	if len(insts) == 0 {
		s.jobs.update(j, "unverified", "no instances configured for this source: nothing to verify")
		return
	}
	corefileChanged := p.NewHash != "" && p.NewHash != p.OldHash
	// expected zone serials for zones that changed and are probed
	wantSerials := map[string]uint32{}
	for _, ch := range p.Changes {
		if ch.Kind != string(source.KindZone) {
			continue
		}
		if zi, err := zonefile.Parse(ch.After, zoneOrigin(c, ch.Path, ch.After)); err == nil {
			wantSerials[zi.Origin] = zi.Serial
		}
	}
	if corefileChanged {
		log("waiting for CoreDNS to reload the Corefile (config hash %s…)", p.NewHash[:12])
	} else if p.NewHash != "" {
		log("Corefile change is comments/whitespace only: CoreDNS keeps running the same config")
	}
	if len(wantSerials) > 0 {
		log("waiting for zone serials: %s", fmtSerials(wantSerials))
	}
	if !corefileChanged && len(wantSerials) == 0 {
		s.jobs.update(j, "applied", "nothing to wait for")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	okMembers := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			s.verifyTimeout(src, p, rev, j, okMembers)
			return
		case <-tick.C:
		}
		total, done, reachable := 0, 0, 0
		for _, in := range insts {
			s.poller.Refresh(ctx, in.ID)
			st, _ := s.poller.Get(in.ID)
			for _, m := range st.Members {
				key := in.ID + "/" + m.Name
				total++
				if !m.Up {
					continue
				}
				reachable++
				if m.ReloadFailed > base[key] {
					s.jobs.update(j, "", fmt.Sprintf("FAIL %s: CoreDNS reported a failed reload", key))
					s.autoRollback(src, p, rev, j)
					return
				}
				ok := true
				if corefileChanged && m.ConfigHash != p.NewHash {
					ok = false
				}
				for zone, want := range wantSerials {
					if got, probed := m.Serials[strings.TrimSuffix(zone, ".")]; probed && got != want {
						ok = false
					} else if got, probed := m.Serials[dns.Fqdn(zone)]; probed && got != want {
						ok = false
					}
				}
				if ok && !okMembers[key] {
					okMembers[key] = true
					log("%s is running the new configuration", key)
				}
				if ok {
					done++
				}
			}
		}
		if total > 0 && done == total {
			s.jobs.update(j, "applied", "all instances confirmed")
			return
		}
		if reachable == 0 && total > 0 && time.Since(j.Started) > 20*time.Second {
			s.jobs.update(j, "unverified", "no instance reachable: can't confirm the change (not rolled back)")
			return
		}
	}
}

func (s *Server) verifyTimeout(src source.Source, p *Plan, rev string, j *job, ok map[string]bool) {
	corefileChanged := p.NewHash != "" && p.NewHash != p.OldHash
	if corefileChanged && len(ok) == 0 {
		// no instance picked up the new Corefile: most likely "Corefile parse failed" (old config keeps
		// running), so the files on disk no longer match what runs. Put the old ones back.
		s.jobs.update(j, "", "FAIL no instance loaded the new Corefile before the deadline")
		s.autoRollback(src, p, rev, j)
		return
	}
	s.jobs.update(j, "unverified", fmt.Sprintf("only %d instance(s) confirmed before the deadline; check the instances (not rolled back)", len(ok)))
}

func (s *Server) autoRollback(src source.Source, p *Plan, rev string, j *job) {
	mu := s.lock(src.Config().ID)
	mu.Lock()
	defer mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	changes := make([]source.Change, 0, len(p.Changes))
	for _, ch := range p.Changes {
		changes = append(changes, source.Change{Path: ch.Path, Content: ch.Before})
	}
	sort.Slice(changes, func(i, k int) bool { return changes[i].Path < changes[k].Path })
	newRev, err := src.Apply(ctx, rev, changes, "Automatic rollback of "+shortRev(rev)+": "+j.Title, source.Author{Username: "coredns-manager"})
	s.dropCached(src.Config().ID)
	if err != nil {
		s.jobs.update(j, "failed", "ROLLBACK FAILED: "+err.Error()+" (fix by hand!)")
		s.st.Audit(ctx, "coredns-manager", "auto-rollback", src.Config().ID, "failed", err.Error())
		return
	}
	s.jobs.update(j, "rolled-back", "ROLLBACK previous files restored ("+shortRev(newRev)+")")
	s.st.Audit(ctx, "coredns-manager", "auto-rollback", src.Config().ID, "ok", j.Title)
	s.log.Warn("change rolled back", "source", src.Config().ID, "rev", rev)
}

func fmtSerials(m map[string]uint32) string {
	var parts []string
	for z, s := range m {
		parts = append(parts, fmt.Sprintf("%s=%d", z, s))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
