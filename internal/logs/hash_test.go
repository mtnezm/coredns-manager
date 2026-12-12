package logs

import (
	"strings"
	"testing"
)

func TestLastHash(t *testing.T) {
	h1, h2 := strings.Repeat("a", 128), strings.Repeat("b", 128)
	// docker multiplexed stream: 8-byte frame headers in front of each line
	log := "\x01\x00\x00\x00\x00\x00\x00\x40.:53\n" +
		"\x01\x00\x00\x00\x00\x00\x00\x99[INFO] plugin/reload: Running configuration SHA512 = " + h1 + "\n" +
		"[INFO] Reloading\n[INFO] plugin/reload: Running configuration SHA512 = " + h2 + "\n[INFO] Reloading complete\n"
	if got := lastHash(strings.NewReader(log)); got != h2 {
		t.Errorf("got %q", got)
	}
	if got := lastHash(strings.NewReader("[INFO] nothing here\n")); got != "" {
		t.Errorf("got %q", got)
	}
}
