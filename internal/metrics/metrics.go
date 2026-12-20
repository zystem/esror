// Package metrics is a tiny counter registry that writes the Prometheus text format.
package metrics

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

// maxSeries bounds the number of label sets so a flood of new index names
// cannot grow memory; later ones are counted under label values "other".
const maxSeries = 1000

type Registry struct {
	mu     sync.Mutex
	help   map[string]string
	series map[string]uint64
}

func New() *Registry {
	return &Registry{help: map[string]string{}, series: map[string]uint64{}}
}

func (r *Registry) Describe(name, help string) {
	r.mu.Lock()
	r.help[name] = help
	r.mu.Unlock()
}

// Inc adds one to name{labels}. labels is a list of key, value pairs.
func (r *Registry) Inc(name string, labels ...string) { r.Add(name, 1, labels...) }

func (r *Registry) Add(name string, n uint64, labels ...string) {
	key := format(name, labels)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.series[key]; !ok && len(r.series) >= maxSeries {
		other := make([]string, len(labels))
		copy(other, labels)
		for i := 1; i < len(other); i += 2 {
			other[i] = "other"
		}
		key = format(name, other)
	}
	r.series[key] += n
}

func (r *Registry) Get(name string, labels ...string) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.series[format(name, labels)]
}

func format(name string, labels []string) string {
	if len(labels) == 0 {
		return name
	}
	var b strings.Builder
	b.WriteString(name + "{")
	for i := 0; i+1 < len(labels); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%s=%q", labels[i], labels[i+1])
	}
	b.WriteByte('}')
	return b.String()
}

func (r *Registry) WriteText(w io.Writer) {
	r.mu.Lock()
	keys := make([]string, 0, len(r.series))
	for k := range r.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	vals := make(map[string]uint64, len(keys))
	for _, k := range keys {
		vals[k] = r.series[k]
	}
	help := map[string]string{}
	for k, v := range r.help {
		help[k] = v
	}
	r.mu.Unlock()
	seen := map[string]bool{}
	for _, k := range keys {
		name := k
		if i := strings.IndexByte(k, '{'); i >= 0 {
			name = k[:i]
		}
		if !seen[name] {
			seen[name] = true
			_, _ = fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", name, help[name], name)
		}
		_, _ = fmt.Fprintf(w, "%s %d\n", k, vals[k])
	}
}
