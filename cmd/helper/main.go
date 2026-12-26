// The helper runs beside HolyArrs and does what a plugin may not: run yt-dlp
// and ffmpeg.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Y4JS0N/holyarrs-music-links/internal/fetch"
	"github.com/Y4JS0N/holyarrs-music-links/internal/route"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
	"github.com/Y4JS0N/holyarrs-music-links/internal/ytmusic"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := command(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string) error {
	known := upload.NewArtists(nil)
	if file := os.Getenv("ARTISTS_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		known = upload.NewArtists(strings.Split(string(b), "\n"))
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

func tools() (*fetch.Getter, *spotify.Client) {
	client := route.Client(30 * time.Second)
	return &fetch.Getter{HTTP: client, Search: &ytmusic.Client{HTTP: client}, Tagger: "/usr/local/lib/tag.py"},
		&spotify.Client{ID: os.Getenv("SPOTIFY_CLIENT_ID"), Secret: os.Getenv("SPOTIFY_CLIENT_SECRET"), HTTP: client}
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
			r, err := g.Get(ctx, t, dir)
			say(t, r, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d songs failed", failed)
	}
	return nil
}
