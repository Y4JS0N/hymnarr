package playlist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// Songs by others go on, however many of one closed folder come before them.
func TestSongsBehindAClosedFolderGoOn(t *testing.T) {
	for _, bands := range []string{"A A A A A Other Other Other Other Other", "A A B B C C D D Other Other"} {
		l := newLab(t)
		root := l.put(t, file("Third/Third.flac", "Third"))
		for _, b := range []string{"A", "B", "C", "D"} {
			if err := os.Symlink(t.TempDir(), filepath.Join(root, b)); err != nil {
				t.Fatal(err)
			}
		}
		artist, others := map[string]string{}, 0
		for i, b := range strings.Fields(bands) {
			id := string(rune('a' + i))
			artist[id] = b
			l.site.songs = append(l.site.songs, sounds(id))
			if b == "Other" {
				others++
			}
		}
		l.Remote = named{l.site, artist}
		if _, c := l.run(t, nil); c.Here != others {
			t.Errorf("%s: %+v", bands, c)
		}
		// Also those that come later.
		artist["z"] = "Other"
		l.site.songs = append(l.site.songs, sounds("z"))
		if asked, c := l.run(t, nil); asked != "z" || c.Here != others+1 {
			t.Errorf("%s: then asked for %q: %+v", bands, asked, c)
		}
	}
}

func TestALookThatFailsCounts(t *testing.T) {
	l := newLab(t)
	root := l.put(t, file("Third/Third.flac", "Third"))
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "Band")); err != nil {
		t.Fatal(err)
	}
	for _, id := range strings.Fields("a b c d e f g h i j") {
		l.site.songs = append(l.site.songs, sounds(id))
	}
	l.Remote = blind{later{l.site}}
	if asked, c := l.run(t, ErrBlocked); asked != "a b" || c.Failed != 5 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

type blind struct{ later }

func (blind) Look(context.Context, string) (upload.Track, error) {
	return upload.Track{}, errors.New("offline")
}

func TestVideosBlockedInThisCountryDoNotStopTheRun(t *testing.T) {
	for text, all := range map[string]bool{
		"The uploader has not made this video available in your country": true,
		"Requested format is not available":                              false, // YouTube may be refusing
	} {
		l := newLab(t)
		for _, id := range strings.Fields("a b c d e f") {
			l.site.songs = append(l.site.songs, song(id, "Song "+id))
			l.site.fail[id] = errors.New("download: ERROR: [youtube] x: " + text)
		}
		l.site.songs = append(l.site.songs, song("x", "One"))
		want, stop := "a b c d e f x", error(nil)
		if !all {
			want, stop = "a b c d e", ErrBlocked
		}
		if asked, _ := l.run(t, stop); asked != want {
			t.Errorf("%s: asked for %q", text, asked)
		}
	}
}

func TestSongsBeside(t *testing.T) {
	on := func(id, date string, n int) upload.Track {
		x := song(id, id)
		x.Album, x.Date, x.Number = "Rivers", date, n
		return x
	}
	l := newLab(t, on("a", "2001", 1), on("b", "2001", 2), on("c", "2009", 1), song("d", "d"))
	l.run(t, nil)
	if got := l.beside(l.State.Lists[0].Songs[0]); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("%+v", got)
	}
}

// A song that waits its turn does not show why it failed before.
func TestRetryForgetsTheError(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.site.fail["a"] = errors.New("offline")
	l.run(t, nil)
	x := l.State.Lists[0].Songs[0]
	if x.State != Failed || x.Error == "" {
		t.Fatalf("%q %q", x.State, x.Error)
	}
	l.do(t, Ask{Do: Retry, Song: "a"}, true)
	if x = l.State.Lists[0].Songs[0]; x.State != "" || x.Error != "" {
		t.Errorf("%q %q", x.State, x.Error)
	}
}

func TestAPickedUploadIsNotHeldByTheOldArtist(t *testing.T) {
	l := newLab(t, sounds("a"), sounds("b"), sounds("c"), sounds("d"))
	root := l.put(t, file("Third/Third.flac", "Third"))
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "A")); err != nil {
		t.Fatal(err)
	}
	artist := map[string]string{"a": "A", "b": "A", "c": "A", "d": "A"}
	l.Remote = named{l.site, artist}
	if asked, _ := l.run(t, nil); asked != "a b" {
		t.Fatalf("asked for %q", asked)
	}
	l.do(t, Ask{Do: Pick, Song: "c", Link: "https://youtu.be/abcdefghijk"}, true)
	artist["c"] = "Other"
	if asked, c := l.run(t, nil); asked != "c" || c.Here != 1 {
		t.Errorf("then asked for %q: %+v", asked, c)
	}
}

func TestLookedUpSongsDoNotUseUpTheLimit(t *testing.T) {
	l := newLab(t)
	root := l.put(t, file("Third/Third.flac", "Third"))
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "A")); err != nil {
		t.Fatal(err)
	}
	artist := map[string]string{"x": "Other", "y": "Other"}
	for i := range 20 {
		id := string(rune('a' + i))
		artist[id] = "A"
		l.site.songs = append(l.site.songs, sounds(id))
	}
	l.site.songs = append(l.site.songs, sounds("x"), sounds("y"))
	l.Remote, l.Limit = named{l.site, artist}, 4
	if asked, c := l.run(t, nil); asked != "a b x y" || c.Here != 2 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

// A song of the library under another title is found by its place on the album.
func TestASongIsKnownByItsPlaceOnTheAlbum(t *testing.T) {
	var songs []upload.Track
	var files []library.File
	for i, n := range []string{"Morning", "Candle", "Swan Lake", "Thunder", "Velvet"} {
		x := song(n, n)
		x.Album, x.AlbumArtist, x.Number, x.Disc, x.Seconds = "Rivers", "Band", i+1, 1, 200+float64(10*i)
		songs = append(songs, x)
		f := file("Band/Rivers/"+n+".mp3", n)
		f.Album, f.Number, f.Seconds = "Rivers", i+1, x.Seconds
		files = append(files, f)
	}
	files[2].Title = "Schwanensee"
	l := newLab(t, songs...)
	l.Library = library.New(files)
	l.Album = func(spotify.Track) (all []spotify.Track) {
		for _, x := range songs {
			all = append(all, x.Track)
		}
		return all
	}
	if asked, c := l.run(t, nil); asked != "" || c.Here != 5 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	// The file says that it is another recording.
	files[2].Recording = "other"
	for id, want := range map[string]string{"rec": "Swan Lake", "other": "", "": ""} {
		m := newLab(t, songs...)
		m.Library, m.Album = library.New(files), l.Album
		n := m.brainz(brainz.Recording{ID: id}, nil)
		if asked, _ := m.run(t, nil); asked != want || *n != 1 {
			t.Errorf("MusicBrainz says %q: asked for %q, %d questions", id, asked, *n)
		}
	}
	files[2].Recording = ""
	// Without the others of the album nobody can know.
	l = newLab(t, songs[2])
	l.Library = library.New(files)
	if asked, _ := l.run(t, nil); asked != "Swan Lake" {
		t.Errorf("alone asked for %q", asked)
	}
}
