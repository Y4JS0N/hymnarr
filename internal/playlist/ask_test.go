package playlist

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/shelf"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

func (l *lab) do(t *testing.T, a Ask, again bool) {
	t.Helper()
	got, err := l.Do(context.Background(), a)
	if err != nil || got != again {
		t.Fatalf("%+v: again %v, %v", a, got, err)
	}
}

func (l *lab) refuse(t *testing.T, a Ask) {
	t.Helper()
	if _, err := l.Do(context.Background(), a); err == nil {
		t.Errorf("%+v was accepted", a)
	}
}

func (l *lab) first() *Song { return l.State.Lists[0].Songs[0] }

func TestOffers(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.site.fail["a"] = fetch.ErrNoMatch
	l.run(t, nil)
	l.do(t, Ask{Do: Refuse, Song: "a"}, true)
	if asked, _ := l.run(t, nil); asked != "a" || strings.Join(l.first().Not, " ") != "nearnearnea" {
		t.Fatalf("after refusing: asked %q, %+v", asked, l.first())
	}
	l.do(t, Ask{Do: Pick, Song: "a"}, true)
	delete(l.site.fail, "a")
	if l.first().Pick != "nearnearnea" {
		t.Fatalf("picked %q", l.first().Pick)
	}
	if asked, c := l.run(t, nil); asked != "a" || c.Got != 1 || l.first().Pick != "" {
		t.Errorf("after picking: asked %q, %+v", asked, c)
	}
	l.refuse(t, Ask{Do: Pick, Song: "a", Link: "https://youtu.be/abcdefghijk"})
}

func TestPickOwnLink(t *testing.T) {
	l := newLab(t, song("a", "One"))
	l.site.fail["a"] = fetch.ErrNoMatch
	l.run(t, nil)
	l.refuse(t, Ask{Do: Pick, Song: "a", Link: "https://example.com/x"})
	l.refuse(t, Ask{Do: Pick, Song: "a", Link: "https://www.youtube.com/playlist?list=PL0123456789abc"})
	l.do(t, Ask{Do: Pick, Song: "a", Link: "https://youtu.be/abcdefghijk?si=x"}, true)
	if l.first().Pick != "abcdefghijk" {
		t.Errorf("picked %q", l.first().Pick)
	}
}

func TestSkipAndBring(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"))
	l.State.Fetched["a"] = true
	l.Dry = true
	if _, c := l.run(t, nil); c.Gone != 1 {
		t.Fatalf("%+v", c)
	}
	l.do(t, Ask{Do: Skip, Song: "b"}, false)
	l.do(t, Ask{Do: Bring, Song: "a"}, true)
	l.Dry = false
	if asked, c := l.run(t, nil); asked != "a" || c.Got != 1 || c.Gone != 1 {
		t.Fatalf("asked %q, %+v", asked, c)
	}
	// Removed a second time it stays away.
	if err := os.Remove(filepath.Join(l.Inbox, "One.opus")); err != nil {
		t.Fatal(err)
	}
	if asked, c := l.run(t, nil); asked != "" || c.Gone != 2 {
		t.Errorf("asked %q, %+v", asked, c)
	}
}

func TestLists(t *testing.T) {
	const link = "https://open.spotify.com/playlist/0123456789abcdefABCDEF"
	l := newLab(t, song("a", "One"))
	l.do(t, Ask{Do: Add, Link: link + "?si=share", Name: " Mine "}, true)
	l.refuse(t, Ask{Do: Add, Link: link})
	l.refuse(t, Ask{Do: Add, Link: "https://example.com"})
	if a := l.State.Active(); len(a) != 1 || a[0] != (Source{"Mine", link}) {
		t.Fatalf("%+v", a)
	}
	l.do(t, Ask{Do: Drop, Link: link}, false)
	if len(l.State.Active()) != 0 || len(l.State.Lists) != 1 {
		t.Error("a dropped list must stay known, but not be read")
	}
	l.do(t, Ask{Do: Add, Link: link}, true)
	if a := l.State.Active(); len(a) != 1 || a[0].Name != "Mine" {
		t.Errorf("%+v", a)
	}
}

func TestRename(t *testing.T) {
	doubtful := upload.Track{Link: "https://www.youtube.com/watch?v=abcdefghijk", Track: spotify.Track{ID: "abcdefghijk", Title: "Mix", Artists: []string{"Uploader"}, AlbumArtist: "Uploader", Seconds: 200}}
	l := newLab(t, doubtful)
	root := t.TempDir()
	l.Shelf = &shelf.Shelf{Root: root, Inbox: l.Inbox}
	l.run(t, nil)
	if p := l.first().Path; p != "Uploader/Singles/Mix.opus" {
		t.Fatalf("filed as %q", p)
	}
	l.refuse(t, Ask{Do: Rename, Song: "abcdefghijk", Title: "Mix", Artists: []string{" "}})
	l.do(t, Ask{Do: Rename, Song: "abcdefghijk", Title: "Stay (DJ Remix)", Artists: []string{"Rihanna", "DJ"}}, false)
	x := l.first()
	if x.Path != "Rihanna/Singles/Stay (DJ Remix).opus" || !x.Sure || !l.Library.Has(x.Path) || l.Library.Has("Uploader/Singles/Mix.opus") {
		t.Errorf("now %+v", x)
	}
	if _, err := os.Stat(filepath.Join(root, "Uploader")); err == nil {
		t.Error("the empty folder is still there")
	}
	if asked, c := l.run(t, nil); asked != "" || c.Here != 1 {
		t.Errorf("asked %q, %+v", asked, c)
	}
	// Songs that were in the library before are none of its business.
	l.Library = library.New([]library.File{file("x.mp3", "One")})
	l.site.songs = []upload.Track{song("b", "One")}
	l.run(t, nil)
	l.refuse(t, Ask{Do: Rename, Song: "b", Title: "Other", Artists: []string{"Band"}})
}

func TestRunEndsEarly(t *testing.T) {
	l := newLab(t, song("a", "One"), song("b", "Two"), song("c", "Three"))
	n := 0
	l.Between = func(doing string) bool { n++; return doing == "get Band - Two" }
	if asked, _ := l.run(t, ErrStopped); asked != "a" {
		t.Errorf("asked %q", asked)
	}
	l.Between = nil
	l.Hold = upload.ErrRefused
	if asked, _ := l.run(t, upload.ErrRefused); asked != "" {
		t.Errorf("on hold it asked %q", asked)
	}
	l.Hold = nil
	l.State.Lists[0].Songs[2].Pick = "abcdefghijk"
	l.State.Lists[0].Songs[2].Offer = &ytmusic.Result{ID: "x"}
	if asked, _ := l.run(t, nil); asked != "c b" {
		t.Errorf("what a person asked for comes first, not %q", asked)
	}
}

func TestBringFromADroppedLink(t *testing.T) {
	const link = "https://open.spotify.com/playlist/0123456789abcdefABCDEF"
	l := newLab(t, song("a", "One"), song("b", "Two"), song("c", "Three"))
	l.State.Fetched["a"], l.State.Fetched["b"] = true, true
	l.do(t, Ask{Do: Add, Link: link}, true)
	l.Dry = true
	run := func() string {
		t.Helper()
		l.site.asked = nil
		if _, err := l.Run(context.Background(), l.State.Active()); err != nil {
			t.Fatal(err)
		}
		return strings.Join(l.site.asked, " ")
	}
	run()
	l.Dry = false
	l.do(t, Ask{Do: Drop, Link: link}, false)
	if asked := run(); asked != "" || l.State.Waits() {
		t.Fatalf("a dropped link asked for %q", asked)
	}
	// Dropping the link again takes back what was asked for.
	l.do(t, Ask{Do: Bring, Song: "a"}, true)
	l.do(t, Ask{Do: Drop, Link: link}, false)
	if asked := run(); asked != "" || l.first().State != Gone {
		t.Fatalf("asked for %q, %+v", asked, l.first())
	}
	l.do(t, Ask{Do: Bring, Song: "a"}, true)
	if !l.State.Waits() {
		t.Error("nothing waits")
	}
	if asked := run(); asked != "a" || l.first().State != Got {
		t.Fatalf("asked for %q, %+v", asked, l.first())
	}
	if asked := run(); asked != "" || l.State.Waits() {
		t.Errorf("asked for %q again", asked)
	}
}
