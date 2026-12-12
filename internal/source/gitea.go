package source

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/mtnezm/coredns-manager/internal/config"
)

// Gitea edits a git repo through the Gitea API; commits land on the configured branch and the repo's own
// CI validates and deploys them (and rolls back on failure). The app never touches the nodes.
type Gitea struct {
	cfg   config.Source
	g     *config.GiteaSource
	http  *http.Client
	mu    sync.Mutex
	cache *Snapshot // files at cache.Rev (commit sha)
}

func newGitea(c config.Source) (*Gitea, error) {
	if c.Gitea.URL == "" || c.Gitea.Repo == "" || !strings.Contains(c.Gitea.Repo, "/") {
		return nil, fmt.Errorf("source %s: gitea.url and gitea.repo (owner/name) are required", c.ID)
	}
	return &Gitea{cfg: c, g: c.Gitea, http: &http.Client{Timeout: 20 * time.Second}}, nil
}

func (g *Gitea) Config() config.Source { return g.cfg }
func (g *Gitea) Delivery() string      { return "git" }

func (g *Gitea) api(ctx context.Context, method, p string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	u := strings.TrimSuffix(g.g.URL, "/") + "/api/v1/repos/" + g.g.Repo + p
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return err
	}
	if g.g.Token != "" {
		req.Header.Set("Authorization", "token "+g.g.Token)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusUnprocessableEntity && bytes.Contains(b, []byte("sha")) {
		return ErrConflict
	}
	if resp.StatusCode >= 300 {
		var e struct{ Message string }
		_ = json.Unmarshal(b, &e)
		if e.Message == "" {
			e.Message = strings.TrimSpace(string(b))
		}
		return fmt.Errorf("gitea %s %s: %d %s", method, p, resp.StatusCode, e.Message)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (g *Gitea) head(ctx context.Context) (string, error) {
	var br struct {
		Commit struct{ ID string } `json:"commit"`
	}
	if err := g.api(ctx, "GET", "/branches/"+url.PathEscape(g.g.Branch), nil, &br); err != nil {
		return "", err
	}
	return br.Commit.ID, nil
}

type contentEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Type    string `json:"type"`
	SHA     string `json:"sha"`
	Size    int    `json:"size"`
	Content string `json:"content"`
}

func (g *Gitea) dirPath() string {
	d := strings.Trim(g.g.Dir, "/")
	if d == "" {
		return ""
	}
	return "/" + d
}

func (g *Gitea) filesAt(ctx context.Context, rev string) (map[string]string, map[string]string, error) {
	var entries []contentEntry
	if err := g.api(ctx, "GET", "/contents"+g.dirPath()+"?ref="+url.QueryEscape(rev), nil, &entries); err != nil {
		return nil, nil, err
	}
	files, shas := map[string]string{}, map[string]string{}
	for _, e := range entries {
		if e.Type != "file" || excluded(e.Name, g.g.Exclude) || e.Size > 1<<20 {
			continue
		}
		var full contentEntry
		if err := g.api(ctx, "GET", "/contents/"+escapePath(e.Path)+"?ref="+url.QueryEscape(rev), nil, &full); err != nil {
			return nil, nil, err
		}
		b, err := base64.StdEncoding.DecodeString(full.Content)
		if err != nil {
			return nil, nil, err
		}
		files[e.Name] = string(b)
		shas[e.Name] = e.SHA
	}
	return files, shas, nil
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func (g *Gitea) Load(ctx context.Context) (*Snapshot, error) {
	sha, err := g.head(ctx)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	if g.cache != nil && g.cache.Rev == sha {
		c := g.cache
		g.mu.Unlock()
		return c, nil
	}
	g.mu.Unlock()
	files, _, err := g.filesAt(ctx, sha)
	if err != nil {
		return nil, err
	}
	snap := &Snapshot{Rev: sha, Files: toFiles(files)}
	g.mu.Lock()
	g.cache = snap
	g.mu.Unlock()
	return snap, nil
}

func (g *Gitea) Apply(ctx context.Context, base string, changes []Change, message string, a Author) (string, error) {
	head, err := g.head(ctx)
	if err != nil {
		return "", err
	}
	if head != base {
		return "", ErrConflict
	}
	_, shas, err := g.filesAt(ctx, head)
	if err != nil {
		return "", err
	}
	type fileOp struct {
		Operation string `json:"operation"`
		Path      string `json:"path"`
		Content   string `json:"content"`
		SHA       string `json:"sha,omitempty"`
	}
	type ident struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	req := struct {
		Branch  string   `json:"branch"`
		Message string   `json:"message"`
		Author  *ident   `json:"author,omitempty"`
		Files   []fileOp `json:"files"`
	}{Branch: g.g.Branch, Message: message}
	if a.Email != "" {
		name := a.Name
		if name == "" {
			name = a.Username
		}
		req.Author = &ident{name, a.Email}
	}
	for _, c := range changes {
		if strings.ContainsAny(c.Path, `/\`) || c.Path == "" {
			return "", fmt.Errorf("invalid file name %q", c.Path)
		}
		op := fileOp{Operation: "create", Path: strings.TrimPrefix(path.Join(strings.Trim(g.g.Dir, "/"), c.Path), "/"), Content: base64.StdEncoding.EncodeToString([]byte(c.Content))}
		if sha, ok := shas[c.Path]; ok {
			op.Operation, op.SHA = "update", sha
		}
		req.Files = append(req.Files, op)
	}
	var resp struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if err := g.api(ctx, "POST", "/contents", req, &resp); err != nil {
		return "", err
	}
	return resp.Commit.SHA, nil
}

func (g *Gitea) History(ctx context.Context, limit int) ([]Revision, error) {
	q := url.Values{"sha": {g.g.Branch}, "limit": {fmt.Sprint(limit)}, "stat": {"false"}, "verification": {"false"}, "files": {"false"}}
	if d := strings.Trim(g.g.Dir, "/"); d != "" {
		q.Set("path", d)
	}
	var commits []struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message string `json:"message"`
			Author  struct {
				Name string    `json:"name"`
				Date time.Time `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	if err := g.api(ctx, "GET", "/commits?"+q.Encode(), nil, &commits); err != nil {
		return nil, err
	}
	out := make([]Revision, 0, len(commits))
	for _, c := range commits {
		out = append(out, Revision{Rev: c.SHA, Short: c.SHA[:8], Message: c.Commit.Message, Author: c.Commit.Author.Name, Time: c.Commit.Author.Date, URL: c.HTMLURL})
	}
	return out, nil
}

func (g *Gitea) At(ctx context.Context, rev string) (map[string]string, error) {
	files, _, err := g.filesAt(ctx, rev)
	return files, err
}

// ---- CI

type apiRun struct {
	ID           int64     `json:"id"`
	DisplayTitle string    `json:"display_title"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	HeadSHA      string    `json:"head_sha"`
	Event        string    `json:"event"`
	HTMLURL      string    `json:"html_url"`
	Path         string    `json:"path"`
	StartedAt    time.Time `json:"started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (r apiRun) run() Run {
	return Run{ID: r.ID, Title: r.DisplayTitle, Status: r.Status, Conclusion: r.Conclusion, Commit: r.HeadSHA, Event: r.Event, URL: r.HTMLURL, Started: r.StartedAt, Updated: r.UpdatedAt}
}

func (g *Gitea) Runs(ctx context.Context, limit int) ([]Run, error) {
	var resp struct {
		Runs []apiRun `json:"workflow_runs"`
	}
	// over-fetch when filtering by workflow
	n := limit
	if g.g.Workflow != "" {
		n = limit * 3
	}
	if err := g.api(ctx, "GET", fmt.Sprintf("/actions/runs?limit=%d", n), nil, &resp); err != nil {
		return nil, err
	}
	out := []Run{}
	for _, r := range resp.Runs {
		if g.g.Workflow != "" && !strings.HasPrefix(r.Path, g.g.Workflow+"@") && r.Path != g.g.Workflow {
			continue
		}
		out = append(out, r.run())
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (g *Gitea) RunDetail(ctx context.Context, id int64) (*Run, error) {
	var r apiRun
	if err := g.api(ctx, "GET", fmt.Sprintf("/actions/runs/%d", id), nil, &r); err != nil {
		return nil, err
	}
	run := r.run()
	var jobs struct {
		Jobs []struct {
			Name        string    `json:"name"`
			Status      string    `json:"status"`
			Conclusion  string    `json:"conclusion"`
			StartedAt   time.Time `json:"started_at"`
			CompletedAt time.Time `json:"completed_at"`
			Steps       []Step    `json:"steps"`
		} `json:"jobs"`
	}
	if err := g.api(ctx, "GET", fmt.Sprintf("/actions/runs/%d/jobs", id), nil, &jobs); err != nil {
		return nil, err
	}
	for _, j := range jobs.Jobs {
		run.Jobs = append(run.Jobs, Job{Name: j.Name, Status: j.Status, Conclusion: j.Conclusion, Started: j.StartedAt, Completed: j.CompletedAt, Steps: j.Steps})
	}
	return &run, nil
}
