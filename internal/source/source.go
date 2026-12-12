// Package source abstracts where a CoreDNS configuration lives: a git repo in Gitea (CI deploys it), a
// Kubernetes ConfigMap, or a local directory. The app edits sources; instances only report what they run.
package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/store"
	"github.com/mtnezm/coredns-manager/internal/zonefile"
)

type Kind string

const (
	KindCorefile Kind = "corefile"
	KindZone     Kind = "zone"
	KindOther    Kind = "other"
)

type File struct {
	Path    string `json:"path"`
	Kind    Kind   `json:"kind"`
	Content string `json:"content,omitempty"`
	Size    int    `json:"size"`
}

type Snapshot struct {
	Rev   string
	Files []File
}

func (s *Snapshot) File(p string) *File {
	for i := range s.Files {
		if s.Files[i].Path == p {
			return &s.Files[i]
		}
	}
	return nil
}

func (s *Snapshot) Map() map[string]string {
	m := map[string]string{}
	for _, f := range s.Files {
		m[f.Path] = f.Content
	}
	return m
}

type Change struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type Author struct {
	Username string
	Name     string
	Email    string
}

func (a Author) String() string { return a.Username }

type Revision struct {
	Rev     string    `json:"rev"`
	Short   string    `json:"short"`
	Message string    `json:"message"`
	Author  string    `json:"author"`
	Time    time.Time `json:"time"`
	URL     string    `json:"url,omitempty"`
}

// Run is a CI run (git sources): validate + deploy.
type Run struct {
	ID         int64     `json:"id"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`     // queued, in_progress, completed, waiting
	Conclusion string    `json:"conclusion"` // success, failure, cancelled, skipped
	Commit     string    `json:"commit"`
	Event      string    `json:"event"`
	URL        string    `json:"url"`
	Started    time.Time `json:"started"`
	Updated    time.Time `json:"updated"`
	Jobs       []Job     `json:"jobs,omitempty"`
}

type Job struct {
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	Started    time.Time `json:"started"`
	Completed  time.Time `json:"completed"`
	Steps      []Step    `json:"steps"`
}

type Step struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

var ErrConflict = errors.New("the configuration changed since it was loaded; reload and re-apply")

type Source interface {
	Config() config.Source
	// Kind of delivery, shown in the UI: "git" (CI deploys), "configmap", "local".
	Delivery() string
	Load(ctx context.Context) (*Snapshot, error)
	// Apply writes changes on top of base (optimistic concurrency) and returns the new revision.
	Apply(ctx context.Context, base string, changes []Change, message string, a Author) (string, error)
	History(ctx context.Context, limit int) ([]Revision, error)
	// At returns the files of an older revision (for diff / rollback).
	At(ctx context.Context, rev string) (map[string]string, error)
}

// Deployer is implemented by sources whose changes are deployed by CI.
type Deployer interface {
	Runs(ctx context.Context, limit int) ([]Run, error)
	RunDetail(ctx context.Context, id int64) (*Run, error)
}

func New(c config.Source, st *store.Store) (Source, error) {
	switch c.Type {
	case "local":
		return &Local{cfg: c, st: st}, nil
	case "kubernetes":
		return newKube(c, st)
	case "gitea":
		return newGitea(c)
	}
	return nil, fmt.Errorf("unknown source type %q", c.Type)
}

// Classify guesses what a file is.
func Classify(name, content string) Kind {
	base := path.Base(name)
	if base == "Corefile" || strings.HasSuffix(base, ".Corefile") {
		return KindCorefile
	}
	if strings.HasSuffix(base, ".md") || strings.HasPrefix(base, ".") || strings.HasSuffix(base, ".yaml") || strings.HasSuffix(base, ".yml") {
		return KindOther
	}
	if zonefile.Looks(content) {
		return KindZone
	}
	return KindOther
}

// contentRev is a stable revision id for sources without native versions.
func contentRev(files map[string]string) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(files[k]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func toFiles(m map[string]string) []File {
	out := make([]File, 0, len(m))
	for p, c := range m {
		out = append(out, File{Path: p, Kind: Classify(p, c), Content: c, Size: len(c)})
	}
	sort.Slice(out, func(i, j int) bool {
		// Corefile first, then zones, then the rest
		ri, rj := rank(out[i].Kind), rank(out[j].Kind)
		if ri != rj {
			return ri < rj
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func rank(k Kind) int {
	switch k {
	case KindCorefile:
		return 0
	case KindZone:
		return 1
	}
	return 2
}

func excluded(name string, extra []string) bool {
	if strings.HasPrefix(name, ".") || name == "README.md" {
		return true
	}
	for _, e := range extra {
		if ok, _ := path.Match(e, name); ok {
			return true
		}
	}
	return false
}

// snapshotHistory implements History/At from the app's own snapshot table (local and ConfigMap sources).
type snapshotHistory struct {
	id string
	st *store.Store
}

func (h snapshotHistory) History(ctx context.Context, limit int) ([]Revision, error) {
	sn, err := h.st.Snapshots(ctx, h.id, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Revision, 0, len(sn))
	for _, s := range sn {
		out = append(out, Revision{Rev: s.Rev, Short: short(s.Rev), Message: s.Message, Author: s.Author, Time: s.Time})
	}
	return out, nil
}

func (h snapshotHistory) At(ctx context.Context, rev string) (map[string]string, error) {
	return h.st.SnapshotFiles(ctx, h.id, rev)
}

// record stores the state before a change (if unknown, e.g. a hand edit) and after it.
func (h snapshotHistory) record(ctx context.Context, before *Snapshot, afterRev string, after map[string]string, msg string, a Author) {
	_ = h.st.SaveSnapshot(ctx, h.id, before.Rev, "", "state before change (not made by this app, or initial)", before.Map())
	_ = h.st.SaveSnapshot(ctx, h.id, afterRev, a.Username, msg, after)
	h.st.PruneSnapshots(ctx, h.id, 200)
}

func short(rev string) string {
	if len(rev) > 8 {
		return rev[:8]
	}
	return rev
}
