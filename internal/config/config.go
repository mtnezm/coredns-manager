// Package config loads the YAML configuration. ${VAR} placeholders are expanded from the environment so
// secrets can come from Kubernetes Secrets / compose env files.
package config

import (
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Listen    string     `yaml:"listen"`
	DataDir   string     `yaml:"dataDir"`
	PublicURL string     `yaml:"publicURL"`
	Auth      Auth       `yaml:"auth"`
	Sources   []Source   `yaml:"sources"`
	Instances []Instance `yaml:"instances"`
	// PollInterval for instance status (metrics, health, DNS probes).
	PollInterval time.Duration `yaml:"pollInterval"`
	// ExtraPlugins: plugin names of custom CoreDNS builds, accepted by validation.
	ExtraPlugins []string `yaml:"extraPlugins"`
	// TrustedProxies: reverse proxies whose X-Forwarded-For is believed (CIDRs). The client address is the
	// rightmost X-Forwarded-For entry not in this list. Default: loopback only; list your reverse proxy.
	TrustedProxies []string `yaml:"trustedProxies"`
}

type Auth struct {
	Local struct {
		Enabled bool `yaml:"enabled"`
		// MinPasswordLength for local accounts (default 12).
		MinPasswordLength int `yaml:"minPasswordLength"`
	} `yaml:"local"`
	OIDC OIDC `yaml:"oidc"`
	// EditModeTimeout: Edit mode drops back to Read-only after this much inactivity.
	EditModeTimeout time.Duration `yaml:"editModeTimeout"`
	SessionTTL      time.Duration `yaml:"sessionTTL"`
	// SecureCookies: set false only for plain-HTTP local development.
	SecureCookies *bool `yaml:"secureCookies"`
}

type OIDC struct {
	Enabled      bool     `yaml:"enabled"`
	Name         string   `yaml:"name"` // button label, e.g. "Authentik"
	Issuer       string   `yaml:"issuer"`
	ClientID     string   `yaml:"clientID"`
	ClientSecret string   `yaml:"clientSecret"`
	Scopes       []string `yaml:"scopes"`
	GroupsClaim  string   `yaml:"groupsClaim"`
	// Group -> role mapping. A user gets the highest role of their groups; no match = no access unless
	// DefaultRole is set.
	AdminGroups  []string `yaml:"adminGroups"`
	EditorGroups []string `yaml:"editorGroups"`
	ViewerGroups []string `yaml:"viewerGroups"`
	DefaultRole  string   `yaml:"defaultRole"`
}

type Source struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	// Type: gitea | kubernetes | local
	Type     string `yaml:"type"`
	ReadOnly bool   `yaml:"readOnly"`
	// ZoneOrigins maps zone file names to their origin when the file has no $ORIGIN.
	ZoneOrigins map[string]string `yaml:"zoneOrigins"`

	Gitea      *GiteaSource `yaml:"gitea"`
	Kubernetes *KubeSource  `yaml:"kubernetes"`
	Local      *LocalSource `yaml:"local"`
}

type GiteaSource struct {
	URL    string `yaml:"url"`
	Repo   string `yaml:"repo"` // owner/name
	Branch string `yaml:"branch"`
	Dir    string `yaml:"dir"` // subdirectory holding the Corefile ("" = root)
	Token  string `yaml:"token"`
	// Exclude file names from the editor (README.md, .gitignore, ... are excluded by default).
	Exclude []string `yaml:"exclude"`
	// Workflow file name whose runs are shown as deployments (e.g. coredns.yaml); empty = all runs.
	Workflow string `yaml:"workflow"`
}

type KubeSource struct {
	// APIServer: empty = in-cluster (service account). For development, `kubectl proxy` URL.
	APIServer string `yaml:"apiServer"`
	Namespace string `yaml:"namespace"`
	ConfigMap string `yaml:"configMap"`
}

type LocalSource struct {
	Dir     string   `yaml:"dir"`
	Exclude []string `yaml:"exclude"`
}

type Instance struct {
	ID     string `yaml:"id"`
	Name   string `yaml:"name"`
	Source string `yaml:"source"`
	// Role is informational: primary, backup, cluster, ...
	Role string `yaml:"role"`
	// Endpoints (static instances). For kubernetes instances they're derived per pod.
	Metrics string `yaml:"metrics"` // http://host:9153/metrics
	Health  string `yaml:"health"`  // http://host:8080/health
	Ready   string `yaml:"ready"`   // http://host:8181/ready
	DNS     string `yaml:"dns"`     // host:port for SOA probes
	// Probes: zones whose SOA serial is queried and compared with the source's zone file.
	Probes []string `yaml:"probes"`

	Kubernetes *KubeInstance `yaml:"kubernetes"`
	Logs       Logs          `yaml:"logs"`
}

type KubeInstance struct {
	APIServer   string `yaml:"apiServer"`
	Namespace   string `yaml:"namespace"`
	Selector    string `yaml:"selector"` // k8s-app=kube-dns
	MetricsPort int    `yaml:"metricsPort"`
	HealthPort  int    `yaml:"healthPort"`
	DNSPort     int    `yaml:"dnsPort"`
}

type Logs struct {
	// Type: docker | kubernetes | loki | none
	Type string `yaml:"type"`
	// docker: container on the local Docker socket
	Container string `yaml:"container"`
	Socket    string `yaml:"socket"`
	// loki
	URL      string `yaml:"url"`
	Query    string `yaml:"query"` // LogQL stream selector, e.g. {host="dns1",container="coredns"}
	TenantID string `yaml:"tenantID"`
}

var envRe = regexp.MustCompile(`\$\{([A-Z0-9_]+)\}`)

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	expanded := envRe.ReplaceAllStringFunc(string(b), func(m string) string {
		return os.Getenv(envRe.FindStringSubmatch(m)[1])
	})
	c := &Config{}
	if err := yaml.Unmarshal([]byte(expanded), c); err != nil {
		return nil, err
	}
	c.defaults()
	return c, c.validate()
}

func (c *Config) defaults() {
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.DataDir == "" {
		c.DataDir = "/data"
	}
	if c.TrustedProxies == nil {
		c.TrustedProxies = []string{"127.0.0.0/8", "::1/128"}
	}
	if c.PollInterval == 0 {
		c.PollInterval = 10 * time.Second
	}
	if c.Auth.Local.MinPasswordLength <= 0 {
		c.Auth.Local.MinPasswordLength = 12
	}
	if c.Auth.EditModeTimeout == 0 {
		c.Auth.EditModeTimeout = 15 * time.Minute
	}
	if c.Auth.SessionTTL == 0 {
		c.Auth.SessionTTL = 7 * 24 * time.Hour
	}
	if c.Auth.OIDC.Name == "" {
		c.Auth.OIDC.Name = "SSO"
	}
	if len(c.Auth.OIDC.Scopes) == 0 {
		c.Auth.OIDC.Scopes = []string{"openid", "profile", "email"} // Authentik: groups come with "profile"
	}
	if c.Auth.OIDC.GroupsClaim == "" {
		c.Auth.OIDC.GroupsClaim = "groups"
	}
	for i := range c.Sources {
		s := &c.Sources[i]
		if s.Name == "" {
			s.Name = s.ID
		}
		if s.Gitea != nil && s.Gitea.Branch == "" {
			s.Gitea.Branch = "main"
		}
	}
	for i := range c.Instances {
		in := &c.Instances[i]
		if in.Name == "" {
			in.Name = in.ID
		}
		if k := in.Kubernetes; k != nil {
			if k.MetricsPort == 0 {
				k.MetricsPort = 9153
			}
			if k.HealthPort == 0 {
				k.HealthPort = 8080
			}
			if k.DNSPort == 0 {
				k.DNSPort = 53
			}
		}
		if in.Logs.Type == "docker" && in.Logs.Socket == "" {
			in.Logs.Socket = "/var/run/docker.sock"
		}
	}
}

func (c *Config) validate() error {
	ids := map[string]bool{}
	for _, s := range c.Sources {
		if s.ID == "" || ids[s.ID] {
			return fmt.Errorf("source id %q missing or duplicated", s.ID)
		}
		ids[s.ID] = true
		ok := map[string]bool{"gitea": s.Gitea != nil, "kubernetes": s.Kubernetes != nil, "local": s.Local != nil}
		if v, known := ok[s.Type]; !known || !v {
			return fmt.Errorf("source %s: type %q needs a matching %q section", s.ID, s.Type, s.Type)
		}
	}
	iids := map[string]bool{}
	for _, in := range c.Instances {
		if in.ID == "" || iids[in.ID] {
			return fmt.Errorf("instance id %q missing or duplicated", in.ID)
		}
		iids[in.ID] = true
		if in.Source != "" && !ids[in.Source] {
			return fmt.Errorf("instance %s: unknown source %q", in.ID, in.Source)
		}
		switch in.Logs.Type {
		case "", "none", "docker", "kubernetes", "loki":
		default:
			return fmt.Errorf("instance %s: unknown logs type %q", in.ID, in.Logs.Type)
		}
	}
	for _, cidr := range c.TrustedProxies {
		if _, err := netip.ParsePrefix(cidr); err != nil {
			return fmt.Errorf("trustedProxies: %w", err)
		}
	}
	if !c.Auth.Local.Enabled && !c.Auth.OIDC.Enabled {
		return fmt.Errorf("enable at least one of auth.local and auth.oidc")
	}
	return nil
}

func (c *Config) SourceByID(id string) *Source {
	for i := range c.Sources {
		if c.Sources[i].ID == id {
			return &c.Sources[i]
		}
	}
	return nil
}
