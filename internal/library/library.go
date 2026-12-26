// Package library knows which songs are on disk. Tags are read once per file
// and remembered, since a library on a network share takes minutes to read.
package library

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Y4JS0N/holyarrs-music-links/internal/genre"
	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
)

// File is one song on disk. Path is relative to the library folder.
type File struct {
	Path    string   `json:"path"`
	Size    int64    `json:"size"`
	Changed int64    `json:"changed"`
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Seconds float64  `json:"seconds"`
	ISRC    string   `json:"isrc,omitempty"`
	Upload  string   `json:"upload,omitempty"` // the video it was made from
	Genres  []string `json:"genres,omitempty"`
	Error   string   `json:"error,omitempty"`
	Form    int      `json:"form"` // which fields were read, see form
}

// form goes up when more is read from the tags, so old notes are made anew.
const form = 1

// Library is ready to be asked for songs.
type Library struct {
	Files    []File
	prepared []match.Prepared
	paths    map[string]bool
	uploads  map[string]int
	genres   map[string]map[string]int // folded artist, genre, number of songs
	changes  int
}

func New(files []File) *Library {
	l := &Library{Files: files, paths: map[string]bool{}, uploads: map[string]int{}, genres: map[string]map[string]int{}}
	for i, f := range files {
		l.index(i, f)
	}
	return l
}

func (l *Library) index(i int, f File) {
	l.paths[f.Path] = true
	if f.Upload != "" {
		l.uploads[f.Upload] = i
	}
	if len(f.Artists) > 0 {
		artist := match.Fold(f.Artists[0])
		for _, g := range genre.Clean(f.Genres) {
			if l.genres[artist] == nil {
				l.genres[artist] = map[string]int{}
			}
			l.genres[artist][g]++
		}
	}
	l.prepared = append(l.prepared, match.Prepare(match.Song{Title: f.Title, Artists: f.Artists, Seconds: f.Seconds, ISRC: f.ISRC}))
}

// Remove forgets a song that is no longer on disk.
func (l *Library) Remove(path string) {
	l.changes++
	delete(l.paths, path)
	for i, f := range l.Files {
		if f.Path == path {
			l.prepared[i] = match.Prepared{}
			if at, ok := l.uploads[f.Upload]; ok && at == i {
				delete(l.uploads, f.Upload)
			}
		}
	}
}

// Add takes in a song that was put on disk after the scan.
func (l *Library) Add(f File) {
	l.changes++
	l.Files = append(l.Files, f)
	l.index(len(l.Files)-1, f)
}

// Changes goes up with every song added or removed since the scan.
func (l *Library) Changes() int { return l.changes }

// Present are the files that are still there. Files itself keeps those that
// were removed, and a path twice when a song came back to it.
func (l *Library) Present() []File {
	var out []File
	seen := map[string]bool{}
	for _, f := range slices.Backward(l.Files) {
		if l.paths[f.Path] && !seen[f.Path] {
			seen[f.Path] = true
			out = append(out, f)
		}
	}
	slices.Reverse(out)
	return out
}

// Genres are those most songs of the artist carry, the most common first.
func (l *Library) Genres(artist string) []string {
	count := l.genres[match.Fold(artist)]
	names := slices.SortedFunc(maps.Keys(count), func(a, b string) int {
		return cmp.Or(count[b]-count[a], strings.Compare(a, b))
	})
	for i, g := range names {
		if i == genre.Most || 3*count[g] < count[names[0]] {
			return names[:i]
		}
	}
	return names
}

// Has says whether a file is there.
func (l *Library) Has(path string) bool { return l.paths[path] }

// Upload finds the song made from exactly this video.
func (l *Library) Upload(id string) (string, bool) {
	i, ok := l.uploads[id]
	if !ok {
		return "", false
	}
	return l.Files[i].Path, true
}

// Find returns the file that is surely this song.
func (l *Library) Find(s match.Song) (string, bool) {
	i, _ := match.Best(s, l.prepared)
	if i < 0 {
		return "", false
	}
	return l.Files[i].Path, true
}

var sound = []string{".opus", ".ogg", ".mp3", ".m4a", ".flac", ".aac", ".wma", ".wav", ".aiff", ".alac"}

// ErrShrunk means most songs are gone, as when a network share is not mounted.
// Going on would download all of them again.
var ErrShrunk = errors.New("most of the library is missing, so its disk is probably not there")

// Scan reads the library folder. memory is the file that keeps what was read
// before; reader is the path of scan.py.
func Scan(ctx context.Context, root, memory, reader string) (*Library, error) {
	var before []File
	if b, err := os.ReadFile(memory); err == nil {
		if err := json.Unmarshal(b, &before); err != nil {
			return nil, fmt.Errorf("%s is damaged: %w", memory, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	known := map[string]File{}
	for _, f := range before {
		known[f.Path] = f
	}
	files, err := walk(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", root, err)
	}
	var fresh []int
	for i, f := range files {
		if k, ok := known[f.Path]; ok && k.Form == form && k.Size == f.Size && k.Changed == f.Changed {
			files[i] = k
		} else {
			fresh = append(fresh, i)
		}
	}
	if len(before) > 20 && len(files) < len(before)/2 {
		return nil, fmt.Errorf("%w: %d songs before, %d now", ErrShrunk, len(before), len(files))
	}
	if err := read(ctx, root, reader, files, fresh); err != nil {
		// What was read counts for the next time; the rest is still without form.
		return nil, errors.Join(err, Save(memory, files))
	}
	return New(files), Save(memory, files)
}

// atOnce is how many folders are read at the same time. On a network share
// nearly all the time goes into waiting for answers.
const atOnce = 16

// walk lists the songs below root in the order of their paths.
func walk(ctx context.Context, root string) ([]File, error) {
	var (
		files []File
		first error
		mu    sync.Mutex
		all   sync.WaitGroup
		slots = make(chan struct{}, atOnce)
		visit func(dir string)
	)
	visit = func(dir string) {
		defer all.Done()
		slots <- struct{}{}
		found, below, err := list(ctx, root, dir)
		<-slots
		mu.Lock()
		defer mu.Unlock()
		if first == nil {
			first = err
		}
		if first != nil {
			return
		}
		files = append(files, found...)
		for _, d := range below {
			all.Add(1)
			go visit(d)
		}
	}
	all.Add(1)
	go visit("")
	all.Wait()
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, first
}

// list reads one folder; dir is relative to root.
func list(ctx context.Context, root, dir string) (files []File, below []string, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if dir != "" && errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil // moved while the library was read
	} else if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		at := path.Join(dir, e.Name())
		switch {
		case strings.HasPrefix(e.Name(), "."):
		case e.IsDir():
			below = append(below, at)
		case e.Type().IsRegular() && slices.Contains(sound, strings.ToLower(path.Ext(at))):
			info, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return nil, nil, err
			}
			files = append(files, File{Path: at, Size: info.Size(), Changed: info.ModTime().Unix()})
		}
	}
	return files, below, nil
}

func read(ctx context.Context, root, reader string, files []File, fresh []int) error {
	if len(fresh) == 0 {
		return nil
	}
	var in strings.Builder
	at := map[string]int{}
	for _, i := range fresh {
		path := filepath.Join(root, filepath.FromSlash(files[i].Path))
		at[path] = i
		line, _ := json.Marshal(path)
		in.Write(append(line, '\n'))
	}
	cmd := exec.CommandContext(ctx, "python3", reader)
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	lines, count := bufio.NewScanner(out), 0
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var f File
		if json.Unmarshal(lines.Bytes(), &f) != nil {
			continue
		}
		i, ok := at[f.Path]
		if !ok {
			continue
		}
		f.Path, f.Size, f.Changed = files[i].Path, files[i].Size, files[i].Changed
		f.Form = form
		files[i] = f
		count++
	}
	if err := errors.Join(lines.Err(), cmd.Wait()); err != nil {
		return fmt.Errorf("cannot read the tags: %w", err)
	}
	if count != len(fresh) {
		return fmt.Errorf("the tags of %d songs could not be read", len(fresh)-count)
	}
	return nil
}

// Save writes v as JSON so that a crash leaves the old file or the new one.
func Save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return Replace(path, b)
}

// Replace writes a whole file at once.
func Replace(path string, b []byte) error { return ReplaceMode(path, b, 0o644) }

// ReplaceMode is Replace for a file with other permissions.
func ReplaceMode(path string, b []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
