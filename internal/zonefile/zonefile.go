// Package zonefile validates RFC 1035 zone files and bumps SOA serials without reformatting the file.
package zonefile

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
)

type Info struct {
	Origin  string `json:"origin"`
	Serial  uint32 `json:"serial"`
	Records int    `json:"records"`
}

// Looks reports whether content looks like a zone file (has a SOA or $ORIGIN), used to classify files.
func Looks(content string) bool {
	u := strings.ToUpper(content)
	return strings.Contains(u, "$ORIGIN") || regexp.MustCompile(`\bSOA\b`).MatchString(u)
}

// Parse validates the zone. origin is used when the file has no $ORIGIN (CoreDNS passes the zone name).
func Parse(content, origin string) (*Info, error) {
	if origin != "" {
		origin = dns.Fqdn(origin)
	}
	zp := dns.NewZoneParser(strings.NewReader(content), origin, "")
	info := &Info{Origin: origin}
	soa := 0
	for rr, ok := zp.Next(); ok; rr, ok = zp.Next() {
		info.Records++
		if s, isSOA := rr.(*dns.SOA); isSOA {
			soa++
			info.Serial = s.Serial
			info.Origin = s.Hdr.Name
		}
	}
	if err := zp.Err(); err != nil {
		return nil, err
	}
	if soa != 1 {
		return nil, fmt.Errorf("zone must have exactly one SOA record, found %d", soa)
	}
	return info, nil
}

// soaRe finds the serial: the first number after "SOA <mname> <rname>" (possibly inside parentheses,
// possibly across lines).
var soaRe = regexp.MustCompile(`(?is)\bSOA\s+\S+\s+\S+\s*\(?\s*(?:;[^\n]*\n\s*)*(\d+)`)

// NextSerial: date-based YYYYMMDDnn if the current serial looks like one (or is smaller than today's),
// otherwise +1.
func NextSerial(cur uint32, now time.Time) uint32 {
	today, _ := strconv.ParseUint(now.Format("20060102")+"00", 10, 32)
	if cur < uint32(today) && cur >= 1970010100 {
		return uint32(today)
	}
	if cur < uint32(today) && cur < 1970010100 {
		return cur + 1 // plain counter: don't jump to a date
	}
	return cur + 1
}

// BumpSerial rewrites only the serial digits.
func BumpSerial(content string, now time.Time) (string, uint32, uint32, error) {
	loc := soaRe.FindStringSubmatchIndex(content)
	if loc == nil {
		return "", 0, 0, fmt.Errorf("SOA serial not found")
	}
	cur64, err := strconv.ParseUint(content[loc[2]:loc[3]], 10, 32)
	if err != nil {
		return "", 0, 0, err
	}
	next := NextSerial(uint32(cur64), now)
	return content[:loc[2]] + strconv.FormatUint(uint64(next), 10) + content[loc[3]:], uint32(cur64), next, nil
}

// EnsureBumped: if a zone's content changed but its serial didn't, bump it (secondaries and caches rely on
// it). Returns the possibly rewritten content and whether a bump happened.
func EnsureBumped(old, updated, origin string, now time.Time) (string, bool, error) {
	if old == updated {
		return updated, false, nil
	}
	oi, err := Parse(old, origin)
	if err != nil {
		return updated, false, nil // old was broken: nothing to compare against
	}
	ni, err := Parse(updated, origin)
	if err != nil {
		return "", false, err
	}
	if ni.Serial != oi.Serial {
		return updated, false, nil
	}
	out, _, _, err := BumpSerial(updated, now)
	return out, err == nil, err
}
