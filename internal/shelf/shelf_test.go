package shelf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4JS0N/holyarrs-music-links/internal/library"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func TestPut(t *testing.T) {
	long := strings.Repeat("ü", 200)
	for _, c := range []struct {
		name string
		have string // a file already in the library
		song spotify.Track
		want string
	}{
		{"new album", "", spotify.Track{Title: "Song", Artists: []string{"Band", "Guest"}, Album: "Album", AlbumArtist: "Band", Date: "2020-05-01", Number: 3, Disc: 1}, "Band/Album (2020)/03 Song.opus"},
		{"second disc", "", spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: "Album", Date: "2020", Number: 3, Disc: 2}, "Band/Album (2020)/2-03 Song.opus"},
		{"a remix without an album", "", spotify.Track{Title: "Song (DJ Remix)", Artists: []string{"Band"}, Date: "2020"}, "Band/Singles/Song (DJ Remix).opus"},
		{"compilation", "", spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: "Hits", AlbumArtist: "Various Artists", Date: "2020", Number: 1}, "Various Artists/Hits (2020)/01 Song.opus"},
		{"artist spelled differently", "Ke$ha/Animal (2010)/01 A.mp3", spotify.Track{Title: "Song", Artists: []string{"Kesha"}, Album: "Animal", Date: "2010", Number: 2}, "Ke$ha/Animal (2010)/02 Song.opus"},
		{"signs no letters are left of", "(((())))/Singles/A.mp3", spotify.Track{Title: "Song", Artists: []string{"!!!"}}, "!!!/Singles/Song.opus"},
		{"album without a year", "Band/Album/01 A.mp3", spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: "Album", Date: "2020", Number: 2}, "Band/Album/02 Song.opus"},
		{"album a year off", "Band/Album (2019)/01 A.mp3", spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: "Album", Date: "2020", Number: 2}, "Band/Album (2019)/02 Song.opus"},
		{"another album of the same name", "Band/Band (1994)/01 A.mp3", spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: "Band", Date: "2020", Number: 2}, "Band/Band (2020)/02 Song.opus"},
		{"name taken", "Band/Singles/Song.opus", spotify.Track{Title: "Song", Artists: []string{"Band"}}, "Band/Singles/Song (2).opus"},
		{"signs in names", "", spotify.Track{Title: "What? A/B", Artists: []string{"../AC/DC"}, Album: "..", Date: "2020", Number: 1}, "_._AC_DC/_ (2020)/01 What_ A_B.opus"},
		{"long names", "", spotify.Track{Title: long, Artists: []string{long}, Album: long, Date: "2020"}, strings.Repeat("ü", 90) + "/" + strings.Repeat("ü", 80) + " (2020)/" + strings.Repeat("ü", 80) + ".opus"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
			var files []library.File
			if c.have != "" {
				write(t, filepath.Join(s.Root, c.have), "old")
				files = append(files, library.File{Path: c.have})
			}
			lib := library.New(files)
			write(t, filepath.Join(s.Inbox, "x.opus"), "new")
			got, err := s.Put("x.opus", upload.Track{Track: c.song}, lib)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v, want %q", got, err, c.want)
			}
			if b, _ := os.ReadFile(filepath.Join(s.Root, got)); string(b) != "new" {
				t.Errorf("the song holds %q", b)
			}
			if b, _ := os.ReadFile(filepath.Join(s.Root, c.have)); c.have != "" && string(b) != "old" {
				t.Errorf("the older file now holds %q", b)
			}
			if !lib.Has(got) {
				t.Error("the library was not told")
			}
			if left, _ := os.ReadDir(s.Inbox); len(left) > 0 {
				t.Errorf("left in the inbox: %v", left)
			}
			if left, _ := filepath.Glob(filepath.Join(s.Root, "*", "*", ".new-*")); len(left) > 0 {
				t.Errorf("left in the library: %v", left)
			}
		})
	}
}

func TestPutWithoutTheDisk(t *testing.T) {
	s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
	write(t, filepath.Join(s.Inbox, "x.opus"), "new")
	lib := library.New([]library.File{{Path: "Band/Album/01 A.mp3"}})
	_, err := s.Put("x.opus", upload.Track{Track: spotify.Track{Title: "Song", Artists: []string{"Band"}}}, lib)
	if !errors.Is(err, ErrAway) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Inbox, "x.opus")); err != nil {
		t.Error("the download is lost")
	}
	if left, _ := os.ReadDir(s.Root); len(left) > 0 {
		t.Error("something was written to the empty folder")
	}
}

func TestMove(t *testing.T) {
	one := func(artists ...string) upload.Track {
		return upload.Track{Track: spotify.Track{Title: "One", Artists: artists}}
	}
	for _, c := range []struct {
		name  string
		at    string
		other string // another song in the library
		to    upload.Track
		want  string
	}{
		{"only a guest", "Band/Singles/One.opus", "", one("Band", "Guest"), "Band/Singles/One.opus"},
		{"only a guest, and a number", "Band/Singles/One (2).opus", "Band/Singles/One.opus", one("Band", "Guest"), "Band/Singles/One (2).opus"},
		{"the number is no longer needed", "Band/Singles/One (2).opus", "", one("Band"), "Band/Singles/One.opus"},
		{"the place of another song", "Uploader/Singles/One.opus", "Band/Singles/One.opus", one("Band"), "Band/Singles/One (2).opus"},
		{"another case", "Band/Singles/one.opus", "", one("Band"), "Band/Singles/One.opus"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
			files := []library.File{{Path: c.at, Title: "One", Upload: "abc"}}
			write(t, filepath.Join(s.Root, c.at), "old")
			if c.other != "" {
				write(t, filepath.Join(s.Root, c.other), "other")
				files = append(files, library.File{Path: c.other})
			}
			lib := library.New(files)
			if _, err := s.Move(c.at, c.to, lib, func(string) error { return errors.New("no") }); err == nil {
				t.Fatal("a failed rename went on")
			}
			got, err := s.Move(c.at, c.to, lib, func(file string) error { return os.WriteFile(file, []byte("new"), 0o644) })
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v, want %q", got, err, c.want)
			}
			if b, _ := os.ReadFile(filepath.Join(s.Root, got)); string(b) != "new" {
				t.Errorf("the song holds %q", b)
			}
			if b, _ := os.ReadFile(filepath.Join(s.Root, c.other)); c.other != "" && string(b) != "other" {
				t.Errorf("the other song now holds %q", b)
			}
			on, _ := filepath.Glob(filepath.Join(s.Root, "*", "*", "*"))
			if len(on) != len(files) || len(lib.Present()) != len(files) || !lib.Has(got) {
				t.Errorf("on disk %v, known %v", on, lib.Present())
			}
		})
	}
}
