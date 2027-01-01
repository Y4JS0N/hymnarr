package fetch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// note is kept beside a finished download. When the helper is killed before it
// could remember the download, the next run finds it here and need not load it
// a second time.
type note struct {
	File   string       `json:"file"` // in the same folder
	Size   int64        `json:"size"`
	Link   string       `json:"link"` // of the upload
	Track  upload.Track `json:"track"`
	Report Report       `json:"report"`
}

func notePath(dir, id string) string { return filepath.Join(dir, ".got-"+FileName(id)+".json") }

// left returns the finished download of a song that an earlier run left behind.
func left(dir, id string, fits func(n note) bool) (note, bool) {
	if id == "" {
		return note{}, false
	}
	n, ok := readNote(notePath(dir, id))
	if !ok || !fits(n) {
		return note{}, false
	}
	n.Report.Path = filepath.Join(dir, n.File)
	return n, true
}

// readNote says whether the download the note speaks of is still there, unchanged.
func readNote(path string) (n note, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &n) != nil || n.File == "" || n.File != filepath.Base(n.File) {
		return n, false
	}
	info, err := os.Lstat(filepath.Join(filepath.Dir(path), n.File))
	return n, err == nil && info.Mode().IsRegular() && info.Size() == n.Size
}

func sameNames(a, b spotify.Track) bool {
	return a.Title == b.Title && a.Album == b.Album && slices.Equal(a.Artists, b.Artists)
}

// keep gives a finished song its name in dir and returns its path. An older
// file is never replaced: the song then gets a number.
func keep(song, dir, id string, n note) (string, error) {
	info, err := os.Stat(song)
	if err != nil {
		return "", err
	}
	n.Size = info.Size()
	name := FileName(strings.Join(n.Track.Artists, ", ") + " - " + n.Track.Title)
	for i := 1; i < 100; i++ {
		n.File = name + ".opus"
		if i > 1 {
			n.File = fmt.Sprintf("%s (%d).opus", name, i)
		}
		to := filepath.Join(dir, n.File)
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		// The note comes first. Without its file it means nothing, but a file
		// without a note would be downloaded again.
		if id != "" {
			if err := library.Save(notePath(dir, id), n); err != nil {
				return "", err
			}
		}
		if err := place(song, to); err == nil {
			return to, nil
		} else if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many files with this name are already there")
}

// link is os.Link, which not every disk can do.
var link = os.Link

// place moves the file to a name that must be free. ErrExist means the name was
// taken just now.
func place(from, to string) error {
	if err := link(from, to); err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if err = f.Close(); err == nil {
		err = os.Rename(from, to)
	}
	if errors.Is(err, syscall.EXDEV) { // what older systems say to a plugin that moves a file to another folder
		err = library.Duplicate(from, to)
	}
	if err != nil {
		os.Remove(to) // the empty file made above
		return err
	}
	return nil
}

const inUse = "lock"

// workFolder makes a folder for one download. Its lock ends with the process,
// however that ends, so Clean can tell a folder in use from a forgotten one.
func workFolder(dir string) (work string, done func(), err error) {
	if work, err = os.MkdirTemp(dir, ".get-"); err != nil {
		return "", nil, err
	}
	f, err := os.Create(filepath.Join(work, inUse))
	if err != nil {
		os.RemoveAll(work)
		return "", nil, err
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	return work, func() { os.RemoveAll(work); f.Close() }, nil
}

// Clean removes what killed runs left in dir: their work folders, also those
// in which package shelf copies a song to rename it, and notes
// whose download has gone to the library since.
func Clean(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		at := filepath.Join(dir, e.Name())
		switch {
		case e.IsDir() && (strings.HasPrefix(e.Name(), ".get-") || strings.HasPrefix(e.Name(), ".move-")):
			if forgotten(at) {
				os.RemoveAll(at)
			}
		case e.Type().IsRegular() && strings.HasPrefix(e.Name(), ".got-") && strings.HasSuffix(e.Name(), ".json"):
			if n, ok := readNote(at); !ok && n.File != "" {
				os.Remove(at)
			}
		}
	}
}

// forgotten says whether a work folder is one of ours and nobody uses it.
func forgotten(work string) bool {
	entries, err := os.ReadDir(work)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || n != inUse && !strings.HasPrefix(n, "song.") && !strings.HasPrefix(n, "cover.jpg") {
			return false
		}
	}
	f, err := os.Open(filepath.Join(work, inUse))
	if errors.Is(err, fs.ErrNotExist) {
		return true // from a version that had no locks
	} else if err != nil {
		return false
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}
