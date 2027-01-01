// Package work keeps the library in step: in the helper, or in the plugin itself.
package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/fetch"
	"github.com/Y4JS0N/hymnarr/internal/route"
	"github.com/Y4JS0N/hymnarr/internal/scripts"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
	"github.com/Y4JS0N/hymnarr/internal/upload"
	"github.com/Y4JS0N/hymnarr/internal/ytmusic"
)

// Command is what the helper does for the words on its command line.
func Command(ctx context.Context, args []string) error {
	known := upload.NewArtists(nil)
	if len(args) > 0 && (args[0] == "read" || args[0] == "get") {
		if err := sameWay("/desk", "/state"); err != nil {
			return err
		}
	}
	switch {
	case len(args) == 2 && args[0] == "read":
		g, sp := tools()
		l, err := (&remote{get: g, spotify: sp, known: known}).list(ctx, args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(l)
	case len(args) == 3 && args[0] == "get":
		return get(ctx, args[1], args[2], known)
	case len(args) > 0 && args[0] == "sync":
		return sync(ctx, args[1:], known)
	case len(args) > 0 && args[0] == "serve":
		return serve(ctx, args[1:], known)
	}
	return fmt.Errorf("usage: helper read <link> | helper get <link> <folder> | helper sync -h | helper serve -h")
}

// sameWay takes the proxy the plugin's settings name, so that a command typed
// by hand does not go out without it.
func sameWay(folder, state string) error {
	s, found, err := desk.ReadSettings(folder)
	if err != nil {
		return err
	}
	if !found {
		if _, err := os.Stat(filepath.Join(state, settingsNote)); !errors.Is(err, fs.ErrNotExist) {
			return errNoSettings
		}
	}
	return route.Use(s.Proxy)
}

// hasKey says whether Spotify can be read.
func hasKey() bool {
	return os.Getenv("SPOTIFY_CLIENT_ID") != "" && os.Getenv("SPOTIFY_CLIENT_SECRET") != ""
}

func tools() (*fetch.Getter, *spotify.Client) {
	client := route.Client(30 * time.Second)
	sp := &spotify.Client{ID: os.Getenv("SPOTIFY_CLIENT_ID"), Secret: os.Getenv("SPOTIFY_CLIENT_SECRET"), HTTP: client}
	return &fetch.Getter{HTTP: client, Search: &ytmusic.Client{HTTP: client}, Tagger: filepath.Join(scripts.Dir, "tag.py"), Album: sp.Album}, sp
}

func get(ctx context.Context, link, dir string, known upload.Artists) error {
	g, sp := tools()
	failed := 0
	say := func(song, r any, err error) {
		line := map[string]any{"song": song, "report": r}
		if err != nil {
			failed++
			line["error"] = err.Error()
		}
		_ = json.NewEncoder(os.Stdout).Encode(line)
	}
	if _, ok := upload.Parse(link); ok {
		l, err := upload.Read(ctx, link, known)
		if err != nil {
			return err
		}
		for _, t := range l.Tracks {
			t, r, err := g.GetUpload(ctx, t, false, known, dir)
			say(t, r, err)
		}
	} else {
		l, err := sp.Read(ctx, link)
		if err != nil {
			return err
		}
		for _, t := range l.Tracks {
			r, err := g.Get(ctx, t, l.Tracks, dir)
			say(t, r, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d songs failed", failed)
	}
	return nil
}
