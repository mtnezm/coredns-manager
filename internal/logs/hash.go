package logs

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/kube"
)

// CoreDNS's reload plugin logs the hash of the configuration it runs at startup and after every reload. The
// coredns_reload_version_info metric only exists after the first reload, so for an instance that has not
// reloaded since it started, the startup line is the evidence of what it runs.
var configHashRe = regexp.MustCompile(`Running configuration SHA512 = ([0-9a-f]{128})`)

const maxScan = 8 << 20

func lastHash(r io.Reader) string {
	sc := bufio.NewScanner(io.LimitReader(r, maxScan))
	sc.Buffer(make([]byte, 256<<10), 256<<10)
	h := ""
	for sc.Scan() {
		if m := configHashRe.FindStringSubmatch(sc.Text()); m != nil {
			h = m[1]
		}
	}
	return h
}

// StartupHash returns the configuration hash a member logged since it started. member is the pod name for
// Kubernetes instances. An empty hash with no error means the line was not found.
func StartupHash(ctx context.Context, in config.Instance, member string, started time.Time) (string, error) {
	switch in.Logs.Type {
	case "kubernetes":
		if in.Kubernetes == nil {
			return "", fmt.Errorf("not a kubernetes instance")
		}
		c, err := kube.Get(in.Kubernetes.APIServer)
		if err != nil {
			return "", err
		}
		// the head of the current container's log holds the startup lines
		body, err := c.PodLogsHead(ctx, in.Kubernetes.Namespace, member, 512<<10)
		if err != nil {
			return "", err
		}
		defer body.Close()
		return lastHash(body), nil
	case "docker":
		cl, base := dockerClient(in.Logs.Socket)
		q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "since": {strconv.FormatInt(started.Add(-time.Minute).Unix(), 10)}}
		req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(base, "/")+"/containers/"+url.PathEscape(in.Logs.Container)+"/logs?"+q.Encode(), nil)
		resp, err := cl.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("container logs: HTTP %d", resp.StatusCode)
		}
		// frame headers are binary noise between lines; the regex still matches the payload
		return lastHash(resp.Body), nil
	case "loki":
		hc := &http.Client{Timeout: 15 * time.Second}
		q := url.Values{
			"query":     {in.Logs.Query + ` |= "Running configuration SHA512"`},
			"start":     {strconv.FormatInt(started.Add(-time.Minute).UnixNano(), 10)},
			"end":       {strconv.FormatInt(time.Now().UnixNano(), 10)},
			"direction": {"backward"},
			"limit":     {"1"},
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(in.Logs.URL, "/")+"/loki/api/v1/query_range?"+q.Encode(), nil)
		if in.Logs.TenantID != "" {
			req.Header.Set("X-Scope-OrgID", in.Logs.TenantID)
		}
		resp, err := hc.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("loki: HTTP %d", resp.StatusCode)
		}
		var r struct {
			Data struct {
				Result []struct {
					Values [][2]string `json:"values"`
				} `json:"result"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
			return "", err
		}
		h := ""
		var newest int64
		for _, s := range r.Data.Result {
			for _, v := range s.Values {
				ns, _ := strconv.ParseInt(v[0], 10, 64)
				if m := configHashRe.FindStringSubmatch(v[1]); m != nil && ns >= newest {
					h, newest = m[1], ns
				}
			}
		}
		return h, nil
	}
	return "", nil
}
