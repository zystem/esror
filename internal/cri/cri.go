// Package cri removes the prefix that a container runtime puts before every line of a
// container's log: "2026-12-16T21:20:57.519366293Z stderr F the line". A line that the
// runtime had to cut is tagged P (partial) and its rest follows in the next lines; the
// last piece is tagged F (full). A Joiner puts the pieces back together.
package cri

import "bytes"

// MaxLine bounds one joined line; the rest of a longer line is dropped.
const MaxLine = 4 << 20

// Joiner is for one file: it keeps the unfinished line between calls.
type Joiner struct {
	partial []byte
}

// Line takes one line of the file. It returns the text of a finished line, or ok=false
// when the line is only a piece of a longer one. A line that is not in the CRI format
// is returned as it is.
func (j *Joiner) Line(line []byte) (text []byte, ok bool) {
	content, tag, isCRI := split(line)
	if !isCRI {
		return line, true
	}
	if tag == 'P' {
		if room := MaxLine - len(j.partial); room > 0 {
			j.partial = append(j.partial, content[:min(len(content), room)]...)
		}
		return nil, false
	}
	if len(j.partial) == 0 {
		return content, true
	}
	if room := MaxLine - len(j.partial); room > 0 {
		j.partial = append(j.partial, content[:min(len(content), room)]...)
	}
	text, j.partial = j.partial, nil
	return text, true
}

// split reads "<time> <stream> <tag> <content>". The time must look like a time (digits
// and the usual separators), the stream must be stdout or stderr, the tag P or F.
func split(line []byte) (content []byte, tag byte, ok bool) {
	t := bytes.IndexByte(line, ' ')
	if t < 20 || t > 40 || !looksLikeTime(line[:t]) {
		return nil, 0, false
	}
	rest := line[t+1:]
	s := bytes.IndexByte(rest, ' ')
	if s < 0 {
		return nil, 0, false
	}
	if stream := string(rest[:s]); stream != "stdout" && stream != "stderr" {
		return nil, 0, false
	}
	rest = rest[s+1:]
	if len(rest) < 1 || (rest[0] != 'P' && rest[0] != 'F') || (len(rest) > 1 && rest[1] != ' ') {
		return nil, 0, false
	}
	if len(rest) == 1 {
		return nil, rest[0], true
	}
	return rest[2:], rest[0], true
}

func looksLikeTime(b []byte) bool {
	for _, c := range b {
		switch {
		case c >= '0' && c <= '9', c == '-', c == ':', c == '.', c == 'T', c == 'Z', c == '+':
		default:
			return false
		}
	}
	return true
}
