package work

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/route"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

func TestSettingsVanish(t *testing.T) {
	defer route.Use("")
	folder, state := t.TempDir(), t.TempDir()
	start := func() *server {
		return &server{desk: folder, options: options{state: state}, Syncer: &playlist.Syncer{State: &playlist.State{}}, start: desk.Settings{Limit: 7, Hours: 24}}
	}
	v := start()
	if v.settings(); v.bad != nil || v.Limit != 7 {
		t.Fatalf("before the plugin saved any: %v, limit %d", v.bad, v.Limit)
	}
	save := func(s desk.Settings) {
		t.Helper()
		if err := desk.SaveSettings(folder, s); err != nil {
			t.Fatal(err)
		}
	}
	const proxy = "http://me:secret@proxy.example:1"
	save(desk.Settings{Proxy: proxy, Hours: 9999999})
	if v.settings(); v.bad != nil || !strings.Contains(strings.Join(route.Env(true), " "), proxy) || v.every != 365*24*time.Hour {
		t.Fatalf("%v, every %v", v.bad, v.every)
	}
	if err := os.Remove(filepath.Join(folder, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if changed := v.settings(); !changed || v.bad != errNoSettings || !strings.Contains(strings.Join(route.Env(true), " "), proxy) {
		t.Fatalf("running: %v", v.bad)
	}
	v = start()
	if v.run(context.Background()); v.bad != errNoSettings || v.status.Error == "" || v.Library != nil {
		t.Fatalf("started again: %v", v.bad)
	}
	notes, _ := filepath.Glob(filepath.Join(state, "*"))
	for _, f := range notes {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "secret") || strings.Contains(string(b), "proxy.example") {
			t.Errorf("%s holds the proxy", f)
		}
	}
	save(desk.Settings{Proxy: proxy, Hours: 24})
	if v.settings(); v.bad != nil {
		t.Fatalf("saved again: %v", v.bad)
	}
}

func TestOptions(t *testing.T) {
	var o options
	if err := o.flags("sync").Parse([]string{"-removed", "/a", "-removed", "/b", "-new-library"}); err != nil || len(o.removed) != 2 || !o.fresh {
		t.Fatalf("%v %+v", err, o)
	}
	// Going on without an archive would fetch its songs again.
	gone := filepath.Join(t.TempDir(), "archive.txt")
	o = options{state: t.TempDir(), archives: files{gone}}
	if _, _, err := o.syncer(); err == nil || !strings.Contains(err.Error(), gone) {
		t.Fatalf("a missing archive: %v", err)
	}
}

func TestScanWithoutTheDisk(t *testing.T) {
	o := options{state: t.TempDir(), music: t.TempDir()}
	s := &playlist.Syncer{}
	if err := o.scan(context.Background(), s, nil); err == nil || !strings.Contains(err.Error(), "-new-library") || s.Library != nil {
		t.Fatalf("an empty folder: %v", err)
	}
	o.fresh, o.removed = true, files{filepath.Join(o.state, "never there")}
	if err := o.scan(context.Background(), s, nil); err != nil || s.Library == nil || s.Removed == nil {
		t.Fatalf("a new library: %v", err)
	}
	if _, err := os.Stat(filepath.Join(o.state, "removed.json")); err != nil {
		t.Error(err)
	}
}

func TestReadSpotify(t *testing.T) {
	t.Setenv("SPOTIFY_CLIENT_ID", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // so nothing goes out
	const link = "https://open.spotify.com/track/003vvx7Niy0yvhvHt4a68B"
	// The complaint about the key can only come from the reader for Spotify.
	if err := Command(ctx, []string{"read", link}); err == nil || !strings.Contains(err.Error(), "Spotify client ID") {
		t.Fatal(err)
	}
}

func TestWritable(t *testing.T) {
	dir := t.TempDir()
	if err := writable(dir); err != nil {
		t.Error(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if err := writable(dir, filepath.Join(dir, "none")); err == nil || !strings.Contains(err.Error(), "none") {
		t.Errorf("a missing folder gave %v", err)
	}
}

func TestAlone(t *testing.T) {
	dir := t.TempDir()
	f, err := alone(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alone(dir); err == nil {
		t.Error("two helpers share a folder")
	}
	f.Close()
	if f, err = alone(dir); err != nil {
		t.Error(err)
	}
	f.Close()
}

func TestRested(t *testing.T) {
	defer route.Use("")
	for _, c := range []struct {
		what string
		last string
		list playlist.List
		want bool
	}{
		{"never ran", "", playlist.List{Read: time.Now()}, false},
		{"ran a moment ago", `{"last":"` + time.Now().Format(time.RFC3339) + `","next":"2100-01-01T00:00:00Z"}`, playlist.List{Read: time.Now()}, true},
		{"was due", `{"last":"2020-01-01T00:00:00Z","next":"2020-01-02T00:00:00Z"}`, playlist.List{Read: time.Now()}, false},
		{"was cut short", `{"last":"2020-01-01T00:00:00Z","next":"0001-01-01T00:00:00Z"}`, playlist.List{Read: time.Now()}, false},
		{"ran before the clock went back", `{"last":"2090-01-01T00:00:00Z","next":"2100-01-01T00:00:00Z"}`, playlist.List{Read: time.Now()}, false},
		{"has a new link", `{"last":"` + time.Now().Format(time.RFC3339) + `","next":"2100-01-01T00:00:00Z"}`, playlist.List{}, false},
	} {
		state := t.TempDir()
		v := &server{desk: t.TempDir(), every: time.Hour, options: options{state: state, music: t.TempDir(), fresh: true, dry: true},
			Syncer: &playlist.Syncer{State: &playlist.State{Lists: []*playlist.List{&c.list}}}, start: desk.Settings{Hours: 24}}
		if c.last != "" {
			if err := os.WriteFile(v.lastFile(), []byte(c.last), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := desk.SaveSettings(v.desk, v.start); err != nil {
			t.Fatal(err)
		}
		if got := v.rested(context.Background()); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
		if c.want && (v.Library == nil || v.status.Running || time.Until(v.status.Next) > 25*time.Hour) {
			t.Errorf("%s: %+v", c.what, v.status)
		}
	}
}

// still is a site where nothing new appears.
type still struct {
	playlist.Remote
	runs *int
}

func (s still) Read(context.Context, string) (string, string, []upload.Track, error) {
	*s.runs++
	return "Gym", "playlist", []upload.Track{{Sure: true, Track: spotify.Track{ID: "a", Title: "One", Artists: []string{"Band"}}}}, nil
}

func started(t *testing.T) (v *server, runs *int) {
	t.Helper()
	runs = new(int)
	lib := library.New([]library.File{{Path: "1", Title: "One", Artists: []string{"Band"}}})
	v = &server{desk: t.TempDir(), scanned: time.Now(), options: options{state: t.TempDir()},
		Syncer: &playlist.Syncer{State: &playlist.State{Fetched: map[string]bool{}}, Library: lib, Remote: still{runs: runs}, Now: time.Now, Say: t.Logf,
			Save: func() error { return nil }}, start: desk.Settings{Hours: 24}}
	v.Join([]playlist.Source{{Link: "https://example.com/list"}})
	return v, runs
}

type dead struct{ still }

func (d dead) Read(context.Context, string) (string, string, []upload.Track, error) {
	*d.runs++
	return "", "", nil, errors.New("cannot reach Spotify")
}

// A link that failed waits a day, but not when a person did something about it.
func TestAPersonHasAFailedLinkReadAgain(t *testing.T) {
	defer route.Use("")
	v, runs := started(t)
	v.status.Answers = map[string]string{}
	v.Remote = dead{still{runs: runs}}
	l := v.State.Lists[0]
	l.Kind, l.Read = "artist", time.Now().Add(-8*24*time.Hour)
	run := func(what string, want int) {
		t.Helper()
		if v.run(context.Background()); *runs != want {
			t.Errorf("%s: read %d times, want %d", what, *runs, want)
		}
	}
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	run("first", 1)
	run("soon after", 1)
	if err := desk.Leave(v.desk, "aaaaaaaa", playlist.Ask{Do: desk.Sync}); err != nil {
		t.Fatal(err)
	}
	if v.notes(context.Background()); !v.force {
		t.Fatal("the sync was not asked for")
	}
	v.force = false // as in the run that goes on after a note ended the forced one
	run("asked for", 2)
	run("soon after that", 2)
	other := v.start
	other.Proxy = "http://127.0.0.1:1"
	if err := desk.SaveSettings(v.desk, other); err != nil {
		t.Fatal(err)
	}
	run("another proxy", 3)
	run("the same proxy", 3)
	for _, p := range []string{"nonsense", other.Proxy} {
		other.Proxy = p
		if err := desk.SaveSettings(v.desk, other); err != nil {
			t.Fatal(err)
		}
		v.settings()
	}
	run("put right again", 4)
}

func TestLinksWaitForTheSettings(t *testing.T) {
	defer route.Use("")
	v, runs := started(t)
	if v.run(context.Background()); v.bad != errNotYet || *runs != 0 {
		t.Fatalf("before the plugin was there: %v, read %d times", v.bad, *runs)
	}
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	if v.run(context.Background()); v.bad != nil || *runs != 1 || v.status.Error != "" {
		t.Fatalf("after: %v, %q, read %d times", v.bad, v.status.Error, *runs)
	}
}

func TestPlaylistsThatCannotBeWritten(t *testing.T) {
	defer route.Use("")
	v, runs := started(t)
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	above := filepath.Join(t.TempDir(), "gone")
	v.out = filepath.Join(above, "lists")
	v.run(context.Background())
	if v.missed.IsZero() || !strings.HasPrefix(v.status.Error, noList) || time.Until(v.status.Next) < 23*time.Hour {
		t.Fatalf("%q, next in %v", v.status.Error, time.Until(v.status.Next))
	}
	if err := os.Mkdir(above, 0o755); err != nil {
		t.Fatal(err)
	}
	if v.list(); !v.missed.IsZero() || v.status.Error != "" || *runs != 1 {
		t.Errorf("%q after %d runs", v.status.Error, *runs)
	}
	if _, err := os.Stat(filepath.Join(v.out, "Gym.m3u")); err != nil {
		t.Error(err)
	}
}

func TestBrokenRunsComeLessOften(t *testing.T) {
	defer route.Use("")
	v, _ := started(t)
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	v.Save = func() error { return errors.New("disk full") }
	for _, want := range []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 80 * time.Minute, 160 * time.Minute, tryNext, tryNext} {
		v.run(context.Background())
		if got := time.Until(v.status.Next).Round(time.Minute); got != want {
			t.Errorf("next in %v, want %v", got, want)
		}
	}
	v.Save = func() error { return nil }
	if v.run(context.Background()); v.broken != 0 || time.Until(v.status.Next) < 23*time.Hour {
		t.Errorf("%d broken, next in %v", v.broken, time.Until(v.status.Next))
	}
}

func TestNotesAreAnswered(t *testing.T) {
	v, _ := started(t)
	v.status.Answers = map[string]string{}
	if err := desk.Leave(v.desk, "aaaaaaaa", playlist.Ask{Do: desk.Sync}); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(v.desk, "notes")
	if err := os.Chmod(at, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(at, 0o755)
	if os.Getuid() == 0 {
		t.Skip("root may remove everything")
	}
	if !v.notes(context.Background()) || v.force || v.status.Answers["aaaaaaaa"] != desk.ErrStuck.Error() {
		t.Errorf("a note that stays: %q, force %v", v.status.Answers, v.force)
	}
	if v.notes(context.Background()) {
		t.Error("it was answered again")
	}
}

func TestRenamedAlthoughAListCannotBeWritten(t *testing.T) {
	v, _ := started(t)
	v.status.Answers = map[string]string{}
	v.out = filepath.Join(t.TempDir(), "gone", "lists")
	v.State.Lists[0].Title, v.State.Lists[0].Kind = "Gym", "playlist"
	v.State.Lists[0].Songs = []*playlist.Song{{Track: upload.Track{Track: spotify.Track{ID: "a", Title: "Mix", Artists: []string{"Uploader"}}}}}
	if err := desk.Leave(v.desk, "aaaaaaaa", playlist.Ask{Do: playlist.Rename, Song: "a", Title: "One", Artists: []string{"Band"}}); err != nil {
		t.Fatal(err)
	}
	v.notes(context.Background())
	if a, ok := v.status.Answers["aaaaaaaa"]; !ok || a != "" || v.State.Lists[0].Songs[0].Title != "One" {
		t.Errorf("answered %q", a)
	}
	if !strings.HasPrefix(v.status.Error, noList) || v.missed.IsZero() {
		t.Errorf("the page says %q", v.status.Error)
	}
}

func TestReached(t *testing.T) {
	if soon := time.Now().Add(time.Hour); reached(soon) || !reached(time.Now()) {
		t.Error("too early or too late")
	}
	// The computer slept for two hours, in which one of the clocks stood still.
	next := time.Now().Add(-time.Hour)
	(*struct {
		wall uint64
		ext  int64
	})(unsafe.Pointer(&next)).ext += int64(2 * time.Hour)
	if !time.Now().Before(next) {
		t.Fatal("the clock did not stand still")
	}
	if !reached(next) {
		t.Error("the run waits for as long as the computer slept")
	}
}

func TestNotesThatCannotBeListed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may read everything")
	}
	defer route.Use("")
	v, _ := started(t)
	v.status.Answers = map[string]string{}
	at := filepath.Join(v.desk, "notes")
	if err := errors.Join(desk.SaveSettings(v.desk, v.start), os.Mkdir(at, 0)); err != nil {
		t.Fatal(err)
	}
	says := func() string {
		t.Helper()
		v.publish()
		s, err := desk.Read(v.desk)
		if err != nil {
			t.Fatal(err)
		}
		return s.Error
	}
	if !v.notes(context.Background()) || v.notes(context.Background()) || says() != desk.ErrStuck.Error() {
		t.Errorf("the page says %q", says())
	}
	if v.run(context.Background()); says() != desk.ErrStuck.Error() {
		t.Errorf("after a run the page says %q", says())
	}
	if err := os.Chmod(at, 0o755); err != nil {
		t.Fatal(err)
	}
	if !v.notes(context.Background()) || says() != "" {
		t.Errorf("once it is mended the page says %q", says())
	}
}

func TestPlaylistsInTheLibraryItself(t *testing.T) {
	for _, c := range []struct{ out, up, want string }{{"/music/", "..", "."}, {"/music/.playlists", "..", ".."}, {"/music", "/songs", "/songs"}, {"", "..", ".."}} {
		o := options{state: t.TempDir(), music: "/music", out: c.out, up: c.up}
		if _, _, err := o.syncer(); err != nil || o.up != c.want {
			t.Errorf("%q: %q %v", c.out, o.up, err)
		}
		o.lock.Close()
	}
}

// renaming is a helper whose playlist folder is away, and a way to rename its song.
func renaming(t *testing.T) (v *server, away string, rename func(id string)) {
	t.Helper()
	v, _ = started(t)
	v.status.Answers = map[string]string{}
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	v.run(context.Background())
	x := v.State.Lists[0].Songs[0]
	x.State = playlist.Gone // so that no file has to be moved
	away = filepath.Join(t.TempDir(), "gone")
	v.out = filepath.Join(away, "lists")
	return v, away, func(id string) {
		t.Helper()
		if err := desk.Leave(v.desk, id, playlist.Ask{Do: playlist.Rename, Song: x.ID, Title: "One", Artists: []string{"Band"}}); err != nil {
			t.Fatal(err)
		}
		if v.notes(context.Background()); v.status.Answers[id] != "" {
			t.Fatal(v.status.Answers[id])
		}
	}
}

func TestAListErrorDuringARunGoesAway(t *testing.T) {
	defer route.Use("")
	v, away, rename := renaming(t)
	v.scanned, v.Fresh = time.Now(), 0
	v.State.Lists[0].Read = time.Time{}
	once := false
	v.Between = func(string) bool {
		if !once {
			once = true
			rename("aaaaaaaa")
			if !strings.HasPrefix(v.status.Error, noList) {
				t.Errorf("during the run: %q", v.status.Error)
			}
			if err := os.Mkdir(away, 0o755); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	if v.run(context.Background()); !once || v.status.Error != "" || !v.missed.IsZero() {
		t.Errorf("after the run: %q", v.status.Error)
	}
}

func TestAListErrorOutlivesARestart(t *testing.T) {
	defer route.Use("")
	v, away, rename := renaming(t)
	left := func() (l last) {
		t.Helper()
		b, err := os.ReadFile(v.lastFile())
		if err := errors.Join(err, json.Unmarshal(b, &l)); err != nil {
			t.Fatal(err)
		}
		return l
	}
	rename("aaaaaaaa")
	if l := left(); l.Missed.IsZero() || !strings.HasPrefix(l.Error, noList) || !l.Next.Equal(v.status.Next) {
		t.Errorf("after the failure: %+v", l)
	}
	if err := os.Mkdir(away, 0o755); err != nil {
		t.Fatal(err)
	}
	rename("bbbbbbbb")
	if l := left(); !l.Missed.IsZero() || l.Error != "" {
		t.Errorf("once it is written: %+v", l)
	}
	// Settings that cannot be read are looked at anew by the next start.
	v.bad = errors.New("bad settings")
	v.status.Error = v.bad.Error()
	if rename("dddddddd"); left().Error != "" {
		t.Error("the trouble with the settings outlives a restart")
	}
	v.bad, v.status.Error = nil, ""
	// After a run that broke, the next start still runs at once.
	v.Save = func() error { return errors.New("disk full") }
	v.run(context.Background())
	v.Save = func() error { return nil }
	if rename("cccccccc"); !left().Next.IsZero() {
		t.Error("the broken run counts as done")
	}
}

// A song in a SoundCloud set has no names before its page was read. The upload
// a person picked for it instead says what it is.
func TestOwnLinkForASongWithoutNames(t *testing.T) {
	bin := t.TempDir()
	for name, script := range map[string]string{
		"yt-dlp": `while [ "$1" != -o ]; do shift; done
[ "$4" = https://www.youtube.com/watch?v=aaaaaaaaaaa ] || exit 1
d=$(dirname "$2")
echo sound > "$d/song.opus"
echo '{"id":"aaaaaaaaaaa","title":"Band - One","uploader":"Band","duration":10,"webpage_url":"https://www.youtube.com/watch?v=aaaaaaaaaaa"}' > "$d/song.info.json"`,
		"ffprobe": "echo 10",
		"ffmpeg":  "echo 'I: -10.0 LUFS' >&2",
		"python3": "exit 0",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	lyrics := httptest.NewServer(http.NotFoundHandler())
	defer lyrics.Close()
	r := &remote{get: &fetch.Getter{HTTP: lyrics.Client(), Lyrics: lyrics.URL}, inbox: t.TempDir()}
	x := &playlist.Song{Pick: "aaaaaaaaaaa"}
	x.ID, x.Link = "123", "https://api-v2.soundcloud.com/tracks/123"
	got, report, err := r.Get(context.Background(), x)
	if err != nil || got.Title != "One" || len(got.Artists) != 1 || got.Artists[0] != "Band" || report.Source.ID != "aaaaaaaaaaa" {
		t.Errorf("%+v %+v %v", got, report, err)
	}
}

func TestANewProxyDuringARunCounts(t *testing.T) {
	defer route.Use("")
	v, _ := started(t)
	if err := desk.SaveSettings(v.desk, v.start); err != nil {
		t.Fatal(err)
	}
	v.run(context.Background())
	v.refused, v.again = time.Now(), false
	if v.between(context.Background(), "read x"); v.refused.IsZero() || v.again {
		t.Fatal("the same way is tried again")
	}
	o := v.start
	o.Proxy = "http://127.0.0.1:1"
	if err := desk.SaveSettings(v.desk, o); err != nil {
		t.Fatal(err)
	}
	if v.between(context.Background(), "read x"); !v.refused.IsZero() || !v.again {
		t.Errorf("refused %v, again %v", v.refused, v.again)
	}
}
