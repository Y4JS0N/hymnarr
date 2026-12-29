// Package brainz asks MusicBrainz which recording a song is. The same recording
// often has several codes and names, but only one id there, which Lidarr and
// Picard write into files.
package brainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/match"
)

// Close is how many seconds two lengths of one recording may differ.
const Close = 5

// ErrAway means MusicBrainz did not answer several times and is not asked again.
var ErrAway = errors.New("MusicBrainz does not answer, so it is left out of this run")

// Recording is one recording as MusicBrainz knows it.
type Recording struct {
	ID    string   `json:"id"`
	Codes []string `json:"codes,omitempty"` // its ISRCs
}

// Client asks at most once a second, as MusicBrainz wants it. It is made for one
// run and one caller at a time.
type Client struct {
	HTTP  *http.Client
	Base  string        // for tests; empty means MusicBrainz
	Pause time.Duration // between two questions; 0 means a little over a second

	last   time.Time
	failed int // songs in a row without an answer
}

// inARow songs without an answer end the asking.
const inARow = 3

var code = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)

type answer struct {
	Recordings []struct {
		ID     string   `json:"id"`
		Length float64  `json:"length"` // in milliseconds, may be missing
		Codes  []string `json:"isrcs"`
		Video  bool     `json:"video"`
	} `json:"recordings"`
}

// Of returns the recording of a song by its code. Some codes stand for several
// recordings, so the length must fit exactly one. Else the id is empty. The
// names MusicBrainz knows are not used, as some belong to other songs.
func (c *Client) Of(ctx context.Context, want match.Song) (out Recording, err error) {
	isrc := strings.ToUpper(strings.ReplaceAll(want.ISRC, "-", ""))
	if !code.MatchString(isrc) || want.Seconds <= 0 {
		return out, nil
	}
	if c.failed >= inARow {
		return out, ErrAway
	}
	a, err := c.ask(ctx, isrc)
	if err != nil {
		if c.failed++; ctx.Err() == nil && c.failed == inARow {
			err = ErrAway
		}
		return out, err
	}
	c.failed = 0
	for _, r := range a.Recordings {
		if r.Video || r.ID == "" || r.Length > 0 && math.Abs(r.Length/1000-want.Seconds) > Close {
			continue
		}
		if out.ID != "" || r.Length <= 0 { // one without a length may be it or not
			return Recording{}, nil
		}
		out = Recording{ID: r.ID, Codes: r.Codes}
	}
	if out.ID != "" && !slices.Contains(out.Codes, isrc) {
		out.Codes = append(out.Codes, isrc)
	}
	return out, nil
}

// busy is an answer that asks for patience.
type busy int

func (b busy) Error() string { return fmt.Sprintf("MusicBrainz answered %d", int(b)) }

func (c *Client) ask(ctx context.Context, isrc string) (a answer, err error) {
	pause := c.Pause
	if pause == 0 {
		pause = 1100 * time.Millisecond
	}
	for try := range 2 {
		wait := pause
		if try > 0 {
			wait *= 3
		}
		select {
		case <-ctx.Done():
			return a, ctx.Err()
		case <-time.After(time.Until(c.last.Add(wait))):
		}
		a, err = c.once(ctx, isrc)
		c.last = time.Now()
		if b := busy(0); !errors.As(err, &b) {
			break
		}
	}
	return a, err
}

func (c *Client) once(ctx context.Context, isrc string) (a answer, err error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	base := c.Base
	if base == "" {
		base = "https://musicbrainz.org"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/ws/2/isrc/"+isrc+"?fmt=json&inc=isrcs", nil)
	if err != nil {
		return a, err
	}
	// MusicBrainz refuses programs that do not say who they are.
	req.Header.Set("User-Agent", "hymnarr (https://github.com/Y4JS0N/hymnarr)")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return a, errors.New("cannot reach MusicBrainz")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 404: // it does not know the code
		return a, nil
	case res.StatusCode == 429 || res.StatusCode == 503:
		return a, busy(res.StatusCode)
	case res.StatusCode != 200:
		return a, fmt.Errorf("MusicBrainz answered %d", res.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&a)
	return a, err
}
