package main

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"time"

	"encoding/json"

	"github.com/Y4JS0N/holyarrs-music-links/internal/desk"
	"github.com/Y4JS0N/holyarrs-music-links/internal/playlist"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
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
	s, sources, err := v.syncer()
	if err != nil {
		return err
	}
	v.Syncer = s
	v.Join(sources)
	v.Between = func(doing string) bool {
		v.status.Doing = doing
		v.notes(ctx)
		v.publish()
		return v.again || v.force || ctx.Err() != nil
	}
	v.status.Spotify = os.Getenv("SPOTIFY_CLIENT_ID") != ""
	v.status.Answers = map[string]string{}
	for ctx.Err() == nil {
		v.run(ctx)
		v.wait(ctx)
	}
	v.status.Running, v.status.Alive = false, time.Time{} // so the page says so at once
	return desk.Publish(v.desk, &v.status)
}

// run does one run and settles when the next one is.
func (v *server) run(ctx context.Context) {
	force := v.force
	v.again, v.force = false, false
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
		return // wait sees at once that there is more to do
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
		if v.notes(ctx) || time.Since(v.status.Alive) > beat {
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

// publish says how things stand. The version changes only when something else
// than the time did, so the page need not load the rest.
func (v *server) publish() {
	v.status.Describe(v.State)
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
