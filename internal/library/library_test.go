package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The stand-in for scan.py names each song after its file and counts its runs.
const reader = `import json, os, sys
open(os.environ["RUNS"], "a").write("x")
for line in sys.stdin:
    p = json.loads(line)
    print(json.dumps({"path": p, "title": os.path.basename(p)[:-5], "artists": ["Band"], "seconds": 1}))
`

func TestScan(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	root, state := t.TempDir(), t.TempDir()
	runs, script, memory := filepath.Join(state, "runs"), filepath.Join(state, "scan.py"), filepath.Join(state, "library.json")
	t.Setenv("RUNS", runs)
	write := func(path string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(reader), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	write(script)
	for i := range 30 {
		write(filepath.Join(root, "Bänd\nTwo", fmt.Sprintf("Song %d.opus", i)))
	}
	write(filepath.Join(root, ".trash", "old.opus"))
	write(filepath.Join(root, "cover.jpg"))
	for range 2 { // the second time nothing is read
		l, err := Scan(context.Background(), root, memory, script)
		if err != nil || len(l.Files) != 30 || !l.Has("Bänd\nTwo/Song 7.opus") || l.Files[0].Title == "" {
			t.Fatalf("%v %+v", err, l)
		}
	}
	if b, _ := os.ReadFile(runs); len(b) != 1 {
		t.Fatalf("the tags were read %d times", len(b))
	}
	if _, err := Scan(context.Background(), t.TempDir(), memory, script); !errors.Is(err, ErrShrunk) {
		t.Fatalf("an empty disk: %v", err)
	}
}

func TestPresent(t *testing.T) {
	l := New([]File{{Path: "a"}, {Path: "b"}, {Path: "c"}})
	l.Remove("a")
	l.Remove("b")
	l.Add(File{Path: "b", Title: "again"})
	got := l.Present()
	if len(got) != 2 || got[0].Path != "c" || got[1].Title != "again" || l.Changes() != 3 {
		t.Errorf("%d changes, %+v", l.Changes(), got)
	}
}
