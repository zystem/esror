// Package shipperlog turns lines of a log shipper's own log (Filebeat, Fluent Bit,
// Vector, Logstash, Fluentd) into findings: a dropped event, throttling, a lost connection.
//
// Only what the shipper writes is known here. Where it does not say why
// (a plain 429), the cause is "unknown" and the finding says so.
package shipperlog

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Kind is what happened.
type Kind string

const (
	KindDropped     Kind = "dropped_event"   // events were refused or given up on, and are lost
	KindDropSummary Kind = "dropped_summary" // the shipper's own count of dropped events
	KindThrottled   Kind = "throttled"       // Elasticsearch answered 429
	KindConnect     Kind = "connect_error"   // the shipper cannot reach Elasticsearch
)

// Cause is why, as far as the log tells.
type Cause string

const (
	CauseMappingConflict Cause = "mapping_conflict" // failed to parse field [f] of type [t]
	CauseFieldLimit      Cause = "field_limit"      // Limit of total fields [n] has been exceeded
	CauseStrictMapping   Cause = "strict_mapping"   // dynamic introduction of [f] is not allowed
	CauseWriteOverload   Cause = "write_overload"   // es_rejected_execution_exception
	CauseDiskFloodStage  Cause = "disk_flood_stage" // cluster_block_exception, flood-stage watermark
	CauseOther           Cause = "other"            // a refusal with a reason we do not know
	CauseUnknown         Cause = "unknown"          // the log does not say
)

// Shipper names.
const (
	Filebeat  = "filebeat"
	FluentBit = "fluent-bit"
	Vector    = "vector"
	Logstash  = "logstash"
	Fluentd   = "fluentd"
)

// Finding is one thing found in one or more log lines.
type Finding struct {
	Shipper   string
	Time      time.Time
	Kind      Kind
	Cause     Cause
	Status    int    // HTTP status of the item or the request, when the log has it
	ErrorType string // Elasticsearch error type, when the log has it
	Reason    string // Elasticsearch reason, when the log has it
	Field     string // field name for mapping_conflict and strict_mapping
	FieldType string // mapping type for mapping_conflict
	Count     int    // events covered (a lower bound where the shipper does not count)
	Sample    string // the dropped event as the shipper wrote it; may hold secrets
}

// Parser reads lines of one shipper's log. A Parser may keep state between lines,
// so use one per file and do not share it between goroutines.
type Parser interface {
	// Parse returns a finding when the line is, or completes, one.
	Parse(line []byte) (Finding, bool)
}

// New returns a parser for the shipper: "filebeat", "fluent-bit", "vector", "logstash" or "fluentd".
func New(shipper string) (Parser, error) {
	switch shipper {
	case Filebeat:
		return &filebeat{}, nil
	case FluentBit:
		return newFluentBit(), nil
	case Vector:
		return &vector{}, nil
	case Logstash:
		return &logstash{}, nil
	case Fluentd:
		return &fluentd{}, nil
	}
	return nil, fmt.Errorf("unknown shipper %q (want filebeat, fluent-bit, vector, logstash or fluentd)", shipper)
}

var (
	reParse    = regexp.MustCompile(`failed to parse field \[([^\]]+)\] of type \[([^\]]+)\]`)
	reLimit    = regexp.MustCompile(`Limit of total fields \[\d+\] has been exceeded`)
	reStrict   = regexp.MustCompile(`dynamic introduction of \[([^\]]+)\]`)
	reRejected = regexp.MustCompile(`es_rejected_execution_exception`)
	reFlood    = regexp.MustCompile(`flood-stage watermark|cluster_block_exception`)
)

// classify fills Cause, Field and FieldType from the Elasticsearch error type and reason.
func classify(f *Finding) {
	f.Cause = CauseOther
	switch {
	case reParse.MatchString(f.Reason):
		m := reParse.FindStringSubmatch(f.Reason)
		f.Cause, f.Field, f.FieldType = CauseMappingConflict, m[1], m[2]
	case reLimit.MatchString(f.Reason):
		f.Cause = CauseFieldLimit
	case f.ErrorType == "strict_dynamic_mapping_exception" || reStrict.MatchString(f.Reason):
		f.Cause = CauseStrictMapping
		if m := reStrict.FindStringSubmatch(f.Reason); m != nil {
			f.Field = m[1]
		}
	case f.ErrorType == "es_rejected_execution_exception" || reRejected.MatchString(f.Reason):
		f.Cause = CauseWriteOverload
	case f.ErrorType == "cluster_block_exception" || reFlood.MatchString(f.Reason):
		f.Cause = CauseDiskFloodStage
	}
}

func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// Key groups findings that mean the same thing, for counting and for notices.
func (f Finding) Key() string {
	return strings.Join([]string{f.Shipper, string(f.Kind), string(f.Cause), f.ErrorType, f.Field, f.FieldType}, "|")
}
