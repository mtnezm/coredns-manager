package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/miekg/dns"

	"github.com/mtnezm/coredns-manager/internal/auth"
	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/corefile"
	"github.com/mtnezm/coredns-manager/internal/instance"
	"github.com/mtnezm/coredns-manager/internal/source"
	"github.com/mtnezm/coredns-manager/internal/zonefile"
)

type SourceView struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	Delivery   string            `json:"delivery"`
	ReadOnly   bool              `json:"readOnly"`
	Location   string            `json:"location"`
	Rev        string            `json:"rev"`
	Hash       string            `json:"hash,omitempty"`
	Serials    map[string]uint32 `json:"serials"`
	Files      []source.File     `json:"files"`
	Instances  []string          `json:"instances"`
	LastChange *time.Time        `json:"lastChange,omitempty"`
	LatestRun  *source.Run       `json:"latestRun,omitempty"`
	Error      string            `json:"error,omitempty"`
}

type SyncInfo struct {
	State  string `json:"state"` // in-sync | behind | deploying | unknown | down
	Detail string `json:"detail"`
}

type InstanceView struct {
	instance.Status
	Sync map[string]SyncInfo `json:"sync"` // member name -> sync
}

func location(c config.Source) string {
	switch c.Type {
	case "gitea":
		loc := strings.TrimSuffix(c.Gitea.URL, "/") + "/" + c.Gitea.Repo
		if d := strings.Trim(c.Gitea.Dir, "/"); d != "" {
			loc += "/" + d
		}
		return loc + " @ " + c.Gitea.Branch
	case "kubernetes":
		return "ConfigMap " + c.Kubernetes.Namespace + "/" + c.Kubernetes.ConfigMap
	case "local":
		return c.Local.Dir
	}
	return ""
}

func zoneOrigin(c config.Source, name, content string) string {
	if o := c.ZoneOrigins[name]; o != "" {
		return o
	}
	if strings.Contains(strings.ToUpper(content), "$ORIGIN") {
		return ""
	}
	return path.Base(name)
}

func (s *Server) sourceView(ctx context.Context, id string, withContent bool) SourceView {
	src := s.sources[id]
	c := src.Config()
	v := SourceView{ID: id, Name: c.Name, Type: c.Type, Delivery: src.Delivery(), ReadOnly: c.ReadOnly, Location: location(c), Serials: map[string]uint32{}, Files: []source.File{}, Instances: []string{}}
	for _, in := range s.cfg.Instances {
		if in.Source == id {
			v.Instances = append(v.Instances, in.ID)
		}
	}
	snap, err := s.snapshot(ctx, id, 15*time.Second)
	if err != nil {
		v.Error = err.Error()
		return v
	}
	v.Rev = snap.Rev
	for _, f := range snap.Files {
		switch f.Kind {
		case source.KindCorefile:
			if f.Path == "Corefile" || v.Hash == "" {
				v.Hash, _ = corefile.ConfigHash(f.Content)
			}
		case source.KindZone:
			if zi, err := zonefile.Parse(f.Content, zoneOrigin(c, f.Path, f.Content)); err == nil {
				v.Serials[zi.Origin] = zi.Serial
			}
		}
		if !withContent {
			f.Content = ""
		}
		v.Files = append(v.Files, f)
	}
	if h, err := s.cachedHistory(ctx, id); err == nil && len(h) > 0 {
		t := h[0].Time
		v.LastChange = &t
	}
	if d, ok := src.(source.Deployer); ok {
		if runs, err := s.cachedRuns(ctx, id, d); err == nil && len(runs) > 0 {
			v.LatestRun = &runs[0]
		}
	} else if j := s.jobs.latest(id); j != nil {
		r := j.run()
		v.LatestRun = &r
	}
	return v
}

// small TTL caches for history and runs used by the overview
type ttlEntry struct {
	at  time.Time
	val any
	err error
}

func (s *Server) cached(key string, ttl time.Duration, f func() (any, error)) (any, error) {
	s.snapMu.Lock()
	e, ok := s.ttl[key]
	s.snapMu.Unlock()
	if ok && time.Since(e.at) < ttl {
		return e.val, e.err
	}
	v, err := f()
	s.snapMu.Lock()
	s.ttl[key] = ttlEntry{time.Now(), v, err}
	s.snapMu.Unlock()
	return v, err
}

func (s *Server) dropCached(id string) {
	s.snapMu.Lock()
	for k := range s.ttl {
		if strings.HasSuffix(k, ":"+id) {
			delete(s.ttl, k)
		}
	}
	s.snapMu.Unlock()
	s.invalidate(id)
}

func (s *Server) cachedHistory(ctx context.Context, id string) ([]source.Revision, error) {
	v, err := s.cached("hist:"+id, 15*time.Second, func() (any, error) { return s.sources[id].History(ctx, 1) })
	if err != nil {
		return nil, err
	}
	return v.([]source.Revision), nil
}

func (s *Server) cachedRuns(ctx context.Context, id string, d source.Deployer) ([]source.Run, error) {
	v, err := s.cached("runs:"+id, 5*time.Second, func() (any, error) { return d.Runs(ctx, 5) })
	if err != nil {
		return nil, err
	}
	return v.([]source.Run), nil
}

func syncFor(m instance.Member, sv *SourceView, probes []string) SyncInfo {
	if sv == nil {
		return SyncInfo{"unknown", "no config source"}
	}
	if !m.Up {
		d := m.Error
		if d == "" {
			d = "not responding"
		}
		return SyncInfo{"down", d}
	}
	deploying := sv.LatestRun != nil && sv.LatestRun.Status != "completed" && sv.LatestRun.Status != "applied" && sv.LatestRun.Commit == sv.Rev
	if sv.Error != "" {
		return SyncInfo{"unknown", "source unavailable: " + sv.Error}
	}
	state, detail := "unknown", ""
	switch {
	case m.ConfigHash != "" && m.ConfigHash == sv.Hash:
		state, detail = "in-sync", "running the current Corefile (config hash matches)"
		if m.ConfigHashFrom == "log" {
			detail = "running the current Corefile (hash logged at startup matches; no reload since)"
		}
	case m.ConfigHash != "":
		state, detail = "behind", "running a different Corefile"
		if deploying {
			state = "deploying"
		}
	case m.Started != nil && sv.LastChange != nil && m.Started.After(*sv.LastChange):
		state, detail = "in-sync", "started after the last change (no reload since start, so no config hash yet)"
	default:
		detail = "no reload since start, so CoreDNS exports no config hash; can't confirm"
		if deploying {
			state = "deploying"
		}
	}
	for _, z := range probes {
		want, ok := sv.Serials[dns.Fqdn(z)]
		got, ok2 := m.Serials[z]
		if !ok || !ok2 {
			continue
		}
		if got != want {
			if state == "in-sync" || state == "unknown" {
				state = "behind"
			}
			detail += fmt.Sprintf("; %s serial %d, source has %d (zone files reload within a minute)", z, got, want)
		}
	}
	return SyncInfo{state, detail}
}

func (s *Server) instanceView(st instance.Status, views map[string]*SourceView) InstanceView {
	iv := InstanceView{Status: st, Sync: map[string]SyncInfo{}}
	var probes []string
	for _, in := range s.cfg.Instances {
		if in.ID == st.ID {
			probes = in.Probes
		}
	}
	for _, m := range st.Members {
		iv.Sync[m.Name] = syncFor(m, views[st.Source], probes)
	}
	return iv
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	views := map[string]*SourceView{}
	out := struct {
		Sources   []SourceView   `json:"sources"`
		Instances []InstanceView `json:"instances"`
	}{Sources: []SourceView{}, Instances: []InstanceView{}}
	type res struct {
		id string
		v  SourceView
	}
	ch := make(chan res, len(s.order))
	for _, id := range s.order {
		go func(id string) { ch <- res{id, s.sourceView(ctx, id, false)} }(id)
	}
	got := map[string]SourceView{}
	for range s.order {
		r := <-ch
		got[r.id] = r.v
	}
	for _, id := range s.order {
		v := got[id]
		out.Sources = append(out.Sources, v)
		views[id] = &v
	}
	for _, st := range s.poller.All() {
		out.Instances = append(out.Instances, s.instanceView(st, views))
	}
	writeJSON(w, out)
}

type sourceDetail struct {
	SourceView
	Model    map[string]any     `json:"model"`
	Problems []corefile.Problem `json:"problems"`
	Zones    []zoneView         `json:"zones"`
}

type zoneView struct {
	Path    string `json:"path"`
	Origin  string `json:"origin"`
	Serial  uint32 `json:"serial"`
	Records int    `json:"records"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) getSource(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	id := src.Config().ID
	if r.URL.Query().Get("fresh") == "1" {
		s.invalidate(id)
	}
	v := s.sourceView(r.Context(), id, true)
	d := sourceDetail{SourceView: v, Model: map[string]any{}, Problems: []corefile.Problem{}, Zones: []zoneView{}}
	for _, f := range v.Files {
		switch f.Kind {
		case source.KindCorefile:
			cf, err := corefile.Parse(f.Content)
			if err != nil {
				d.Problems = append(d.Problems, corefile.Problem{Severity: "error", Msg: f.Path + ": " + err.Error()})
				continue
			}
			d.Model[f.Path] = map[string]any{"blocks": cf.Overview(), "hosts": cf.Hosts(), "logs": cf.LogLevels()}
			for _, p := range corefile.Validate(f.Content) {
				p.Msg = f.Path + ": " + p.Msg
				d.Problems = append(d.Problems, p)
			}
		case source.KindZone:
			zv := zoneView{Path: f.Path}
			zi, err := zonefile.Parse(f.Content, zoneOrigin(src.Config(), f.Path, f.Content))
			if err != nil {
				zv.Error = err.Error()
			} else {
				zv.Origin, zv.Serial, zv.Records = zi.Origin, zi.Serial, zi.Records
			}
			d.Zones = append(d.Zones, zv)
		}
	}
	writeJSON(w, d)
}

type changeReq struct {
	Base    string `json:"base"`
	Ops     []Op   `json:"ops"`
	Message string `json:"message"`
}

func (s *Server) plan(ctx context.Context, src source.Source, req changeReq) (*Plan, error) {
	snap, err := src.Load(ctx)
	if err != nil {
		return nil, err
	}
	if req.Base != "" && snap.Rev != req.Base {
		return nil, source.ErrConflict
	}
	return buildPlan(snap, req.Ops, src.Config().ZoneOrigins, time.Now())
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	var req changeReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.plan(r.Context(), src, req)
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, p)
}

func statusFor(err error) int {
	if errors.Is(err, source.ErrConflict) {
		return http.StatusConflict
	}
	return http.StatusUnprocessableEntity
}

func (s *Server) author(r *http.Request) source.Author {
	u := auth.FromContext(r.Context()).User
	return source.Author{Username: u.Username, Name: u.Display, Email: u.Email}
}

func (s *Server) apply(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	c := src.Config()
	if c.ReadOnly {
		writeErr(w, http.StatusForbidden, errors.New("this source is read-only"))
		return
	}
	var req changeReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Base == "" {
		writeErr(w, http.StatusBadRequest, errors.New("base revision is required"))
		return
	}
	mu := s.lock(c.ID)
	mu.Lock()
	defer mu.Unlock()
	p, err := s.plan(r.Context(), src, req)
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	if p.Blocked() {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("the change has errors: "+firstError(p)))
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = p.Message
	}
	user := auth.FromContext(r.Context()).User.Username
	if src.Delivery() == "git" {
		msg += "\n\nVia coredns-manager by " + user
	}
	rev, err := s.commit(r.Context(), src, p, msg, s.author(r))
	if err != nil {
		s.st.Audit(r.Context(), user, "apply", c.ID, "failed", err.Error())
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, map[string]any{"rev": rev, "plan": p})
}

func firstError(p *Plan) string {
	for _, pr := range p.Problems {
		if pr.Severity == "error" {
			return pr.Msg
		}
	}
	return ""
}

// commit writes a plan, audits it and starts verification for sources the app deploys itself.
func (s *Server) commit(ctx context.Context, src source.Source, p *Plan, msg string, a source.Author) (string, error) {
	c := src.Config()
	changes := make([]source.Change, 0, len(p.Changes))
	var diffs []string
	for _, ch := range p.Changes {
		changes = append(changes, source.Change{Path: ch.Path, Content: ch.After})
		diffs = append(diffs, ch.Diff)
	}
	rev, err := src.Apply(ctx, p.Base, changes, msg, a)
	if err != nil {
		return "", err
	}
	s.dropCached(c.ID)
	s.st.Audit(ctx, a.Username, "apply", c.ID, "ok", strings.SplitN(msg, "\n", 2)[0]+"\n\n"+strings.Join(diffs, "\n"))
	s.log.Info("config applied", "source", c.ID, "rev", rev, "user", a.Username)
	if src.Delivery() != "git" {
		s.startVerify(src, p, rev, msg, a)
	}
	return rev, nil
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	h, err := src.History(r.Context(), 30)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, h)
}

// historyDiff shows what rolling back to rev would change (rev -> current).
func (s *Server) historyDiff(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	old, err := src.At(r.Context(), r.PathValue("rev"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	cur, err := src.Load(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	var ops []Op
	for p, content := range old {
		if f := cur.File(p); f == nil || f.Content != content {
			ops = append(ops, Op{Op: "file.set", Path: p, Content: content})
		}
	}
	if len(ops) == 0 {
		writeJSON(w, map[string]any{"base": cur.Rev, "changes": []FileChange{}, "problems": []corefile.Problem{}, "notes": []string{"identical to the current configuration"}})
		return
	}
	p, err := buildPlan(cur, ops, src.Config().ZoneOrigins, time.Now())
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	p.Message = "Roll back to " + shortRev(r.PathValue("rev"))
	writeJSON(w, p)
}

func shortRev(r string) string {
	if len(r) > 8 {
		return r[:8]
	}
	return r
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	if src.Config().ReadOnly {
		writeErr(w, http.StatusForbidden, errors.New("this source is read-only"))
		return
	}
	var req struct {
		Base    string `json:"base"`
		Rev     string `json:"rev"`
		Message string `json:"message"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	mu := s.lock(src.Config().ID)
	mu.Lock()
	defer mu.Unlock()
	old, err := src.At(r.Context(), req.Rev)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	cur, err := src.Load(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if cur.Rev != req.Base {
		writeErr(w, http.StatusConflict, source.ErrConflict)
		return
	}
	var ops []Op
	for p, content := range old {
		if f := cur.File(p); f == nil || f.Content != content {
			ops = append(ops, Op{Op: "file.set", Path: p, Content: content})
		}
	}
	if len(ops) == 0 {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("already identical to that revision"))
		return
	}
	p, err := buildPlan(cur, ops, src.Config().ZoneOrigins, time.Now())
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "Roll back to " + shortRev(req.Rev)
	}
	if src.Delivery() == "git" {
		msg += "\n\nVia coredns-manager by " + auth.FromContext(r.Context()).User.Username
	}
	rev, err := s.commit(r.Context(), src, p, msg, s.author(r))
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, map[string]any{"rev": rev, "plan": p})
}

func (s *Server) runs(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	if d, ok := src.(source.Deployer); ok {
		runs, err := d.Runs(r.Context(), 20)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, runs)
		return
	}
	writeJSON(w, s.jobs.runs(src.Config().ID))
}

func (s *Server) runDetail(w http.ResponseWriter, r *http.Request) {
	src := s.source(w, r)
	if src == nil {
		return
	}
	id := atoi64(r.PathValue("run"))
	if d, ok := src.(source.Deployer); ok {
		run, err := d.RunDetail(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, run)
		return
	}
	for _, run := range s.jobs.runs(src.Config().ID) {
		if run.ID == id {
			writeJSON(w, run)
			return
		}
	}
	writeErr(w, http.StatusNotFound, errors.New("unknown run"))
}

func (s *Server) getInstance(w http.ResponseWriter, r *http.Request) {
	st, ok := s.poller.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, errors.New("unknown instance"))
		return
	}
	views := map[string]*SourceView{}
	if st.Source != "" {
		v := s.sourceView(r.Context(), st.Source, false)
		views[st.Source] = &v
	}
	writeJSON(w, s.instanceView(st, views))
}
