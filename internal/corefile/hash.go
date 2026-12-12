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
// an instance's metric proves which Corefile that instance is running. Configs with file imports or
// environment placeholders return ErrUnhashable: they depend on the CoreDNS host, and resolving them here
// would read this app's files and environment.
func ConfigHash(src string) (string, error) {
	n, err := neutralize(src)
	if err != nil {
		return "", err
	}
	if len(n.fileImports) > 0 || n.envRefs {
		return "", ErrUnhashable
	}
	sb, err := caddyfile.Parse("Corefile", bytes.NewReader([]byte(n.src)), nil)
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

// Validate runs the lossless parser, then CoreDNS's own Corefile parser (braces, snippets, plugin names) on a
// neutralized copy (no file imports, no environment expansion), then a few semantic checks.
func Validate(src string) []Problem {
	var out []Problem
	n, err := neutralize(src)
	if err != nil {
		return []Problem{{"error", err.Error()}}
	}
	for _, fi := range n.fileImports {
		out = append(out, Problem{"warning", fmt.Sprintf("import %s: file imports are not validated here (CoreDNS resolves them on its host)", fi)})
	}
	if n.envRefs {
		out = append(out, Problem{"warning", "environment placeholders ({$VAR}) are not expanded during validation"})
	}
	if _, err := caddyfile.Parse("Corefile", bytes.NewReader([]byte(n.src)), nil); err != nil {
		return append(out, Problem{"error", err.Error()})
	} else if _, err := caddyfile.Parse("Corefile", bytes.NewReader([]byte(n.src)), Directives()); err != nil {
		// syntax is fine but a plugin name is unknown: CoreDNS would refuse to load it
		return append(out, Problem{"error", err.Error() + " (not a plugin compiled into CoreDNS; add it to extraPlugins if your build has it)"})
	}
	f, _ := Parse(src)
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
			for _, nm := range e.Names {
				if prev, ok := dup[nm]; ok && prev != e.Line {
					out = append(out, Problem{"warning", fmt.Sprintf("%s: %s is defined on lines %d and %d", hb.Block, nm, prev, e.Line)})
				}
				dup[nm] = e.Line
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
