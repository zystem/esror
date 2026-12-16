package tail

import (
	"strings"
	"testing"
)

// FuzzLines cuts arbitrary bytes into lines. No line holds a newline, none is longer
// than maxLine, and when no line was cut the lines joined by newlines give the input back.
func FuzzLines(f *testing.F) {
	f.Add([]byte("a\nb\nlast"))
	f.Add([]byte(""))
	f.Add([]byte("\n\n"))
	f.Add([]byte("no newline"))
	f.Add([]byte("a\r\nb\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var lines []string
		if err := Lines(strings.NewReader(string(data)), func(l []byte) { lines = append(lines, string(l)) }); err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			if strings.Contains(l, "\n") || len(l) > maxLine {
				t.Fatalf("bad line of %d bytes", len(l))
			}
		}
		if got, want := strings.Join(lines, "\n"), strings.TrimSuffix(string(data), "\n"); got != want {
			t.Fatalf("lines do not give the input back:\n got %q\nwant %q", got, want)
		}
	})
}
