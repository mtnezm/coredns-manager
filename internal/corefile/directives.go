package corefile

import "sync"

// builtinDirectives: plugins compiled into the official CoreDNS image (core/dnsserver/zdirectives.go,
// CoreDNS 1.15). Custom builds can add theirs with config `extraPlugins`.
var builtinDirectives = []string{
	"root", "metadata", "geoip", "cancel", "proxyproto", "quic", "grpc_server", "https", "https3", "timeouts",
	"multisocket", "reload", "nsid", "bufsize", "bind", "debug", "trace", "ready", "health", "pprof", "shed",
	"prometheus", "errors", "log", "dnstap", "local", "dns64", "siit", "any", "chaos", "loadbalance", "tsig",
	"rewrite", "autopath", "acl", "cache", "header", "dnssec", "tls", "minimal", "template", "transfer",
	"dynupdate", "hosts", "route53", "azure", "clouddns", "k8s_external", "kubernetes", "file", "auto",
	"secondary", "etcd", "loop", "forward", "grpc", "erratic", "whoami", "on", "sign", "view", "nomad",
}

var (
	dirMu sync.RWMutex
	extra []string
)

// SetExtraDirectives registers plugins of custom CoreDNS builds.
func SetExtraDirectives(d []string) {
	dirMu.Lock()
	defer dirMu.Unlock()
	extra = append([]string{}, d...)
}

func Directives() []string {
	dirMu.RLock()
	defer dirMu.RUnlock()
	return append(append([]string{}, builtinDirectives...), extra...)
}
