package corefile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression: user-supplied Corefiles must not make the app read its own files or environment.
func TestNoFileOrEnvDisclosure(t *testing.T) {
	d := t.TempDir()
	secretFile := filepath.Join(d, "environ")
	if err := os.WriteFile(secretFile, []byte("GITEA_TOKEN=filesecret123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CDM_TEST_SECRET", "envsecret456")
	cases := map[string]string{
		"file import":         ".:53 {\n  import " + secretFile + "\n}\n",
		"glob import":         ".:53 {\n  import " + d + "/*\n}\n",
		"top-level import":    "import " + secretFile + "\n.:53 {\n  whoami\n}\n",
		"import in snippet":   "(s) {\n  import " + secretFile + "\n}\n.:53 {\n  import s\n}\n",
		"env placeholder":     ".:53 {\n  {$CDM_TEST_SECRET}\n}\n",
		"env placeholder pct": ".:53 {\n  {%CDM_TEST_SECRET%}\n}\n",
		"env in args":         ".:53 {\n  forward . {$CDM_TEST_SECRET}\n}\n",
	}
	for name, src := range cases {
		for _, p := range Validate(src) {
			if strings.Contains(p.Msg, "filesecret123") || strings.Contains(p.Msg, "envsecret456") {
				t.Errorf("%s: disclosed in %q", name, p.Msg)
			}
		}
		if h, err := ConfigHash(src); err != ErrUnhashable || h != "" {
			t.Errorf("%s: ConfigHash = %q, %v (want ErrUnhashable)", name, h, err)
		}
	}
}

func TestImportDevZeroDoesNotHang(t *testing.T) {
	done := make(chan struct{})
	go func() {
		Validate(".:53 {\n  import /dev/zero\n}\n")
		ConfigHash(".:53 {\n  import /dev/zero\n}\n")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("import /dev/zero hangs")
	}
}

func TestSnippetImportsStillValidated(t *testing.T) {
	// snippet imports are expanded (no file access) and plugin names inside them are checked
	if ps := Validate("(s) {\n  bogus\n}\n.:53 {\n  import s\n}\n"); !HasErrors(ps) {
		t.Errorf("unknown plugin in snippet not reported: %+v", ps)
	}
	// a file import is a warning, not an error, and line numbers of later errors stay right
	ps := Validate(".:53 {\n  import /etc/coredns/extra\n  nosuch\n}\n")
	if !HasErrors(ps) || !strings.Contains(ps[len(ps)-1].Msg, "Corefile:3") {
		t.Errorf("want error on line 3, got %+v", ps)
	}
}
