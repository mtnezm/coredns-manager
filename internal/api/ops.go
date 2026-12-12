package api

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/mtnezm/coredns-manager/internal/corefile"
	"github.com/mtnezm/coredns-manager/internal/source"
	"github.com/mtnezm/coredns-manager/internal/zonefile"
)

// Op is one change requested by the UI. Ops are applied in order on the source's current files; entries
// are matched by content (not line numbers), so an op fails cleanly if the file changed underneath.
type Op struct {
	Op       string   `json:"op"` // file.set | hosts.add | hosts.update | hosts.delete | log.set | debug.set
	Path     string   `json:"path"`
	Content  string   `json:"content,omitempty"`
	Block    string   `json:"block,omitempty"`
	Section  string   `json:"section,omitempty"`
	IP       string   `json:"ip,omitempty"`
	Names    []string `json:"names,omitempty"`
	OldIP    string   `json:"oldIp,omitempty"`
	OldNames []string `json:"oldNames,omitempty"`
	Level    string   `json:"level,omitempty"`
	On       bool     `json:"on,omitempty"`
}

type FileChange struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Before string `json:"before"`
	After  string `json:"after"`
	Diff   string `json:"diff"`
	New    bool   `json:"new"`
}

type Plan struct {
	Base     string             `json:"base"`
	Changes  []FileChange       `json:"changes"`
	Problems []corefile.Problem `json:"problems"`
	Notes    []string           `json:"notes"`
	Message  string             `json:"message"` // suggested commit message
	OldHash  string             `json:"oldHash,omitempty"`
	NewHash  string             `json:"newHash,omitempty"`
}

func (p *Plan) Blocked() bool { return corefile.HasErrors(p.Problems) }

func describe(op Op) string {
	names := strings.Join(op.Names, " ")
	switch op.Op {
	case "hosts.add":
		return fmt.Sprintf("%s: add %s (%s)", op.Block, names, op.IP)
	case "hosts.update":
		if op.OldIP != op.IP && strings.Join(op.OldNames, " ") == names {
			return fmt.Sprintf("%s: %s %s -> %s", op.Block, names, op.OldIP, op.IP)
		}
		return fmt.Sprintf("%s: %s %s -> %s %s", op.Block, op.OldIP, strings.Join(op.OldNames, " "), op.IP, names)
	case "hosts.delete":
		return fmt.Sprintf("%s: remove %s (%s)", op.Block, names, op.IP)
	case "log.set":
		return fmt.Sprintf("%s: query logging %s", op.Block, op.Level)
	case "debug.set":
		if op.On {
			return fmt.Sprintf("%s: enable debug", op.Block)
		}
		return fmt.Sprintf("%s: disable debug", op.Block)
	case "file.set":
		return fmt.Sprintf("%s: edit", op.Path)
	}
	return op.Op
}

func buildPlan(snap *source.Snapshot, ops []Op, zoneOrigins map[string]string, now time.Time) (*Plan, error) {
	if len(ops) == 0 {
		return nil, fmt.Errorf("nothing to change")
	}
	files := snap.Map()
	orig := snap.Map()
	plan := &Plan{Base: snap.Rev, Problems: []corefile.Problem{}, Notes: []string{}, Changes: []FileChange{}}
	var msgs []string
	for _, op := range ops {
		cur, exists := files[op.Path]
		if !exists && op.Op != "file.set" {
			return nil, fmt.Errorf("%s: file %q not found", op.Op, op.Path)
		}
		var out string
		var err error
		if op.Op == "file.set" {
			if op.Path == "" || strings.ContainsAny(op.Path, `/\`) || strings.HasPrefix(op.Path, ".") {
				return nil, fmt.Errorf("invalid file name %q", op.Path)
			}
			out = op.Content
		} else {
			f, perr := corefile.Parse(cur)
			if perr != nil {
				return nil, fmt.Errorf("%s does not parse (%v); use the raw editor", op.Path, perr)
			}
			switch op.Op {
			case "hosts.add":
				out, err = f.HostsAdd(op.Block, op.Section, op.IP, op.Names)
			case "hosts.update":
				out, err = f.HostsUpdate(op.Block, op.OldIP, op.OldNames, op.IP, op.Names)
			case "hosts.delete":
				out, err = f.HostsDelete(op.Block, op.IP, op.Names)
			case "log.set":
				out, err = f.SetLogLevel(op.Block, corefile.LogLevel(op.Level))
			case "debug.set":
				out, err = f.SetDebug(op.Block, op.On)
			default:
				err = fmt.Errorf("unknown op %q", op.Op)
			}
		}
		if err != nil {
			return nil, err
		}
		files[op.Path] = out
		msgs = append(msgs, describe(op))
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		after, before := files[p], orig[p]
		if after == before {
			continue
		}
		kind := source.Classify(p, after)
		if kind == source.KindZone {
			origin := zoneOrigins[p]
			if origin == "" && !strings.Contains(strings.ToUpper(after), "$ORIGIN") {
				origin = path.Base(p)
			}
			if bumped, did, err := zonefile.EnsureBumped(before, after, origin, now); err != nil {
				plan.Problems = append(plan.Problems, corefile.Problem{Severity: "error", Msg: p + ": " + err.Error()})
			} else {
				if did {
					oi, _ := zonefile.Parse(before, origin)
					ni, _ := zonefile.Parse(bumped, origin)
					plan.Notes = append(plan.Notes, fmt.Sprintf("%s: SOA serial bumped %d -> %d", p, oi.Serial, ni.Serial))
				}
				after = bumped
			}
		}
		if kind == source.KindCorefile {
			for _, pr := range corefile.Validate(after) {
				// only report warnings the change introduces
				if pr.Severity == "warning" && containsProblem(corefile.Validate(before), pr) {
					continue
				}
				pr.Msg = p + ": " + pr.Msg
				plan.Problems = append(plan.Problems, pr)
			}
			plan.OldHash, _ = corefile.ConfigHash(before)
			plan.NewHash, _ = corefile.ConfigHash(after)
			if plan.OldHash != "" && plan.OldHash == plan.NewHash {
				plan.Notes = append(plan.Notes, p+": comments/whitespace only, CoreDNS will not reload")
			}
		}
		_, existed := orig[p]
		plan.Changes = append(plan.Changes, FileChange{Path: p, Kind: string(kind), Before: before, After: after, Diff: unifiedDiff(p, before, after), New: !existed})
	}
	if len(plan.Changes) == 0 {
		return nil, fmt.Errorf("the change produces no difference")
	}
	plan.Message = commitMessage(msgs)
	return plan, nil
}

func containsProblem(list []corefile.Problem, p corefile.Problem) bool {
	for _, q := range list {
		if q == p {
			return true
		}
	}
	return false
}

// commitMessage follows the common "zone: what changed" style ("example.lab: add host (ip)"); several ops become a summary line
// plus a bullet list.
func commitMessage(msgs []string) string {
	if len(msgs) == 1 {
		return msgs[0]
	}
	// group by prefix (block)
	prefix := ""
	same := true
	for i, m := range msgs {
		p, _, _ := strings.Cut(m, ": ")
		if i == 0 {
			prefix = p
		} else if p != prefix {
			same = false
		}
	}
	head := fmt.Sprintf("%d changes", len(msgs))
	if same && prefix != "" {
		head = fmt.Sprintf("%s: %d changes", prefix, len(msgs))
	}
	return head + "\n\n- " + strings.Join(msgs, "\n- ")
}
