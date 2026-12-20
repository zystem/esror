// Package tail follows files that match glob patterns and hands out complete lines.
package tail

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const maxLine = 4 << 20 // a longer line is cut; Filebeat events can be large

type state struct {
	info   os.FileInfo
	offset int64
}

// Follow polls the patterns every poll interval and calls fn for each complete line.
// Files that exist at the first scan are read from their end unless fromStart is set;
// files that appear later are read from their start. A file that shrinks or is
// replaced (rotation) is read again from its start.
func Follow(ctx context.Context, patterns []string, fromStart bool, poll time.Duration, fn func(path string, line []byte)) {
	files := map[string]*state{}
	first := true
	for {
		for _, p := range scan(patterns) {
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				continue
			}
			s := files[p]
			switch {
			case s == nil:
				s = &state{info: st}
				if first && !fromStart {
					s.offset = st.Size()
				}
				files[p] = s
			case !os.SameFile(s.info, st) || st.Size() < s.offset:
				s.info, s.offset = st, 0
			}
			s.offset = readFrom(p, s.offset, func(b []byte) { fn(p, b) })
		}
		first = false
		select {
		case <-ctx.Done():
			return
		case <-time.After(poll):
		}
	}
}

func scan(patterns []string) []string {
	seen := map[string]bool{}
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		for _, f := range m {
			seen[f] = true
		}
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// readFrom reads whole lines from offset and returns the new offset, after the last newline.
func readFrom(path string, offset int64, fn func([]byte)) int64 {
	fh, err := os.Open(path) //nolint:gosec // G304: the path comes from the operator's -file patterns; reading it is the job
	if err != nil {
		return offset
	}
	defer func() { _ = fh.Close() }() // read only
	if _, err := fh.Seek(offset, io.SeekStart); err != nil {
		return offset
	}
	r := bufio.NewReaderSize(fh, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil { // a last line without a newline is not complete yet
			return offset
		}
		offset += int64(len(line))
		if len(line) > maxLine {
			line = line[:maxLine]
		}
		fn(line[:len(line)-1])
	}
}

// Lines reads r to its end and calls fn for each line (used for standard input).
func Lines(r io.Reader, fn func([]byte)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if len(line) > maxLine {
				line = line[:maxLine]
			}
			if line[len(line)-1] == '\n' {
				line = line[:len(line)-1]
			}
			fn(line)
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
