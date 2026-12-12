package source

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/store"
)

// Local manages a directory on the same host (e.g. /data/coredns bind-mounted into both containers).
type Local struct {
	cfg config.Source
	st  *store.Store
	mu  sync.Mutex
}

func (l *Local) Config() config.Source { return l.cfg }
func (l *Local) Delivery() string      { return "local" }

func (l *Local) read() (map[string]string, error) {
	entries, err := os.ReadDir(l.cfg.Local.Dir)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, e := range entries {
		if !e.Type().IsRegular() || excluded(e.Name(), l.cfg.Local.Exclude) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(l.cfg.Local.Dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if len(b) > 1<<20 {
			continue // not a config file
		}
		files[e.Name()] = string(b)
	}
	return files, nil
}

func (l *Local) Load(ctx context.Context) (*Snapshot, error) {
	files, err := l.read()
	if err != nil {
		return nil, err
	}
	return &Snapshot{Rev: contentRev(files), Files: toFiles(files)}, nil
}

func (l *Local) Apply(ctx context.Context, base string, changes []Change, message string, a Author) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, err := l.Load(ctx)
	if err != nil {
		return "", err
	}
	if cur.Rev != base {
		return "", ErrConflict
	}
	after := cur.Map()
	for _, c := range changes {
		if strings.ContainsAny(c.Path, `/\`) || c.Path == "" || strings.HasPrefix(c.Path, ".") {
			return "", fmt.Errorf("invalid file name %q", c.Path)
		}
		if err := writeAtomic(filepath.Join(l.cfg.Local.Dir, c.Path), c.Content); err != nil {
			return "", err
		}
		after[c.Path] = c.Content
	}
	rev := contentRev(after)
	snapshotHistory{l.cfg.ID, l.st}.record(ctx, cur, rev, after, message, a)
	return rev, nil
}

// writeAtomic writes in place when the file is a single-file bind mount (rename would detach it from the
// container), and via temp file + rename otherwise.
func writeAtomic(path, content string) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cdm-*")
	if err != nil {
		// directory not writable but the file may be (single-file mount): write in place
		return os.WriteFile(path, []byte(content), mode)
	}
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	_ = os.Chmod(tmp.Name(), mode)
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return os.WriteFile(path, []byte(content), mode)
	}
	return nil
}

func (l *Local) History(ctx context.Context, limit int) ([]Revision, error) {
	return snapshotHistory{l.cfg.ID, l.st}.History(ctx, limit)
}

func (l *Local) At(ctx context.Context, rev string) (map[string]string, error) {
	return snapshotHistory{l.cfg.ID, l.st}.At(ctx, rev)
}
