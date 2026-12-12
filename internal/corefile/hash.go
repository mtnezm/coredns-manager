package corefile

import (
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/coredns/caddy/caddyfile"
)

// ConfigHash reproduces the hash CoreDNS's reload plugin exports as coredns_reload_version_info: SHA512 of
// the JSON encoding of the parsed server blocks (comments and whitespace don't count). Matching it against
// an instance's metric proves which Corefile that instance is running.
func ConfigHash(src string) (string, error) {
	sb, err := caddyfile.Parse("Corefile", bytes.NewReader([]byte(src)), nil)
	if err != nil {
		return "", err
	}
	j, err := json.Marshal(sb)
	if err != nil {
		return "", err
	}
	s := sha512.Sum512(j)
	return hex.EncodeToString(s[:]), nil
}

type Problem struct {
	Severity string `json:"severity"` // "error" blocks applying, "warning" doesn't
	Msg      string `json:"msg"`
}

// Validate runs CoreDNS's own Corefile parser (braces, snippets, env placeholders) and the lossless parser,
// then a few semantic checks. Imports of external files can't be resolved here and are tolerated.
func Validate(src string) []Problem {
	var out []Problem
	if _, err := caddyfile.Parse("Corefile", bytes.NewReader([]byte(src)), nil); err != nil {
		msg := err.Error()
		if !strings.Contains(msg, "no such file") && !strings.Contains(msg, "Could not import") {
			out = append(out, Problem{"error", msg})
		}
	} else if _, err := caddyfile.Parse("Corefile", bytes.NewReader([]byte(src)), Directives()); err != nil {
		// syntax is fine but a plugin name is unknown: CoreDNS would refuse to load it
		out = append(out, Problem{"error", err.Error() + " (not a plugin compiled into CoreDNS; add it to extraPlugins if your build has it)"})
	}
	f, err := Parse(src)
	if err != nil {
		return append(out, Problem{"error", err.Error()})
	}
	seen := map[string]int{}
	for _, b := range f.ServerBlocks() {
		for _, k := range b.Keys() {
			k = strings.TrimSuffix(k, ",")
			if prev, ok := seen[k]; ok {
				out = append(out, Problem{"error", fmt.Sprintf("duplicate server block %s (lines %d and %d)", k, prev, b.Line)})
			}
			seen[k] = b.Line
		}
	}
	for _, hb := range f.Hosts() {
		dup := map[string]int{}
		for _, e := range hb.Entries {
			for _, n := range e.Names {
				if prev, ok := dup[n]; ok && prev != e.Line {
					out = append(out, Problem{"warning", fmt.Sprintf("%s: %s is defined on lines %d and %d", hb.Block, n, prev, e.Line)})
				}
				dup[n] = e.Line
			}
		}
	}
	for _, l := range f.LogLevels() {
		if l.Warning != "" {
			out = append(out, Problem{"warning", l.Block + ": " + l.Warning})
		}
	}
	return out
}

func HasErrors(ps []Problem) bool {
	for _, p := range ps {
		if p.Severity == "error" {
			return true
		}
	}
	return false
}
