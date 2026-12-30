package shelf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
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
		{"a bin of the same name", "#recycle/Singles/A.mp3", spotify.Track{Title: "Song", Artists: []string{"Recycle"}}, "Recycle/Singles/Song.opus"},
		{"the name of a bin", "", spotify.Track{Title: "Song", Artists: []string{"#Recycle"}, Album: "@eaDir"}, "_#Recycle/_@eaDir/Song.opus"},
		{"signs of an artist", "", spotify.Track{Title: "Song", Artists: []string{"$NOT"}, Album: "#1"}, "$NOT/#1/Song.opus"},
		{"singles in small letters", "Band/singles/A.mp3", spotify.Track{Title: "Song", Artists: []string{"Band"}}, "Band/singles/Song.opus"},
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

func locked(t *testing.T, dir string) (unlock func()) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root may write everywhere")
	}
	unlock = func() { os.Chmod(dir, 0o755) }
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
	return unlock
}

// A song that is in its place is filed, even if the download cannot be removed.
func TestPutFromALockedInbox(t *testing.T) {
	s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
	write(t, filepath.Join(s.Inbox, "x.opus"), "new")
	locked(t, s.Inbox)
	lib := library.New(nil)
	got, err := s.Put("x.opus", upload.Track{Track: spotify.Track{Title: "Song", Artists: []string{"Band"}}}, lib)
	if err != nil || !lib.Has(got) {
		t.Fatalf("%q %v", got, err)
	}
}

// A link or file that is in the way must not hide the folder there is.
func TestPutBesideALink(t *testing.T) {
	for _, to := range []string{"nowhere", "a file", "BAND"} {
		s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
		write(t, filepath.Join(s.Root, "a file"), "")
		if err := errors.Join(os.Mkdir(filepath.Join(s.Root, "BAND"), 0o755), os.Symlink(to, filepath.Join(s.Root, "Band"))); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(s.Inbox, "x.opus"), "new")
		got, err := s.Put("x.opus", upload.Track{Track: spotify.Track{Title: "Song", Artists: []string{"Band"}}}, library.New(nil))
		if err != nil || got != "BAND/Singles/Song.opus" {
			t.Errorf("%s: %q %v", to, got, err)
		}
	}
}

// Other programs list hidden songs too, so half a song must not look like one.
func TestHalfASongHasNoEnding(t *testing.T) {
	dir, inbox := t.TempDir(), t.TempDir()
	from := filepath.Join(inbox, "x.opus")
	if err := syscall.Mkfifo(from, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { _, _, err := move(from, dir, "Song", ".opus", ""); done <- err }()
	in, err := os.OpenFile(from, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for range 200 { // until the copy is under way
		if names, _ = filepath.Glob(filepath.Join(dir, "*")); len(names) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	in.Close()
	<-done
	if len(names) != 1 || filepath.Ext(names[0]) == ".opus" {
		t.Errorf("%q", names)
	}
}

// A song that cannot leave its folder must not be there twice after each try.
func TestMoveFromALockedFolder(t *testing.T) {
	s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
	write(t, filepath.Join(s.Root, "Old", "Singles", "One.opus"), "old")
	write(t, filepath.Join(s.Root, "Other.opus"), "")
	lib := library.New([]library.File{{Path: "Old/Singles/One.opus", Title: "One", Upload: "id"}, {Path: "Other.opus"}})
	unlock := locked(t, filepath.Join(s.Root, "Old", "Singles"))
	to := upload.Track{Link: "x", Track: spotify.Track{ID: "id", Title: "One", Artists: []string{"Band"}}}
	nothing := func(string) error { return nil }
	if _, err := s.Move("Old/Singles/One.opus", to, lib, nothing); err == nil {
		t.Fatal("it moved")
	}
	if on, _ := filepath.Glob(filepath.Join(s.Root, "*", "*", "*")); len(on) != 1 || len(lib.Present()) != 2 || !lib.Has("Old/Singles/One.opus") {
		t.Fatalf("on disk %q, known %+v", on, lib.Present())
	}
	if at, _ := lib.Upload("id"); at != "Old/Singles/One.opus" {
		t.Errorf("the upload is at %q", at)
	}
	unlock()
	// Gone by itself, the copy is the only one left and must stay.
	got, err := s.Move("Old/Singles/One.opus", to, lib, func(string) error { return os.Remove(filepath.Join(s.Root, "Old", "Singles", "One.opus")) })
	if at, _ := lib.Upload("id"); at != got {
		t.Errorf("the upload is at %q", at)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Root, got)); err != nil || got != "Band/Singles/One.opus" || string(b) != "old" {
		t.Fatalf("%q %v holds %q", got, err, b)
	}
}

// Scans follow no links, so a song filed through one would be lost to them.
func TestNothingLeavesTheLibrary(t *testing.T) {
	for _, c := range []struct{ at, album string }{{"Band", ""}, {"Band", "Album"}, {"Band/Singles", ""}, {"Band/Album", "Album"}} {
		for _, there := range []bool{true, false} {
			real, other := t.TempDir(), t.TempDir()
			s := &Shelf{Root: filepath.Join(t.TempDir(), "library"), Inbox: t.TempDir()}
			write(t, filepath.Join(real, "Old", "Singles", "One.opus"), "old")
			write(t, filepath.Join(s.Inbox, "x.opus"), "new")
			at := filepath.Join(real, c.at)
			to := other
			if !there {
				to = filepath.Join(other, "gone")
			}
			if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.Symlink(to, at), os.Symlink(real, s.Root)); err != nil {
				t.Fatal(err)
			}
			lib := library.New([]library.File{{Path: "Old/Singles/One.opus", Title: "One"}})
			song := upload.Track{Track: spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: c.album}}
			if got, err := s.Put("x.opus", song, lib); !errors.Is(err, ErrLink) {
				t.Errorf("%+v: filed at %q: %v", c, got, err)
			}
			if got, err := s.Move("Old/Singles/One.opus", song, lib, func(string) error { return nil }); !errors.Is(err, ErrLink) {
				t.Errorf("%+v: moved to %q: %v", c, got, err)
			}
			for _, f := range []string{filepath.Join(s.Inbox, "x.opus"), filepath.Join(real, "Old", "Singles", "One.opus")} {
				if _, err := os.Stat(f); err != nil {
					t.Error(err)
				}
			}
			if left, _ := os.ReadDir(other); len(left) > 0 || len(lib.Present()) != 1 {
				t.Errorf("%+v: %v is outside, known %+v", c, left, lib.Present())
			}
			// The root itself may be a link.
			song.Artists = []string{"Other"}
			if got, err := s.Put("x.opus", song, lib); err != nil {
				t.Errorf("%q %v", got, err)
			}
		}
	}
}

// A link to a file is refused with the same words.
func TestArtistIsALinkToAFile(t *testing.T) {
	s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
	write(t, filepath.Join(s.Root, "Old", "One.opus"), "old")
	write(t, filepath.Join(s.Inbox, "x.opus"), "new")
	if err := os.Symlink(filepath.Join(s.Root, "Old", "One.opus"), filepath.Join(s.Root, "Band")); err != nil {
		t.Fatal(err)
	}
	song := upload.Track{Track: spotify.Track{Title: "Song", Artists: []string{"Band"}, Album: "Album"}}
	if _, err := s.Put("x.opus", song, library.New([]library.File{{Path: "Old/One.opus", Title: "One"}})); !errors.Is(err, ErrLink) {
		t.Error(err)
	}
}

// A folder that has become a link since the scan holds songs of others.
func TestMoveTakesNothingFromOutside(t *testing.T) {
	s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
	other := t.TempDir()
	write(t, filepath.Join(other, "Singles", "One.opus"), "theirs")
	if err := os.Symlink(other, filepath.Join(s.Root, "Old")); err != nil {
		t.Fatal(err)
	}
	lib := library.New([]library.File{{Path: "Old/Singles/One.opus", Title: "One"}})
	to := upload.Track{Track: spotify.Track{Title: "One", Artists: []string{"Band"}}}
	if got, err := s.Move("Old/Singles/One.opus", to, lib, func(string) error { return nil }); !errors.Is(err, ErrLink) {
		t.Errorf("moved to %q: %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(other, "Singles", "One.opus")); err != nil {
		t.Error(err)
	}
}

// The old file can vanish while its new copy is written, which then gets its place.
func TestMoveToThePlaceOfAVanishedFile(t *testing.T) {
	const at = "Band/Singles/One.opus"
	s := &Shelf{Root: t.TempDir(), Inbox: t.TempDir()}
	write(t, filepath.Join(s.Root, at), "old")
	write(t, filepath.Join(s.Root, "Other.opus"), "other")
	lib := library.New([]library.File{{Path: at}, {Path: "Other.opus"}})
	to := upload.Track{Track: spotify.Track{Title: "One", Artists: []string{"Band", "Guest"}}}
	got, err := s.Move(at, to, lib, func(string) error { return os.Remove(filepath.Join(s.Root, at)) })
	if err != nil || got != at || !lib.Has(at) {
		t.Fatalf("%q %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Root, at)); string(b) != "old" {
		t.Errorf("the song holds %q", b)
	}
}
