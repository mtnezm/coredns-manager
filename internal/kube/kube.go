// Package kube is a minimal Kubernetes REST client: in-cluster service account, or a `kubectl proxy` URL
// for development. Only what the app needs (ConfigMaps, pods, pod logs).
package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const saDir = "/var/run/secrets/kubernetes.io/serviceaccount"

type Client struct {
	base   string
	token  string
	http   *http.Client // short requests
	stream *http.Client // log streams (no timeout)
}

var (
	clientsMu sync.Mutex
	clients   = map[string]*Client{}
)

// Get returns a shared client for apiServer ("" = in-cluster).
func Get(apiServer string) (*Client, error) {
	clientsMu.Lock()
	defer clientsMu.Unlock()
	if c, ok := clients[apiServer]; ok {
		return c, nil
	}
	c, err := newClient(apiServer)
	if err != nil {
		return nil, err
	}
	clients[apiServer] = c
	return c, nil
}

func newClient(apiServer string) (*Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	c := &Client{base: strings.TrimSuffix(apiServer, "/")}
	if apiServer == "" {
		host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
		if host == "" {
			return nil, fmt.Errorf("not running in a cluster and no apiServer configured")
		}
		ca, err := os.ReadFile(saDir + "/ca.crt")
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(ca)
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		c.base = "https://" + host + ":" + port
		c.token = "file" // re-read on each request: projected tokens rotate
	}
	c.http = &http.Client{Transport: tr, Timeout: 15 * time.Second}
	c.stream = &http.Client{Transport: tr}
	return c, nil
}

func (c *Client) req(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		t, err := os.ReadFile(saDir + "/token")
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(t)))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	return req, nil
}

type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("kubernetes API %d: %s", e.Code, e.Message) }

func IsConflict(err error) bool {
	e, ok := err.(*APIError)
	return ok && e.Code == http.StatusConflict
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	req, err := c.req(ctx, method, path, body)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var st struct{ Message string }
		_ = json.Unmarshal(b, &st)
		if st.Message == "" {
			st.Message = strings.TrimSpace(string(b))
		}
		return &APIError{resp.StatusCode, st.Message}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

type ObjectMeta struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace,omitempty"`
	ResourceVersion string            `json:"resourceVersion,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Annotations     map[string]string `json:"annotations,omitempty"`
}

type ConfigMap struct {
	APIVersion string            `json:"apiVersion"`
	Kind       string            `json:"kind"`
	Metadata   ObjectMeta        `json:"metadata"`
	Data       map[string]string `json:"data"`
}

func (c *Client) GetConfigMap(ctx context.Context, ns, name string) (*ConfigMap, error) {
	cm := &ConfigMap{}
	return cm, c.do(ctx, "GET", fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", ns, name), nil, cm)
}

// UpdateConfigMap replaces the ConfigMap; metadata.resourceVersion makes it fail with 409 if it changed.
func (c *Client) UpdateConfigMap(ctx context.Context, cm *ConfigMap) (*ConfigMap, error) {
	cm.APIVersion, cm.Kind = "v1", "ConfigMap"
	out := &ConfigMap{}
	return out, c.do(ctx, "PUT", fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", cm.Metadata.Namespace, cm.Metadata.Name), cm, out)
}

type Pod struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     struct {
		NodeName   string `json:"nodeName"`
		Containers []struct {
			Name string `json:"name"`
		} `json:"containers"`
	} `json:"spec"`
	Status struct {
		Phase      string `json:"phase"`
		PodIP      string `json:"podIP"`
		StartTime  string `json:"startTime"`
		Conditions []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions"`
	} `json:"status"`
}

func (p Pod) Ready() bool {
	for _, c := range p.Status.Conditions {
		if c.Type == "Ready" {
			return c.Status == "True"
		}
	}
	return false
}

func (c *Client) ListPods(ctx context.Context, ns, selector string) ([]Pod, error) {
	var out struct{ Items []Pod }
	err := c.do(ctx, "GET", fmt.Sprintf("/api/v1/namespaces/%s/pods?labelSelector=%s", ns, url.QueryEscape(selector)), nil, &out)
	return out.Items, err
}

// PodLogsHead returns the first limitBytes of a pod's current log (the startup lines).
func (c *Client) PodLogsHead(ctx context.Context, ns, pod string, limitBytes int) (io.ReadCloser, error) {
	req, err := c.req(ctx, "GET", fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/log?limitBytes=%d", ns, pod, limitBytes), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, &APIError{resp.StatusCode, strings.TrimSpace(string(b))}
	}
	return resp.Body, nil
}

// PodLogs streams a pod's logs (follow) with timestamps. Close the body to stop.
func (c *Client) PodLogs(ctx context.Context, ns, pod string, tail int, follow bool) (io.ReadCloser, error) {
	q := url.Values{"timestamps": {"true"}, "tailLines": {fmt.Sprint(tail)}}
	if follow {
		q.Set("follow", "true")
	}
	req, err := c.req(ctx, "GET", fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/log?%s", ns, pod, q.Encode()), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := c.stream.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, &APIError{resp.StatusCode, strings.TrimSpace(string(b))}
	}
	return resp.Body, nil
}
