// Package instance polls running CoreDNS instances: health, readiness, Prometheus metrics (version, the
// running config hash, rates) and SOA serials over DNS.
package instance

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/kube"
	"github.com/mtnezm/coredns-manager/internal/logs"
)

type Member struct {
	Name    string     `json:"name"`
	Address string     `json:"address"`
	Node    string     `json:"node,omitempty"`
	Up      bool       `json:"up"` // /health OK (or metrics reachable when no health URL)
	Ready   *bool      `json:"ready,omitempty"`
	Error   string     `json:"error,omitempty"`
	Version string     `json:"version,omitempty"`
	Started *time.Time `json:"started,omitempty"`
	// ConfigHash: from coredns_reload_version_info, which only exists after the first reload since start;
	// before that, from the "Running configuration SHA512" line CoreDNS logs at startup. ConfigHashFrom says
	// which ("metric" or "log").
	ConfigHash     string             `json:"configHash,omitempty"`
	ConfigHashFrom string             `json:"configHashFrom,omitempty"`
	ReloadFailed   float64            `json:"reloadFailed"`
	Panics         float64            `json:"panics"`
	QPS            float64            `json:"qps"`
	CacheHitRate   *float64           `json:"cacheHitRate,omitempty"`
	AvgLatencyMs   *float64           `json:"avgLatencyMs,omitempty"`
	Rcodes         map[string]float64 `json:"rcodes"`    // per second
	Types          map[string]float64 `json:"types"`     // per second
	Upstreams      []Upstream         `json:"upstreams"` // per second
	Serials        map[string]uint32  `json:"serials,omitempty"`
	SerialErrors   map[string]string  `json:"serialErrors,omitempty"`
	History        []Point            `json:"history"`
}

type Upstream struct {
	To     string  `json:"to"`
	QPS    float64 `json:"qps"`
	ErrQPS float64 `json:"errQps"`
}

type Point struct {
	T   int64   `json:"t"`
	QPS float64 `json:"qps"`
}

type Status struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Source    string    `json:"source"`
	Role      string    `json:"role"`
	Kind      string    `json:"kind"` // static | kubernetes
	Logs      string    `json:"logs"` // log backend type or "none"
	Members   []Member  `json:"members"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type target struct {
	name, address, node    string
	metrics, health, ready string
	dns                    string
}

type prev struct {
	at time.Time
	c  counters
}

type Poller struct {
	cfg    []config.Instance
	every  time.Duration
	http   *http.Client
	mu     sync.RWMutex
	status map[string]*Status
	prev   map[string]prev    // member key -> last counters
	hist   map[string][]Point // member key -> qps history
	// SOA probes are real queries (they show up in query logs): at most once a minute per member, except
	// while a change is being verified (Refresh).
	probed  map[string]time.Time
	serials map[string]map[string]uint32
	// startup config hash from logs, per member and process start
	logHash map[string]logHash
}

type logHash struct {
	started int64
	hash    string
	tried   time.Time
}

const historyLen = 90

func NewPoller(cfg []config.Instance, every time.Duration) *Poller {
	return &Poller{
		cfg: cfg, every: every,
		http:   &http.Client{Timeout: 4 * time.Second},
		status: map[string]*Status{}, prev: map[string]prev{}, hist: map[string][]Point{},
		probed: map[string]time.Time{}, serials: map[string]map[string]uint32{}, logHash: map[string]logHash{},
	}
}

func (p *Poller) Run(ctx context.Context) {
	p.pollAll(ctx)
	t := time.NewTicker(p.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.pollAll(ctx)
		}
	}
}

// Refresh polls one instance now (after an apply, to see the reload quickly).
func (p *Poller) Refresh(ctx context.Context, id string) {
	for _, in := range p.cfg {
		if in.ID == id {
			p.mu.Lock()
			for k := range p.probed {
				if strings.HasPrefix(k, id+"/") {
					delete(p.probed, k)
				}
			}
			p.mu.Unlock()
			p.poll(ctx, in)
		}
	}
}

func (p *Poller) pollAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, in := range p.cfg {
		wg.Add(1)
		go func(in config.Instance) {
			defer wg.Done()
			p.poll(ctx, in)
		}(in)
	}
	wg.Wait()
}

func (p *Poller) All() []Status {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]Status, 0, len(p.cfg))
	for _, in := range p.cfg {
		if s, ok := p.status[in.ID]; ok {
			out = append(out, *s)
		} else {
			out = append(out, Status{ID: in.ID, Name: in.Name, Source: in.Source, Role: in.Role, Logs: logsType(in), Members: []Member{}})
		}
	}
	return out
}

func (p *Poller) Get(id string) (Status, bool) {
	for _, s := range p.All() {
		if s.ID == id {
			return s, true
		}
	}
	return Status{}, false
}

func logsType(in config.Instance) string {
	if in.Logs.Type == "" {
		return "none"
	}
	return in.Logs.Type
}

func (p *Poller) targets(ctx context.Context, in config.Instance) ([]target, error) {
	if k := in.Kubernetes; k != nil {
		c, err := kube.Get(k.APIServer)
		if err != nil {
			return nil, err
		}
		pods, err := c.ListPods(ctx, k.Namespace, k.Selector)
		if err != nil {
			return nil, err
		}
		var out []target
		for _, pod := range pods {
			ip := pod.Status.PodIP
			t := target{name: pod.Metadata.Name, address: ip, node: pod.Spec.NodeName}
			if ip != "" {
				host := ip
				if net.ParseIP(ip).To4() == nil {
					host = "[" + ip + "]"
				}
				t.metrics = fmt.Sprintf("http://%s:%d/metrics", host, k.MetricsPort)
				t.health = fmt.Sprintf("http://%s:%d/health", host, k.HealthPort)
				t.dns = net.JoinHostPort(ip, strconv.Itoa(k.DNSPort))
			}
			out = append(out, t)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
		return out, nil
	}
	addr := in.DNS
	if addr == "" {
		addr = in.Metrics
	}
	return []target{{name: in.Name, address: addr, metrics: in.Metrics, health: in.Health, ready: in.Ready, dns: in.DNS}}, nil
}

func (p *Poller) poll(ctx context.Context, in config.Instance) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	st := &Status{ID: in.ID, Name: in.Name, Source: in.Source, Role: in.Role, Kind: "static", Logs: logsType(in), Members: []Member{}, UpdatedAt: time.Now()}
	if in.Kubernetes != nil {
		st.Kind = "kubernetes"
	}
	targets, err := p.targets(ctx, in)
	if err != nil {
		st.Error = err.Error()
	}
	var wg sync.WaitGroup
	members := make([]Member, len(targets))
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t target) {
			defer wg.Done()
			members[i] = p.pollMember(ctx, in.ID+"/"+t.name, t, in.Probes)
			p.fillLogHash(ctx, in, in.ID+"/"+t.name, &members[i])
		}(i, t)
	}
	wg.Wait()
	st.Members = members
	p.mu.Lock()
	p.status[in.ID] = st
	p.mu.Unlock()
}

func (p *Poller) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	return p.http.Do(req)
}

func (p *Poller) pollMember(ctx context.Context, key string, t target, probes []string) Member {
	m := Member{Name: t.name, Address: t.address, Node: t.node, Rcodes: map[string]float64{}, Types: map[string]float64{}, Upstreams: []Upstream{}}
	var errs []string
	if t.health != "" {
		resp, err := p.get(ctx, t.health)
		if err != nil {
			errs = append(errs, "health: "+err.Error())
		} else {
			resp.Body.Close()
			m.Up = resp.StatusCode == 200
			if !m.Up {
				errs = append(errs, fmt.Sprintf("health: HTTP %d", resp.StatusCode))
			}
		}
	}
	if t.ready != "" {
		if resp, err := p.get(ctx, t.ready); err == nil {
			resp.Body.Close()
			r := resp.StatusCode == 200
			m.Ready = &r
		}
	}
	if t.metrics != "" {
		resp, err := p.get(ctx, t.metrics)
		if err != nil {
			errs = append(errs, "metrics: "+err.Error())
		} else {
			sc := summarize(parseMetrics(resp.Body))
			resp.Body.Close()
			if t.health == "" {
				m.Up = true
			}
			m.Version, m.ConfigHash, m.ReloadFailed, m.Panics = sc.version, sc.configHash, sc.reloadFailed, sc.panics
			if m.ConfigHash != "" {
				m.ConfigHashFrom = "metric"
			}
			if sc.startTime > 0 {
				st := time.Unix(int64(sc.startTime), 0)
				m.Started = &st
			}
			p.rates(key, &m, sc.c)
		}
	}
	if t.dns != "" && len(probes) > 0 {
		p.mu.Lock()
		due := time.Since(p.probed[key]) >= time.Minute
		cached := p.serials[key]
		p.mu.Unlock()
		if due || cached == nil {
			m.Serials, m.SerialErrors = map[string]uint32{}, map[string]string{}
			for _, z := range probes {
				s, err := soaSerial(ctx, t.dns, z)
				if err != nil {
					m.SerialErrors[z] = err.Error()
				} else {
					m.Serials[z] = s
				}
			}
			p.mu.Lock()
			p.probed[key], p.serials[key] = time.Now(), m.Serials
			p.mu.Unlock()
		} else {
			m.Serials = cached
		}
	}
	if len(errs) > 0 {
		m.Error = errs[0]
	}
	return m
}

func (p *Poller) rates(key string, m *Member, c counters) {
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	pr, ok := p.prev[key]
	p.prev[key] = prev{now, c}
	if !ok {
		m.History = append([]Point{}, p.hist[key]...)
		return
	}
	dt := now.Sub(pr.at).Seconds()
	if dt <= 0 || c.requests < pr.c.requests { // restart: counters reset
		return
	}
	m.QPS = (c.requests - pr.c.requests) / dt
	for k, v := range c.byRcode {
		if d := v - pr.c.byRcode[k]; d > 0 {
			m.Rcodes[k] = d / dt
		}
	}
	for k, v := range c.byType {
		if d := v - pr.c.byType[k]; d > 0 {
			m.Types[k] = d / dt
		}
	}
	if h, ms := c.cacheHits-pr.c.cacheHits, c.cacheMisses-pr.c.cacheMisses; h+ms > 0 {
		r := h / (h + ms)
		m.CacheHitRate = &r
	}
	if n := c.durCount - pr.c.durCount; n > 0 {
		l := (c.durSum - pr.c.durSum) / n * 1000
		m.AvgLatencyMs = &l
	}
	for to, v := range c.upstreams {
		m.Upstreams = append(m.Upstreams, Upstream{To: to, QPS: max(0, (v-pr.c.upstreams[to])/dt), ErrQPS: max(0, (c.upstreamErrs[to]-pr.c.upstreamErrs[to])/dt)})
	}
	sort.Slice(m.Upstreams, func(i, j int) bool { return m.Upstreams[i].To < m.Upstreams[j].To })
	h := append(p.hist[key], Point{now.Unix(), m.QPS})
	if len(h) > historyLen {
		h = h[len(h)-historyLen:]
	}
	p.hist[key] = h
	m.History = append([]Point{}, h...)
}

// fillLogHash sets the config hash from the startup log line when the metric is not there yet.
func (p *Poller) fillLogHash(ctx context.Context, in config.Instance, key string, m *Member) {
	if m.ConfigHash != "" || !m.Up || m.Started == nil || in.Logs.Type == "" || in.Logs.Type == "none" {
		return
	}
	started := m.Started.Unix()
	p.mu.Lock()
	c, ok := p.logHash[key]
	p.mu.Unlock()
	if ok && c.started == started && (c.hash != "" || time.Since(c.tried) < 5*time.Minute) {
		if c.hash != "" {
			m.ConfigHash, m.ConfigHashFrom = c.hash, "log"
		}
		return
	}
	h, err := logs.StartupHash(ctx, in, m.Name, *m.Started)
	p.mu.Lock()
	p.logHash[key] = logHash{started: started, hash: h, tried: time.Now()}
	p.mu.Unlock()
	if err == nil && h != "" {
		m.ConfigHash, m.ConfigHashFrom = h, "log"
	}
}

func soaSerial(ctx context.Context, server, zone string) (uint32, error) {
	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(zone), dns.TypeSOA)
	c := &dns.Client{Timeout: 2 * time.Second}
	r, _, err := c.ExchangeContext(ctx, msg, server)
	if err != nil {
		return 0, err
	}
	if r.Rcode != dns.RcodeSuccess {
		return 0, fmt.Errorf("%s", dns.RcodeToString[r.Rcode])
	}
	for _, rr := range r.Answer {
		if s, ok := rr.(*dns.SOA); ok {
			return s.Serial, nil
		}
	}
	return 0, fmt.Errorf("no SOA in answer")
}
