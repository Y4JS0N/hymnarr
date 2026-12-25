// Package shelf puts downloaded songs in their place in the library. It never
// replaces a file and keeps to the folders that are already there.
package shelf

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/fetch"
	"github.com/Y4JS0N/holyarrs-music-links/internal/library"
	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
)

// Shelf moves songs from the inbox to the library.
type Shelf struct {
	Root  string // the library folder
	Inbox string
}

// Aside is the folder in the inbox for downloads the library turned out to
// have already.
const Aside = "already here"

// ErrAway means the library's disk went away. Writing on would fill the empty
// folder it was mounted on.
var ErrAway = errors.New("the library is not there, so its disk is probably gone")

// Put moves name from the inbox to its place in the library and tells lib.
func (s *Shelf) Put(name string, t upload.Track, lib *library.Library) (string, error) {
	if !s.there(lib) {
		return "", ErrAway
	}
	artist, err := existing(s.Root, artistFolder(t), sameName)
	if err != nil {
		return "", err
	}
	album := "Singles"
	if t.Album != "" {
		if album, err = existing(filepath.Join(s.Root, artist), albumFolder(t), sameAlbum); err != nil {
			return "", err
		}
	}
	dir := filepath.Join(s.Root, artist, album)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	from := filepath.Join(s.Inbox, name)
	file, err := move(from, dir, songName(t), filepath.Ext(name))
	if err != nil {
		return "", err
	}
	f := library.File{Path: path.Join(artist, album, file), Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC}
	if t.Link != "" {
		f.Upload = t.ID
	}
	lib.Add(f)
	return f.Path, nil
}

// Move gives a song in the library new names and the place that goes with
// them. rename changes the tags of a copy, so a failure leaves the song as it was.
func (s *Shelf) Move(at string, t upload.Track, lib *library.Library, rename func(file string) error) (string, error) {
	old := filepath.Join(s.Root, filepath.FromSlash(at))
	work, err := os.MkdirTemp(s.Inbox, ".move-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	name := "song" + filepath.Ext(at)
	if err := duplicate(old, filepath.Join(work, name)); err != nil {
		return "", err
	}
	if err := rename(filepath.Join(work, name)); err != nil {
		return "", err
	}
	to, err := (&Shelf{Root: s.Root, Inbox: work}).Put(name, t, lib)
	if err != nil {
		return "", err
	}
	if err := os.Remove(old); err != nil {
		return "", fmt.Errorf("the song is in both places: %w", err)
	}
	lib.Remove(at)
	// Folders that still hold something refuse to go, which is just right.
	if os.Remove(filepath.Dir(old)) == nil {
		os.Remove(filepath.Dir(filepath.Dir(old)))
	}
	return to, nil
}

func duplicate(from, to string) error {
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

// SetAside keeps a download that is not needed, for a person to look at.
func (s *Shelf) SetAside(name string) error {
	dir := filepath.Join(s.Inbox, Aside)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ext := filepath.Ext(name)
	_, err := move(filepath.Join(s.Inbox, name), dir, strings.TrimSuffix(name, ext), ext)
	return err
}

// there says whether at least one of a few known songs is still on disk.
func (s *Shelf) there(lib *library.Library) bool {
	if _, err := os.Stat(s.Root); err != nil {
		return false
	}
	step := len(lib.Files)/10 + 1
	for i := 0; i < len(lib.Files); i += step {
		if _, err := os.Stat(filepath.Join(s.Root, filepath.FromSlash(lib.Files[i].Path))); err == nil {
			return true
		}
	}
	return len(lib.Files) == 0
}

func artistFolder(t upload.Track) string {
	name := t.AlbumArtist
	if name == "" && len(t.Artists) > 0 {
		name = t.Artists[0]
	}
	return fetch.FileName(name)
}

func albumFolder(t upload.Track) string {
	if len(t.Date) >= 4 {
		// The year goes last, so a long name must be cut before it is added.
		return fetch.FileName(short(t.Album)) + " (" + t.Date[:4] + ")"
	}
	return fetch.FileName(t.Album)
}

func songName(t upload.Track) string {
	name := t.Title
	if t.Number > 0 {
		name = fmt.Sprintf("%02d %s", t.Number, name)
		if t.Disc > 1 {
			name = fmt.Sprintf("%d-%s", t.Disc, name)
		}
	}
	return fetch.FileName(short(name))
}

// short leaves room for a year, a counter and the ending.
func short(s string) string {
	for r := []rune(s); len(s) > 160; s = string(r) {
		r = r[:len(r)-1]
	}
	return s
}

// existing returns the folder in dir that already stands for want, or want.
// The same spelling wins over one that differs in case, accents or signs.
func existing(dir, want string, same func(a, b string) bool) (string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return want, nil
	} else if err != nil {
		return "", err
	}
	found := ""
	for _, e := range entries {
		switch {
		case !e.IsDir() || strings.HasPrefix(e.Name(), "."):
		case e.Name() == want:
			return want, nil
		case found == "" && same(e.Name(), want), strings.EqualFold(e.Name(), want):
			found = e.Name()
		}
	}
	if found != "" {
		return found, nil
	}
	return want, nil
}

func sameName(a, b string) bool {
	a, b = match.Fold(a), match.Fold(b)
	return a != "" && a == b
}

var withYear = regexp.MustCompile(`^(.*) \((\d{4})\)$`)

// sameAlbum forgives a missing year and one that is off by one, as sites
// disagree on it. Further apart it may be another album of the same name.
func sameAlbum(a, b string) bool {
	nameA, yearA := split(a)
	nameB, yearB := split(b)
	return sameName(nameA, nameB) && (yearA == 0 || yearB == 0 || yearA-yearB <= 1 && yearB-yearA <= 1)
}

func split(folder string) (string, int) {
	m := withYear.FindStringSubmatch(folder)
	if m == nil {
		return folder, 0
	}
	year, _ := strconv.Atoi(m[2])
	return m[1], year
}

// move copies a file into dir and removes the original once the copy is safe,
// since the inbox is often on another disk. The copy gets a hidden name until
// it is whole, so players never see half a song.
func move(from, dir, name, ext string) (string, error) {
	in, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return "", err
	}
	out, err := os.CreateTemp(dir, ".new-*"+ext)
	if err != nil {
		return "", err
	}
	defer os.Remove(out.Name())
	n, err := io.Copy(out, in)
	if err == nil && n != info.Size() {
		err = io.ErrUnexpectedEOF
	}
	if err := errors.Join(err, out.Chmod(0o644), out.Sync(), out.Close()); err != nil {
		return "", fmt.Errorf("copy: %w", err)
	}
	file, err := claim(dir, name, ext)
	if err != nil {
		return "", err
	}
	if err := os.Rename(out.Name(), filepath.Join(dir, file)); err != nil {
		os.Remove(filepath.Join(dir, file)) // the empty file from claim
		return "", err
	}
	return file, os.Remove(from)
}

// claim creates an empty file under the first free name. Creating it is the
// one way to be sure of a name that also works on network shares.
func claim(dir, name, ext string) (string, error) {
	for i := 1; i < 100; i++ {
		file := name + ext
		if i > 1 {
			file = fmt.Sprintf("%s (%d)%s", name, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return file, f.Close()
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("too many songs named %q", name)
}
