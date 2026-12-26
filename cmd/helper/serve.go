package main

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
	mend    = 10 * time.Minute // the next run after something went wrong
	answers = 50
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
	scanned time.Time
	refused time.Time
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
	s, sources, err := v.syncer()
	if err != nil {
		return err
	}
	v.Syncer = s
	v.Join(sources)
	v.start = desk.Settings{Limit: v.limit, Hours: int(v.every.Hours())}
	v.Between = func(doing string) bool { return v.between(ctx, doing) }
	v.status.Spotify = os.Getenv("SPOTIFY_CLIENT_ID") != ""
	v.status.Answers = map[string]string{}
	for ctx.Err() == nil {
		v.run(ctx)
		v.wait(ctx)
	}
	v.status.Running, v.status.Alive = false, time.Time{} // so the page says so at once
	return desk.Publish(v.desk, &v.status)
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
		changed := v.settings()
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

// settings takes over what the owner chose and says whether it changed.
func (v *server) settings() bool {
	s, found, err := desk.ReadSettings(v.desk)
	if err == nil {
		err = v.remember(found)
	}
	if err == nil && !found {
		s = v.start
	}
	if err == nil {
		err = route.Use(s.Proxy)
	}
	if err != nil {
		changed := v.bad == nil
		v.bad = err
		return changed
	}
	changed := v.bad != nil || v.status.Proxy != (s.Proxy != "") || s != v.now
	v.bad, v.now, v.status.Proxy = nil, s, s.Proxy != ""
	v.Limit, v.pause, v.every = s.Limit, time.Duration(s.Pause)*time.Second, time.Duration(s.Hours)*time.Hour
	return changed
}

var errNoSettings = errors.New("the settings the plugin saved are gone from the shared folder, and maybe a proxy with them; turn the plugin off and on again to save them")

// remember notes in the state folder that the plugin has saved settings. If
// they vanish later, going on without them could mean going on without the
// proxy. The note does not hold the settings themselves.
func (v *server) remember(found bool) error {
	note := filepath.Join(v.state, "settings-saved")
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
	next := v.every
	switch {
	case errors.Is(err, upload.ErrRefused):
		if v.Hold == nil {
			v.refused = time.Now()
		}
		next = min(next, tryNext)
	case err != nil:
		say("%v", err)
		v.status.Error = err.Error()
		next = min(next, mend)
	default:
		v.refused = time.Time{}
	}
	if err == nil || counts.Songs > 0 {
		v.status.Counts = counts
	}
	v.status.Refused = !v.refused.IsZero()
	v.status.Next = time.Now().Add(next)
	v.publish()
}

func (v *server) sync(ctx context.Context, force bool) (playlist.Counts, error) {
	if force || v.Library == nil || time.Since(v.scanned) > recent {
		if err := v.scan(ctx, v.Syncer, v.known); err != nil {
			return playlist.Counts{}, err
		}
		v.scanned = time.Now()
	}
	counts, err := v.Run(ctx, v.State.Active())
	return counts, errors.Join(err, v.playlists())
}

func (v *server) playlists() error {
	if v.out == "" || v.dry {
		return nil
	}
	return v.Write(v.out, v.up)
}

// wait passes the time until the next run.
func (v *server) wait(ctx context.Context) {
	tick := time.NewTicker(look)
	defer tick.Stop()
	for !v.again && !v.force && time.Now().Before(v.status.Next) {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		proxy, bad := v.now.Proxy, v.bad != nil
		changed := v.settings()
		if v.now.Proxy != proxy || bad != (v.bad != nil) {
			// Another way to the internet is worth another try.
			v.refused, v.again = time.Time{}, true
		}
		if v.notes(ctx) || changed || time.Since(v.status.Alive) > beat {
			v.publish()
		}
	}
}

// notes does what the page asked for and says whether there was anything.
func (v *server) notes(ctx context.Context) (any bool) {
	err := desk.Take(v.desk, func(id string, a playlist.Ask, err error) {
		any = true
		again := false
		if err == nil {
			switch {
			case a.Do == desk.Sync:
				v.force = true
			case v.Library == nil:
				err = errors.New("the library is not read yet; try again in a moment")
			default:
				if again, err = v.Do(ctx, a); err == nil && a.Do == playlist.Rename {
					err = v.playlists()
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
	if err != nil {
		say("cannot read the notes: %v", err)
	}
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

// publish says how things stand. The version changes only when something else
// than the time did, so the page need not load the rest.
func (v *server) publish() {
	v.status.Describe(v.State)
	v.twins()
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
