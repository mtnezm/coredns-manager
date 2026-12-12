// Package logs streams CoreDNS logs from wherever they are: the local Docker socket (instance on the same
// host as the app, no forwarding needed), the Kubernetes API (in-cluster pods) or Loki (remote hosts that
// ship their container logs with Alloy).
package logs

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/kube"
)

type Line struct {
	T      time.Time `json:"t"`
	Member string    `json:"member,omitempty"`
	Level  string    `json:"level"` // info, warning, error, query, debug
	Rcode  string    `json:"rcode,omitempty"`
	Text   string    `json:"text"`
}

var (
	levelRe = regexp.MustCompile(`^\[(INFO|ERROR|WARNING|DEBUG|FATAL)\]`)
	queryRe = regexp.MustCompile(`^\[INFO\] \S+:\d+ - \d+ ".*?" (\S+) `)
)

func classify(l *Line) {
	l.Text = strings.TrimRight(l.Text, "\r\n")
	if m := queryRe.FindStringSubmatch(l.Text); m != nil {
		l.Level, l.Rcode = "query", m[1]
		return
	}
	if m := levelRe.FindStringSubmatch(l.Text); m != nil {
		l.Level = strings.ToLower(m[1])
		if l.Level == "fatal" {
			l.Level = "error"
		}
		return
	}
	l.Level = "info"
}

// Stream sends lines until ctx is cancelled: first up to `tail` recent lines, then new ones.
func Stream(ctx context.Context, in config.Instance, tail int, out chan<- Line) error {
	switch in.Logs.Type {
	case "docker":
		return docker(ctx, in.Logs.Socket, in.Logs.Container, tail, out)
	case "kubernetes":
		if in.Kubernetes == nil {
			return fmt.Errorf("logs type kubernetes needs a kubernetes instance")
		}
		return kubeLogs(ctx, in.Kubernetes, tail, out)
	case "loki":
		return loki(ctx, in.Logs, tail, out)
	}
	return fmt.Errorf("no log source configured for %s", in.ID)
}

// ---- Docker

// dockerClient talks to a Docker API: a unix socket path, or an http:// / tcp:// URL (e.g. a read-only
// docker-socket-proxy, so the app never holds the raw socket). Returns the client and the base URL.
func dockerClient(socket string) (*http.Client, string) {
	if strings.HasPrefix(socket, "http://") || strings.HasPrefix(socket, "tcp://") {
		return &http.Client{}, "http://" + strings.TrimPrefix(strings.TrimPrefix(socket, "http://"), "tcp://")
	}
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", strings.TrimPrefix(socket, "unix://"))
	}}}, "http://docker"
}

func docker(ctx context.Context, socket, container string, tail int, out chan<- Line) error {
	c, base := dockerClient(socket)
	base = strings.TrimSuffix(base, "/")
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/containers/"+url.PathEscape(container)+"/json", nil)
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("docker socket: %w", err)
	}
	var info struct {
		Config struct{ Tty bool }
	}
	_ = json.NewDecoder(resp.Body).Decode(&info)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("container %q: HTTP %d", container, resp.StatusCode)
	}
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "follow": {"1"}, "timestamps": {"1"}, "tail": {strconv.Itoa(tail)}}
	req, _ = http.NewRequestWithContext(ctx, "GET", base+"/containers/"+url.PathEscape(container)+"/logs?"+q.Encode(), nil)
	resp, err = c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("container logs: HTTP %d", resp.StatusCode)
	}
	var r io.Reader = resp.Body
	if !info.Config.Tty {
		pr, pw := io.Pipe()
		go func() { pw.CloseWithError(demux(resp.Body, pw)) }()
		r = pr
	}
	return readTimestamped(ctx, r, "", out)
}

// demux strips Docker's 8-byte stream frame headers.
func demux(r io.Reader, w io.Writer) error {
	hdr := make([]byte, 8)
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			return err
		}
		n := binary.BigEndian.Uint32(hdr[4:])
		if _, err := io.CopyN(w, r, int64(n)); err != nil {
			return err
		}
	}
}

// readTimestamped reads "RFC3339Nano text" lines (Docker and Kubernetes timestamps=true format).
func readTimestamped(ctx context.Context, r io.Reader, member string, out chan<- Line) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 256<<10), 256<<10)
	for sc.Scan() {
		text := sc.Text()
		l := Line{Member: member, Text: text, T: time.Now()}
		if i := strings.IndexByte(text, ' '); i > 0 {
			if t, err := time.Parse(time.RFC3339Nano, text[:i]); err == nil {
				l.T, l.Text = t, text[i+1:]
			}
		}
		classify(&l)
		select {
		case out <- l:
		case <-ctx.Done():
			return nil
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return sc.Err()
}

// ---- Kubernetes

func kubeLogs(ctx context.Context, k *config.KubeInstance, tail int, out chan<- Line) error {
	c, err := kube.Get(k.APIServer)
	if err != nil {
		return err
	}
	pods, err := c.ListPods(ctx, k.Namespace, k.Selector)
	if err != nil {
		return err
	}
	if len(pods) == 0 {
		return fmt.Errorf("no pods match %s", k.Selector)
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(pods))
	for _, p := range pods {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			body, err := c.PodLogs(ctx, k.Namespace, name, tail/len(pods)+1, true)
			if err != nil {
				errs <- err
				return
			}
			defer body.Close()
			go func() { <-ctx.Done(); body.Close() }()
			if err := readTimestamped(ctx, body, name, out); err != nil {
				errs <- err
			}
		}(p.Metadata.Name)
	}
	wg.Wait()
	close(errs)
	return <-errs
}

// ---- Loki

func loki(ctx context.Context, cfg config.Logs, tail int, out chan<- Line) error {
	hc := &http.Client{Timeout: 15 * time.Second}
	query := func(start time.Time, dir string, limit int) ([]Line, error) {
		q := url.Values{"query": {cfg.Query}, "start": {strconv.FormatInt(start.UnixNano(), 10)}, "end": {strconv.FormatInt(time.Now().UnixNano(), 10)}, "direction": {dir}, "limit": {strconv.Itoa(limit)}}
		req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(cfg.URL, "/")+"/loki/api/v1/query_range?"+q.Encode(), nil)
		if cfg.TenantID != "" {
			req.Header.Set("X-Scope-OrgID", cfg.TenantID)
		}
		resp, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return nil, fmt.Errorf("loki: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		}
		var r struct {
			Data struct {
				Result []struct {
					Stream map[string]string `json:"stream"`
					Values [][2]string       `json:"values"`
				} `json:"result"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
			return nil, err
		}
		var lines []Line
		for _, s := range r.Data.Result {
			member := s.Stream["host"]
			if member == "" {
				member = s.Stream["hostname"]
			}
			for _, v := range s.Values {
				ns, _ := strconv.ParseInt(v[0], 10, 64)
				l := Line{T: time.Unix(0, ns), Member: member, Text: v[1]}
				classify(&l)
				lines = append(lines, l)
			}
		}
		sort.Slice(lines, func(i, j int) bool { return lines[i].T.Before(lines[j].T) })
		return lines, nil
	}
	lines, err := query(time.Now().Add(-6*time.Hour), "backward", tail)
	if err != nil {
		return err
	}
	last := time.Now().Add(-10 * time.Second)
	for _, l := range lines {
		select {
		case out <- l:
		case <-ctx.Done():
			return nil
		}
		last = l.T
	}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		lines, err := query(last.Add(time.Nanosecond), "forward", 1000)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		for _, l := range lines {
			select {
			case out <- l:
			case <-ctx.Done():
				return nil
			}
			last = l.T
		}
	}
}
