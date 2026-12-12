package instance

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// sample is one Prometheus series from the text exposition format.
type sample struct {
	name   string
	labels map[string]string
	value  float64
}

// parseMetrics is a small parser for the Prometheus text format (enough for CoreDNS's exporter).
func parseMetrics(r io.Reader) []sample {
	var out []sample
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		s := sample{labels: map[string]string{}}
		rest := line
		if i := strings.IndexByte(line, '{'); i >= 0 {
			s.name = line[:i]
			j := strings.LastIndexByte(line, '}')
			if j < i {
				continue
			}
			parseLabels(line[i+1:j], s.labels)
			rest = strings.TrimSpace(line[j+1:])
		} else {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			s.name, rest = f[0], f[1]
		}
		if f := strings.Fields(rest); len(f) > 0 {
			v, err := strconv.ParseFloat(f[0], 64)
			if err != nil {
				continue
			}
			s.value = v
		}
		out = append(out, s)
	}
	return out
}

func parseLabels(s string, into map[string]string) {
	for len(s) > 0 {
		eq := strings.IndexByte(s, '=')
		if eq < 0 || eq+1 >= len(s) || s[eq+1] != '"' {
			return
		}
		key := strings.TrimSpace(strings.TrimPrefix(s[:eq], ","))
		i := eq + 2
		var b strings.Builder
		for i < len(s) && s[i] != '"' {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				switch s[i] {
				case 'n':
					b.WriteByte('\n')
				default:
					b.WriteByte(s[i])
				}
			} else {
				b.WriteByte(s[i])
			}
			i++
		}
		into[key] = b.String()
		s = strings.TrimPrefix(s[min(i+1, len(s)):], ",")
	}
}

// counters extracted from one scrape; rates are computed between two scrapes.
type counters struct {
	requests     float64
	byRcode      map[string]float64
	byType       map[string]float64
	cacheHits    float64
	cacheMisses  float64
	durSum       float64
	durCount     float64
	upstreams    map[string]float64 // forward target -> requests
	upstreamErrs map[string]float64 // forward target -> SERVFAIL/REFUSED/errors
}

type scrape struct {
	version      string
	configHash   string
	reloadFailed float64
	panics       float64
	startTime    float64
	c            counters
}

func summarize(ss []sample) scrape {
	sc := scrape{c: counters{byRcode: map[string]float64{}, byType: map[string]float64{}, upstreams: map[string]float64{}, upstreamErrs: map[string]float64{}}}
	for _, s := range ss {
		switch s.name {
		case "coredns_build_info":
			sc.version = s.labels["version"]
		case "coredns_reload_version_info":
			sc.configHash = s.labels["value"]
		case "coredns_reload_failed_total":
			sc.reloadFailed = s.value
		case "coredns_panics_total":
			sc.panics += s.value
		case "process_start_time_seconds":
			sc.startTime = s.value
		case "coredns_dns_requests_total":
			sc.c.requests += s.value
			sc.c.byType[s.labels["type"]] += s.value
		case "coredns_dns_responses_total":
			sc.c.byRcode[s.labels["rcode"]] += s.value
		case "coredns_cache_hits_total":
			sc.c.cacheHits += s.value
		case "coredns_cache_misses_total":
			sc.c.cacheMisses += s.value
		case "coredns_dns_request_duration_seconds_sum":
			sc.c.durSum += s.value
		case "coredns_dns_request_duration_seconds_count":
			sc.c.durCount += s.value
		case "coredns_proxy_request_duration_seconds_count":
			to := s.labels["to"]
			sc.c.upstreams[to] += s.value
			if rc := s.labels["rcode"]; rc == "SERVFAIL" || rc == "REFUSED" {
				sc.c.upstreamErrs[to] += s.value
			}
		case "coredns_forward_requests_total": // older CoreDNS
			sc.c.upstreams[s.labels["to"]] += s.value
		}
	}
	return sc
}
