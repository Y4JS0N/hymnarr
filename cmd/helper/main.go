// The helper runs beside HolyArrs and does what a plugin may not: run yt-dlp
// and ffmpeg.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Y4JS0N/holyarrs-music-links/internal/fetch"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/ytmusic"
)

func main() {
	if len(os.Args) != 4 || os.Args[1] != "get" {
		fmt.Fprintln(os.Stderr, "usage: helper get <spotify link> <folder>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client := &http.Client{Timeout: 30 * time.Second}
	sp := &spotify.Client{ID: os.Getenv("SPOTIFY_CLIENT_ID"), Secret: os.Getenv("SPOTIFY_CLIENT_SECRET"), HTTP: client}
	g := &fetch.Getter{HTTP: client, Search: &ytmusic.Client{HTTP: client}, Tagger: "/usr/local/lib/tag.py"}
	list, err := sp.Read(ctx, os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	failed := false
	for _, t := range list.Tracks {
		r, err := g.Get(ctx, t, os.Args[3])
		line := map[string]any{"song": t.Title, "artists": t.Artists, "report": r}
		if err != nil {
			failed = true
			line["error"] = err.Error()
		}
		b, _ := json.Marshal(line)
		fmt.Println(string(b))
	}
	if failed {
		os.Exit(1)
	}
}
