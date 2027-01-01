package playlist

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/shelf"
)

const header = "#EXTM3U\n"

// mark is a comment that tells our playlists from those of people and other
// programs, which are never replaced.
const mark = "# Written by Hymnarr for HolyArrs, which replaces this file. Delete this line to keep your changes.\n"

func (x *Song) line() string {
	return fmt.Sprintf("#EXTINF:%.0f,%s - %s\n", x.Seconds, oneLine(strings.Join(x.Artists, ", ")), oneLine(x.Title))
}

// M3U is the playlist as players read it, with paths relative to its own
// folder. Songs that are not in the library are left out.
func (l *List) M3U(lib *library.Library, up string) string {
	var b strings.Builder
	b.WriteString(header + mark)
	for _, x := range l.Songs {
		if x.State == Here && lib.Has(x.Path) && !strings.ContainsAny(x.Path, "\r\n") {
			b.WriteString(x.line() + up + "/" + x.Path + "\n")
		}
	}
	return b.String()
}

// wrote says whether an older version, which left no mark, made the text of a
// playlist file: it holds songs of this list alone, each written our way.
func (l *List) wrote(text, up string) bool {
	rest, ok := strings.CutPrefix(text, header)
	lines := strings.SplitAfter(rest, "\n")
	if !ok || len(lines) < 3 || len(lines)%2 == 0 || lines[len(lines)-1] != "" {
		return false
	}
	ours := map[string]bool{}
	for _, x := range l.Songs {
		ours[x.line()] = true
	}
	for i := 0; i+1 < len(lines); i += 2 {
		if !ours[lines[i]] || !strings.HasPrefix(lines[i+1], up+"/") {
			return false
		}
	}
	return true
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// cut shortens s to at most n bytes without splitting a letter.
func cut(s string, n int) string {
	for len(s) > n {
		_, last := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-last]
	}
	return s
}

// Write saves the playlists, one file each. Albums, artists and single songs
// are none. A file someone else made stays as it is unless TakeOver is set.
func (s *Syncer) Write(dir, up string) error {
	if s.Dry {
		return nil
	}
	if s.Shelf != nil && !s.Shelf.There(s.Library) {
		return shelf.ErrAway
	}
	taken := map[string]bool{}
	var first error // one file that is out of reach does not stop the others
	took := func(name string) error {
		if name = strings.ToLower(name); !s.TakeOver || s.State.Taken[name] {
			return nil
		}
		if s.State.Taken == nil {
			s.State.Taken = map[string]bool{}
		}
		s.State.Taken[name] = true
		err := s.Save()
		if err != nil {
			delete(s.State.Taken, name)
		}
		return err
	}
	for _, l := range s.State.Lists {
		if l.Kind != "playlist" || len(l.Songs) == 0 {
			continue
		}
		name := fetch.FileName(l.name())
		for i := 2; taken[strings.ToLower(name)]; i++ {
			// FileName cuts a long name at its end, where the number is.
			number := fmt.Sprintf(" (%d)", i)
			name = fetch.FileName(cut(l.name(), 180-len(number)) + number)
		}
		taken[strings.ToLower(name)] = true
		path, text := filepath.Join(dir, name+".m3u"), l.M3U(s.Library, up)
		old, err := os.ReadFile(path)
		// The file of a dropped playlist stays, and so does the name. It only
		// follows its songs, and none is made or taken over.
		if l.Off && (err != nil || !strings.HasPrefix(string(old), header+mark)) {
			continue
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			first = cmp.Or(first, err)
			continue
		case string(old) == text:
			if err := took(name); err != nil {
				return err
			}
			continue
		case s.TakeOver && !s.State.Taken[strings.ToLower(name)], strings.HasPrefix(string(old), header+mark):
		case !s.State.Marked && l.wrote(string(old), up):
		default:
			s.Say("%s was not written by this program, so it stays as it is", path)
			continue
		}
		// Only this folder, not those above it: they may be on a disk that is gone.
		if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := library.Replace(path, []byte(text)); err != nil {
			first = cmp.Or(first, err)
			continue
		}
		if err := took(name); err != nil {
			return err
		}
	}
	if first != nil || s.State.Marked {
		return first
	}
	// From now on a file without the mark is one whose mark a person took out.
	s.State.Marked = true
	return s.Save()
}
