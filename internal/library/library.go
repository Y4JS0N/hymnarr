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
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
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
	// Recording is the id MusicBrainz gave it.
	Recording string   `json:"recording,omitempty"`
	Upload    string   `json:"upload,omitempty"`  // the video it was made from
	Spotify   string   `json:"spotify,omitempty"` // the song it was fetched for, whatever its title says
	Genres    []string `json:"genres,omitempty"`
	Album     string   `json:"album,omitempty"`
	Of        string   `json:"album_artist,omitempty"` // who the album is by
	Number    int      `json:"number,omitempty"`
	Disc      int      `json:"disc,omitempty"`
	Error     string   `json:"error,omitempty"`
	Form      int      `json:"form"` // which fields were read, see form

	kept bool // from memory, as its folder cannot be read now
}

// form goes up when more is read from the tags, so old notes are made anew.
func form(path string) int {
	if strings.EqualFold(filepath.Ext(path), ".wma") {
		return 5
	}
	return 4
}

// karaoke albums often name the version nowhere but in the album.
var karaoke = regexp.MustCompile(`(?i)karaoke`)

// Library is ready to be asked for songs.
type Library struct {
	Files    []File
	Skipped  []string // what could not be read and why, for the owner
	prepared []match.Prepared
	discs    map[disc][]int
	albums   map[disc]match.Prepared // the name of each, as reading it takes time
	paths    map[string]bool
	uploads  map[string]int
	genres   map[string]map[string]int // folded artist, genre, number of songs
	changes  int
}

func New(files []File) *Library {
	l := &Library{Files: files, paths: map[string]bool{}, uploads: map[string]int{}, discs: map[disc][]int{}, albums: map[disc]match.Prepared{}, genres: map[string]map[string]int{}}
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
	if by := cmp.Or(f.Of, strings.Join(f.Artists[:min(len(f.Artists), 1)], "")); f.Album != "" && f.Number > 0 && by != "" {
		d := disc{filepath.Dir(f.Path), f.Album, by, max(f.Disc, 1)}
		if l.discs[d] == nil {
			l.albums[d] = match.Prepare(match.Song{Title: d.album, Artists: []string{d.by}})
		}
		l.discs[d] = append(l.discs[d], i)
	}
	title := f.Title
	if karaoke.MatchString(filepath.Base(filepath.Dir(f.Path))) {
		title += " (Karaoke)"
	}
	l.prepared = append(l.prepared, match.Prepare(match.Song{Title: title, Artists: f.Artists, Seconds: f.Seconds, ISRC: f.ISRC}))
}

// disc is one disc of an album as it is on disk.
type disc struct {
	folder, album, by string
	number            int
}

// OnAlbum finds a song by its place on the album, for a title that is written
// in a way no rule knows. Beside are other songs on the same disc, and whole
// returns all of them, see match.InPlace.
func (l *Library) OnAlbum(album, by string, number int, want match.Placed, beside []match.Placed, whole func() []match.Placed) (string, bool) {
	if len(beside) < 3 {
		return "", false
	}
	w := match.Prepare(match.Song{Title: album, Artists: []string{by}})
	var all []disc
	for d, files := range l.discs {
		if len(files) > 3 && d.number == max(number, 1) && w.Score(l.albums[d]) >= match.Accept {
			all = append(all, d)
		}
	}
	slices.SortFunc(all, func(a, b disc) int { return strings.Compare(a.folder, b.folder) })
	for _, d := range all {
		var have []match.Prepared
		var places, at []int
		sorted := true
		for _, i := range l.discs[d] {
			if f := l.Files[i]; l.paths[f.Path] && l.prepared[i].Title != "" {
				have, places, at = append(have, l.prepared[i]), append(places, f.Number), append(at, i)
				sorted = sorted && f.Disc > 0
			}
		}
		// A file that was fetched for another song of Spotify is that one.
		if i := match.InPlace(want, beside, have, places, sorted, whole); i >= 0 && l.Files[at[i]].Spotify == "" {
			return l.Files[at[i]].Path, true
		}
	}
	return "", false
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

// Fits says whether the file at path is surely this song.
func (l *Library) Fits(path string, s match.Song) bool {
	for i, f := range slices.Backward(l.Files) {
		if f.Path == path {
			at, _ := match.Best(s, l.prepared[i:i+1])
			return at == 0
		}
	}
	return false
}

var sound = []string{".opus", ".ogg", ".mp3", ".m4a", ".flac", ".aac", ".wma", ".wav", ".aiff", ".alac"}

// ErrShrunk means most songs are gone, as when a network share is not mounted.
// Going on would download all of them again.
var ErrShrunk = errors.New("most of the library is missing, so its disk is probably not there")

// ErrEmpty is the same on the very first scan, when nothing is known to be missing.
var ErrEmpty = errors.New("the library holds no songs, so its disk is probably not there; if it really is a new library, say so with -new-library or in the settings of the plugin")

// ErrUnread means the disk went away while the tags were read. Songs without
// names would be downloaded again.
var ErrUnread = errors.New("many songs could not be read, so their disk is probably not there")

// ErrClosed means too much is locked to know which songs are owned or were
// thrown out.
var ErrClosed = errors.New("too many songs or folders cannot be read; give the user Hymnarr runs as the right to")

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
// read before. Songs in a folder that cannot be read now stay as remembered:
// without them they would count as removed, or be downloaded again.
func (s Scanner) Library(ctx context.Context, root, memory string) (*Library, error) {
	before, err := recall(memory, "delete it and all songs are read again")
	if err != nil {
		return nil, err
	}
	before = slices.DeleteFunc(before, func(f File) bool { return inSystem(f.Path) || f.unmet() })
	found, err := s.walk(ctx, root, false)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", root, err)
	}
	files := found.files
	kept := found.keep(before)
	skipped, unknown := s.report(found.shut)
	gone := func(n int) bool { return n == 0 && len(before) > 0 || len(before) > 20 && n < len(before)/2 }
	switch {
	case len(files) == 0 && len(before) == 0 && unknown > 0,
		len(skipped) > 0 && gone(len(files)) && !gone(len(files)+len(kept)),
		found.closed(unknown):
		return nil, fmt.Errorf("%w: %d folders, such as %s", ErrClosed, len(skipped), skipped[0])
	case len(files) == 0 && len(before) == 0 && !s.New:
		return nil, fmt.Errorf("%s: %w", root, ErrEmpty)
	case gone(len(files)):
		return nil, fmt.Errorf("%w: %d songs before, %d now; if that is right, delete %s", ErrShrunk, len(before), len(files), memory)
	}
	unread, err := s.tags(ctx, root, files, before)
	if err != nil {
		// What was read counts for the next time, and nothing is forgotten, as
		// the disk may be on its way out.
		files = slices.DeleteFunc(files, func(f File) bool { return f.Form == 0 })
		have := paths(files)
		for _, f := range before {
			if !have[f.Path] {
				files = append(files, f)
			}
		}
		return nil, errors.Join(err, Save(memory, files))
	}
	if !There(root, files) { // it went away in the middle, so some may be missing
		return nil, ErrUnread
	}
	files = append(files, kept...)
	slices.SortFunc(files, byPath)
	l := New(files)
	l.Skipped = append(skipped, unread...)
	return l, Save(memory, files)
}

// unmet says that the song was never read, so nobody can miss it.
func (f File) unmet() bool { return f.Form == 0 && f.Title == "" }

func byPath(a, b File) int { return strings.Compare(a.Path, b.Path) }

func paths(files []File) map[string]bool {
	have := map[string]bool{}
	for _, f := range files {
		have[f.Path] = true
	}
	return have
}

// keep returns the songs of before that are in a place that cannot be read now.
func (w *walked) keep(before []File) (kept []File) {
	have, shut := paths(w.files), map[string]*shut{}
	for i := range w.shut {
		for _, p := range w.shut[i].paths {
			shut[p] = &w.shut[i]
		}
	}
	for _, f := range before {
		if have[f.Path] {
			continue
		}
		for p := f.Path; p != "." && p != "/"; p = path.Dir(p) {
			if at := shut[p]; at != nil {
				if f.Title != "" || f.Error == "" && !f.unmet() { // else nobody knows what it is
					at.kept++
				}
				f.kept = true
				kept = append(kept, f)
				break
			}
		}
	}
	return kept
}

// closed says whether so many folders are unknown that it is not their own fault.
func (w *walked) closed(unknown int) bool { return unknown > aFew && unknown*10 > w.folders }

// report tells the owner what could not be read. unknown is in how many
// folders there may be songs nobody has heard of.
func (s Scanner) report(all []shut) (skipped []string, unknown int) {
	for _, x := range all {
		if x.kept == 0 && path.Base(x.dir) == lost && errors.Is(x.why, fs.ErrPermission) {
			continue
		}
		why := x.why
		if p := (*fs.PathError)(nil); errors.As(why, &p) {
			why = p.Err
		}
		text := fmt.Sprintf("%s: %v", x.dir, why)
		if x.kept == 0 {
			unknown++
			s.say("skipped, and its songs are not known: %s", text)
		} else {
			s.say("skipped, but its %d songs known from before still count: %s", x.kept, text)
		}
		skipped = append(skipped, text)
	}
	return skipped, unknown
}

// There says whether at least one of a few of these files is still on disk.
func There(root string, files []File) bool {
	files = slices.DeleteFunc(slices.Clone(files), func(f File) bool { return f.kept })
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
	before, err := recall(memory, "take it from a backup; if you delete it, songs thrown out before may come back")
	if err != nil {
		return nil, err
	}
	for i, f := range before {
		if !filepath.IsAbs(f.Path) { // from when there was only one folder
			before[i].Path = filepath.Join(roots[0], f.Path)
		}
	}
	var (
		files   []File
		skipped []string
	)
	for _, root := range roots {
		if root == "" {
			continue // or it would be the folder the helper runs in
		}
		if root, err = filepath.Abs(root); err != nil {
			return nil, err
		}
		found, err := s.walk(ctx, root, true)
		if errors.Is(err, fs.ErrNotExist) {
			s.say("there is no folder %s; songs seen in it before stay known", root)
			continue
		} else if err != nil {
			return nil, fmt.Errorf("cannot read %s: %w", root, err)
		}
		for _, f := range found.files {
			f.Path = filepath.Join(root, f.Path)
			files = append(files, f)
		}
		for i := range found.shut {
			x := &found.shut[i]
			x.dir = filepath.Join(root, x.dir)
			for j, p := range x.paths {
				x.paths[j] = filepath.Join(root, p)
			}
		}
		found.keep(before) // only to count them, as all of before is kept below
		more, unknown := s.report(found.shut)
		if found.closed(unknown) {
			return nil, fmt.Errorf("%w: %d folders, such as %s", ErrClosed, len(more), more[0])
		}
		skipped = append(skipped, more...)
	}
	slices.SortFunc(files, byPath)
	files = slices.CompactFunc(files, func(a, b File) bool { return a.Path == b.Path })
	unread, err := s.tags(ctx, "", files, before)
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
	l := New(files)
	l.Skipped = append(skipped, unread...)
	return l, nil
}

// names tells songs apart wherever their files are.
func (f File) names() string {
	return fmt.Sprintf("%q %q %g %q %q", f.Title, f.Artists, f.Seconds, f.ISRC, f.Upload)
}

func recall(memory, advice string) (files []File, err error) {
	b, err := os.ReadFile(memory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &files); err != nil {
		return nil, fmt.Errorf("%s is damaged (%w); %s", memory, err, advice)
	}
	return files, nil
}

// aFew songs the disk will not give out are the songs' fault, not the disk's.
const aFew = 5

// tags fills in files, from before where a file is still the same. skipped
// tells the owner of songs without names.
func (s Scanner) tags(ctx context.Context, root string, files, before []File) (skipped []string, err error) {
	known := map[string]File{}
	for _, f := range slices.Backward(before) { // Removed puts what is long gone last
		known[f.Path] = f
	}
	var fresh, unmet []int // unmet were never read, the others in fresh failed before
	for i, f := range files {
		k, ok := known[f.Path]
		same := ok && k.Size == f.Size && k.Changed == f.Changed && k.Form == form(f.Path)
		if ok {
			// The old names hold until there are new ones.
			files[i] = k
		}
		if !same {
			files[i].Size, files[i].Changed, files[i].Form, files[i].Error = f.Size, f.Changed, 0, ""
			unmet = append(unmet, i)
		}
		if !same || k.Error != "" {
			fresh = append(fresh, i)
		}
	}
	failed, err := read(ctx, root, s.Reader, files, fresh)
	about := func(i int) string { return files[i].Path + ": " + files[i].Error }
	away, closed, broken := 0, 0, 0
	var absent, locked, example string
	for _, i := range unmet {
		if failed[i] == unread {
			away++
			absent = about(i)
		}
	}
	for _, i := range fresh {
		if files[i].Error != "" && files[i].Title == "" {
			broken++
			example = about(i)
			if failed[i] == denied {
				closed++
				locked = example
			}
		}
	}
	switch {
	case err != nil:
	case away > aFew && away*100 > len(unmet):
		err = fmt.Errorf("%w: %d of %d, such as %s", ErrUnread, away, len(unmet), absent)
	case closed > aFew && closed*10 > len(files):
		err = fmt.Errorf("%w: %d of %d songs, such as %s", ErrClosed, closed, len(files), locked)
	}
	if err != nil {
		// Failures count anew next time, or a disk that stays away would pass then.
		for _, i := range unmet {
			if files[i].Error != "" {
				files[i].Error, files[i].Form = "", 0
			}
		}
		return nil, err
	}
	if locked != "" {
		example = locked // the one the owner can do something about
	}
	if broken > 0 {
		skipped = []string{fmt.Sprintf("the tags of %d songs, such as %s", broken, example)}
		s.say("cannot read %s", skipped[0])
	}
	return skipped, nil
}

// lost is where a disk check puts what it found. Every ext4 disk has it.
const lost = "lost+found"

// Others are rubbish bins, snapshots and thumbnails of Synology, QNAP, Windows
// and macOS. Those that begin with a dot are skipped anyway.
var system = []string{"#recycle", "#snapshot", "@eaDir", "@Recycle", "@Recently-Snapshot", "$RECYCLE.BIN", "System Volume Information", "Network Trash Folder"}

// System says whether a folder of this name belongs to the system or a NAS.
// Whole names count, as artists may begin with the same signs.
func System(name string) bool {
	return name == lost || slices.ContainsFunc(system, func(s string) bool { return strings.EqualFold(s, name) })
}

// passed says whether scans leave the folder out by its name alone. Only the
// system can read its own lost+found; one that can be read may be an album.
func passed(name string) bool { return name != lost && System(name) }

func inSystem(file string) bool {
	return slices.ContainsFunc(strings.Split(path.Dir(file), "/"), passed)
}

// atOnce is how many folders are read at the same time. On a network share
// nearly all the time goes into waiting for answers.
const atOnce = 16

// walked is what a walk came across.
type walked struct {
	files   []File
	shut    []shut
	folders int
}

// shut is a folder that cannot be read. paths are the parts of it concerned,
// which is the folder itself or some of its files.
type shut struct {
	dir   string
	paths []string
	why   error
	kept  int // songs known from before
}

// walk lists the songs below root in the order of their paths. In a folder of
// thrown out songs, thrown, nothing is skipped by name. Links are not followed:
// they can lead to songs that are here under another name, or thrown out.
func (s Scanner) walk(ctx context.Context, root string, thrown bool) (*walked, error) {
	var (
		out   walked
		first error
		mu    sync.Mutex
		all   sync.WaitGroup
		slots = make(chan struct{}, atOnce)
		visit func(dir string)
	)
	visit = func(dir string) {
		defer all.Done()
		slots <- struct{}{}
		f, err := list(ctx, root, dir, thrown)
		<-slots
		mu.Lock()
		defer mu.Unlock()
		for _, name := range f.odd {
			s.say("skipped, as its name is not valid UTF-8: %q", name)
		}
		if first == nil {
			first = err
		}
		if first != nil {
			return
		}
		out.folders++
		out.files = append(out.files, f.files...)
		if f.why != nil {
			out.shut = append(out.shut, shut{dir: cmp.Or(dir, "."), paths: f.shut, why: f.why})
		}
		for _, d := range f.below {
			all.Add(1)
			go visit(d)
		}
	}
	all.Add(1)
	go visit("")
	all.Wait()
	if first != nil {
		return nil, first
	}
	slices.SortFunc(out.files, byPath)
	slices.SortFunc(out.shut, func(a, b shut) int { return strings.Compare(a.dir, b.dir) })
	return &out, nil
}

func isSound(name string) bool { return slices.Contains(sound, strings.ToLower(path.Ext(name))) }

// folder is what one folder holds. odd are names JSON cannot hold, so neither
// scan.py nor the memory could find them again. shut are parts that cannot be
// read, which may be all of it.
type folder struct {
	files            []File
	below, odd, shut []string
	why              error
}

// list reads one folder; dir is relative to root. Only the root must be readable.
func list(ctx context.Context, root, dir string, thrown bool) (f folder, err error) {
	if err := ctx.Err(); err != nil {
		return f, err
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	switch {
	case err == nil:
	case dir == "":
		return f, err
	case errors.Is(err, fs.ErrNotExist): // moved while the library was read
		return f, nil
	default:
		return folder{shut: []string{dir}, why: err}, nil
	}
	for _, e := range entries {
		at := path.Join(dir, e.Name())
		switch {
		case strings.HasPrefix(e.Name(), "."), !thrown && passed(e.Name()):
		case !e.IsDir() && !(e.Type().IsRegular() && isSound(at)):
		case !utf8.ValidString(e.Name()):
			f.odd = append(f.odd, at)
		case e.IsDir():
			f.below = append(f.below, at)
		default:
			info, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				f.shut, f.why = append(f.shut, at), err
				continue
			}
			f.files = append(f.files, File{Path: at, Size: info.Size(), Changed: info.ModTime().Unix()})
		}
	}
	if len(f.below) > 0 || dir == "" {
		// Some folders give out names but nothing behind them. That is one locked
		// folder, not one for each name.
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir)) + "/."); errors.Is(err, fs.ErrPermission) {
			if dir == "" {
				return f, err
			}
			return folder{shut: []string{dir}, why: err}, nil
		}
	}
	return f, nil
}

// Why the disk did not give out a file, unlike one that is no proper song.
const (
	unread = "unread"
	denied = "denied" // the disk is there, but the helper has no right to the file
)

// read asks scan.py for the tags of fresh. failed says which the disk
// did not give out; those keep the names they had.
func read(ctx context.Context, root, reader string, files []File, fresh []int) (failed map[int]string, err error) {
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
	cmd.Stdin, cmd.Stderr = strings.NewReader(in.String()), io.Discard // a plugin may not write to /dev/null
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	failed, answered := map[int]string{}, map[int]bool{}
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var f struct {
			File
			Failed string `json:"failed"`
		}
		if json.Unmarshal(lines.Bytes(), &f) != nil {
			continue
		}
		i, ok := at[f.Path]
		if !ok {
			continue
		}
		answered[i] = true
		if f.Failed != "" {
			failed[i] = f.Failed
			files[i].Error, files[i].Form = cmp.Or(f.Error, f.Failed), form(files[i].Path)
			continue
		}
		f.Path, f.Size, f.Changed = files[i].Path, files[i].Size, files[i].Changed
		f.Form = form(f.Path)
		files[i] = f.File
	}
	_, _ = io.Copy(io.Discard, out) // or a program with more to say would never end
	if err := errors.Join(lines.Err(), cmd.Wait()); err != nil {
		return failed, fmt.Errorf("cannot read the tags: %w", err)
	}
	for _, i := range fresh {
		if !answered[i] { // the answer made no sense
			failed[i] = unread
			files[i].Error, files[i].Form = "no usable answer from the tag reader", form(files[i].Path)
		}
	}
	return failed, nil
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
	if err := errors.Join(err, Settle(f, mode)); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// chmod can be refused, see Settle.
var chmod = (*os.File).Chmod

// Settle sets the permissions of a new file, brings it to the disk and closes
// it. Some network shares and USB disks give every file the same permissions
// and refuse others, and some know no sync. The file is good all the same.
func Settle(f *os.File, mode fs.FileMode) error {
	_ = chmod(f, mode)
	err := f.Sync()
	if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EINVAL) {
		err = nil
	}
	return errors.Join(err, f.Close())
}

// Duplicate copies a file.
func Duplicate(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
