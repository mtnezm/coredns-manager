package source

import (
	"context"
	"os"
	"testing"

	"github.com/mtnezm/coredns-manager/internal/config"
)

// Read-only check against a real Gitea; runs only with GITEA_LIVE_TOKEN set. Never writes.
func TestGiteaLive(t *testing.T) {
	tok := os.Getenv("GITEA_LIVE_TOKEN")
	if tok == "" {
		t.Skip("GITEA_LIVE_TOKEN not set")
	}
	g, err := newGitea(config.Source{ID: "live", Gitea: &config.GiteaSource{URL: os.Getenv("GITEA_LIVE_URL"), Repo: os.Getenv("GITEA_LIVE_REPO"), Branch: "main", Token: tok, Workflow: "coredns.yaml"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := g.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("rev %s", s.Rev[:8])
	for _, f := range s.Files {
		t.Logf("  %-18s %-8s %d bytes", f.Path, f.Kind, f.Size)
	}
	h, err := g.History(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range h {
		t.Logf("  commit %s %s", r.Short, r.Message[:min(50, len(r.Message))])
	}
	runs, err := g.Runs(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	d, err := g.RunDetail(ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range d.Jobs {
		t.Logf("  run %d job %s %s/%s steps=%d", d.ID, j.Name, j.Status, j.Conclusion, len(j.Steps))
	}
}
