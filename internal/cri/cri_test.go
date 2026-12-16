package cri

import (
	"strings"
	"testing"
)

func TestFullLine(t *testing.T) {
	var j Joiner
	got, ok := j.Line([]byte("2026-12-16T21:20:57.519366293Z stderr F hello world"))
	if !ok || string(got) != "hello world" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestPartialLinesAreJoined(t *testing.T) {
	var j Joiner
	for _, l := range []string{
		"2026-12-16T21:20:57.519366293Z stdout P part one, ",
		"2026-12-16T21:20:57.519366294Z stdout P part two, ",
	} {
		if got, ok := j.Line([]byte(l)); ok {
			t.Fatalf("a piece must not come out alone: %q", got)
		}
	}
	got, ok := j.Line([]byte("2026-12-16T21:20:57.519366295Z stdout F end"))
	if !ok || string(got) != "part one, part two, end" {
		t.Fatalf("got %q %v", got, ok)
	}
	got, ok = j.Line([]byte("2026-12-16T21:20:58.000000000Z stdout F next"))
	if !ok || string(got) != "next" {
		t.Fatalf("state leaked into the next line: %q", got)
	}
}

func TestNotCRIPassesThrough(t *testing.T) {
	var j Joiner
	for _, l := range []string{
		`{"message":"x"}`, "plain text", "",
		"2026-12-16T21:20:57Z stderr X bad tag",
		"2026-12-16T21:20:57.519366293Z journal F wrong stream",
		"not-a-time-at-all-here stderr F x",
	} {
		got, ok := j.Line([]byte(l))
		if !ok || string(got) != l {
			t.Errorf("%q came out as %q %v", l, got, ok)
		}
	}
}

func TestEmptyContent(t *testing.T) {
	var j Joiner
	got, ok := j.Line([]byte("2026-12-16T21:20:57.519366293Z stdout F"))
	if !ok || len(got) != 0 {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestLongLineIsBounded(t *testing.T) {
	var j Joiner
	piece := "2026-12-16T21:20:57.519366293Z stdout P " + strings.Repeat("x", 1<<20)
	for i := 0; i < 8; i++ {
		j.Line([]byte(piece))
	}
	got, _ := j.Line([]byte("2026-12-16T21:20:57.519366293Z stdout F end"))
	if len(got) > MaxLine {
		t.Fatalf("joined line is %d bytes, over the bound", len(got))
	}
}

// FuzzJoiner: any sequence of lines must come out without a panic, with every returned line
// within the bound, and a line that is not in the CRI format must come out unchanged.
func FuzzJoiner(f *testing.F) {
	f.Add([]byte("2026-12-16T21:20:57.519366293Z stderr F hello\n2026-12-16T21:20:57.519366294Z stdout P a\nplain"))
	f.Add([]byte(""))
	f.Add([]byte("2026-12-16T21:20:57.519366293Z stderr"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var j Joiner
		for _, line := range strings.Split(string(data), "\n") {
			got, ok := j.Line([]byte(line))
			if len(got) > MaxLine {
				t.Fatalf("line of %d bytes", len(got))
			}
			if _, _, isCRI := split([]byte(line)); !isCRI && (!ok || string(got) != line) {
				t.Fatalf("%q was changed to %q", line, got)
			}
		}
	})
}
