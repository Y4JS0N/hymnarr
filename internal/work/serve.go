package work

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"encoding/json"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/library"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/route"
	"github.com/Y4JS0N/hymnarr/internal/twins"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

const (
	look    = time.Second      // how often the folder is checked for notes
	beat    = 30 * time.Second // how often the status says the helper is alive
	recent  = 10 * time.Minute // what was read this short ago is not read again for a note
	rest    = time.Hour        // how long YouTube is left alone after it refused
	tryNext = 3 * time.Hour    // the next run after a refusal
	mend    = 10 * time.Minute // the next try after something went wrong, longer each time for a run
	answers = 1000             // kept for the page, which may leave many notes during one download
)

// server runs the sync by the clock and whenever the page asks for something.
// Everything happens in one goroutine: notes are read between two songs.
type server struct {
	options
	*playlist.Syncer
	known   upload.Artists
	desk    string
	every   time.Duration
	status  desk.Status
	order   []string // ids of the answered notes, oldest first
	again   bool     // a note gave a run something new to do
	force   bool     // a person asked for a full run
	inside  bool     // it runs in the plugin and not in the helper
	leaves  bool     // a person asked for the work to move to the plugin
	stuck   error    // why that did not go
	scanned time.Time
	refused time.Time
	broken  int           // how many runs in a row went wrong
	deaf    bool          // the notes cannot be read, which was said
	missed  time.Time     // when the playlist files could last not be written
	pause   time.Duration // between two downloads
	got     time.Time     // when the last download began
	start   desk.Settings // from the command line, used until the plugin saves its own
	now     desk.Settings // in use
	chosen  bool          // the plugin has saved settings, see remember
	bad     error         // why the settings cannot be used; nothing goes out until they can

	seen    *library.Library // the library last searched for songs it has twice
	changes int              // how often it had changed by then
}

func serve(ctx context.Context, args []string, known upload.Artists) error {
	v := &server{known: known}
	set := v.flags("serve")
	set.StringVar(&v.desk, "desk", "/desk", "folder shared with the plugin")
	set.BoolVar(&v.inside, "inside", false, "used by the plugin for its own work")
	set.DurationVar(&v.every, "every", 24*time.Hour, "time between two runs")
	if err := set.Parse(args); err != nil {
		return err
	}
	if v.every < time.Hour {
		return errors.New("-every must be at least 1h")
	}
	if err := os.MkdirAll(v.desk, 0o755); err != nil {
		return err
	}
	needed := []string{v.desk, v.state}
	if !v.dry {
		needed = append(needed, v.inbox)
	}
	if err := writable(needed...); err != nil {
		return err
	}
	v.status.Talk = desk.Talk
	if moved, err := v.gone(); err != nil {
		return err
	} else if moved {
		v.Syncer = &playlist.Syncer{State: &playlist.State{}}
		return v.retired(ctx)
	}
	s, sources, err := v.syncer()
	if err != nil {
		return err
	}
	defer v.lock.Close()
	v.Syncer = s
	v.Join(sources)
	v.start = desk.Settings{Limit: v.limit, Hours: int(v.every.Hours())}
	v.Between = func(doing string) bool { return v.between(ctx, doing) }
	v.status.Moves = !v.inside && v.canMove() == nil
	v.status.Spotify = os.Getenv("SPOTIFY_CLIENT_ID") != "" && os.Getenv("SPOTIFY_CLIENT_SECRET") != ""
	v.status.Answers = map[string]string{}
	if v.rested(ctx) {
		v.wait(ctx)
	}
	for ctx.Err() == nil {
		if v.leaves {
			err := v.handOver()
			if err == nil {
				v.lock.Close()
				return v.retired(ctx)
			}
			v.leaves, v.stuck = false, fmt.Errorf("the work could not be handed over to the plugin: %w", err)
			say("%v", v.stuck)
		}
		v.run(ctx)
		v.wait(ctx)
	}
	// So the page says so at once. The version is one no running helper has.
	v.status.Running, v.status.Doing, v.status.Alive, v.status.Version = false, "", time.Time{}, "1"
	return desk.Publish(v.desk, &v.status)
}

// last is what a new start needs to know of the run before it.
type last struct {
	Last    time.Time       `json:"last"`
	Next    time.Time       `json:"next"`
	Refused time.Time       `json:"refused,omitzero"`
	Error   string          `json:"error,omitempty"`
	Counts  playlist.Counts `json:"counts"`
	Missed  time.Time       `json:"missed,omitzero"`
}

func (v *server) lastFile() string { return filepath.Join(v.state, "last-run.json") }

// note remembers the run for the next start. A zero next means that start
// should run at once, as it does after a run that broke.
func (v *server) note(next time.Time) {
	if v.broken > 0 {
		next = time.Time{}
	}
	l := last{v.status.Last, next, v.refused, v.status.Error, v.status.Counts, v.missed}
	if err := library.Save(v.lastFile(), l); err != nil {
		say("cannot remember this run: %v", err)
	}
}

// rested says whether the run before this start still holds good, so that
// starting the helper often does not ask the sites more often. It then reads
// only the library, which answers to the page need.
func (v *server) rested(ctx context.Context) bool {
	var l last
	b, err := os.ReadFile(v.lastFile())
	if now := time.Now(); err != nil || json.Unmarshal(b, &l) != nil || l.Last.After(now) || l.Refused.After(now) || l.Missed.After(now) {
		return false
	}
	v.refused = l.Refused
	v.settings()
	if most := l.Last.Add(v.every); l.Next.After(most) { // the owner wants it more often now
		l.Next = most
	}
	if v.bad != nil || !time.Now().Before(l.Next) || v.State.Waits() {
		return false
	}
	v.status.Last, v.status.Next, v.status.Counts, v.status.Refused = l.Last, l.Next, l.Counts, !l.Refused.IsZero()
	v.status.Error, v.missed = l.Error, l.Missed
	v.status.Running, v.status.Doing = true, "scan"
	v.publish()
	if err := v.scan(ctx, v.Syncer, v.known); err != nil {
		return false // the run says what is wrong
	}
	v.scanned = time.Now()
	v.status.Running, v.status.Doing = false, ""
	v.publish()
	return true
}

// writable says which folder the helper may not write to. Docker makes a missing
// folder for root, so this is the first thing to go wrong in a new setup.
func writable(dirs ...string) error {
	for _, dir := range dirs {
		f, err := os.CreateTemp(dir, ".try-*")
		if err != nil {
			return fmt.Errorf("cannot write to the folder %s as user %d; make it yourself and give it to that user: %w", dir, os.Getuid(), err)
		}
		f.Close()
		if err := os.Remove(f.Name()); err != nil {
			return err
		}
	}
	return nil
}

// between runs before each step of a sync and says whether to end it.
func (v *server) between(ctx context.Context, doing string) bool {
	v.status.Doing = doing
	loading := strings.HasPrefix(doing, "get ")
	for first := true; ; first = false {
		changed := v.moved()
		if v.notes(ctx) || changed || first || time.Since(v.status.Alive) > beat {
			v.publish()
		}
		if v.again || v.force || v.bad != nil || ctx.Err() != nil {
			return true
		}
		if !loading || time.Since(v.got) >= v.pause {
			break
		}
		time.Sleep(look)
	}
	if loading {
		v.got = time.Now()
	}
	return false
}

// moved reads the settings. Another way to the internet is worth another try.
func (v *server) moved() (changed bool) {
	proxy, bad := v.now.Proxy, v.bad != nil
	changed = v.settings()
	if v.now.Proxy != proxy || bad != (v.bad != nil) {
		v.refused, v.again = time.Time{}, true
	}
	return changed
}

// settings takes over what the owner chose and says whether it changed.
func (v *server) settings() bool {
	s, found, err := desk.ReadSettings(v.desk)
	if err == nil {
		err = v.remember(found)
	}
	if err == nil && !found {
		if s = v.start; len(v.State.Active()) > 0 { // links from the command line
			err = errNotYet
		}
	}
	if err == nil && v.inside && s.Proxy != "" {
		err = errInsideProxy
	}
	if err == nil && !v.inside {
		if taken, _ := exists(filepath.Join(v.desk, insideNote)); taken {
			err = errInside
		}
	}
	if err == nil {
		err = route.Use(s.Proxy)
	}
	if err != nil {
		changed := v.bad == nil || v.bad.Error() != err.Error()
		if v.bad = err; changed {
			say("%v", err)
		}
		return changed
	}
	if v.bad != nil || s.Proxy != v.now.Proxy {
		v.TryAgain()
	}
	changed := v.bad != nil || v.status.Proxy != (s.Proxy != "") || s != v.now
	v.bad, v.now, v.status.Proxy = nil, s, s.Proxy != ""
	v.Limit, v.pause, v.every = s.Limit, time.Duration(s.Pause)*time.Second, time.Duration(s.Hours)*time.Hour
	return changed
}

// settingsNote is the file in the state folder that remember leaves.
const settingsNote = "settings-saved"

var errNoSettings = errors.New("the settings the plugin saved are gone from the shared folder, and maybe a proxy with them; turn the plugin off and on again to save them")

// errNotYet comes before the first settings: a direct connection is a choice of
// the owner, not a guess of the helper.
var errNotYet = errors.New("the plugin has not saved its settings yet; install Hymnarr in HolyArrs and choose the shared folder there")

// remember notes in the state folder that the plugin has saved settings. If
// they vanish later, going on without them could mean going on without the
// proxy. The note does not hold the settings themselves.
func (v *server) remember(found bool) error {
	note := filepath.Join(v.state, settingsNote)
	switch {
	case found && v.chosen:
		return nil
	case found:
		err := library.Replace(note, []byte("The plugin has saved settings. Without them the helper stops.\n"))
		v.chosen = err == nil
		return err
	case !v.chosen:
		if _, err := os.Stat(note); errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return errNoSettings
}

// run does one run and settles when the next one is.
func (v *server) run(ctx context.Context) {
	force := v.force
	v.again, v.force = false, false
	v.settings()
	if v.bad != nil {
		// Not even a playlist is read: it would show the address the proxy hides.
		v.status.Running, v.status.Doing, v.status.Error = false, "", v.bad.Error()
		v.status.Next = time.Now().Add(mend)
		v.publish()
		return
	}
	v.note(time.Time{}) // in case it does not get to its end
	v.Fresh, v.Hold = recent, nil
	if force {
		v.Fresh = 0
	} else if time.Since(v.refused) < rest {
		v.Hold = upload.ErrRefused
	}
	v.status.Running, v.status.Doing, v.status.Error = true, "scan", ""
	v.publish()
	counts, err := v.sync(ctx, force)
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, playlist.ErrStopped) {
		v.status.Next = time.Time{} // go on at once
		return
	}
	v.status.Running, v.status.Doing, v.status.Last = false, "", time.Now()
	next, soon := v.every, false
	switch {
	case errors.Is(err, upload.ErrRefused):
		if v.Hold == nil {
			v.refused = time.Now()
		}
		next = min(next, tryNext)
	case errors.Is(err, playlist.ErrBlocked), errors.Is(err, playlist.ErrUnfiled):
		say("%v", err)
		v.status.Error = err.Error()
		next = min(next, tryNext)
	case err != nil:
		say("%v", err)
		v.status.Error = err.Error()
		soon = true
	default:
		v.refused = time.Time{}
	}
	if soon {
		// Each run may download as much as is allowed, so it must not go on
		// every few minutes.
		next = min(v.every, tryNext, mend<<min(v.broken, 8))
		v.broken++
	} else {
		v.broken = 0
	}
	v.missed = time.Time{}
	if !soon {
		v.list()
	}
	if err == nil || counts.Songs > 0 {
		v.status.Counts = counts
	}
	v.status.Refused = !v.refused.IsZero()
	v.status.Next = time.Now().Add(next)
	if soon {
		v.note(time.Time{})
	} else {
		v.note(v.status.Next)
	}
	v.publish()
}

func (v *server) sync(ctx context.Context, force bool) (playlist.Counts, error) {
	if force || v.Library == nil || time.Since(v.scanned) > recent {
		if err := v.scan(ctx, v.Syncer, v.known); err != nil {
			return playlist.Counts{}, err
		}
		v.scanned = time.Now()
	}
	return v.Run(ctx, v.State.Active())
}

// list writes the playlist files. When that fails it is tried again soon, but
// alone: another run would download more songs.
func (v *server) list() {
	err := v.playlists()
	switch {
	case err != nil:
		v.missed = time.Now()
		if text := noList + err.Error(); v.status.Error == "" || strings.HasPrefix(v.status.Error, noList) && v.status.Error != text {
			v.status.Error = text
			say("%s", text)
		}
	default:
		v.missed = time.Time{}
		if strings.HasPrefix(v.status.Error, noList) {
			v.status.Error = ""
		}
	}
}

const noList = "the playlists cannot be written: "

func (v *server) playlists() error {
	if v.out == "" || v.dry {
		return nil
	}
	return v.Write(v.out, v.up)
}

// reached asks both clocks: the one that can be set, and the one that stands
// still while the computer sleeps.
func reached(t time.Time) bool {
	now := time.Now()
	return !now.Before(t) || !now.Round(0).Before(t.Round(0))
}

// wait passes the time until the next run.
func (v *server) wait(ctx context.Context) {
	tick := time.NewTicker(look)
	defer tick.Stop()
	for !v.again && !v.force && !reached(v.status.Next) {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		every := v.every
		changed := v.moved()
		if v.every != every && v.status.Error == "" && !v.status.Refused && !v.status.Last.IsZero() {
			v.status.Next = v.status.Last.Add(v.every)
		}
		if changed && v.bad != nil {
			v.status.Error = v.bad.Error()
		}
		if !v.missed.IsZero() && v.bad == nil && v.Library != nil && time.Since(v.missed) > mend {
			v.list()
			v.note(v.status.Next)
			changed = true
		}
		if v.notes(ctx) || changed || time.Since(v.status.Alive) > beat {
			v.publish()
		}
	}
}

// notes does what the page asked for and says whether there was anything.
func (v *server) notes(ctx context.Context) (any bool) {
	err := desk.Take(v.desk, func(id string, a playlist.Ask, err error) {
		if _, done := v.status.Answers[id]; done {
			return // the page asked twice, or the note cannot be removed
		}
		any = true
		again := false
		if err == nil {
			switch {
			case a.Do == desk.Sync:
				v.force = true
				v.TryAgain()
			case a.Do == desk.Move:
				if err = v.canMove(); err == nil {
					v.leaves, v.stuck, again = true, nil, true
				}
			case v.Library == nil:
				err = errors.New("the library is not read yet; try again in a moment")
			default:
				if again, err = v.Do(ctx, a); err == nil && a.Do == playlist.Rename {
					v.list() // the song has its name even if this fails
					if !v.status.Running && v.bad == nil {
						v.note(v.status.Next) // for a start before the next try
					}
				}
			}
		}
		v.again = v.again || again
		v.status.Answers[id] = ""
		if err != nil {
			v.status.Answers[id] = err.Error()
			say("%s: %v", a.Do, err)
		}
		if v.order = append(v.order, id); len(v.order) > answers {
			delete(v.status.Answers, v.order[0])
			v.order = v.order[1:]
		}
	})
	if err != nil && !v.deaf {
		say("cannot read the notes: %v", err)
	}
	any = any || v.deaf != (err != nil)
	v.deaf = err != nil
	return any
}

// twins looks for songs that are there twice, but only after a scan or when a
// song came or went, since the status is written far more often than that.
func (v *server) twins() {
	if v.Library == nil || v.Library == v.seen && v.Library.Changes() == v.changes {
		return
	}
	v.seen, v.changes = v.Library, v.Library.Changes()
	v.status.Repeat(twins.Find(v.Library.Present()))
}

// beside picks what the page is told of two troubles beside the runs.
func beside(stuck error, deaf bool) error {
	if stuck == nil && deaf {
		return desk.ErrStuck
	}
	return stuck
}

// publish says how things stand. The version changes only when something else
// than the time did, so the page need not load the rest.
func (v *server) publish() {
	v.status.Describe(v.State)
	v.status.Skipped = nil
	for _, l := range []*library.Library{v.Library, v.Removed} {
		if l != nil {
			v.status.Skipped = append(v.status.Skipped, l.Skipped[:min(len(l.Skipped), 20)]...)
		}
	}
	v.twins()
	if said := beside(v.stuck, v.deaf); said != nil && v.status.Error == "" { // only for the page: no run went wrong
		v.status.Error = said.Error()
		defer func() { v.status.Error = "" }()
	}
	v.status.Version, v.status.Alive = "", time.Time{}
	b, err := json.Marshal(v.status)
	if err == nil {
		h := fnv.New64a()
		h.Write(b)
		v.status.Version = fmt.Sprintf("%x", h.Sum64())
		v.status.Alive = time.Now()
		err = desk.Publish(v.desk, &v.status)
	}
	if err != nil {
		say("cannot write the status: %v", err)
	}
}
