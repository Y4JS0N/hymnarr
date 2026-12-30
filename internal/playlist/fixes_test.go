package playlist

import (
	"context"
	"errors"
	"fmt"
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
)

// surely names every upload "One" by Band once it is downloaded.
type surely struct{ *site }

func (s surely) Get(ctx context.Context, x *Song) (upload.Track, fetch.Report, error) {
	t, r, err := s.site.Get(ctx, x)
	t.Title, t.Artists, t.Sure = "One", []string{"Band"}, true
	return t, r, err
}

func doubtful(id, title string) upload.Track {
	t := song(id, title)
	t.Link, t.Sure = "https://www.youtube.com/watch?v="+id, false
	return t
}

// put makes real files in a new library with a shelf.
func (l *lab) put(t *testing.T, files ...library.File) string {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		at := filepath.Join(root, f.Path)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, nil, 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	l.Library = library.New(files)
	l.Shelf = &shelf.Shelf{Root: root, Inbox: l.Inbox}
	return root
}

func there(path ...string) bool {
	_, err := os.Stat(filepath.Join(path...))
	return err == nil
}

func TestUploadsAreComparedAgainOnceTheirNamesAreSure(t *testing.T) {
	start := func() (*lab, string) {
		l := newLab(t, doubtful("aaaaaaaaaaa", "Band One official"))
		l.Remote = surely{l.site}
		return l, l.put(t, file("Band/Album/01 Other.flac", "Other"))
	}
	l, _ := start()
	root := l.put(t, file("Band/Album/01 One.flac", "One"))
	if asked, c := l.run(t, nil); asked != "aaaaaaaaaaa" || c.Here != 1 || l.first().Path != "Band/Album/01 One.flac" {
		t.Fatalf("asked %q, %+v, %+v", asked, c, l.first())
	}
	if there(root, "Band/Singles") || !there(l.Inbox, shelf.Aside, "Band One official.opus") {
		t.Error("the spare download was not put aside")
	}
	if asked, _ := l.run(t, nil); asked != "" {
		t.Errorf("asked again for %q", asked)
	}

	l, root = start()
	l.Removed = library.New([]library.File{file("trash/One.mp3", "One")})
	if _, c := l.run(t, nil); c.Gone != 1 || there(root, "Band/Singles") {
		t.Errorf("a song that was thrown out is back: %+v", c)
	}
	l.do(t, Ask{Do: Bring, Song: "aaaaaaaaaaa"}, true)
	if _, c := l.run(t, nil); c.Here != 1 || !there(root, "Band/Singles/One.opus") {
		t.Errorf("a person asked for it: %+v", c)
	}

	// Two uploads of one song, both new.
	l, root = start()
	l.site.songs = append(l.site.songs, doubtful("bbbbbbbbbbb", "One (HQ) Band"))
	if _, c := l.run(t, nil); c.Here != 2 || there(root, "Band/Singles/One (2).opus") {
		t.Errorf("%+v", c)
	}
}

func TestNotesDuringARunCount(t *testing.T) {
	const link = "https://open.spotify.com/playlist/0123456789abcdefABCDEF"
	const other = "https://open.spotify.com/playlist/ABCDEF0123456789abcdef"
	during := func(l *lab, a Ask) {
		l.Between = func(doing string) bool {
			if doing == "get Band - One" {
				l.Between = nil
				l.do(t, a, false)
			}
			return false
		}
	}
	l := newLab(t, song("a", "One"), song("b", "Two"))
	during(l, Ask{Do: Skip, Song: "a"})
	if asked, c := l.run(t, nil); asked != "b" || c.Gone != 1 {
		t.Errorf("after skip: asked %q, %+v", asked, c)
	}
	l = newLab(t, song("a", "One"), song("b", "Two"))
	during(l, Ask{Do: Drop, Link: link})
	if _, err := l.Run(context.Background(), []Source{{Link: link}}); err != nil || len(l.site.asked) != 0 {
		t.Errorf("after drop: asked %q, %v", l.site.asked, err)
	}
	// What another list wants as well is still fetched, and once.
	l = newLab(t, song("a", "One"), song("b", "Two"))
	during(l, Ask{Do: Drop, Link: link})
	if _, err := l.Run(context.Background(), []Source{{Link: link}, {Link: other}}); err != nil || strings.Join(l.site.asked, " ") != "a b" {
		t.Errorf("with another list: asked %q, %v", l.site.asked, err)
	}
	// A new name can turn out to be a song of the library.
	l = newLab(t, song("a", "One"))
	l.Library = library.New([]library.File{file("x.mp3", "Uno")})
	during(l, Ask{Do: Rename, Song: "a", Title: "Uno", Artists: []string{"Band"}})
	if asked, c := l.run(t, nil); asked != "" || c.Here != 1 {
		t.Errorf("after rename: asked %q, %+v", asked, c)
	}
}

func TestOneRecordingWithTwoIds(t *testing.T) {
	single, album := song("a", "One"), song("b", "Uno")
	single.ISRC, album.ISRC = "AAA", "AAA"
	album.Seconds = 205

	// Deleted under one id, it does not come back under another. The state is
	// one of an older version: ids alone, and the songs on the lists.
	dir := t.TempDir()
	old := `{"lists":[{"name":"","link":"https://example.com/list","title":"My List","kind":"playlist","songs":[
		{"id":"a","title":"One","artists":["Band"],"seconds":200,"isrc":"AAA","sure":true,"state":"gone"}]}],"fetched":{"a":true,"unlisted":true}}`
	if err := os.WriteFile(filepath.Join(dir, "sync.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	l := newLab(t, single, album, song("c", "Two"), song("unlisted", "Three"))
	st, err := Load(filepath.Join(dir, "sync.json"))
	if err != nil {
		t.Fatal(err)
	}
	l.State = st
	if asked, c := l.run(t, nil); asked != "c" || c.Gone != 3 {
		t.Fatalf("asked %q, %+v", asked, c)
	}
	l.do(t, Ask{Do: Bring, Song: "b"}, true)
	if asked, _ := l.run(t, nil); asked != "b" {
		t.Errorf("a person asked for it, but it asked for %q", asked)
	}

	// A code that a label gave to two songs says nothing.
	wrong := song("wrong", "Another")
	wrong.ISRC, wrong.Seconds = "AAA", 260
	l.site.songs = append(l.site.songs, wrong)
	if asked, _ := l.run(t, nil); asked != "wrong" {
		t.Errorf("another song with the same code: asked %q", asked)
	}

	// Both new: one download is for both, before and after it is filed.
	l = newLab(t, single, album)
	if asked, c := l.run(t, nil); asked != "a" || c.Got != 2 {
		t.Fatalf("asked %q, %+v", asked, c)
	}
	root := l.put(t, file("Band/Album/01 Other.flac", "Other"))
	if asked, c := l.run(t, nil); asked != "" || c.Here != 2 || !there(root, "Band/Singles/One.opus") {
		t.Errorf("asked %q, %+v", asked, c)
	}
	// Skipped by a person, the other id is skipped too.
	l = newLab(t, single, album)
	l.Dry = true
	l.run(t, nil)
	l.Dry = false
	l.do(t, Ask{Do: Skip, Song: "a"}, false)
	if asked, _ := l.run(t, nil); asked != "" {
		t.Errorf("asked %q", asked)
	}
}

func TestSureNamesOfARemovedUploadAreKept(t *testing.T) {
	l := newLab(t, doubtful("aaaaaaaaaaa", "Band One official"))
	l.Remote = surely{l.site}
	l.run(t, nil)
	if err := os.Remove(filepath.Join(l.Inbox, "Band One official.opus")); err != nil {
		t.Fatal(err)
	}
	l.run(t, nil)
	l.site.songs = append(l.site.songs, song("spotify", "One"))
	for range 2 {
		if asked, c := l.run(t, nil); asked != "" || c.Gone != 2 {
			t.Fatalf("asked %q, %+v", asked, c)
		}
	}
}

func TestStoppingIsNoFailure(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.site.fail["a"] = fetch.ErrNoMatch
	l.run(t, nil)
	l.do(t, Ask{Do: Pick, Song: "a"}, true)
	want := *l.first()
	l.site.fail["a"] = errors.New("yt-dlp: signal: killed")
	ctx, cancel := context.WithCancel(context.Background())
	l.Between = func(doing string) bool {
		if strings.HasPrefix(doing, "get ") {
			cancel()
		}
		return false
	}
	_, err := l.Run(ctx, []Source{{Link: "https://example.com/list"}})
	if x := l.first(); !errors.Is(err, context.Canceled) || x.State != "" || x.Tries != want.Tries || !x.Next.IsZero() || !x.Soon || x.Pick != want.Pick || x.Error != "" {
		t.Errorf("%v, %+v", err, x)
	}
}

func TestRenameLeavesOtherFilesAlone(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.put(t, file("Band/Album/01 Other.flac", "Other"))
	l.run(t, nil)
	if l.first().Filed.IsZero() {
		t.Fatal("not filed")
	}
	// Ours is deleted and Lidarr brings its own.
	root := l.put(t, file("Band/Album/02 One.flac", "One"))
	l.run(t, nil)
	if x := l.first(); x.Path != "Band/Album/02 One.flac" || !x.Filed.IsZero() {
		t.Fatalf("%+v", x)
	}
	l.refuse(t, Ask{Do: Rename, Song: "a", Title: "Uno", Artists: []string{"Band"}})
	if !there(root, "Band/Album/02 One.flac") {
		t.Error("a file from elsewhere was moved")
	}
}

// artist is a link to an artist.
type artist struct{ *site }

func (a artist) Read(ctx context.Context, link string) (string, string, []upload.Track, error) {
	_, _, songs, err := a.site.Read(ctx, link)
	return "Band", "artist", songs, err
}

func TestArtistsAreReadOnceAWeek(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.Library = library.New([]library.File{file("1", "One")})
	l.Remote = artist{l.site}
	for range 15 {
		l.run(t, nil)
		l.now = l.now.Add(24 * time.Hour)
	}
	if l.site.reads != 3 {
		t.Errorf("read %d times in two weeks", l.site.reads)
	}
	dir := t.TempDir()
	if err := l.Write(dir, ".."); err != nil || there(dir, "Band.m3u") {
		t.Errorf("an artist is no playlist: %v", err)
	}
}

func TestWriteReplacesOnlyItsOwnFiles(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	l.Library = library.New([]library.File{file("1", "One")})
	l.run(t, nil)
	dir := t.TempDir()
	path := filepath.Join(dir, "My List.m3u")
	ours := header + mark + "#EXTINF:200,Band - One\n../1\n"
	write := func(before, want string) {
		t.Helper()
		if before != "" {
			if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := l.Write(dir, ".."); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Errorf("before\n%s\nnow\n%s", before, b)
		}
	}
	l.Dry = true
	write("", "")
	l.Dry = false
	for _, foreign := range []string{"hand made\n", header + "../1\n", header, header + "#EXTINF:200,Band - Six\n../6\n",
		header + "#EXTINF:200,Band - One\n/elsewhere/1\n"} {
		l.State.Marked = false
		write(foreign, foreign)
	}
	// Files of the version before this one have no mark yet.
	old := header + "#EXTINF:200,Band - Two\n../old/2\n#EXTINF:200,Band - One\n../1\n"
	l.State.Marked = false
	write(old, ours)
	write(header+mark, ours)
	write(old, old) // a person took the mark out
	// The file of the pipeline this one replaces, on request.
	l.TakeOver = true
	write(header+"../1\n", ours)
}

// Playlists in the library itself need no folder that looks like an artist. The
// dot in front keeps a folder such as "#1 Band" from being read as a comment.
func TestWriteIntoTheLibraryItself(t *testing.T) {
	l := newLab(t, song("a", "One"))
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "#1.opus"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l.Library = library.New([]library.File{file("#1.opus", "One")})
	l.run(t, nil)
	l.Shelf = &shelf.Shelf{Root: root}
	if err := l.Write(root+"/", "."); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "My List.m3u")); !strings.HasSuffix(string(b), "\n./#1.opus\n") {
		t.Errorf("%s", b)
	}
}

func TestOneLockedPlaylistFile(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.Library = library.New([]library.File{file("1", "One")})
	l.run(t, nil)
	other := *l.State.Lists[0]
	other.Name = "Second"
	l.State.Lists, l.State.Marked = append(l.State.Lists, &other), false
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "My List.m3u"), 0o755); err != nil { // cannot be read as a file
		t.Fatal(err)
	}
	if err := l.Write(dir, ".."); err == nil || !there(dir, "Second.m3u") {
		t.Errorf("the second playlist was not written, error %v", err)
	}
	if l.State.Marked {
		t.Error("a file nobody read counts as looked at")
	}
}

func TestLongTitles(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.Library = library.New([]library.File{file("1", "One")})
	l.run(t, nil)
	songs, long := l.State.Lists[0].Songs, strings.Repeat("夏", 70)
	l.State.Lists = nil
	for range 3 {
		l.State.Lists = append(l.State.Lists, &List{Title: long, Kind: "playlist", Songs: songs})
	}
	dir := t.TempDir()
	if err := l.Write(dir, ".."); err != nil {
		t.Fatal(err)
	}
	found, _ := filepath.Glob(filepath.Join(dir, "*.m3u"))
	if len(found) != 3 {
		t.Errorf("%q", found)
	}
}

// A person can keep a file for good even while TakeOver stays on.
func TestTakeOverOnce(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.Library = library.New([]library.File{file("1", "One")})
	l.run(t, nil)
	l.TakeOver = true
	dir := t.TempDir()
	path := filepath.Join(dir, "My List.m3u")
	for i, step := range []struct {
		before string
		taken  bool
	}{{"of another program\n", true}, {"kept by a person\n", false}} {
		if err := os.WriteFile(path, []byte(step.before), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := l.Write(dir, ".."); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); (string(b) != step.before) != step.taken {
			t.Errorf("step %d: %s", i, b)
		}
	}
}

func TestAFailedSongThatLeftOnePlaylistIsTriedForTheOther(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.site.fail["a"] = errors.New("no")
	l.run(t, nil)
	first := l.State.Lists[0]
	x := *first.Songs[0]
	l.State.Lists = append(l.State.Lists, &List{Source: Source{Link: "https://example.com/other"}, Kind: "playlist", Songs: []*Song{&x}})
	first.Songs[0].Left, l.site.songs, l.site.asked = true, nil, nil
	l.now = l.now.Add(24 * time.Hour)
	for _, s := range l.State.Lists {
		s.Read = l.now
	}
	l.Fresh = time.Hour
	if _, err := l.Run(context.Background(), l.State.Active()); err != nil || len(l.site.asked) != 1 {
		t.Errorf("asked for %v: %v", l.site.asked, err)
	}
}

func TestClockSetBack(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.run(t, nil)
	l.now = l.now.Add(-48 * time.Hour)
	if l.run(t, nil); l.site.reads != 2 {
		t.Errorf("read %d times", l.site.reads)
	}
}

func TestOneClosedFolderDoesNotStopTheOthers(t *testing.T) {
	var songs []upload.Track
	for i, title := range strings.Fields("Morning River Candle Thunder Velvet Compass") {
		songs = append(songs, song(string(rune('a'+i)), title))
	}
	other := song("x", "Elsewhere")
	other.Artists = []string{"Other"}
	l := newLab(t, append(songs, other)...)
	root := l.put(t, file("Third/Third.flac", "Third"))
	if err := os.WriteFile(filepath.Join(root, "Band"), nil, 0o644); err != nil { // in the way of the artist's folder
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "a b x" || c.Here != 1 || c.Got != 2 || c.Waiting != 4 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	other.ID, other.Title = "y", "Another"
	l.site.songs = append(l.site.songs, other)
	if asked, _ := l.run(t, nil); asked != "y" || l.first().Error == "" {
		t.Errorf("then asked for %q, %q", asked, l.first().Error)
	}
	if err := os.Remove(filepath.Join(root, "Band")); err != nil {
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "c d e f" || c.Here != 8 {
		t.Errorf("at last asked for %q: %+v", asked, c)
	}
}

func TestDownloadsAreNotGoneWithTheInbox(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.run(t, nil)
	if err := os.Rename(l.Inbox, l.Inbox+" away"); err != nil {
		t.Fatal(err)
	}
	if _, c := l.run(t, nil); c.Got != 1 {
		t.Errorf("while the inbox is away: %+v", c)
	}
	if err := os.Rename(l.Inbox+" away", l.Inbox); err != nil {
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "" || c.Got != 1 {
		t.Errorf("once it is back: %q %+v", asked, c)
	}
	if err := os.Remove(filepath.Join(l.Inbox, "One.opus")); err != nil {
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 1 {
		t.Errorf("once a person removed it: %q %+v", asked, c)
	}
}

func TestPartOfAListTakesNothingOffIt(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	l.site.fail["b"] = errors.New("offline")
	l.run(t, nil)
	l.now = l.now.Add(7 * time.Hour)
	l.site.songs, l.site.down = []upload.Track{song("c", "Three")}, upload.ErrPart
	asked, c := l.run(t, nil)
	if x := l.State.Lists[0]; asked != "c b" || c.Unread != 1 || x.Error == "" || l.titles() != "Three One Two" {
		t.Errorf("asked for %q, %+v, %q, %q", asked, c, x.Error, l.titles())
	}
	l.site.down = nil
	if l.run(t, nil); !l.State.Lists[0].Songs[1].Left || l.State.Lists[0].Error != "" {
		t.Error("a whole list says what is no longer on it")
	}
}

func TestOneLinkInTwoSpellings(t *testing.T) {
	l := newLab(t)
	l.do(t, Ask{Do: Add, Link: "https://www.youtube.com/@Some.One"}, true)
	l.refuse(t, Ask{Do: Add, Link: "https://youtube.com/@some.one/videos"})
	l.do(t, Ask{Do: Add, Link: "https://soundcloud.com/some-one/Sets/mix"}, true)
	l.refuse(t, Ask{Do: Add, Link: "https://soundcloud.com/some-one/sets/mix"})
	l.do(t, Ask{Do: Drop, Link: "https://www.youtube.com/@Some.One/videos"}, false)
	l.do(t, Ask{Do: Add, Link: "https://www.youtube.com/@SOME.ONE"}, true)
	// These are two videos.
	l.do(t, Ask{Do: Add, Link: "https://youtu.be/abcdefghijk"}, true)
	l.do(t, Ask{Do: Add, Link: "https://youtu.be/abcdefghijK"}, true)
	if n := len(l.State.Active()); n != 4 || len(l.State.Lists) != 4 {
		t.Errorf("%d links", n)
	}
}

// later learns the artist only from the download, as with SoundCloud's lists.
type later struct{ *site }

func (s later) Get(ctx context.Context, x *Song) (upload.Track, fetch.Report, error) {
	x.Title = x.Upload
	t, r, err := s.site.Get(ctx, x)
	t.Artists = []string{"Band"}
	if x.Upload == "Elsewhere" {
		t.Artists = []string{"Other"}
	}
	return t, r, err
}

func TestUnknownArtistsDoNotPileUp(t *testing.T) {
	var songs []upload.Track
	for i, name := range strings.Fields("Elsewhere Morning River Candle Thunder Velvet Compass Harbour Lantern Meadow") {
		id := string(rune('a' + i))
		songs = append(songs, upload.Track{Link: "https://soundcloud.com/nobody/" + id, Upload: name, Track: spotify.Track{ID: id, Seconds: 200}})
	}
	l := newLab(t, songs...)
	l.Remote = later{l.site}
	root := l.put(t, file("Third/Third.flac", "Third"))
	if err := os.WriteFile(filepath.Join(root, "Band"), nil, 0o644); err != nil { // in the way of the artist's folder
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "a b c" || c.Here != 1 || c.Got != 2 || len(l.site.looked) != 7 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	for range 3 {
		if asked, _ := l.run(t, nil); asked != "" || len(l.site.looked) > 0 {
			t.Fatalf("then asked for %q and looked up %q", asked, l.site.looked)
		}
	}
	if x := l.State.Lists[0].Songs[9]; x.Error != closed || x.State != "" {
		t.Errorf("the page says %q %q", x.State, x.Error)
	}
	if err := os.Remove(filepath.Join(root, "Band")); err != nil {
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "d e f g h i j" || c.Here != 10 {
		t.Errorf("at last asked for %q: %+v", asked, c)
	}
}

func TestWaitingDownloadsAreFiledFirst(t *testing.T) {
	l := newLab(t, song("a", "Morning"), song("b", "River"))
	root := l.put(t, file("Third/Third.flac", "Third"))
	if err := os.WriteFile(filepath.Join(root, "Band"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l.run(t, nil)
	l.site.songs = append([]upload.Track{song("c", "Candle"), song("d", "Thunder")}, l.site.songs...) // the newest come first
	if asked, c := l.run(t, nil); asked != "" || c.Got != 2 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

func sounds(id string) upload.Track {
	return upload.Track{Track: spotify.Track{ID: id}, Link: "https://soundcloud.com/x/" + id, Upload: id}
}

func TestASetOfLockedSongsDoesNotStopOthers(t *testing.T) {
	l := newLab(t)
	for _, id := range strings.Fields("a b c d e f g h") {
		l.site.songs = append(l.site.songs, sounds(id))
		l.site.fail[id] = errors.New("ERROR: [soundcloud] 1: This video is DRM protected")
	}
	l.site.songs = append(l.site.songs, song("x", "One"))
	if asked, c := l.run(t, nil); asked != "a b c d e f g h x" || c.Got != 1 || c.Failed != 8 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

func TestOneSiteThatFailsDoesNotStopTheOthers(t *testing.T) {
	l := newLab(t)
	for _, id := range strings.Fields("a b c d e f g h") {
		l.site.songs = append(l.site.songs, sounds(id))
		l.site.fail[id] = errors.New("offline")
	}
	l.site.songs = append(l.site.songs, song("x", "One"))
	if asked, c := l.run(t, ErrBlocked); asked != "a b c d e x" || c.Got != 1 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

func TestLinkedArtistFoldersDoNotStopTheOthers(t *testing.T) {
	l := newLab(t)
	root := l.put(t, file("Third/Third.flac", "Third"))
	for _, id := range strings.Fields("a b c d e f") {
		x := song(id, "Song "+id)
		x.Artists = []string{"Band " + id}
		l.site.songs = append(l.site.songs, x)
		if err := os.Symlink(t.TempDir(), filepath.Join(root, "Band "+id)); err != nil {
			t.Fatal(err)
		}
	}
	other := song("x", "Elsewhere")
	other.Artists = []string{"Other"}
	l.site.songs = append(l.site.songs, other)
	if asked, c := l.run(t, nil); asked != "a b c d e f x" || c.Here != 1 || c.Got != 6 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	other.ID, other.Title = "y", "Another"
	l.site.songs = append(l.site.songs, other)
	if asked, c := l.run(t, nil); asked != "y" || c.Here != 2 {
		t.Errorf("then asked for %q: %+v", asked, c)
	}
}

func TestLockedArtistFoldersDoNotStopTheOthers(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nothing is locked for root")
	}
	l := newLab(t)
	root := l.put(t, file("Third/Third.flac", "Third"))
	for _, id := range strings.Fields("a b c d e f") {
		x := song(id, "Song "+id)
		x.Artists = []string{"Band " + id}
		l.site.songs = append(l.site.songs, x)
		if err := os.Mkdir(filepath.Join(root, "Band "+id), 0o555); err != nil {
			t.Fatal(err)
		}
	}
	other := song("x", "Elsewhere")
	other.Artists = []string{"Other"}
	l.site.songs = append(l.site.songs, other)
	if asked, c := l.run(t, nil); asked != "a b c d e f x" || c.Here != 1 || c.Got != 6 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	// With the whole library locked, nothing more is loaded.
	for i, id := range strings.Fields("g h i j k l") {
		x := song(id, "Song "+id)
		x.Artists = []string{"Group " + id}
		l.site.songs = append(l.site.songs[:7+i], x)
	}
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0o755)
	if asked, _ := l.run(t, ErrUnfiled); asked != "" {
		t.Errorf("asked for %q with a locked library", asked)
	}
}

func TestAnotherSiteThatRefusesDoesNotStopYouTube(t *testing.T) {
	l := newLab(t, sounds("a"), sounds("b"), song("x", "One"))
	l.site.fail["a"] = upload.ErrRefused
	if asked, c := l.run(t, ErrBlocked); asked != "a x" || c.Got != 1 || c.Waiting != 2 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	l = newLab(t)
	l.site.down = upload.ErrRefused
	if _, err := l.Run(context.Background(), []Source{{Link: "https://soundcloud.com/x/sets/y"}}); err != nil || strings.Contains(l.State.Lists[0].Error, "YouTube") {
		t.Errorf("%v, %q", err, l.State.Lists[0].Error)
	}
}

func TestSongsBlockedInThisCountryDoNotStopTheirSet(t *testing.T) {
	l := newLab(t)
	for _, id := range strings.Fields("a b c d e f") {
		l.site.songs = append(l.site.songs, sounds(id))
		l.site.fail[id] = errors.New("ERROR: [soundcloud] 1: This video is not available from your location due to geo restriction")
	}
	l.site.songs = append(l.site.songs, sounds("x"))
	if asked, _ := l.run(t, nil); asked != "a b c d e f x" {
		t.Errorf("asked for %q", asked)
	}
}

// named gives an upload its names once it is downloaded.
type named struct {
	*site
	artist map[string]string
}

func (n named) Get(ctx context.Context, x *Song) (upload.Track, fetch.Report, error) {
	x.Title = "Song " + x.ID
	t, r, err := n.site.Get(ctx, x)
	t.Artists, t.Sure = []string{n.artist[x.ID]}, true
	return t, r, err
}

func (n named) Look(ctx context.Context, link string) (upload.Track, error) {
	t, err := n.site.Look(ctx, link)
	t.Artists = []string{n.artist[link[strings.LastIndex(link, "/")+1:]]}
	return t, err
}

func TestLinkedArtistFoldersDoNotCloseASet(t *testing.T) {
	l := newLab(t)
	root := l.put(t, file("Third/Third.flac", "Third"))
	artist := map[string]string{"x": "Other"}
	for _, id := range strings.Fields("a b c d e f") {
		artist[id] = "Band " + id
		l.site.songs = append(l.site.songs, sounds(id))
		if err := os.Symlink(t.TempDir(), filepath.Join(root, artist[id])); err != nil {
			t.Fatal(err)
		}
	}
	l.Remote = named{l.site, artist}
	l.site.songs = append(l.site.songs, sounds("x"))
	if asked, c := l.run(t, nil); asked != "a b c d e f x" || c.Here != 1 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	// A set by one such artist is given up, also in the next run.
	l = newLab(t)
	root = l.put(t, file("Third/Third.flac", "Third"))
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "Band")); err != nil {
		t.Fatal(err)
	}
	for _, id := range strings.Fields("a b c d e f g h i j") {
		artist[id] = "Band"
		l.site.songs = append(l.site.songs, sounds(id))
	}
	l.Remote = named{l.site, artist}
	if asked, _ := l.run(t, nil); asked != "a b" {
		t.Errorf("of one artist asked for %q", asked)
	}
	if asked, _ := l.run(t, nil); asked != "" {
		t.Errorf("then asked for %q", asked)
	}
}

func TestLockedSongsDoNotUseUpTheLimit(t *testing.T) {
	l := newLab(t)
	for _, id := range strings.Fields("a b c d e f") {
		l.site.songs = append(l.site.songs, sounds(id))
		l.site.fail[id] = errors.New("ERROR: [soundcloud] 1: This video is DRM protected")
	}
	l.site.songs = append(l.site.songs, song("x", "One"), song("y", "Two"), song("z", "Three"))
	l.Limit = 2
	if asked, c := l.run(t, nil); asked != "a b c d e f x y" || c.Got != 2 || c.Waiting != 1 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

// Bandcamp may refuse for months, which must not hold up the songs of others.
func TestASiteThatRefusesHoldsUpNothing(t *testing.T) {
	var songs []upload.Track
	for _, id := range []string{"a", "b", "c", "d"} {
		songs = append(songs, song(id, "Song "+id))
	}
	songs[0].Link, songs[1].Link = "https://one.bandcamp.com/track/a", "https://two.bandcamp.com/track/b"
	l := newLab(t, songs...)
	l.Limit = 2
	l.site.fail["a"], l.site.fail["b"] = upload.ErrSite, upload.ErrSite
	if asked, c := l.run(t, nil); asked != "a b c d" || c.Got != 2 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
	if x := l.first(); x.State != Failed || x.Error != upload.ErrSite.Error() || x.Next.IsZero() {
		t.Errorf("%+v", x)
	}
	// Nor does YouTube, and a site is left alone after some refusals.
	l = newLab(t, song("y", "Yes"))
	l.Limit = 1
	l.site.fail["y"] = upload.ErrRefused
	for _, id := range strings.Fields("a b c d e f") {
		x := song(id, "Song "+id)
		x.Link = "https://artist-" + id + ".bandcamp.com/track/" + id
		l.site.songs = append(l.site.songs, x)
		l.site.fail[id] = upload.ErrSite
	}
	l.site.songs = append(l.site.songs, sounds("s"))
	if asked, c := l.run(t, upload.ErrRefused); asked != "y a b c d e s" || c.Got != 1 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

// The page of an artist can be broken while all others are fine.
func TestBrokenPagesDoNotHoldUpOtherArtists(t *testing.T) {
	l := newLab(t)
	for _, id := range strings.Fields("a b c d e f g") {
		x := song(id, "Song "+id)
		x.Link = "https://artist-" + id + ".bandcamp.com/track/" + id
		l.site.songs = append(l.site.songs, x)
		if id < "f" {
			l.site.fail[id] = errors.New("this page sends its visitors elsewhere")
		}
	}
	if asked, c := l.run(t, nil); asked != "a b c d e f g" || c.Got != 2 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

func TestAListThatIsRefusedSaysSo(t *testing.T) {
	l := newLab(t)
	l.site.down = fmt.Errorf("cannot read the link: %w", upload.ErrSite)
	l.run(t, nil)
	if got := l.State.Lists[0].Error; got != upload.ErrSite.Error() {
		t.Errorf("it says %q", got)
	}
}

// Version 0.1.8 kept no album ids, and an album is read only every 30 days.
func TestAListWithoutAlbumIDsIsReadAgain(t *testing.T) {
	for state, reads := range map[string]int{"": 1, Failed: 1, NoMatch: 1, Here: 0, Gone: 0} {
		x := song("a", "One")
		x.Album = "Rivers"
		l := newLab(t, x)
		l.run(t, nil)
		first := l.State.Lists[0]
		first.Kind, first.Songs[0].State, first.Songs[0].Next = "album", state, l.now.Add(24*time.Hour)
		l.site.reads, l.site.songs[0].AlbumID = 0, "id"
		l.now = l.now.Add(time.Hour)
		l.run(t, nil)
		first.Kind = "album"
		l.run(t, nil)
		if l.site.reads != reads {
			t.Errorf("%q: read %d times", state, l.site.reads)
		}
	}
}

// A read for the album ids that fails is tried again the next day, not at every sync,
// and a link that answers again does not wait for the rest of an album.
func TestAFailedReadForAlbumIDsRests(t *testing.T) {
	x := song("a", "One")
	x.Album = "Rivers"
	l := newLab(t, x)
	l.site.fail["a"] = fetch.ErrNoMatch
	l.run(t, nil)
	first := l.State.Lists[0]
	first.Kind = "album"
	l.site.reads, l.site.down = 0, errors.New("gone")
	for range 5 {
		l.now = l.now.Add(time.Hour)
		l.run(t, nil)
	}
	if l.site.reads != 1 {
		t.Errorf("read %d times, want once", l.site.reads)
	}
	// The same once its rest is over.
	l.now = l.now.Add(40 * 24 * time.Hour)
	for range 5 {
		first.Songs[0].Next = l.now.Add(24 * time.Hour)
		l.now = l.now.Add(time.Hour)
		l.run(t, nil)
	}
	if l.site.reads != 2 {
		t.Errorf("after its rest: read %d times, want twice", l.site.reads)
	}
	l.TryAgain()
	l.run(t, nil)
	if l.site.reads != 3 {
		t.Errorf("a person asked: read %d times, want 3", l.site.reads)
	}
	l.site.down, l.site.songs[0].AlbumID = nil, "id"
	l.now = l.now.Add(20 * time.Hour)
	l.run(t, nil)
	if id := first.Songs[0].AlbumID; l.site.reads != 4 || id != "id" || first.Error != "" {
		t.Errorf("the next day: read %d times, album %q, error %q", l.site.reads, id, first.Error)
	}
}

type halfDead struct {
	artist
	artists int
}

func (h *halfDead) Read(ctx context.Context, link string) (string, string, []upload.Track, error) {
	if strings.HasSuffix(link, "/dead") {
		return "", "", nil, errors.New("gone")
	}
	h.artists++
	return h.artist.Read(ctx, link)
}

// A dead playlist of 0.1.8 must not take the album id away from another list.
func TestADeadListTakesNoAlbumID(t *testing.T) {
	x := song("a", "One")
	x.Album = "Rivers"
	l := newLab(t, x)
	l.site.fail["a"] = fetch.ErrNoMatch
	dead, live := Source{Link: "https://example.com/dead"}, Source{Link: "https://example.com/artist"}
	l.State.Lists = []*List{
		{Source: dead, Kind: "playlist", Songs: []*Song{{Track: x, State: NoMatch, Next: l.now.Add(24 * time.Hour)}}},
		{Source: live, Kind: "artist", Read: l.now.Add(-time.Hour), Songs: []*Song{{Track: x, State: NoMatch, Next: l.now.Add(24 * time.Hour)}}},
	}
	l.site.songs[0].AlbumID = "id"
	remote := &halfDead{artist: artist{l.site}}
	l.Remote = remote
	for range 4 {
		if _, err := l.Run(context.Background(), []Source{dead, live}); err != nil {
			t.Fatal(err)
		}
		l.now = l.now.Add(12 * time.Hour)
	}
	if id := l.State.Lists[1].Songs[0].AlbumID; remote.artists != 1 || id != "id" {
		t.Errorf("read %d times, album %q", remote.artists, id)
	}
}

// A dead list comes first, but the album is known from the living one.
func TestADeadListLearnsTheAlbum(t *testing.T) {
	x := song("a", "One")
	x.Album, x.Number = "Rivers", 1
	l := newLab(t, x)
	l.site.fail["a"] = fetch.ErrNoMatch
	living := x
	living.AlbumID, l.site.songs[0].AlbumID = "id", "id"
	l.State.Lists = []*List{{Source: Source{Link: "https://example.com/dead"}, Songs: []*Song{{Track: x}}}, {Source: Source{Link: "https://example.com/list"}, Songs: []*Song{{Track: living}}}}
	l.Remote = &halfDead{artist: artist{l.site}}
	if _, err := l.Run(context.Background(), []Source{{Link: "https://example.com/dead"}, {Link: "https://example.com/list"}}); err != nil {
		t.Fatal(err)
	}
	if id := l.State.Lists[0].Songs[0].AlbumID; id != "id" {
		t.Errorf("album %q", id)
	}
}
