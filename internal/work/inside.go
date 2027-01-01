package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/bundle"
	"github.com/Y4JS0N/hymnarr/internal/child"
	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/scripts"
	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// Home is what the plugin needs to do the work itself.
type Home struct {
	Data     string // the plugin's own folder
	Music    string
	Shared   string // the folder shared with a helper, if there is one
	New      bool   // the library may be empty
	Packages fs.FS  // the programs, see package bundle
}

// Desk is where the page and the work inside the plugin meet.
func (h Home) Desk() string  { return filepath.Join(h.Data, "desk") }
func (h Home) state() string { return filepath.Join(h.Data, "state") }
func (h Home) inbox() string { return filepath.Join(h.Data, "inbox") }

// errInsideProxy is said instead of going out without the proxy.
var errInsideProxy = errors.New("HolyArrs cannot send downloads through your own proxy; empty it in the settings of the plugin, or use the helper")

// Inside does the work in the plugin until ctx ends. What goes wrong is said on
// the page and tried again, as a plugin that ends is turned off.
func Inside(ctx context.Context, h Home) {
	for {
		err := h.work(ctx)
		if ctx.Err() != nil {
			return
		}
		say("%v", err)
		// An open page shows only what has another version.
		h.tell(&desk.Status{Version: fmt.Sprintf("%x", crc32.ChecksumIEEE([]byte(err.Error()))), Error: err.Error()})
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// tell shows the page something from before or after the work.
func (h Home) tell(s *desk.Status) {
	s.Talk, s.Alive = desk.Talk, time.Now()
	if err := desk.Publish(h.Desk(), s); err != nil {
		say("cannot write the status: %v", err)
	}
}

func (h Home) work(ctx context.Context) error {
	for _, dir := range []string{h.Desk(), h.state(), h.inbox()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if child.Start == nil {
		h.tell(&desk.Status{Version: "2", Running: true, Doing: "unpack", Spotify: hasKey()})
		kit, err := bundle.Open(h.Data, h.Packages)
		if err != nil {
			return err
		}
		child.Start, scripts.Dir = kit.Start, kit.Scripts()
	}
	h.claim()
	return serve(ctx, h.options(), upload.NewArtists(nil))
}

// habits are the options of a helper that the plugin goes on with.
type habits struct {
	Playlists string `json:"playlists"` // in the library; none are written if empty
	Up        string `json:"up"`
	TakeOver  bool   `json:"take_over,omitempty"`
	NoBrainz  bool   `json:"no_musicbrainz,omitempty"`
}

const habitsFile = "habits.json"

// options are those of a helper that files songs, with the plugin's folders.
func (h Home) options() []string {
	was := habits{Playlists: ".", Up: "."}
	if b, err := os.ReadFile(filepath.Join(h.state(), habitsFile)); err == nil {
		_ = json.Unmarshal(b, &was)
	}
	all := []string{"-file", "-inside", "-library", h.Music, "-state", h.state(), "-inbox", h.inbox(), "-desk", h.Desk()}
	if was.Playlists != "" {
		all = append(all, "-playlists", filepath.Join(h.Music, was.Playlists), "-up", was.Up)
	}
	if _, err := os.Stat(filepath.Join(h.state(), "removed.json")); err == nil {
		all = append(all, "-removed", "") // no folder, only what was seen in one before
	}
	for _, x := range []struct {
		name string
		on   bool
	}{{"-new-library", h.New}, {"-take-over", was.TakeOver}, {"-no-musicbrainz", was.NoBrainz}} {
		if x.on {
			all = append(all, x.name)
		}
	}
	return all
}
