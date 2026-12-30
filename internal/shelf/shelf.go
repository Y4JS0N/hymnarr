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
	"unicode/utf8"

	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/upload"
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

// ErrLink means a folder of the library is only a link. Scans do not follow it,
// so a song filed there would look removed, and what it leads to is not ours.
var ErrLink = errors.New("is a link, and Hymnarr does not follow links in the library; put a real folder there")

// noLink refuses a path in the library that leads through a link. The library
// folder itself may be one.
func (s *Shelf) noLink(at string) error {
	full := s.Root
	for _, name := range strings.Split(at, "/") {
		full = filepath.Join(full, name)
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s %w", full, ErrLink)
		}
	}
	return nil
}

// Alone says whether an error of Put lies with one folder, while others can still
// be written to.
func (s *Shelf) Alone(err error) bool {
	if errors.Is(err, ErrLink) {
		return true
	}
	if !errors.Is(err, fs.ErrPermission) {
		return false
	}
	probe, err := os.MkdirTemp(s.Root, ".new-")
	return err == nil && os.Remove(probe) == nil
}

// Put moves name from the inbox to its place in the library and tells lib.
func (s *Shelf) Put(name string, t upload.Track, lib *library.Library) (string, error) {
	f, _, err := s.put(name, t, lib, "")
	if err != nil {
		return "", err
	}
	lib.Add(f)
	return f.Path, nil
}

// put is Put for a song that may be in the library already, at own. If that
// is where it belongs it takes that file's place, and stayed is true. lib is
// for the caller to tell.
func (s *Shelf) put(name string, t upload.Track, lib *library.Library, own string) (f library.File, stayed bool, err error) {
	if !s.There(lib) {
		return f, false, ErrAway
	}
	artist, err := existing(s.Root, artistFolder(t), sameName)
	if err != nil {
		return f, false, err
	}
	if err := s.noLink(artist); err != nil {
		return f, false, err
	}
	folder, same := "Singles", strings.EqualFold
	if t.Album != "" {
		folder, same = albumFolder(t), sameAlbum
	}
	album, err := existing(filepath.Join(s.Root, artist), folder, same)
	if err != nil {
		return f, false, err
	}
	if err := s.noLink(path.Join(artist, album)); err != nil {
		return f, false, err
	}
	dir := filepath.Join(s.Root, artist, album)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return f, false, err
	}
	from := filepath.Join(s.Inbox, name)
	file, stayed, err := move(from, dir, songName(t), filepath.Ext(name), filepath.Join(s.Root, filepath.FromSlash(own)))
	if err != nil {
		return f, false, err
	}
	f = library.File{Path: path.Join(artist, album, file), Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC,
		Album: t.Album, Of: t.AlbumArtist, Number: t.Number, Disc: t.Disc, Recording: t.Recording}
	if t.Link != "" {
		f.Upload = t.ID
	}
	return f, stayed, nil
}

// Move gives a song in the library new names and the place that goes with
// them. rename changes the tags of a copy, so a failure leaves the song as it was.
func (s *Shelf) Move(at string, t upload.Track, lib *library.Library, rename func(file string) error) (string, error) {
	if err := s.noLink(at); err != nil {
		return "", err
	}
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
	f, stayed, err := (&Shelf{Root: s.Root, Inbox: work}).put(name, t, lib, at)
	if err != nil {
		return "", err
	}
	// Were the old file gone by now, the new one may have its very place.
	if stayed || sameFile(filepath.Join(s.Root, filepath.FromSlash(f.Path)), old) {
		lib.Remove(at)
		lib.Add(f)
		return f.Path, nil
	}
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// The song stays as it was. Only the copy made above goes.
		if undo := os.Remove(filepath.Join(s.Root, filepath.FromSlash(f.Path))); undo != nil {
			lib.Add(f)
			return "", fmt.Errorf("the song is in both places: %w", errors.Join(err, undo))
		}
		return "", fmt.Errorf("the song cannot be moved: %w", err)
	}
	lib.Remove(at)
	lib.Add(f)
	// Folders that still hold something refuse to go, which is just right.
	if os.Remove(filepath.Dir(old)) == nil {
		os.Remove(filepath.Dir(filepath.Dir(old)))
	}
	return f.Path, nil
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
	_, _, err := move(filepath.Join(s.Inbox, name), dir, strings.TrimSuffix(name, ext), ext, "")
	return err
}

// There says whether the library's disk is still there. No songs are known only
// in a library the owner called new, as a scan refuses any other without songs.
func (s *Shelf) There(lib *library.Library) bool {
	_, err := os.Stat(s.Root)
	return err == nil && library.There(s.Root, lib.Files)
}

func artistFolder(t upload.Track) string {
	name := t.AlbumArtist
	if name == "" && len(t.Artists) > 0 {
		name = t.Artists[0]
	}
	return free(fetch.FileName(name))
}

// free changes a name that belongs to the system, as scans skip such folders.
func free(name string) string {
	if library.System(name) {
		return "_" + name
	}
	return name
}

var year = regexp.MustCompile(`^\d{4}`)

func albumFolder(t upload.Track) string {
	if year.MatchString(t.Date) {
		// The year goes last, so a long name must be cut before it is added.
		return fetch.FileName(short(t.Album)) + " (" + t.Date[:4] + ")"
	}
	return free(fetch.FileName(t.Album))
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
		case !e.IsDir(), strings.HasPrefix(e.Name(), "."), library.System(e.Name()), !utf8.ValidString(e.Name()): // scans skip those too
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
// it is whole, without the ending of a song, as HolyArrs lists hidden songs
// too. So nobody sees half a song. stayed says that it took the
// place of the file own, see claim.
func move(from, dir, name, ext, own string) (file string, stayed bool, err error) {
	in, err := os.Open(from)
	if err != nil {
		return "", false, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return "", false, err
	}
	out, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(out.Name())
	n, err := io.Copy(out, in)
	if err == nil && n != info.Size() {
		err = io.ErrUnexpectedEOF
	}
	if err := errors.Join(err, library.Settle(out, 0o644)); err != nil {
		return "", false, fmt.Errorf("copy: %w", err)
	}
	file, stayed, err = claim(dir, name, ext, own)
	if err != nil {
		return "", false, err
	}
	if err := os.Rename(out.Name(), filepath.Join(dir, file)); err != nil {
		if !stayed {
			os.Remove(filepath.Join(dir, file)) // the empty file from claim
		}
		return "", false, err
	}
	// The song is in its place. Were a failure here one of the whole move, the
	// next run would file the song a second time.
	_ = os.Remove(from)
	return file, stayed, nil
}

// claim creates an empty file under the first free name. Creating it is the
// one way to be sure of a name that also works on network shares. The file own
// is the same song under its old name, so its place counts as free; stayed
// then says that nothing was created.
func claim(dir, name, ext, own string) (file string, stayed bool, err error) {
	for i := 1; i < 100; i++ {
		file := name + ext
		if i > 1 {
			file = fmt.Sprintf("%s (%d)%s", name, i, ext)
		}
		at := filepath.Join(dir, file)
		f, err := os.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return file, false, f.Close()
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", false, err
		}
		if sameFile(at, own) {
			return file, true, nil
		}
	}
	return "", false, fmt.Errorf("too many songs named %q", name)
}

// sameFile says whether two paths are one file. Many shares do not tell upper from
// lower case, so the spelling may differ.
func sameFile(a, b string) bool {
	if a == b || !strings.EqualFold(a, b) {
		return a == b
	}
	x, errX := os.Lstat(a)
	y, errY := os.Lstat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}
