package upload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/child"
	"github.com/Y4JS0N/hymnarr/internal/route"
	"github.com/Y4JS0N/hymnarr/internal/spotify"
)

// Track is one upload with the song it seems to be.
type Track struct {
	spotify.Track
	Link string `json:"link"`
	Sure bool   `json:"sure"`
	Why  string `json:"why,omitempty"`
	// Upload and Uploader are the site's own words, for the person who checks.
	Upload   string `json:"upload"`
	Uploader string `json:"uploader"`
}

type List struct {
	Kind    string  `json:"kind"` // track, album or playlist
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Tracks  []Track `json:"tracks"`
	Skipped int     `json:"skipped"` // private, deleted or live
}

var (
	video    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	playlist = regexp.MustCompile(`^[A-Za-z0-9_-]{12,80}$`)
	author   = regexp.MustCompile(`^/(@[\p{L}\p{N}_.-]{1,60}|channel/UC[A-Za-z0-9_-]{22})(/videos)?/?$`)
	slug     = regexp.MustCompile(`^(/[A-Za-z0-9_-]+){1,4}/?$`)
	number   = regexp.MustCompile(`^/tracks/\d+$`)
)

// Parse checks a link and rebuilds it from its known parts, so nothing else in
// it reaches yt-dlp. A song opened from a playlist means the song alone.
func Parse(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	watch := func(id string) (string, bool) {
		if !video.MatchString(id) {
			return "", false
		}
		return "https://www.youtube.com/watch?v=" + id, true
	}
	switch {
	case host == "youtu.be":
		return watch(strings.Trim(u.Path, "/"))
	case host == "youtube.com" || host == "m.youtube.com" || host == "music.youtube.com":
		q := u.Query()
		if id, ok := strings.CutPrefix(u.Path, "/shorts/"); ok {
			return watch(strings.Trim(id, "/"))
		}
		if u.Path == "/watch" {
			return watch(q.Get("v"))
		}
		if u.Path == "/playlist" && playlist.MatchString(q.Get("list")) {
			return "https://www.youtube.com/playlist?list=" + q.Get("list"), true
		}
		if m := author.FindStringSubmatch(u.Path); m != nil {
			return "https://www.youtube.com/" + m[1] + "/videos", true
		}
	case host == "soundcloud.com" && slug.MatchString(u.Path),
		strings.HasSuffix(host, ".bandcamp.com") && (u.Path == "" || u.Path == "/" || slug.MatchString(u.Path)):
		return "https://" + host + strings.TrimSuffix(u.Path, "/"), true
	case host == "api-v2.soundcloud.com" && number.MatchString(u.Path): // how a long set names most of its songs
		return "https://" + host + u.Path, true
	}
	return "", false
}

// Sites keeps yt-dlp to the sites it has a reader for. Its general reader would
// take a page from anywhere.
const Sites = "default,-generic"

// Stays makes sure that a Bandcamp page does not send its visitors elsewhere,
// as its owner can choose. yt-dlp would follow, even into the network of the
// person who only pasted a link.
func Stays(ctx context.Context, client *http.Client, link string) error {
	bandcamp := func(u *url.URL) bool {
		return u.Scheme == "https" && u.Port() == "" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".bandcamp.com")
	}
	req, err := http.NewRequestWithContext(ctx, "HEAD", link, nil)
	if err != nil {
		return err
	}
	if !bandcamp(req.URL) {
		return nil
	}
	c := *client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if !bandcamp(r.URL) || len(via) > 5 {
			return errAway
		}
		return nil
	}
	res, err := c.Do(req)
	if errors.Is(err, errAway) {
		return errAway
	} else if err != nil {
		return errors.New("Bandcamp is not reachable")
	}
	return res.Body.Close()
}

var errAway = errors.New("this Bandcamp page sends its visitors to another website, which is not followed")

// ErrRefused means YouTube takes this address for a robot. Asking on only
// makes it last longer.
var ErrRefused = errors.New("YouTube refuses this internet address for now")

// ErrSite is a refusal by another site. It can last for months, so unlike
// ErrRefused it counts as a failure, and the song waits longer each time.
var ErrSite = errors.New("the site refuses this internet address for now")

// ErrPart comes with a list that is not whole. What is missing from it may still
// be on the playlist.
var ErrPart = errors.New("YouTube did not send the whole list; the rest comes with a later sync")

// Fault is the line of a program's errors that says what went wrong. yt-dlp may
// give advice after it.
func Fault(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for _, l := range slices.Backward(lines) {
		if strings.HasPrefix(l, "ERROR:") {
			return l
		}
	}
	return lines[len(lines)-1]
}

// Reason makes an error of what yt-dlp said.
func Reason(stderr string) error {
	if strings.Contains(stderr, "not a bot") || strings.Contains(stderr, "HTTP Error 429") {
		return ErrRefused
	}
	if strings.Contains(stderr, "client challenge") { // Bandcamp's word for the same
		return ErrSite
	}
	return errors.New(route.Redact(Fault(stderr)))
}

// Single gives the id of the video a cleaned link names, or "" when it names
// anything else. Such a link never comes to mean another song.
func Single(link string) string {
	id, _ := strings.CutPrefix(link, "https://www.youtube.com/watch?v=")
	if !video.MatchString(id) {
		return ""
	}
	return id
}

// Read says which songs a link holds, without downloading them.
func Read(ctx context.Context, link string, known Artists) (List, error) {
	clean, ok := Parse(link)
	if !ok {
		return List{}, errors.New("not a link to a song, playlist or channel on YouTube, SoundCloud or Bandcamp")
	}
	ctx, stop := context.WithTimeout(ctx, child.Online)
	defer stop()
	if err := Stays(ctx, route.Client(30*time.Second), clean); err != nil {
		return List{}, fmt.Errorf("cannot read the link: %w", err)
	}
	cmd := child.Command(ctx, true, "yt-dlp", "--ignore-config", "--ies", Sites, "--socket-timeout", "30", "--no-playlist", "--flat-playlist", "--no-progress",
		"--quiet", "-J", "--", clean)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return List{}, errors.New("cannot read the link: the site took too long")
	} else if err != nil && strings.TrimSpace(stderr.String()) == "" {
		return List{}, fmt.Errorf("cannot read the link: %w", err)
	} else if err != nil {
		return List{}, fmt.Errorf("cannot read the link: %w", Reason(stderr.String()))
	}
	l, err := parseInfo(out, known)
	// yt-dlp only warns when it gives up on a page, and ends the list there.
	if err == nil && l.Kind != "track" && strings.Contains(stderr.String(), "Incomplete data received. Giving up") {
		err = ErrPart
	}
	return l, err
}

// One reads the details yt-dlp keeps beside a download.
func One(data []byte, known Artists) (Track, error) {
	l, err := parseInfo(data, known)
	if err != nil || l.Kind != "track" {
		return Track{}, errors.Join(errors.New("the upload has no readable details"), err)
	}
	return l.Tracks[0], nil
}

type info struct {
	Type       string   `json:"_type"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Uploader   string   `json:"uploader"`
	Channel    string   `json:"channel"`
	Track      string   `json:"track"`
	Artists    []string `json:"artists"`
	Album      string   `json:"album"`
	Number     int      `json:"track_number"`
	Duration   float64  `json:"duration"`
	Released   string   `json:"release_date"`
	Uploaded   string   `json:"upload_date"`
	Thumbnail  string   `json:"thumbnail"`
	Live       string   `json:"live_status"`
	Page       string   `json:"webpage_url"`
	URL        string   `json:"url"`
	Entries    []*info  `json:"entries"`
	Thumbnails []struct {
		URL string `json:"url"`
	} `json:"thumbnails"`
}

func parseInfo(data []byte, known Artists) (List, error) {
	var in info
	if err := json.Unmarshal(data, &in); err != nil {
		return List{}, errors.New("yt-dlp gave no readable answer")
	}
	if in.Type != "playlist" {
		t, ok := in.track(known)
		if !ok {
			return List{}, errors.New("this is not a finished upload with sound: private, deleted or live")
		}
		return List{Kind: "track", ID: in.ID, Name: t.Title, Tracks: []Track{t}}, nil
	}
	l := List{Kind: "playlist", ID: in.ID, Name: in.Title, Tracks: []Track{}}
	// Anyone can call a playlist "Album - Mix", so only the id tells.
	if strings.HasPrefix(in.ID, "OLAK5uy_") {
		l.Kind, l.Name = "album", strings.TrimPrefix(in.Title, "Album - ")
	}
	for i, e := range in.Entries {
		if e == nil {
			l.Skipped++
			continue
		}
		t, ok := e.track(known)
		if !ok {
			t, ok = e.unopened()
		}
		if !ok {
			l.Skipped++
			continue
		}
		if l.Kind == "album" {
			// On a release every title is the song's name alone.
			t.Album, t.Number, t.Title = l.Name, i+1, e.Title
		}
		l.Tracks = append(l.Tracks, t)
	}
	if len(l.Tracks) == 0 {
		return l, errors.New("the link holds no songs that can be played")
	}
	return l, nil
}

// songPage are the pages of single songs outside YouTube.
var (
	songPage = regexp.MustCompile(`^https://(soundcloud\.com/[^/]+/[^/]+(/s-[^/]+)?|api-v2\.soundcloud\.com/tracks/\d+|[^/]+\.bandcamp\.com/track/[^/]+)$`)
	noSong   = regexp.MustCompile(`^https://soundcloud\.com/[^/]+/(tracks|popular-tracks|albums|sets|reposts|likes|spotlight|comments)(/|$)`)
)

// unopened is an entry of a SoundCloud or Bandcamp list. Those say little more
// than where the song is; the rest comes with the download.
func (in *info) unopened() (Track, bool) {
	link, ok := Parse(in.URL)
	if !ok || in.ID == "" || in.Duration > 0 || !songPage.MatchString(link) || noSong.MatchString(link) {
		return Track{}, false
	}
	t := Track{Link: link, Upload: in.Title}
	if t.ID = in.ID; t.Upload == "" {
		t.Upload = link[strings.LastIndex(link, "/")+1:]
	}
	return t, true
}

func (in *info) track(known Artists) (Track, bool) {
	page := in.Page
	if page == "" {
		page = in.URL
	}
	link, ok := Parse(page)
	if !ok || in.Live == "is_live" || in.Live == "is_upcoming" || in.Live == "post_live" || in.Duration <= 0 {
		return Track{}, false
	}
	t := Track{Link: link, Upload: in.Title, Uploader: in.Uploader}
	if t.Uploader == "" {
		t.Uploader = in.Channel
	}
	t.ID, t.Seconds, t.Album, t.Number, t.Cover = in.ID, in.Duration, in.Album, in.Number, in.Thumbnail
	if t.Cover == "" && len(in.Thumbnails) > 0 {
		t.Cover = in.Thumbnails[len(in.Thumbnails)-1].URL
	}
	day := in.Released
	if len(day) != 8 {
		day = in.Uploaded
	}
	if len(day) == 8 {
		t.Date = day[:4] + "-" + day[4:6] + "-" + day[6:]
	}
	if in.Track != "" && len(in.Artists) > 0 {
		t.Title, t.Sure = in.Track, true
		for _, a := range in.Artists {
			t.Artists = append(t.Artists, spelling(a, known))
		}
	} else {
		g := Name(in.Title, t.Uploader, known)
		t.Title, t.Artists, t.Sure, t.Why = g.Title, g.Artists, g.Sure, g.Why
	}
	if len(t.Artists) > 0 {
		t.AlbumArtist = t.Artists[0]
	}
	if in.Duration > 15*60 && t.Sure {
		t.Sure, t.Why = false, "it is longer than 15 minutes, so it may be a mix"
	}
	return t, true
}
