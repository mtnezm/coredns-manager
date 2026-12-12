package corefile

import (
	"errors"
	"regexp"
	"strings"
)

// CoreDNS's Caddyfile parser reads files for `import <path>` (anything that is not a snippet name, globs included)
// and substitutes environment variables for {$VAR} / {%VAR%}. Run inside this app, both would read the app's
// own filesystem and environment (secrets) and echo them back in parse errors, and `import /dev/zero` would hang
// it. Content from users therefore goes through neutralize() before the Caddyfile parser sees it.

var envRe = regexp.MustCompile(`\{[$%][^}\s]*\}`)

// ErrUnhashable: the config depends on files or environment on the CoreDNS host, so its hash can't be computed
// here.
var ErrUnhashable = errors.New("config uses file imports or environment placeholders")

type neutralized struct {
	src         string
	fileImports []string
	envRefs     bool
}

func neutralize(src string) (*neutralized, error) {
	f, err := Parse(src)
	if err != nil {
		return nil, err
	}
	n := &neutralized{}
	snips := f.Snippets()
	var edits []splice
	var walk func(nodes []*Node)
	walk = func(nodes []*Node) {
		for _, nd := range nodes {
			if nd.Name() == "import" {
				args := nd.Args()
				if len(args) == 0 {
					continue
				}
				if _, ok := snips[args[0]]; !ok {
					n.fileImports = append(n.fileImports, args[0])
					// blank the directive but keep its line count, so parse errors keep their line numbers
					text := src[nd.Words[0].Start:nd.Words[len(nd.Words)-1].End]
					edits = append(edits, splice{nd.Words[0].Start, nd.Words[len(nd.Words)-1].End, "#" + strings.Repeat(" ", max(0, len(text)-1-strings.Count(text, "\n"))) + strings.Repeat("\n", strings.Count(text, "\n"))})
				}
				continue
			}
			walk(nd.Children)
		}
	}
	walk(f.Blocks)
	out := apply(src, edits)
	if envRe.MatchString(out) {
		n.envRefs = true
		out = envRe.ReplaceAllString(out, "ENV_PLACEHOLDER")
	}
	n.src = out
	return n, nil
}
