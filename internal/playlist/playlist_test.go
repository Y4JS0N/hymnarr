package playlist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/shelf"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

func song(id, title string) upload.Track {
	return upload.Track{Sure: true, Track: spotify.Track{ID: id, Title: title, Artists: []string{"Band"}, Seconds: 200}}
}

func file(path, title string) library.File {
	return library.File{Path: path, Title: title, Artists: []string{"Band"}, Seconds: 200}
}

// site is a playlist elsewhere. asked counts the downloads.
type site struct {
	songs  []upload.Track
	down   error
	fail   map[string]error
	asked  []string
	looked []string
	inbox  string
	reads  int
}

func (s *site) Read(context.Context, string) (string, string, []upload.Track, error) {
	s.reads++
	return "My List", "playlist", s.songs, s.down
}

func (s *site) Get(_ context.Context, x *Song) (upload.Track, fetch.Report, error) {
	t := x.Track
	s.asked = append(s.asked, t.ID)
	if err := s.fail[t.ID]; err != nil {
		return t, fetch.Report{Source: fetch.Found{Result: ytmusic.Result{ID: "nearnearnea"}}}, err
	}
	path := filepath.Join(s.inbox, t.Title+".opus")
	return t, fetch.Report{Path: path}, os.WriteFile(path, nil, 0o644)
}

func (s *site) Look(_ context.Context, link string) (upload.Track, error) {
	s.looked = append(s.looked, link[strings.LastIndex(link, "/")+1:])
	return upload.Track{Track: spotify.Track{Artists: []string{"Band"}}}, nil
}

func (s *site) Rename(context.Context, string, upload.Track) error { return nil }

type lab struct {
	*Syncer
	site *site
	now  time.Time
}

func newLab(t *testing.T, songs ...upload.Track) *lab {
	l := &lab{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	l.site = &site{songs: songs, inbox: t.TempDir(), fail: map[string]error{}}
	l.Syncer = &Syncer{State: &State{Fetched: map[string]bool{}}, Library: library.New(nil), Remote: l.site, Inbox: l.site.inbox,
		Save: func() error { return nil }, Now: func() time.Time { return l.now }, Say: t.Logf}
	return l
}

// run syncs once and says which songs were asked for.
func (l *lab) run(t *testing.T, want error) (string, Counts) {
	t.Helper()
	l.site.asked, l.site.looked = nil, nil
	c, err := l.Run(context.Background(), []Source{{Link: "https://example.com/list"}})
	if !errors.Is(err, want) {
		t.Fatalf("run: %v, want %v", err, want)
	}
	return strings.Join(l.site.asked, " "), c
}

func (l *lab) titles() string {
	var out []string
	for _, x := range l.State.Lists[0].Songs {
		out = append(out, x.Title)
	}
	return strings.Join(out, " ")
}

func TestOnlyMissingSongsAreFetchedOnce(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"), song("a", "One"))
	l.Library = library.New([]library.File{file("Band/One.mp3", "One")})
	if asked, c := l.run(t, nil); asked != "b" || c != (Counts{Songs: 2, Here: 1, Got: 1}) {
		t.Fatalf("first run asked for %q: %+v", asked, c)
	}
	if asked, _ := l.run(t, nil); asked != "" {
		t.Fatalf("second run asked for %q again", asked)
	}
	// The download was filed and the playlist grew.
	l.Library = library.New([]library.File{file("Band/One.mp3", "One"), file("Band/Two.opus", "Two")})
	l.site.songs = append(l.site.songs, song("c", "Three"))
	if asked, c := l.run(t, nil); asked != "c" || c.Here != 2 {
		t.Fatalf("third run asked for %q: %+v", asked, c)
	}
}

func TestNothingIsEverTakenAway(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"), song("c", "Three"))
	l.Library = library.New([]library.File{file("1", "One"), file("2", "Two"), file("3", "Three"), file("4", "Four")})
	l.run(t, nil)
	l.site.songs = []upload.Track{song("d", "Four"), song("c", "Three")}
	l.run(t, nil)
	if got := l.titles(); got != "Four Three One Two" {
		t.Fatalf("order %q", got)
	}
	// A playlist that cannot be read, or reads as empty, changes nothing.
	l.site.down = errors.New("offline")
	if _, c := l.run(t, nil); c.Unread != 1 || l.titles() != "Four Three One Two" {
		t.Fatalf("offline: %+v %q", c, l.titles())
	}
	l.site.down, l.site.songs = nil, nil
	if l.run(t, nil); l.titles() != "Four Three One Two" {
		t.Fatalf("empty: %q", l.titles())
	}
	dir := t.TempDir()
	if err := l.Write(dir, ".."); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "My List.m3u"))
	if want := header + mark + "#EXTINF:200,Band - Four\n../4\n"; err != nil || !strings.HasPrefix(string(b), want) || strings.Count(string(b), "../") != 4 {
		t.Fatalf("%v\n%s", err, b)
	}
}

func TestRemovedSongsStayRemoved(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	l.State.Fetched["b"] = true // from spotdl's list
	l.Library = library.New([]library.File{file("1", "One")})
	l.run(t, nil)
	l.Library = library.New(nil)
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 2 {
		t.Fatalf("asked for %q: %+v", asked, c)
	}
}

func TestFailuresWaitAndTryAgain(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	l.site.fail["a"], l.site.fail["b"] = errors.New("refused"), fetch.ErrNoMatch
	if asked, c := l.run(t, nil); asked != "a b" || c.Failed != 1 || c.NoMatch != 1 {
		t.Fatalf("asked for %q: %+v", asked, c)
	}
	if x := l.State.Lists[0].Songs[1]; x.Offer == nil || x.Offer.ID != "nearnearnea" {
		t.Fatalf("the near miss was not kept: %+v", x)
	}
	for _, step := range []struct {
		wait time.Duration
		want string
	}{{time.Hour, ""}, {5 * time.Hour, "a"}, {6 * time.Hour, ""}, {6 * time.Hour, "a"}, {7 * 24 * time.Hour, "a b"}} {
		l.now = l.now.Add(step.wait)
		if asked, _ := l.run(t, nil); asked != step.want {
			t.Fatalf("after another %v asked for %q, want %q", step.wait, asked, step.want)
		}
	}
}

func TestARefusingSiteEndsTheRun(t *testing.T) {
	var songs []upload.Track
	l := newLab(t)
	for _, id := range strings.Split("abcdefgh", "") {
		songs = append(songs, song(id, "Song "+id))
		l.site.fail[id] = errors.New("refused")
	}
	l.site.songs = songs
	if asked, _ := l.run(t, ErrBlocked); asked != "a b c d e" {
		t.Fatalf("asked for %q", asked)
	}
}

func TestDryAndLimit(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	l.Dry = true
	if asked, c := l.run(t, nil); asked != "" || c.Waiting != 2 {
		t.Fatalf("dry asked for %q: %+v", asked, c)
	}
	l.Dry, l.Limit = false, 1
	if asked, c := l.run(t, nil); asked != "a" || c.Waiting != 1 {
		t.Fatalf("limit asked for %q: %+v", asked, c)
	}
}

func TestUploadsAreKnownByTheirVideo(t *testing.T) {
	x := song("dQw4w9WgXcQ", "One")
	x.Link, x.Sure = "https://www.youtube.com/watch?v=dQw4w9WgXcQ", false
	l := newLab(t, x)
	l.Library = library.New([]library.File{file("other", "One")})
	if asked, _ := l.run(t, nil); asked != x.ID {
		t.Fatal("a doubtful name was taken for a song of the library")
	}
	l = newLab(t, x)
	f := file("remix", "Something else")
	f.Upload = x.ID
	l.Library = library.New([]library.File{f})
	if asked, c := l.run(t, nil); asked != "" || c.Here != 1 {
		t.Fatalf("asked for %q: %+v", asked, c)
	}
}

func TestThrownOutSongsAreNotFetched(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "One (Someone Remix)"))
	l.Removed = library.New([]library.File{file("trash/One.mp3", "One")})
	if asked, c := l.run(t, nil); asked != "b" || c.Gone != 1 {
		t.Fatalf("asked for %q: %+v", asked, c)
	}
}

func TestKnownVideosAndRefusals(t *testing.T) {
	links := []Source{{Link: "https://www.youtube.com/watch?v=aaaaaaaaaaa"}, {Link: "https://www.youtube.com/watch?v=bbbbbbbbbbb"}, {Link: "https://www.youtube.com/watch?v=ccccccccccc"}}
	l := newLab(t)
	l.State.Fetched["aaaaaaaaaaa"] = true
	l.site.down = upload.ErrRefused
	c, err := l.Run(context.Background(), links)
	if !errors.Is(err, upload.ErrRefused) || l.site.reads != 1 || c.Gone != 1 || c.Unread != 2 {
		t.Fatalf("%v, read %d links: %+v", err, l.site.reads, c)
	}
	// A download that is refused ends the run and costs the song nothing.
	l = newLab(t, song("a", "One"), song("b", "Two"))
	l.site.fail["a"] = upload.ErrRefused
	for range 2 {
		if asked, c := l.run(t, upload.ErrRefused); asked != "a" || c.Waiting != 2 {
			t.Fatalf("asked for %q: %+v", asked, c)
		}
	}
}

func TestSources(t *testing.T) {
	good, bad := Sources("# list\nGym | A | https://open.spotify.com/intl-de/playlist/0123456789abcdefABCDEF?si=x\n" +
		"https://youtu.be/abcdefghijk?si=1\nhttps://www.youtube.com/watch?v=abcdefghijk\n\nnot a link\n")
	if len(good) != 2 || good[0] != (Source{"Gym | A", "https://open.spotify.com/playlist/0123456789abcdefABCDEF"}) || len(bad) != 1 {
		t.Fatalf("%+v %q", good, bad)
	}
	good, bad = Sources("https://open.spotify.com/intl-de/artist/abcdefABCDEF0123456789?si=x\nhttps://open.spotify.com/artist/abcdefABCDEF0123456789")
	if len(good) != 1 || good[0].Link != "https://open.spotify.com/artist/abcdefABCDEF0123456789" || len(bad) != 0 {
		t.Fatalf("%+v %q", good, bad)
	}
	if a := Archive("https://open.spotify.com/track/ABCDEF0123456789abcdef\nyoutube abcdefghijk\n\nrubbish"); len(a) != 2 || !a["abcdefghijk"] {
		t.Fatalf("%v", a)
	}
}

func TestDownloadsAreFiled(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	root := t.TempDir()
	l.Shelf = &shelf.Shelf{Root: filepath.Join(root, "away"), Inbox: l.Inbox}
	if asked, c := l.run(t, nil); asked != "a b" || c.Got != 2 {
		t.Fatalf("without the library: asked %q, %+v", asked, c)
	}
	// One of them came from elsewhere in the meantime.
	l.Shelf.Root = root
	if err := os.WriteFile(filepath.Join(root, "Two.mp3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l.Library = library.New([]library.File{file("Two.mp3", "Two")})
	asked, c := l.run(t, nil)
	if asked != "" || c.Here != 2 {
		t.Fatalf("with the library: asked %q, %+v", asked, c)
	}
	if m := l.State.Lists[0].M3U(l.Library, ".."); !strings.Contains(m, "../Band/Singles/One.opus\n") || !strings.Contains(m, "../Two.mp3\n") {
		t.Errorf("the playlist is\n%s", m)
	}
	if _, err := os.Stat(filepath.Join(l.Inbox, shelf.Aside, "Two.opus")); err != nil {
		t.Error("the spare download is lost")
	}
	// Taken out of the library again, it stays out.
	l.Library = library.New([]library.File{file("Two.mp3", "Two")})
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 {
		t.Errorf("after removal: asked %q, %+v", asked, c)
	}
}

func TestWriteMakesItsFolder(t *testing.T) {
	root := t.TempDir()
	s := &Syncer{Library: library.New(nil), Save: func() error { return nil }, State: &State{Lists: []*List{{Source: Source{Name: "Mix"}, Kind: "playlist", Songs: []*Song{{}}}}}}
	if err := s.Write(filepath.Join(root, "_playlists"), ".."); err != nil {
		t.Error(err)
	}
	if err := s.Write(filepath.Join(root, "gone", "_playlists"), ".."); err == nil {
		t.Error("made a folder on a disk that is not there")
	}
}

// Without its disk the folder of the library is still there, but empty.
func TestWriteStopsWithoutTheDisk(t *testing.T) {
	root := t.TempDir()
	lib := library.New([]library.File{{Path: "a/b.opus", Title: "b"}})
	s := &Syncer{Library: lib, Shelf: &shelf.Shelf{Root: root}, State: &State{Lists: []*List{{Source: Source{Name: "Mix"}, Kind: "playlist", Songs: []*Song{{}}}}}}
	if err := s.Write(filepath.Join(root, "_playlists"), ".."); !errors.Is(err, shelf.ErrAway) {
		t.Error(err)
	}
	if left, _ := os.ReadDir(root); len(left) != 0 {
		t.Errorf("wrote %v", left)
	}
}

func TestOtherSitesGoOnWhileYouTubeRefuses(t *testing.T) {
	from := func(id, title, link string) upload.Track {
		x := song(id, title)
		x.Link = link
		return x
	}
	l := newLab(t, from("a", "One", "https://www.youtube.com/watch?v=aaaaaaaaaaa"), from("b", "Two", "https://soundcloud.com/x/b"),
		song("c", "Three"), from("d", "Four", "https://soundcloud.com/x/d"), from("e", "Five", "https://soundcloud.com/x/e"))
	l.site.fail["a"], l.site.fail["d"] = upload.ErrRefused, upload.ErrRefused
	// Once another site refuses as well, everything rests.
	if asked, c := l.run(t, upload.ErrRefused); asked != "a b d" || c.Got != 1 || c.Waiting != 4 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

func TestDownloadsDoNotPileUp(t *testing.T) {
	var songs []upload.Track
	root := t.TempDir()
	for _, id := range strings.Fields("a b c d e f g") {
		x := song(id, "Song "+id)
		x.Artists = []string{"Band " + id}
		songs = append(songs, x)
		if err := os.WriteFile(filepath.Join(root, "Band "+id), nil, 0o644); err != nil { // in the way of the artist's folder
			t.Fatal(err)
		}
	}
	l := newLab(t, songs...)
	l.Shelf = &shelf.Shelf{Root: root, Inbox: l.site.inbox}
	if asked, _ := l.run(t, ErrUnfiled); asked != "a b c d e" {
		t.Errorf("first asked for %q", asked)
	}
	if asked, _ := l.run(t, ErrUnfiled); asked != "" {
		t.Errorf("then asked for %q", asked)
	}
	for _, x := range songs {
		if err := os.Remove(filepath.Join(root, x.Artists[0])); err != nil {
			t.Fatal(err)
		}
	}
	if asked, c := l.run(t, nil); asked != "f g" || c.Here != 7 {
		t.Errorf("at last asked for %q: %+v", asked, c)
	}
}
