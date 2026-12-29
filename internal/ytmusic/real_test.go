package ytmusic

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/upload"
)

// TestRealSite asks YouTube Music itself, so it only runs when it is told to.
// The weekly check does, as the other tests stay green when the site changes.
func TestRealSite(t *testing.T) {
	if os.Getenv("REAL_SITES") == "" {
		t.Skip("set REAL_SITES=1 to ask the real site")
	}
	c, ctx := &Client{HTTP: &http.Client{Timeout: 30 * time.Second}}, context.Background()
	fine := func(err error) {
		t.Helper()
		if errors.Is(err, upload.ErrRefused) {
			t.Skip("it refuses this address, which says nothing about its answers")
		} else if err != nil {
			t.Fatal(err)
		}
	}
	for _, filter := range []string{Songs, Videos} {
		got, err := c.Search(ctx, "Rick Astley Never Gonna Give You Up", filter)
		fine(err)
		if len(got) == 0 || !strings.Contains(got[0].Title, "Never Gonna") || len(got[0].Artists) == 0 {
			t.Errorf("filter %s: %+v", filter, got)
		}
	}
	albums, err := c.SearchAlbums(ctx, "Rick Astley Whenever You Need Somebody")
	fine(err)
	if len(albums) == 0 || len(albums[0].Artists) == 0 {
		t.Fatalf("albums: %+v", albums)
	}
	songs, err := c.Release(ctx, albums[0])
	fine(err)
	if len(songs) < 5 || songs[1].Place != 2 || songs[1].Seconds == 0 {
		t.Errorf("on %s: %+v", albums[0].Title, songs)
	}
}
