package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Y4JS0N/hymnarr/internal/desk"
	"github.com/Y4JS0N/hymnarr/internal/playlist"
	"github.com/Y4JS0N/hymnarr/internal/work"
)

func TestFiles(t *testing.T) {
	p := &plugin{home: work.Home{Shared: t.TempDir()}}
	for _, f := range []string{"index.html", "app.js", "style.css"} {
		if code, b := p.file(f); code != 200 || len(b) == 0 {
			t.Errorf("%s: %d", f, code)
		}
	}
	for _, f := range []string{"", "main.go", "../main.go", "status", "x/y"} {
		if code, _ := p.file(f); code == 200 && f != "status" {
			t.Errorf("%q was handed out", f)
		}
	}
}

func TestStatus(t *testing.T) {
	p := &plugin{home: work.Home{Shared: t.TempDir()}}
	s := desk.Status{Version: "7", Doing: "</script>"}
	if err := desk.Publish(p.home.Shared, &s); err != nil {
		t.Fatal(err)
	}
	if _, b := p.file("status/7.1.js"); !strings.HasPrefix(string(b), "page.same(") {
		t.Errorf("got %s", b)
	}
	if _, b := p.file("status/6.2.js"); !strings.HasPrefix(string(b), "page.show(") || strings.Contains(string(b), "</script>") {
		t.Errorf("got %s", b)
	}
	if _, b := (&plugin{}).file("status/0.1.js"); string(b) != `page.trouble("no folder");` {
		t.Errorf("got %s", b)
	}
}

// The page says what keeps the work from moving here.
func TestWhyTheWorkCannotMove(t *testing.T) {
	p := &plugin{home: work.Home{Shared: t.TempDir(), Music: t.TempDir()}}
	for want, s := range map[string]desk.Status{"offer": {Moves: true}, "stays": {Stays: true}, "old": {}, "now": {Moved: true}} {
		s.Version = "1"
		if got := p.move(&s); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The helper must not go on without a proxy it was never told of, unnoticed.
func TestUnsavedSettings(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "desk")
	p := &plugin{home: work.Home{Shared: folder}, settings: desk.Settings{Proxy: "http://vpn:8888"}}
	if _, b := p.file("status/0.1.js"); string(b) != `page.trouble("unsaved");` {
		t.Errorf("got %s", b)
	}
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, b := p.file("status/0.2.js"); !strings.HasPrefix(string(b), "page.show(") {
		t.Errorf("got %s", b)
	}
	if s, found, err := desk.ReadSettings(folder); err != nil || !found || s.Proxy != "http://vpn:8888" {
		t.Errorf("%v %v", found, err)
	}
}

func TestNote(t *testing.T) {
	p := &plugin{home: work.Home{Shared: t.TempDir()}}
	send := func(text string) string {
		_, b := p.file("note/" + base64.RawURLEncoding.EncodeToString([]byte(text)) + ".js")
		return string(b)
	}
	if got := send(`{"id":"abcdefgh","do":"add","link":"https://youtu.be/x","name":"Über"}`); strings.Contains(got, "error") {
		t.Error(got)
	}
	for _, bad := range []string{`{"id":"../../x","do":"add"}`, `{`, `{"do":"add"}`} {
		if got := send(bad); !strings.Contains(got, "error") {
			t.Errorf("%s was accepted", bad)
		}
	}
	n := 0
	if err := desk.Take(p.home.Shared, func(id string, a playlist.Ask, err error) {
		n++
		if id != "abcdefgh" || a.Name != "Über" || err != nil {
			t.Errorf("%s %+v %v", id, a, err)
		}
	}); err != nil || n != 1 {
		t.Errorf("%d notes, %v", n, err)
	}
}

// An older HolyArrs refuses the sidebar; then one file is asked for.
func TestServe(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	puts := 0
	jobs := make(chan string, 1)
	jobs <- `{"id":"j1","op":"file","payload":{"path":"index.html"}}`
	answer := make(chan string, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		switch r.Method {
		case "PUT":
			if puts++; strings.Contains(string(b), "sidebar") {
				w.WriteHeader(400)
			}
		case "GET":
			select {
			case j := <-jobs:
				_, _ = w.Write([]byte(j))
			case <-r.Context().Done():
			}
		case "POST":
			answer <- string(b)
			stop()
		}
	}))
	defer s.Close()
	(&plugin{target: s.URL, token: "key", http: s.Client()}).serve(ctx)
	var a struct {
		Job  string `json:"job"`
		Data struct {
			Status int    `json:"status"`
			Body   []byte `json:"body"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(<-answer), &a); err != nil || a.Job != "j1" || a.Data.Status != 200 || !strings.Contains(string(a.Data.Body), "<html") {
		t.Errorf("%+v %v", a, err)
	}
	if puts != 2 {
		t.Errorf("the page was declared %d times", puts)
	}
}

func TestSettings(t *testing.T) {
	env := map[string]string{"PROXY": " http://vpn:8888 ", "LIMIT": "5", "PAUSE": "x"}
	get := func(k string) (string, bool) {
		v, ok := env[strings.TrimPrefix(k, "HOLYARRS_PLUGIN_SETTING_")]
		return v, ok
	}
	if s := settings(get); s != (desk.Settings{Proxy: "http://vpn:8888", Limit: 5, Pause: 20, Hours: 24}) {
		t.Errorf("%+v", s)
	}
	env["PROXY"] = ""
	if s := settings(get); s.Proxy != "" {
		t.Errorf("%+v", s)
	}
	delete(env, "PROXY") // HolyArrs could not open it
	if s := settings(get); s.Proxy == "" {
		t.Error("a lost proxy must not become a straight connection")
	}
}

// While HolyArrs refuses or talks nonsense the page is not given up.
func TestPollGoesOnAfterErrors(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch asked++; {
		case r.Method == "POST":
			stop()
		case asked == 1:
			w.WriteHeader(401)
		default:
			_, _ = w.Write([]byte(`{"id":"j1","op":"file","payload":{"path":"index.html"}}`))
		}
	}))
	defer s.Close()
	(&plugin{target: s.URL, token: "key", http: s.Client()}).poll(ctx)
	if asked != 3 {
		t.Errorf("asked %d times", asked)
	}
}

// The page translates messages by their exact words, so those must not change alone.
func TestMessagesOfThePage(t *testing.T) {
	var code strings.Builder
	for _, dir := range []string{"internal", "cmd"} {
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				b, _ := os.ReadFile(path)
				code.Write(b)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	words, err := os.ReadFile("web/words.js")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?m)^      '([^']+)': '`).FindAllStringSubmatch(string(words), -1)
	if len(found) < 10 {
		t.Fatalf("found only %d messages", len(found))
	}
	for _, m := range found {
		if !strings.Contains(code.String(), `"`+m[1]+`"`) {
			t.Errorf("nothing says %q any more", m[1])
		}
	}
}

// HolyArrs lists no plugin whose texts are longer than this.
func TestManifestFits(t *testing.T) {
	b, err := os.ReadFile("holyarrs-plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for key, most := range map[string]int{"description": 160, "long_description": 2000, "whats_new": 300} {
		if text, _ := m[key].(string); text == "" || utf8.RuneCountInString(text) > most {
			t.Errorf("%s has %d characters, the most is %d", key, utf8.RuneCountInString(text), most)
		}
	}
}
