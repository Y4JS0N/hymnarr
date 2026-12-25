package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/match"
	"github.com/Y4JS0N/holyarrs-music-links/internal/route"
	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
	"github.com/Y4JS0N/holyarrs-music-links/internal/ytmusic"
)

// Getter downloads songs with yt-dlp and ffmpeg, which must be on the PATH.
type Getter struct {
	HTTP   *http.Client
	Search Searcher
	Tagger string // path of tag.py
	Lyrics string // LRCLIB address; empty means the public one
	// Genres names the genres of a song; it may be nil.
	Genres func(ctx context.Context, t spotify.Track) []string
}

// Report says what was done for one song.
type Report struct {
	Path   string   `json:"path"`
	Source Found    `json:"source"`
	Gain   float64  `json:"gain_db"`
	Lyrics string   `json:"lyrics"` // synced, plain or none
	Genres []string `json:"genres,omitempty"`
	Notes  []string `json:"notes,omitempty"`
}

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// Get finds, downloads and tags one song inside dir. A missing cover or
// missing lyrics is a note; anything wrong with the audio is an error.
func (g *Getter) Get(ctx context.Context, t spotify.Track, dir string, not ...string) (Report, error) {
	found, err := Find(ctx, g.Search, match.Song{Title: t.Title, Artists: t.Artists, Seconds: t.Seconds, ISRC: t.ISRC}, not...)
	r := Report{Source: found}
	if err != nil {
		return r, err
	}
	return g.from(ctx, r, t, dir)
}

// GetPicked downloads the upload a person picked for the song.
func (g *Getter) GetPicked(ctx context.Context, t spotify.Track, id, dir string) (Report, error) {
	return g.from(ctx, Report{Source: Found{Result: ytmusic.Result{ID: id}, Score: 1}}, t, dir)
}

func (g *Getter) from(ctx context.Context, r Report, t spotify.Track, dir string) (Report, error) {
	found := r.Source
	if !videoID.MatchString(found.ID) {
		return r, errors.New("YouTube gave an unusable video id")
	}
	link := "https://music.youtube.com/watch?v=" + found.ID
	return g.finish(ctx, r, dir, link, func(work string) (spotify.Track, float64, error) {
		if found.Seconds == 0 {
			data, err := os.ReadFile(filepath.Join(work, "song.info.json"))
			if err != nil {
				return t, 0, err
			}
			full, err := upload.One(data, nil)
			return t, full.Seconds, err
		}
		return t, found.Seconds, nil
	})
}

// GetUpload downloads exactly the upload behind the link and never looks for
// another one: someone chose this remix. Unless a person has already said what
// the song is, its names are read again from the upload's full details, which
// say more than a playlist does.
func (g *Getter) GetUpload(ctx context.Context, t upload.Track, checked bool, known upload.Artists, dir string) (upload.Track, Report, error) {
	link, ok := upload.Parse(t.Link)
	if !ok {
		return t, Report{}, errors.New("not a link to an upload")
	}
	r, err := g.finish(ctx, Report{}, dir, link, func(work string) (spotify.Track, float64, error) {
		data, err := os.ReadFile(filepath.Join(work, "song.info.json"))
		if err != nil {
			return t.Track, 0, err
		}
		full, err := upload.One(data, known)
		if err != nil {
			return t.Track, 0, err
		}
		switch {
		case checked:
			if t.Cover == "" {
				t.Cover = full.Cover
			}
			if t.Date == "" {
				t.Date = full.Date
			}
		default:
			if t.Number > 0 && t.Album != "" { // the place on the album it was read from
				full.Album, full.Number = t.Album, t.Number
			}
			t = full
		}
		t.Seconds = full.Seconds
		return t.Track, full.Seconds, nil
	})
	r.Source = Found{Result: ytmusic.Result{ID: t.ID, Title: t.Upload, Artists: []string{t.Uploader}, Seconds: t.Seconds, Video: true}, Score: 1}
	return t, r, err
}

// Rename changes the names in a song's tags and leaves the rest as it is.
func (g *Getter) Rename(ctx context.Context, file string, t spotify.Track) error {
	job, _ := json.Marshal(map[string]any{"file": file, "track": t, "names_only": true})
	_, err := run(ctx, "python3", g.Tagger, string(job))
	return err
}

// finish downloads the link, checks the sound and files it. describe names the
// song once the download is there, and says how long it must be.
func (g *Getter) finish(ctx context.Context, r Report, dir, link string, describe func(work string) (spotify.Track, float64, error)) (Report, error) {
	work, err := os.MkdirTemp(dir, ".get-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(work)
	if _, err := run(ctx, "yt-dlp", "--ignore-config", "--no-playlist", "--no-progress", "--quiet", "--no-warnings",
		"-f", "bestaudio[acodec=opus]/bestaudio", "-x", "--audio-format", "opus", "--write-info-json",
		"-o", filepath.Join(work, "song.%(ext)s"), "--", link); err != nil {
		return r, fmt.Errorf("download: %w", upload.Reason(err.Error()))
	}
	t, expected, err := describe(work)
	if err != nil {
		return r, fmt.Errorf("details: %w", err)
	}
	if strings.TrimSpace(t.Title) == "" || len(t.Artists) == 0 {
		return r, errors.New("the song has no title or no artist")
	}
	song := filepath.Join(work, "song.opus")
	seconds, err := duration(ctx, song)
	if err != nil {
		return r, fmt.Errorf("the download is not playable audio: %w", err)
	}
	// YouTube sometimes serves a cut or a preview. The site promised a length.
	if math.Abs(seconds-expected) > 5 {
		return r, fmt.Errorf("the download is %.0f seconds long, expected %.0f", seconds, expected)
	}
	if r.Gain, err = gain(ctx, song); err != nil {
		return r, fmt.Errorf("volume: %w", err)
	}
	cover := ""
	if t.Cover != "" {
		cover = filepath.Join(work, "cover.jpg")
		if err := g.cover(ctx, t.Cover, cover); err != nil {
			cover = ""
			r.Notes = append(r.Notes, "no cover: "+err.Error())
		}
	}
	text, kind, err := g.lyrics(ctx, t)
	if err != nil {
		r.Notes = append(r.Notes, "no lyrics: "+err.Error())
	}
	r.Lyrics = kind
	if g.Genres != nil {
		r.Genres = g.Genres(ctx, t)
	}
	job, _ := json.Marshal(map[string]any{"genres": r.Genres, "file": song, "cover": cover, "lyrics": text, "gain": r.Gain, "source": link, "track": t})
	if _, err := run(ctx, "python3", g.Tagger, string(job)); err != nil {
		return r, fmt.Errorf("tags: %w", err)
	}
	r.Path = filepath.Join(dir, FileName(strings.Join(t.Artists, ", ")+" - "+t.Title)+".opus")
	// Link fails when the name is taken, so an older file is never replaced.
	if err := os.Link(song, r.Path); err != nil {
		r.Path = ""
		return r, errors.New("a file with this name is already there")
	}
	return r, nil
}

// cover saves a picture as a square JPEG. Video pictures are wide: the middle
// is the album art on releases, and the subject on most others.
func (g *Getter) cover(ctx context.Context, from, to string) error {
	raw := to + ".raw"
	if err := g.save(ctx, from, raw); err != nil {
		return err
	}
	_, err := run(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", raw, "-frames:v", "1",
		"-vf", "crop='min(iw,ih)':'min(iw,ih)',scale='min(1000,iw)':-1", "-q:v", "3", to)
	return err
}

var unsafe = regexp.MustCompile(`[\\/<>:"?*|\x00-\x1f]`)

// FileName makes a name every disk and Windows share accepts.
func FileName(s string) string {
	s = strings.TrimSpace(unsafe.ReplaceAllString(s, "_"))
	for len(s) > 180 {
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	s = strings.TrimRight(s, ". ")
	if strings.HasPrefix(s, ".") {
		s = "_" + s[1:]
	}
	if s == "" {
		return "_"
	}
	return s
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = route.Env()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		return "", fmt.Errorf("%s: %s", name, lines[len(lines)-1])
	}
	return string(out) + stderr.String(), nil
}

func duration(ctx context.Context, file string) (float64, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", file)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(out), 64)
}

var loudness = regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`)

// gain is how far the song is from -23 LUFS, the level Opus tags refer to.
func gain(ctx context.Context, file string) (float64, error) {
	out, err := run(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-i", file, "-map", "0:a:0", "-af", "ebur128=framelog=quiet", "-f", "null", "-")
	if err != nil {
		return 0, err
	}
	all := loudness.FindAllStringSubmatch(out, -1)
	if len(all) == 0 {
		return 0, errors.New("ffmpeg gave no loudness")
	}
	v, err := strconv.ParseFloat(all[len(all)-1][1], 64)
	return -23 - v, err
}

func (g *Getter) save(ctx context.Context, from, to string) error {
	res, err := g.open(ctx, from)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, 10<<20))
	return errors.Join(err, f.Close())
}

func (g *Getter) open(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "holyarrs-music-links (https://github.com/Y4JS0N/holyarrs-music-links)")
	res, err := g.HTTP.Do(req)
	if err != nil {
		return nil, errors.New("not reachable")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("answered %d", res.StatusCode)
	}
	return res, nil
}

func (g *Getter) lyrics(ctx context.Context, t spotify.Track) (text, kind string, err error) {
	base := g.Lyrics
	if base == "" {
		base = "https://lrclib.net"
	}
	if len(t.Artists) == 0 {
		return "", "none", nil
	}
	q := url.Values{"track_name": {t.Title}, "artist_name": {t.Artists[0]}, "album_name": {t.Album}, "duration": {strconv.Itoa(int(math.Round(t.Seconds)))}}
	res, err := g.open(ctx, base+"/api/get?"+q.Encode())
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			err = nil // most small artists have none
		}
		return "", "none", err
	}
	defer res.Body.Close()
	var l struct {
		Synced string `json:"syncedLyrics"`
		Plain  string `json:"plainLyrics"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&l); err != nil {
		return "", "none", err
	}
	switch {
	case l.Synced != "":
		return l.Synced, "synced", nil
	case l.Plain != "":
		return l.Plain, "plain", nil
	}
	return "", "none", nil
}
