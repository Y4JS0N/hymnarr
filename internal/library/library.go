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
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Y4JS0N/hymnarr/internal/child"
	"github.com/Y4JS0N/hymnarr/internal/genre"
	"github.com/Y4JS0N/hymnarr/internal/match"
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
	Upload  string   `json:"upload,omitempty"`  // the video it was made from
	Spotify string   `json:"spotify,omitempty"` // the song it was fetched for, whatever its title says
	Genres  []string `json:"genres,omitempty"`
	Error   string   `json:"error,omitempty"`
	Form    int      `json:"form"` // which fields were read, see form
}

// form goes up when more is read from the tags, so old notes are made anew.
const form = 2

// karaoke albums often name the version nowhere but in the album.
var karaoke = regexp.MustCompile(`(?i)karaoke`)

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
	for _, id := range f.ids() {
		l.uploads[id] = i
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
	title := f.Title
	if karaoke.MatchString(filepath.Base(filepath.Dir(f.Path))) {
		title += " (Karaoke)"
	}
	l.prepared = append(l.prepared, match.Prepare(match.Song{Title: title, Artists: f.Artists, Seconds: f.Seconds, ISRC: f.ISRC}))
}

// Remove forgets a song that is no longer on disk.
func (l *Library) Remove(path string) {
	l.changes++
	delete(l.paths, path)
	for i, f := range l.Files {
		if f.Path == path {
			l.prepared[i] = match.Prepared{}
			for _, id := range f.ids() {
				if at, ok := l.uploads[id]; ok && at == i {
					delete(l.uploads, id)
				}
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

// ids are those of the video and of the Spotify song. Their lengths differ, so
// one is never taken for the other.
func (f File) ids() (ids []string) {
	for _, id := range []string{f.Upload, f.Spotify} {
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// Upload finds the song made from exactly this video or for this Spotify song.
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

// ErrEmpty is the same on the very first scan, when nothing is known to be missing.
var ErrEmpty = errors.New("the library holds no songs, so its disk is probably not there; if it really is a new library, start with -new-library")

// ErrUnread means the disk went away while the tags were read. Songs without
// names would be downloaded again.
var ErrUnread = errors.New("many songs could not be read, so their disk is probably not there")

// Scanner reads folders of songs.
type Scanner struct {
	Reader string                           // the path of scan.py
	New    bool                             // the library may be empty
	Say    func(format string, args ...any) // may be nil
}

func (s Scanner) say(format string, args ...any) {
	if s.Say != nil {
		s.Say(format, args...)
	}
}

// Library reads the library folder. memory is the file that keeps what was
// read before.
func (s Scanner) Library(ctx context.Context, root, memory string) (*Library, error) {
	before, err := recall(memory)
	if err != nil {
		return nil, err
	}
	files, err := s.walk(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", root, err)
	}
	switch {
	case len(files) == 0 && len(before) == 0 && !s.New:
		return nil, fmt.Errorf("%s: %w", root, ErrEmpty)
	case len(files) == 0 && len(before) > 0, len(before) > 20 && len(files) < len(before)/2:
		return nil, fmt.Errorf("%w: %d songs before, %d now; if that is right, delete %s", ErrShrunk, len(before), len(files), memory)
	}
	if err := s.tags(ctx, root, files, before); err != nil {
		// What was read counts for the next time; the rest is still without form.
		return nil, errors.Join(err, Save(memory, files))
	}
	if !There(root, files) { // it went away in the middle, so some may be missing
		return nil, ErrUnread
	}
	return New(files), Save(memory, files)
}

// There says whether at least one of a few of these files is still on disk.
func There(root string, files []File) bool {
	step := len(files)/10 + 1
	for i := 0; i < len(files); i += step {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(files[i].Path))); err == nil {
			return true
		}
	}
	return len(files) == 0
}

// Removed reads folders of songs someone threw out. Emptying such a folder is
// normal, so memory keeps every song that was ever in one.
func (s Scanner) Removed(ctx context.Context, roots []string, memory string) (*Library, error) {
	before, err := recall(memory)
	if err != nil {
		return nil, err
	}
	for i, f := range before {
		if !filepath.IsAbs(f.Path) { // from when there was only one folder
			before[i].Path = filepath.Join(roots[0], f.Path)
		}
	}
	var files []File
	for _, root := range roots {
		if root == "" {
			continue // or it would be the folder the helper runs in
		}
		if root, err = filepath.Abs(root); err != nil {
			return nil, err
		}
		found, err := s.walk(ctx, root)
		if errors.Is(err, fs.ErrNotExist) {
			s.say("there is no folder %s; songs seen in it before stay known", root)
			continue
		} else if err != nil {
			return nil, fmt.Errorf("cannot read %s: %w", root, err)
		}
		for _, f := range found {
			f.Path = filepath.Join(root, f.Path)
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	files = slices.CompactFunc(files, func(a, b File) bool { return a.Path == b.Path })
	err = s.tags(ctx, "", files, before)
	have := map[string]bool{}
	for _, f := range files {
		have[f.names()] = true
	}
	for _, f := range before {
		if n := f.names(); !have[n] && (f.Title != "" || f.Upload != "") {
			have[n] = true
			files = append(files, f)
		}
	}
	if err = errors.Join(err, Save(memory, files)); err != nil {
		return nil, err
	}
	return New(files), nil
}

// names tells songs apart wherever their files are.
func (f File) names() string {
	return fmt.Sprintf("%q %q %g %q %q", f.Title, f.Artists, f.Seconds, f.ISRC, f.Upload)
}

func recall(memory string) (files []File, err error) {
	b, err := os.ReadFile(memory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &files); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", memory, err)
	}
	return files, nil
}

// aFew songs the disk will not give out are the songs' fault, not the disk's.
const aFew = 5

// tags fills in files, from before where a file is still the same.
func (s Scanner) tags(ctx context.Context, root string, files, before []File) error {
	type key struct {
		path          string
		size, changed int64
	}
	known := map[key]File{}
	for _, f := range before {
		if f.Form == form {
			known[key{f.Path, f.Size, f.Changed}] = f
		}
	}
	var fresh, unmet []int // unmet were never read, the others in fresh failed before
	for i, f := range files {
		k, ok := known[key{f.Path, f.Size, f.Changed}]
		if ok {
			files[i] = k
		} else {
			unmet = append(unmet, i)
		}
		if !ok || k.Error != "" {
			fresh = append(fresh, i)
		}
	}
	unread, err := read(ctx, root, s.Reader, files, fresh)
	failed, example := 0, ""
	for _, i := range unmet {
		if unread[i] {
			failed++
			example = files[i].Path + ": " + files[i].Error
		}
	}
	if err == nil && failed > aFew && failed*100 > len(unmet) {
		err = fmt.Errorf("%w: %d of %d, such as %s", ErrUnread, failed, len(unmet), example)
	}
	if err != nil {
		// Failures count anew next time, or a disk that stays away would pass then.
		for _, i := range unmet {
			if f := files[i]; f.Error != "" {
				files[i] = File{Path: f.Path, Size: f.Size, Changed: f.Changed}
			}
		}
	}
	return err
}

// atOnce is how many folders are read at the same time. On a network share
// nearly all the time goes into waiting for answers.
const atOnce = 16

// walk lists the songs below root in the order of their paths.
func (s Scanner) walk(ctx context.Context, root string) ([]File, error) {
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
		found, below, odd, err := list(ctx, root, dir)
		<-slots
		mu.Lock()
		defer mu.Unlock()
		for _, name := range odd {
			s.say("skipped, as its name is not valid UTF-8: %q", name)
		}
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

// list reads one folder; dir is relative to root. odd are names JSON cannot
// hold, so neither scan.py nor the memory could find them again.
func list(ctx context.Context, root, dir string) (files []File, below, odd []string, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if dir != "" && errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil, nil // moved while the library was read
	} else if err != nil {
		return nil, nil, nil, err
	}
	for _, e := range entries {
		at := path.Join(dir, e.Name())
		switch {
		case strings.HasPrefix(e.Name(), "."):
		case !e.IsDir() && !(e.Type().IsRegular() && slices.Contains(sound, strings.ToLower(path.Ext(at)))):
		case !utf8.ValidString(e.Name()):
			odd = append(odd, at)
		case e.IsDir():
			below = append(below, at)
		default:
			info, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return nil, nil, nil, err
			}
			files = append(files, File{Path: at, Size: info.Size(), Changed: info.ModTime().Unix()})
		}
	}
	return files, below, odd, nil
}

// read asks scan.py for the tags of fresh. unread are those the disk did not
// give out, unlike files that are no proper songs.
func read(ctx context.Context, root, reader string, files []File, fresh []int) (unread map[int]bool, err error) {
	if len(fresh) == 0 {
		return nil, nil
	}
	var in strings.Builder
	at := map[string]int{}
	for _, i := range fresh {
		path := filepath.Join(root, filepath.FromSlash(files[i].Path))
		at[path] = i
		line, _ := json.Marshal(path)
		in.Write(append(line, '\n'))
	}
	cmd := child.Command(ctx, false, "python3", reader)
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	unread = map[int]bool{}
	lines, count := bufio.NewScanner(out), 0
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var f struct {
			File
			Unread bool `json:"unread"`
		}
		if json.Unmarshal(lines.Bytes(), &f) != nil {
			continue
		}
		i, ok := at[f.Path]
		if !ok {
			continue
		}
		f.Path, f.Size, f.Changed = files[i].Path, files[i].Size, files[i].Changed
		f.Form = form
		files[i], unread[i] = f.File, f.Unread
		count++
	}
	if err := errors.Join(lines.Err(), cmd.Wait()); err != nil {
		return unread, fmt.Errorf("cannot read the tags: %w", err)
	}
	if count != len(fresh) {
		return unread, fmt.Errorf("the tags of %d songs could not be read", len(fresh)-count)
	}
	return unread, nil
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
