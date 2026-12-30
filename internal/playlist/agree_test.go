package playlist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/brainz"
	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/match"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

const (
	listA = "https://www.youtube.com/playlist?list=PLaaaaaaaaaaaa"
	listB = "https://www.youtube.com/playlist?list=PLbbbbbbbbbbbb"
)

// pair is a site with more than one list.
type pair struct {
	*site
	lists map[string][]upload.Track
}

func (p pair) Read(_ context.Context, link string) (string, string, []upload.Track, error) {
	return link, "playlist", p.lists[link], nil
}

func twoLists(t *testing.T, a, b []upload.Track) (l *lab, p pair, run func() string) {
	l = newLab(t)
	p = pair{l.site, map[string][]upload.Track{listA: a, listB: b}}
	l.Remote = p
	l.Join([]Source{{Link: listA}, {Link: listB}})
	return l, p, func() string {
		t.Helper()
		l.site.asked = nil
		if _, err := l.Run(context.Background(), l.State.Active()); err != nil {
			t.Fatal(err)
		}
		return strings.Join(l.site.asked, " ")
	}
}

// states says how the song is on each list.
func (l *lab) states(id string) string {
	var out []string
	for _, li := range l.State.Lists {
		for _, x := range li.Songs {
			if x.ID == id {
				out = append(out, x.State)
			}
		}
	}
	return strings.Join(out, " ")
}

func TestASongKnownFromAnotherListIsHereOnBoth(t *testing.T) {
	l, p, run := twoLists(t, []upload.Track{song("z", "Zed")}, []upload.Track{song("b", "Uno")})
	f := file("Band/Eins.mp3", "Eins")
	f.Recording = "rec"
	l.Library = library.New([]library.File{f})
	l.Recording = func(s match.Song) (brainz.Recording, error) {
		if s.Title != "Uno" {
			return brainz.Recording{}, nil
		}
		return brainz.Recording{ID: "rec"}, nil
	}
	run()
	p.lists[listA] = append(p.lists[listA], song("b", "Uno")) // the list that is read first
	if asked := run(); asked != "" || l.states("b") != "here here" {
		t.Errorf("asked for %q, it is %q", asked, l.states("b"))
	}
}

func TestASongThatChangedListsHasOneState(t *testing.T) {
	l, p, run := twoLists(t, []upload.Track{song("a", "One"), song("k", "Keep")}, nil)
	l.site.fail["a"] = errors.New("offline")
	run()
	p.lists[listA], p.lists[listB] = p.lists[listA][1:], p.lists[listA][:1]
	l.site.fail["a"] = fetch.ErrNoMatch
	l.now = l.now.Add(48 * time.Hour)
	if asked := run(); asked != "a" || l.states("a") != "nomatch nomatch" {
		t.Errorf("asked for %q, it is %q", asked, l.states("a"))
	}
	if x := l.State.Lists[0].Songs; !x[0].Left && !x[1].Left {
		t.Error("it is back on the first list")
	}
}

func TestBroughtBackForNoListAnyMore(t *testing.T) {
	l, _, run := twoLists(t, []upload.Track{song("a", "One")}, []upload.Track{song("a", "One")})
	run()
	for _, li := range l.State.Lists {
		li.Songs[0].State, li.Songs[0].Path = Gone, ""
	}
	l.do(t, Ask{Do: Drop, Link: listA}, false)
	l.do(t, Ask{Do: Bring, Song: "a"}, true)
	l.do(t, Ask{Do: Drop, Link: listB}, false)
	if asked := run(); asked != "" {
		t.Errorf("fetched %q for two dropped links", asked)
	}
}

// The list that is read first no longer has the song, the other one does.
func TestBroughtBackForTheListThatHasIt(t *testing.T) {
	start := func(gone string) (*lab, func() string) {
		one := song("a", "One")
		l, p, run := twoLists(t, []upload.Track{one, song("k", "Keep")}, []upload.Track{song("m", "More"), one})
		l.Library = library.New([]library.File{file("Keep.opus", "Keep")})
		run()
		p.lists[gone] = slices.DeleteFunc(p.lists[gone], func(x upload.Track) bool { return x.ID == "a" })
		for _, li := range l.State.Lists {
			for _, x := range li.Songs {
				if x.ID != "k" {
					x.State, x.Path = Gone, ""
				}
			}
		}
		l.now = l.now.Add(48 * time.Hour)
		if asked := run(); asked != "" || l.states("a") != "gone gone" {
			t.Fatalf("asked for %q, it is %q", asked, l.states("a"))
		}
		return l, run
	}
	for _, gone := range []string{listA, listB} {
		l, run := start(gone)
		l.do(t, Ask{Do: Bring, Song: "a"}, true)
		if asked := run(); asked != "a" || l.states("a") != "got got" {
			t.Errorf("asked for %q, it is %q", asked, l.states("a"))
		}
		if asked := run(); asked != "" {
			t.Errorf("asked for %q again", asked)
		}
	}
	// The same, but the wish comes after the first list was seen to.
	l, run := start(listA)
	l.do(t, Ask{Do: Bring, Song: "m"}, true)
	l.Between = func(string) bool {
		if l.Between = nil; true {
			l.do(t, Ask{Do: Bring, Song: "a"}, true)
		}
		return false
	}
	if asked := run() + " " + run(); !strings.Contains(asked, "a") || l.states("a") != "got got" {
		t.Errorf("asked for %q, it is %q", asked, l.states("a"))
	}
}

func TestAWishEndsWithTheLastListThatHasTheSong(t *testing.T) {
	for _, lists := range [][2]string{{listA, listB}, {listB, listA}} {
		has, left := lists[0], lists[1]
		l, p, run := twoLists(t, []upload.Track{song("a", "One")}, []upload.Track{song("a", "One")})
		run()
		for _, li := range l.State.Lists {
			li.Songs[0].State, li.Songs[0].Path = Gone, ""
		}
		p.lists[left] = []upload.Track{song("k", "Keep")}
		l.now = l.now.Add(48 * time.Hour)
		run()
		l.site.fail["a"] = fetch.ErrNoMatch
		l.do(t, Ask{Do: Bring, Song: "a"}, true)
		if asked := run(); asked != "a" {
			t.Fatalf("asked for %q", asked)
		}
		l.do(t, Ask{Do: Drop, Link: has}, false)
		delete(l.site.fail, "a")
		l.now = l.now.Add(30 * 24 * time.Hour)
		if asked := run(); asked != "" {
			t.Errorf("asked for %q, though no list has it", asked)
		}
	}
}

func TestARefusingSiteLeavesTheLimitToOthers(t *testing.T) {
	l := newLab(t, sounds("a"), sounds("b"), song("x", "One"))
	l.Limit, l.site.fail["a"], l.site.fail["b"] = 1, upload.ErrRefused, upload.ErrRefused
	if asked, c := l.run(t, ErrBlocked); asked != "a x" || c.Got != 1 {
		t.Errorf("asked for %q: %+v", asked, c)
	}
}

func TestAReadListForgetsItsError(t *testing.T) {
	x := song("a", "One")
	x.AlbumID = "album"
	l := newLab(t, x)
	l.run(t, nil)
	l.State.Lists[0].Kind, l.State.Lists[0].Error = "album", "offline"
	l.now = l.now.Add(time.Hour)
	if l.run(t, nil); l.State.Lists[0].Error != "" || l.site.reads != 2 {
		t.Errorf("it still says %q after %d reads", l.State.Lists[0].Error, l.site.reads)
	}
}

// One recording can have two ids and be spelled in two alphabets.
func TestARemovedRecordingStaysAwayUnderAnotherId(t *testing.T) {
	l := newLab(t, song("a", "Reka"))
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	l.run(t, nil)
	x := l.State.Lists[0].Songs[0]
	x.State, x.Path = Here, "gone.opus"
	if l.run(t, nil); x.State != Gone {
		t.Fatalf("%+v", x)
	}
	l.site.songs = append(l.site.songs, song("b", "Река"))
	if asked, _ := l.run(t, nil); asked != "" || l.states("b") != Gone {
		t.Errorf("asked for %q, it is %q", asked, l.states("b"))
	}
	l.do(t, Ask{Do: Bring, Song: "b"}, true)
	if asked, _ := l.run(t, nil); asked != "b" {
		t.Errorf("wanted back, but asked for %q", asked)
	}
}

// Two ids of one recording share a download, until its file is gone.
func TestASharedDownloadIsSettledForBoth(t *testing.T) {
	a, b := song("a", "Reka"), song("b", "Река")
	for _, order := range [][]upload.Track{{a, b}, {b, a}} {
		for _, filed := range []bool{false, true} {
			l := newLab(t, a)
			l.brainz(brainz.Recording{ID: "rec"}, nil)
			l.run(t, nil)
			l.site.songs = order
			if asked, _ := l.run(t, nil); asked != "" || l.states("b") != Got {
				t.Fatalf("asked for %q, it is %q", asked, l.states("b"))
			}
			if err := os.Remove(filepath.Join(l.Inbox, "Reka.opus")); err != nil {
				t.Fatal(err)
			}
			want := Gone
			if filed { // by hand, and without tags that say which recording it is
				want = Here
				l.Library = library.New([]library.File{file("Band/Reka.opus", "Reka")})
			}
			for range 2 {
				if asked, _ := l.run(t, nil); asked != "" || l.states("a") != want || l.states("b") != want {
					t.Errorf("%s first, filed %v: asked for %q, they are %q and %q", order[0].ID, filed, asked, l.states("a"), l.states("b"))
				}
			}
		}
	}
}

func TestTwoWantedIdsShareADownload(t *testing.T) {
	l := newLab(t, song("a", "Reka"), song("b", "Река"))
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	l.run(t, nil)
	if err := os.Remove(filepath.Join(l.Inbox, "Reka.opus")); err != nil {
		t.Fatal(err)
	}
	l.run(t, nil)
	l.do(t, Ask{Do: Bring, Song: "a"}, true)
	l.do(t, Ask{Do: Bring, Song: "b"}, true)
	if asked, _ := l.run(t, nil); asked != "a" || l.states("a")+l.states("b") != Got+Got || l.State.Waits() {
		t.Fatalf("asked for %q, they are %q and %q", asked, l.states("a"), l.states("b"))
	}
	if err := os.Remove(filepath.Join(l.Inbox, "Reka.opus")); err != nil {
		t.Fatal(err)
	}
	if asked, _ := l.run(t, nil); asked != "" || l.states("a")+l.states("b") != Gone+Gone {
		t.Errorf("asked for %q, they are %q and %q", asked, l.states("a"), l.states("b"))
	}
}

// Some instrumentals carry the code of the song.
func TestAnotherVersionWithTheSameCode(t *testing.T) {
	long := song("c", "Reki")
	long.Seconds = 300
	l := newLab(t, song("a", "Rivers"), song("b", "Rivers - Instrumental"), long)
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	if asked, _ := l.run(t, nil); asked != "a b c" {
		t.Errorf("asked for %q", asked)
	}
}

// The old entry still says that the file is there.
func TestARemovedRecordingStaysAwayBeforeAnyoneLooked(t *testing.T) {
	here := func(l *lab) {
		f := file("Band/Reka.mp3", "Reka")
		f.Recording = "rec"
		l.Library = library.New([]library.File{f})
		l.brainz(brainz.Recording{ID: "rec"}, nil)
	}
	known := func(x *Song) { x.Known = &Known{Recording: brainz.Recording{ID: "rec"}} }
	// Its link was dropped.
	l, p, run := twoLists(t, []upload.Track{song("a", "Reka")}, nil)
	here(l)
	run()
	known(l.first())
	l.do(t, Ask{Do: Drop, Link: listA}, false)
	l.Library = library.New(nil)
	p.lists[listB] = []upload.Track{song("b", "Река")}
	l.now = l.now.Add(48 * time.Hour)
	if asked := run(); asked != "" || l.states("b") != Gone {
		t.Errorf("dropped link: asked for %q, it is %q", asked, l.states("b"))
	}
	// The playlist has the new id in place of the old one.
	m := newLab(t, song("a", "Reka"))
	here(m)
	m.run(t, nil)
	known(m.first())
	m.Library = library.New(nil)
	m.site.songs = []upload.Track{song("b", "Река")}
	if asked, _ := m.run(t, nil); asked != "" || m.states("b") != Gone {
		t.Errorf("another id: asked for %q, it is %q", asked, m.states("b"))
	}
}

// A list that is added again meets a copy of the song that knows less.
func TestTheRecordingIsNotForgotten(t *testing.T) {
	l, p, run := twoLists(t, nil, []upload.Track{song("a", "Reka")})
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	run()
	if err := os.Remove(filepath.Join(l.Inbox, "Reka.opus")); err != nil {
		t.Fatal(err)
	}
	run()
	l.do(t, Ask{Do: Drop, Link: listB}, false)
	p.lists[listA] = []upload.Track{song("a", "Reka")}
	l.now = l.now.Add(48 * time.Hour)
	run()
	l.do(t, Ask{Do: Add, Link: listB}, true)
	run()
	p.lists[listA] = append(p.lists[listA], song("b", "Река"))
	l.now = l.now.Add(48 * time.Hour)
	if asked := run(); asked != "" || l.states("b") != Gone {
		t.Errorf("asked for %q, it is %q", asked, l.states("b"))
	}
}

func TestASharedDownloadIsSettledWithoutMusicBrainz(t *testing.T) {
	for _, filed := range []bool{false, true} {
		l := newLab(t, song("a", "Reka"), song("b", "Река"))
		l.brainz(brainz.Recording{ID: "rec"}, nil)
		l.run(t, nil)
		if err := os.Remove(filepath.Join(l.Inbox, "Reka.opus")); err != nil {
			t.Fatal(err)
		}
		want := Gone
		if filed {
			want = Here
			l.Library = library.New([]library.File{file("Band/Reka.opus", "Reka")})
		}
		l.brainz(brainz.Recording{}, brainz.ErrAway)
		if asked, _ := l.run(t, nil); asked != "" || l.states("a")+l.states("b") != want+want {
			t.Errorf("filed %v: asked for %q, they are %q and %q", filed, asked, l.states("a"), l.states("b"))
		}
	}
}

// The link is dropped before or after the person picks an upload.
func TestAPickIsNotKeptByADroppedLink(t *testing.T) {
	for _, before := range []bool{true, false} {
		l, _, run := twoLists(t, []upload.Track{song("a", "One")}, []upload.Track{song("a", "One")})
		l.site.fail["a"] = fetch.ErrNoMatch
		run()
		delete(l.site.fail, "a")
		if before {
			l.do(t, Ask{Do: Drop, Link: listB}, false)
		}
		l.do(t, Ask{Do: Pick, Song: "a", Link: "https://youtu.be/aaaaaaaaaaa"}, true)
		if !before {
			l.do(t, Ask{Do: Drop, Link: listB}, false)
		}
		if asked := run(); asked != "a" {
			t.Fatalf("asked for %q", asked)
		}
		if err := os.Remove(filepath.Join(l.Inbox, "One.opus")); err != nil {
			t.Fatal(err)
		}
		run()
		l.do(t, Ask{Do: Add, Link: listB}, true)
		if asked := run(); asked != "" || l.states("a") != "gone gone" {
			t.Errorf("dropped before %v: asked for %q, it is %q", before, asked, l.states("a"))
		}
	}
}

func TestAMovedFileIsFoundForBothIds(t *testing.T) {
	l := newLab(t, song("a", "Swan Lake"), song("b", "Swan Lake"))
	at := func(path string) {
		f := file(path, "Schwanensee")
		f.Recording = "rec"
		l.Library = library.New([]library.File{f})
	}
	at("Band/one.mp3")
	l.brainz(brainz.Recording{ID: "rec"}, nil)
	l.run(t, nil)
	at("Band/two.mp3")
	if asked, _ := l.run(t, nil); asked != "" || l.states("a")+l.states("b") != Here+Here {
		t.Errorf("asked for %q, they are %q and %q", asked, l.states("a"), l.states("b"))
	}
}

// A download can be called just like a file at the top of the library.
func TestAFileInTheLibraryIsNotTheDownload(t *testing.T) {
	l := newLab(t)
	l.Library = library.New([]library.File{file("One.opus", "One")})
	x := &Song{Track: song("a", "One"), State: Got, Path: "One.opus", Filed: l.now}
	if l.here(x, "One.opus"); !x.Filed.IsZero() {
		t.Error("a file that was there before counts as filed")
	}
	x.Filed = l.now
	if l.here(x, "One.opus"); x.Filed.IsZero() {
		t.Error("the same file was forgotten")
	}
}
