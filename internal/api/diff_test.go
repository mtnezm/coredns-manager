package api

import "testing"

func TestUnifiedDiffOrder(t *testing.T) {
	got := unifiedDiff("f", "a\nold\nc\n", "a\nnew\nc\n")
	want := "--- a/f\n+++ b/f\n@@ -1,3 +1,3 @@\n a\n-old\n+new\n c\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if unifiedDiff("f", "x\n", "x\n") != "" {
		t.Error("identical files produced a diff")
	}
}
