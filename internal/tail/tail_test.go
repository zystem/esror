package tail

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type collector struct {
	mu  sync.Mutex
	got []string
}

func (c *collector) add(_ string, l []byte) {
	c.mu.Lock()
	c.got = append(c.got, string(l))
	c.mu.Unlock()
}
func (c *collector) all() string { c.mu.Lock(); defer c.mu.Unlock(); return strings.Join(c.got, ",") }

func waitFor(t *testing.T, c *collector, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if c.all() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("lines = %q, want %q", c.all(), want)
}

func TestFollow(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "a.log")
	os.WriteFile(old, []byte("old\n"), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &collector{}
	go Follow(ctx, []string{filepath.Join(dir, "*.log")}, false, 5*time.Millisecond, c.add)
	time.Sleep(50 * time.Millisecond)

	f, _ := os.OpenFile(old, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("one\ntw")
	waitFor(t, c, "one") // "tw" is not a whole line yet
	f.WriteString("o\n")
	waitFor(t, c, "one,two")

	os.WriteFile(filepath.Join(dir, "b.log"), []byte("new file\n"), 0o644) // appears later: read from its start
	waitFor(t, c, "one,two,new file")

	os.Remove(old) // rotation: a new file under the same name is read from its start
	os.WriteFile(old, []byte("after\n"), 0o644)
	waitFor(t, c, "one,two,new file,after")
}

func TestFollowFromStart(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.log"), []byte("x\ny\n"), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &collector{}
	go Follow(ctx, []string{filepath.Join(dir, "*.log")}, true, 5*time.Millisecond, c.add)
	waitFor(t, c, "x,y")
}

func TestLines(t *testing.T) {
	var got []string
	if err := Lines(strings.NewReader("a\nb\nlast"), func(l []byte) { got = append(got, string(l)) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "a,b,last" {
		t.Errorf("got %v", got)
	}
}
