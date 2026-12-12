package zonefile

import (
	"strings"
	"testing"
	"time"
)

const zone = `$ORIGIN example.lab.
; SOA-only zone
@   3600 IN SOA ns admin 2026120901 7200 3600 1209600 60
@   3600 IN NS  ns
ns  3600 IN A   192.0.2.53
`

const multi = `$ORIGIN example.org.
@ IN SOA ns admin (
        ; serial
        41
        7200 3600 1209600 60 )
@ IN NS ns
ns IN A 192.0.2.1
`

var now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func TestParse(t *testing.T) {
	i, err := Parse(zone, "")
	if err != nil || i.Serial != 2026120901 || i.Records != 3 || i.Origin != "example.lab." {
		t.Fatalf("%+v %v", i, err)
	}
	if _, err := Parse("@ IN A 1.2.3.4\n", "x.lab"); err == nil {
		t.Error("zone without SOA accepted")
	}
	if _, err := Parse(zone+"bad IN A notanip\n", ""); err == nil {
		t.Error("bad record accepted")
	}
}

func TestBumpDate(t *testing.T) {
	out, old, next, err := BumpSerial(zone, now)
	if err != nil || old != 2026120901 || next != 2026121200 {
		t.Fatalf("%d -> %d %v", old, next, err)
	}
	if strings.Replace(zone, "2026120901", "2026121200", 1) != out {
		t.Errorf("file changed beyond the serial:\n%s", out)
	}
	// same day: increment
	out2, _, next2, _ := BumpSerial(out, now)
	if next2 != 2026121201 || !strings.Contains(out2, "2026121201") {
		t.Errorf("same-day bump = %d", next2)
	}
}

func TestBumpMultiline(t *testing.T) {
	out, old, next, err := BumpSerial(multi, now)
	if err != nil || old != 41 || next != 42 || !strings.Contains(out, "        42\n") {
		t.Fatalf("%d -> %d %v\n%s", old, next, err, out)
	}
}

func TestEnsureBumped(t *testing.T) {
	updated := zone + "www 300 IN A 192.0.2.80\n"
	out, bumped, err := EnsureBumped(zone, updated, "", now)
	if err != nil || !bumped || !strings.Contains(out, "2026121200") {
		t.Fatalf("bumped=%v err=%v\n%s", bumped, err, out)
	}
	// user already bumped: leave it alone
	manual := strings.Replace(updated, "2026120901", "2026120902", 1)
	out, bumped, _ = EnsureBumped(zone, manual, "", now)
	if bumped || out != manual {
		t.Error("overrode a manual serial")
	}
}
