package corefile

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

type splice struct {
	start, end int
	text       string
}

func apply(src string, edits []splice) string {
	sort.Slice(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	for _, e := range edits {
		src = src[:e.start] + e.text + src[e.end:]
	}
	return src
}

// ---------------------------------------------------------------------------------------------------------
// Hosts plugin

type HostEntry struct {
	IP      string   `json:"ip"`
	Names   []string `json:"names"`
	Section string   `json:"section,omitempty"`
	Line    int      `json:"line"`
}

type HostsBlock struct {
	Block   string      `json:"block"` // server block keys, e.g. "example.lab"
	Line    int         `json:"line"`
	Entries []HostEntry `json:"entries"`
	// Sections in file order (from "### Name" comments), so the UI can offer them for new entries.
	Sections []string `json:"sections"`
	// Options are non-entry directives inside hosts {} (fallthrough, ttl, reload, ...).
	Options []string `json:"options"`
	// File is set when hosts reads an external hosts file instead of (or as well as) inline entries.
	File string `json:"file,omitempty"`
}

func isIP(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

func sectionName(c string) string {
	t := strings.TrimSpace(strings.TrimLeft(c, "#"))
	return t
}

// isSectionHeader: "### Name" (3+ hashes) or "# Name" without an IP inside (a commented-out entry is not a
// header).
func isSectionHeader(c string) bool {
	t := strings.TrimSpace(c)
	if !strings.HasPrefix(t, "#") {
		return false
	}
	name := sectionName(t)
	if name == "" {
		return false
	}
	for _, w := range strings.Fields(name) {
		if isIP(w) {
			return false
		}
	}
	return true
}

func blockLabel(b *Node) string { return strings.Join(b.Keys(), " ") }

func (f *File) hostsNodes() []struct{ block, hosts *Node } {
	var out []struct{ block, hosts *Node }
	for _, b := range f.Blocks {
		for _, h := range b.Find("hosts") {
			out = append(out, struct{ block, hosts *Node }{b, h})
		}
	}
	return out
}

func (f *File) Hosts() []HostsBlock {
	var out []HostsBlock
	for _, bh := range f.hostsNodes() {
		h := bh.hosts
		hb := HostsBlock{Block: blockLabel(bh.block), Line: h.Line, Entries: []HostEntry{}, Sections: []string{}, Options: []string{}}
		if args := h.Args(); len(args) > 0 {
			hb.File = args[0]
		}
		seen := map[string]bool{}
		for _, c := range h.BodyComments {
			if isSectionHeader(c.Text) {
				s := sectionName(c.Text)
				if !seen[s] {
					hb.Sections = append(hb.Sections, s)
					seen[s] = true
				}
			}
		}
		for _, ch := range h.Children {
			if isIP(ch.Name()) {
				hb.Entries = append(hb.Entries, HostEntry{IP: ch.Name(), Names: ch.Args(), Section: f.sectionOf(h, ch), Line: ch.Line})
			} else {
				hb.Options = append(hb.Options, strings.TrimSpace(f.Src[ch.Words[0].Start:ch.Words[len(ch.Words)-1].End]))
			}
		}
		out = append(out, hb)
	}
	return out
}

func (f *File) sectionOf(h, entry *Node) string {
	s := ""
	for _, c := range h.BodyComments {
		if c.Start > entry.Span[0] {
			break
		}
		if isSectionHeader(c.Text) {
			s = sectionName(c.Text)
		}
	}
	return s
}

func (f *File) findHosts(block string) (*Node, error) {
	var found []*Node
	for _, bh := range f.hostsNodes() {
		if blockLabel(bh.block) == block {
			found = append(found, bh.hosts)
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("no hosts plugin in block %q", block)
	}
	if len(found) > 1 {
		return nil, fmt.Errorf("block %q has several hosts plugins", block)
	}
	return found[0], nil
}

func findEntry(h *Node, ip string, names []string) (*Node, error) {
	key := strings.Join(names, " ")
	for _, ch := range h.Children {
		if ch.Name() == ip && strings.Join(ch.Args(), " ") == key {
			return ch, nil
		}
	}
	return nil, fmt.Errorf("entry %s %s not found (changed since you loaded it?)", ip, key)
}

func validateEntry(ip string, names []string) error {
	if !isIP(ip) {
		return fmt.Errorf("%q is not an IP address", ip)
	}
	if len(names) == 0 {
		return fmt.Errorf("at least one name is required")
	}
	for _, n := range names {
		if n == "" || strings.ContainsAny(n, " \t#{}\"") {
			return fmt.Errorf("invalid name %q", n)
		}
	}
	return nil
}

// entryLine renders an entry using the separator style of its neighbours (tabs in hand-written files).
func (f *File) entryLine(h *Node, indent, ip string, names []string) string {
	sep := " "
	for _, ch := range h.Children {
		if isIP(ch.Name()) && len(ch.Words) > 1 {
			sep = f.Src[ch.Words[0].End:ch.Words[1].Start]
			break
		}
	}
	return indent + ip + sep + strings.Join(names, " ") + "\n"
}

func (f *File) HostsAdd(block, section, ip string, names []string) (string, error) {
	if err := validateEntry(ip, names); err != nil {
		return "", err
	}
	h, err := f.findHosts(block)
	if err != nil {
		return "", err
	}
	for _, ch := range h.Children {
		if ch.Name() == ip && strings.Join(ch.Args(), " ") == strings.Join(names, " ") {
			return "", fmt.Errorf("entry %s %s already exists", ip, strings.Join(names, " "))
		}
	}
	indent := f.ChildIndent(h)
	var after *Node // insert after the last entry of the section (or of the whole block)
	var firstOption *Node
	for _, ch := range h.Children {
		if !isIP(ch.Name()) {
			if firstOption == nil && after != nil {
				firstOption = ch
			}
			continue
		}
		if section == "" || f.sectionOf(h, ch) == section {
			after = ch
		}
	}
	line := f.entryLine(h, indent, ip, names)
	var pos int
	switch {
	case after != nil:
		pos = after.Span[1]
	case section != "":
		// section header without entries: insert right after the header comment line
		pos = -1
		for _, c := range h.BodyComments {
			if isSectionHeader(c.Text) && sectionName(c.Text) == section {
				pos = strings.IndexByte(f.Src[c.End:], '\n') + c.End + 1
			}
		}
		if pos < 0 {
			return "", fmt.Errorf("section %q not found in %s", section, block)
		}
	default:
		// empty hosts block: before the first option (fallthrough), else before '}'
		if len(h.Children) > 0 {
			pos = h.Children[0].Span[0]
		} else {
			pos = strings.LastIndexByte(f.Src[:h.Close.Start], '\n') + 1
		}
	}
	return apply(f.Src, []splice{{pos, pos, line}}), nil
}

func (f *File) HostsUpdate(block, oldIP string, oldNames []string, ip string, names []string) (string, error) {
	if err := validateEntry(ip, names); err != nil {
		return "", err
	}
	h, err := f.findHosts(block)
	if err != nil {
		return "", err
	}
	e, err := findEntry(h, oldIP, oldNames)
	if err != nil {
		return "", err
	}
	// keep the original separator and any trailing comment
	sep := " "
	if len(e.Words) > 1 {
		sep = f.Src[e.Words[0].End:e.Words[1].Start]
	}
	start, end := e.Words[0].Start, e.Words[len(e.Words)-1].End
	return apply(f.Src, []splice{{start, end, ip + sep + strings.Join(names, " ")}}), nil
}

func (f *File) HostsDelete(block, ip string, names []string) (string, error) {
	h, err := f.findHosts(block)
	if err != nil {
		return "", err
	}
	e, err := findEntry(h, ip, names)
	if err != nil {
		return "", err
	}
	return apply(f.Src, []splice{{e.Span[0], e.Span[1], ""}}), nil
}

// ---------------------------------------------------------------------------------------------------------
// Log level
//
// CoreDNS has no runtime log level: query logging is the `log` plugin, filtered by response class. The
// selector maps levels to `log` class sets. Note `log error` is NOT a class filter: positional arguments
// are zone names, so it only logs queries for names under "error." (a common mistake).

type LogLevel string

const (
	LogOff     LogLevel = "off"
	LogError   LogLevel = "error"   // class error
	LogDenial  LogLevel = "denial"  // class denial error
	LogAll     LogLevel = "all"     // every query
	LogCustom  LogLevel = "custom"  // something the selector can't express (names, formats, other classes)
	LogSuspect LogLevel = "suspect" // `log <word>` that looks like a class but is parsed as a zone name
)

var levelClasses = map[LogLevel][]string{
	LogError:  {"error"},
	LogDenial: {"denial", "error"},
}

type BlockLog struct {
	Block   string   `json:"block"`
	Line    int      `json:"line"`
	Level   LogLevel `json:"level"`
	Via     string   `json:"via,omitempty"` // "inline", "import <snippet>"
	Raw     string   `json:"raw,omitempty"`
	Warning string   `json:"warning,omitempty"`
	Debug   bool     `json:"debug"`
}

var classWords = map[string]bool{"all": true, "denial": true, "error": true, "success": true}

// logLevelOf interprets one `log` directive.
func logLevelOf(n *Node) (LogLevel, string) {
	args := n.Args()
	if len(n.Children) == 0 {
		if len(args) == 0 {
			return LogAll, ""
		}
		if len(args) == 1 && classWords[args[0]] {
			return LogSuspect, fmt.Sprintf("`log %s` logs queries for the zone %q only, not %s-class responses; use `log { class %s }`", args[0], args[0]+".", args[0], args[0])
		}
		return LogCustom, ""
	}
	if len(args) > 0 {
		return LogCustom, ""
	}
	var classes []string
	for _, c := range n.Children {
		if c.Name() != "class" {
			return LogCustom, ""
		}
		classes = append(classes, c.Args()...)
	}
	set := map[string]bool{}
	for _, c := range classes {
		set[c] = true
	}
	switch {
	case set["all"] || (set["denial"] && set["error"] && set["success"]):
		return LogAll, ""
	case len(set) == 1 && set["error"]:
		return LogError, ""
	case len(set) == 2 && set["denial"] && set["error"]:
		return LogDenial, ""
	}
	return LogCustom, ""
}

// snippetLog returns the level of a snippet whose only directive is `log`.
func snippetLog(s *Node) (LogLevel, bool) {
	if len(s.Children) != 1 || s.Children[0].Name() != "log" {
		return "", false
	}
	l, _ := logLevelOf(s.Children[0])
	return l, true
}

func (f *File) LogLevels() []BlockLog {
	snips := f.Snippets()
	var out []BlockLog
	for _, b := range f.ServerBlocks() {
		bl := BlockLog{Block: blockLabel(b), Line: b.Line, Level: LogOff}
		bl.Debug = len(b.Find("debug")) > 0
		for _, c := range b.Children {
			switch c.Name() {
			case "log":
				l, warn := logLevelOf(c)
				bl.Level, bl.Via, bl.Warning = l, "inline", warn
				bl.Raw = strings.TrimSpace(f.Src[c.Span[0]:c.Span[1]])
			case "import":
				if a := c.Args(); len(a) == 1 {
					if s, ok := snips[a[0]]; ok {
						if l, ok := snippetLog(s); ok {
							bl.Level, bl.Via = l, "import "+a[0]
						} else if len(s.Find("log")) > 0 {
							l, warn := logLevelOf(s.Find("log")[0])
							bl.Level, bl.Via, bl.Warning = l, "import "+a[0], warn
						}
					}
				}
			}
		}
		out = append(out, bl)
	}
	return out
}

func (f *File) findBlock(label string) (*Node, error) {
	var found *Node
	for _, b := range f.ServerBlocks() {
		if blockLabel(b) == label {
			if found != nil {
				return nil, fmt.Errorf("several server blocks named %q", label)
			}
			found = b
		}
	}
	if found == nil {
		return nil, fmt.Errorf("server block %q not found", label)
	}
	return found, nil
}

func renderLog(indent, unit string, level LogLevel) string {
	switch level {
	case LogAll:
		return indent + "log\n"
	case LogError, LogDenial:
		return indent + "log {\n" + indent + unit + "class " + strings.Join(levelClasses[level], " ") + "\n" + indent + "}\n"
	}
	return ""
}

// SetLogLevel rewrites the query logging of a server block. If the file already defines a log-only snippet
// for the target level (e.g. "(loglevel-error)"), the block imports it, following the file's own convention;
// otherwise an inline `log` directive is written. Other log directives / log-only imports in the block are
// removed. The `errors` plugin is never touched: errors keep being logged at every level.
func (f *File) SetLogLevel(block string, level LogLevel) (string, error) {
	if _, ok := map[LogLevel]bool{LogOff: true, LogError: true, LogDenial: true, LogAll: true}[level]; !ok {
		return "", fmt.Errorf("unknown log level %q", level)
	}
	b, err := f.findBlock(block)
	if err != nil {
		return "", err
	}
	snips := f.Snippets()
	snippetFor := ""
	if level != LogOff {
		names := make([]string, 0, len(snips))
		for n := range snips {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if l, ok := snippetLog(snips[n]); ok && l == level {
				snippetFor = n
				break
			}
		}
	}
	var edits []splice
	anchor := -1 // index in edits of the first removed node: the replacement goes where logging was before
	for _, c := range b.Children {
		remove := false
		switch c.Name() {
		case "log":
			remove = true
		case "import":
			if a := c.Args(); len(a) == 1 {
				if s, ok := snips[a[0]]; ok {
					if _, ok := snippetLog(s); ok {
						remove = true
					}
				}
			}
		}
		if remove {
			if anchor < 0 {
				anchor = len(edits)
			}
			edits = append(edits, splice{c.Span[0], c.Span[1], ""})
		}
	}
	indent := f.ChildIndent(b)
	unit := strings.TrimPrefix(indent, f.Indent(b.Span[0]))
	if unit == "" {
		unit = "  "
	}
	var text string
	if snippetFor != "" {
		text = indent + "import " + snippetFor + "\n"
	} else {
		text = renderLog(indent, unit, level)
	}
	if text != "" && anchor >= 0 {
		edits[anchor].text = text
	} else if text != "" {
		pos := 0
		{
			// after the leading imports, else right after '{'
			pos = f.lineEndAfter(b.Open.End)
			for _, c := range b.Children {
				if c.Name() != "import" {
					break
				}
				pos = c.Span[1]
			}
		}
		edits = append(edits, splice{pos, pos, text})
	}
	return apply(f.Src, edits), nil
}

func (f *File) lineEndAfter(off int) int {
	i := strings.IndexByte(f.Src[off:], '\n')
	if i < 0 {
		return len(f.Src)
	}
	return off + i + 1
}

// SetDebug toggles the `debug` plugin in a server block.
func (f *File) SetDebug(block string, on bool) (string, error) {
	b, err := f.findBlock(block)
	if err != nil {
		return "", err
	}
	existing := b.Find("debug")
	if on == (len(existing) > 0) {
		return f.Src, nil
	}
	if !on {
		var edits []splice
		for _, d := range existing {
			edits = append(edits, splice{d.Span[0], d.Span[1], ""})
		}
		return apply(f.Src, edits), nil
	}
	pos := f.lineEndAfter(b.Open.End)
	for _, c := range b.Children {
		if c.Name() != "import" {
			break
		}
		pos = c.Span[1]
	}
	return apply(f.Src, []splice{{pos, pos, f.ChildIndent(b) + "debug\n"}}), nil
}

// ---------------------------------------------------------------------------------------------------------
// Overview

type BlockInfo struct {
	Label   string   `json:"label"`
	Snippet bool     `json:"snippet"`
	Line    int      `json:"line"`
	Plugins []string `json:"plugins"`
	Imports []string `json:"imports"`
	Zones   []string `json:"zoneFiles"` // files referenced by `file` / `auto` / `hosts <file>`
}

func (f *File) Overview() []BlockInfo {
	var out []BlockInfo
	for _, b := range f.Blocks {
		if b.Name() == "import" {
			continue
		}
		bi := BlockInfo{Label: blockLabel(b), Snippet: b.IsSnippet(), Line: b.Line, Plugins: []string{}, Imports: []string{}, Zones: []string{}}
		if bi.Snippet {
			bi.Label = b.SnippetName()
		}
		for _, c := range b.Children {
			if c.Name() == "import" {
				bi.Imports = append(bi.Imports, c.Args()...)
				continue
			}
			bi.Plugins = append(bi.Plugins, c.Name())
			switch c.Name() {
			case "file", "auto":
				if a := c.Args(); len(a) > 0 {
					bi.Zones = append(bi.Zones, a[0])
				}
			}
		}
		out = append(out, bi)
	}
	return out
}
