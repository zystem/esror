package main

import "testing"

func TestSplitSpec(t *testing.T) {
	for spec, want := range map[string][2]string{
		"/logs/*":                 {"filebeat", "/logs/*"},
		"-":                       {"filebeat", "-"},
		"vector:/var/log/v.log":   {"vector", "/var/log/v.log"},
		"logstash:/var/log/l.log": {"logstash", "/var/log/l.log"},
		"fluentd:/var/log/f.log":  {"fluentd", "/var/log/f.log"},
		"fluent-bit:-":            {"fluent-bit", "-"},
		"filebeat:/x":             {"filebeat", "/x"},
	} {
		s, p := splitSpec(spec)
		if s != want[0] || p != want[1] {
			t.Errorf("%q = %q %q, want %v", spec, s, p, want)
		}
	}
}

func TestLooksLikeShipper(t *testing.T) {
	for spec, want := range map[string]bool{
		"logstach:/x": true, "fluentbit:-": true,
		"/logs/*": false, "-": false, "./a:b": false, "/var/log/a:b.log": false,
	} {
		if got := looksLikeShipper(spec); got != want {
			t.Errorf("%q = %v, want %v", spec, got, want)
		}
	}
}
