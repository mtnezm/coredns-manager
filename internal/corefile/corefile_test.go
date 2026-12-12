package corefile

import (
	"os"
	"strings"
	"testing"
)

func load(t *testing.T) *File {
	t.Helper()
	b, err := os.ReadFile("testdata/Corefile")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func reparse(t *testing.T, src string) *File {
	t.Helper()
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, src)
	}
	if ps := Validate(src); HasErrors(ps) {
		t.Fatalf("result does not validate: %v\n%s", ps, src)
	}
	return f
}

// changedLines returns the lines that differ between a and b (assumes a pure insertion/removal/replacement).
func diffCount(a, b string) (removed, added []string) {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	i := 0
	for i < len(al) && i < len(bl) && al[i] == bl[i] {
		i++
	}
	j, k := len(al)-1, len(bl)-1
	for j >= i && k >= i && al[j] == bl[k] {
		j--
		k--
	}
	return al[i : j+1], bl[i : k+1]
}

func TestStructure(t *testing.T) {
	f := load(t)
	if got := len(f.Snippets()); got != 3 {
		t.Errorf("snippets = %d, want 3", got)
	}
	var labels []string
	for _, b := range f.ServerBlocks() {
		labels = append(labels, blockLabel(b))
	}
	if strings.Join(labels, "|") != ".:53|.:5301|example.lab" {
		t.Errorf("blocks = %v", labels)
	}
}

func TestHosts(t *testing.T) {
	f := load(t)
	hb := f.Hosts()
	if len(hb) != 1 {
		t.Fatalf("hosts blocks = %d", len(hb))
	}
	h := hb[0]
	if len(h.Entries) != 4 {
		t.Fatalf("entries = %+v", h.Entries)
	}
	if h.Entries[2].Section != "Servers" || strings.Join(h.Entries[2].Names, ",") != "web.example.lab,www.example.lab" {
		t.Errorf("entry 2 = %+v", h.Entries[2])
	}
	if strings.Join(h.Sections, ",") != "Network,Servers,Empty section,Conflictive hosts" {
		t.Errorf("sections = %v (commented-out entries must not be sections)", h.Sections)
	}
	if strings.Join(h.Options, ",") != "fallthrough" {
		t.Errorf("options = %v", h.Options)
	}
}

func TestHostsAddIntoSection(t *testing.T) {
	f := load(t)
	out, err := f.HostsAdd("example.lab", "Network", "10.0.0.3", []string{"ap.example.lab"})
	if err != nil {
		t.Fatal(err)
	}
	rem, add := diffCount(f.Src, out)
	if len(rem) != 0 || len(add) != 1 || add[0] != "    10.0.0.3\t\tap.example.lab" {
		t.Fatalf("removed %q added %q", rem, add)
	}
	// placed after switch, before the blank line + Servers header
	if !strings.Contains(out, "switch.example.lab\n    10.0.0.3\t\tap.example.lab\n\n    ### Servers") {
		t.Errorf("wrong position:\n%s", out)
	}
	g := reparse(t, out)
	if g.Hosts()[0].Entries[2].Section != "Network" {
		t.Errorf("new entry section = %q", g.Hosts()[0].Entries[2].Section)
	}
}

func TestHostsAddEmptySection(t *testing.T) {
	f := load(t)
	out, err := f.HostsAdd("example.lab", "Empty section", "10.0.5.1", []string{"x.example.lab"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "### Empty section\n    10.0.5.1") {
		t.Errorf("not under header:\n%s", out)
	}
	reparse(t, out)
}

func TestHostsAddDuplicate(t *testing.T) {
	f := load(t)
	if _, err := f.HostsAdd("example.lab", "", "10.0.0.1", []string{"router.example.lab"}); err == nil {
		t.Error("duplicate accepted")
	}
	if _, err := f.HostsAdd("example.lab", "", "not-an-ip", []string{"x"}); err == nil {
		t.Error("bad ip accepted")
	}
}

func TestHostsUpdateKeepsComment(t *testing.T) {
	f := load(t)
	out, err := f.HostsUpdate("example.lab", "10.0.1.11", []string{"db.example.lab"}, "10.0.1.12", []string{"db.example.lab"})
	if err != nil {
		t.Fatal(err)
	}
	rem, add := diffCount(f.Src, out)
	if len(rem) != 1 || len(add) != 1 || add[0] != "    10.0.1.12\tdb.example.lab # primary" {
		t.Fatalf("removed %q added %q", rem, add)
	}
	reparse(t, out)
}

func TestHostsDelete(t *testing.T) {
	f := load(t)
	out, err := f.HostsDelete("example.lab", "10.0.0.2", []string{"switch.example.lab"})
	if err != nil {
		t.Fatal(err)
	}
	rem, add := diffCount(f.Src, out)
	if len(rem) != 1 || len(add) != 0 {
		t.Fatalf("removed %q added %q", rem, add)
	}
	if _, err := f.HostsDelete("example.lab", "10.0.0.2", []string{"nope"}); err == nil {
		t.Error("deleting a missing entry succeeded")
	}
}

func TestLogLevels(t *testing.T) {
	f := load(t)
	ll := f.LogLevels()
	if ll[0].Level != LogSuspect || ll[0].Warning == "" {
		t.Errorf(".:53 = %+v, want suspect `log error`", ll[0])
	}
	if ll[1].Level != LogOff || ll[2].Level != LogOff {
		t.Errorf("levels = %+v", ll)
	}
}

func TestSetLogLevelUsesSnippet(t *testing.T) {
	f := load(t)
	// (loglevel-error) is `class denial error` => LogDenial: the block should import it
	out, err := f.SetLogLevel(".:53", LogDenial)
	if err != nil {
		t.Fatal(err)
	}
	rem, add := diffCount(f.Src, out)
	if len(rem) != 1 || rem[0] != "  log error" || len(add) != 1 || add[0] != "  import loglevel-error" {
		t.Fatalf("removed %q added %q", rem, add)
	}
	g := reparse(t, out)
	if l := g.LogLevels()[0]; l.Level != LogDenial || l.Via != "import loglevel-error" {
		t.Errorf("after = %+v", l)
	}
}

func TestSetLogLevelInline(t *testing.T) {
	f := load(t)
	out, err := f.SetLogLevel(".:53", LogError)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "  any\n  log {\n    class error\n  }\n  reload 5s") {
		t.Fatalf("inline log not in place:\n%s", out)
	}
	g := reparse(t, out)
	if l := g.LogLevels()[0]; l.Level != LogError || l.Warning != "" {
		t.Errorf("after = %+v", l)
	}
	// and back off: removes it entirely
	out2, err := g.SetLogLevel(".:53", LogOff)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out2, "class error\n  }\n  reload") || reparse(t, out2).LogLevels()[0].Level != LogOff {
		t.Errorf("off failed:\n%s", out2)
	}
}

func TestSetLogLevelNewBlock(t *testing.T) {
	f := load(t)
	out, err := f.SetLogLevel("example.lab", LogAll)
	if err != nil {
		t.Fatal(err)
	}
	g := reparse(t, out)
	if l := g.LogLevels()[2]; l.Level != LogAll || l.Via != "import loglevel-all" {
		t.Errorf("after = %+v\n%s", l, out)
	}
}

func TestDebugToggle(t *testing.T) {
	f := load(t)
	out, err := f.SetDebug(".:5301", true)
	if err != nil {
		t.Fatal(err)
	}
	g := reparse(t, out)
	if !g.LogLevels()[1].Debug {
		t.Fatal("debug not on")
	}
	out2, _ := g.SetDebug(".:5301", false)
	if out2 != f.Src {
		t.Errorf("round trip changed the file")
	}
}

func TestHashMatchesCoreDNS(t *testing.T) {
	// value printed by CoreDNS 1.15 ("Running configuration SHA512") for this exact file
	src := ".:1053 {\n  prometheus 0.0.0.0:9153\n  reload 2s\n  log {\n    class error\n  }\n  whoami\n}\n"
	h, err := ConfigHash(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "fb1d6d18dbabde79") {
		t.Errorf("hash = %s", h[:16])
	}
}

func TestParseErrors(t *testing.T) {
	for _, src := range []string{".:53 {\n  log\n", ".:53 {\n}\n}\n", ".:53\n"} {
		if _, err := Parse(src); err == nil {
			t.Errorf("no error for %q", src)
		}
	}
}

func TestUnknownPlugin(t *testing.T) {
	ps := Validate(".:53 {\n  whoami\n  nosuchplugin on\n}\n")
	if !HasErrors(ps) || !strings.Contains(ps[0].Msg, "nosuchplugin") {
		t.Errorf("unknown plugin not reported: %+v", ps)
	}
	// plugins inside snippets are checked after import expansion
	if ps := Validate("(s) {\n  bogus\n}\n.:53 {\n  import s\n}\n"); !HasErrors(ps) {
		t.Errorf("unknown plugin in snippet not reported: %+v", ps)
	}
	if ps := Validate(".:53 {\n  forward . 1.1.1.1\n}\n"); HasErrors(ps) {
		t.Errorf("valid config rejected: %+v", ps)
	}
}
