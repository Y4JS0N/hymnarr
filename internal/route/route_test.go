package route

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	for address, ok := range map[string]bool{
		"http://gluetun:8888": true, "socks5://me:secret@10.0.0.2:1080": true, "https://p.example.com:443": true,
		"gluetun:8888": false, "http://gluetun": false, "ftp://x:21": false, "http://:80": false, "?": false, "http://me:secret@ho st:1": false,
	} {
		_, err := Check(address)
		if (err == nil) != ok {
			t.Errorf("%s: %v", address, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("the error tells the password: %v", err)
		}
	}
}

func TestThroughTheProxy(t *testing.T) {
	defer Use("")
	asked := ""
	p := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { asked = r.URL.String() }))
	straight := 0
	site := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { straight++ }))
	defer site.Close()
	if err := Use(p.URL); err != nil {
		t.Fatal(err)
	}
	c := Client(2 * time.Second)
	if _, err := c.Get("http://music.example/x"); err != nil || asked != "http://music.example/x" {
		t.Errorf("the proxy was asked for %q, %v", asked, err)
	}
	t.Setenv("HTTPS_PROXY", "http://other:1")
	if e := Env(true); !slices.Contains(e, "https_proxy="+p.URL) || slices.Contains(e, "HTTPS_PROXY=http://other:1") {
		t.Errorf("yt-dlp gets %v", e)
	}
	// A proxy that is down must not lead to a straight connection.
	p.Close()
	if _, err := c.Get("http://music.example/x"); err == nil {
		t.Error("it got through without the proxy")
	}
	if err := Use("nonsense"); err == nil || proxy.Load() == nil {
		t.Error("a bad address must leave the old proxy in place")
	}
	if err := Use(""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(site.URL); err != nil || straight != 1 {
		t.Errorf("straight: %d, %v", straight, err)
	}
}

func TestEnvironment(t *testing.T) {
	defer Use("")
	t.Setenv("SPOTIFY_CLIENT_SECRET", "hush")
	t.Setenv("ALL_PROXY", "socks5://vpn:1080")
	r, _ := http.NewRequest("GET", "http://example.com", nil) // Go looks up HTTPS_PROXY once only
	if u, err := fromEnv(r); err != nil || u.String() != "socks5h://vpn:1080" {
		t.Errorf("Go goes through %v, %v", u, err)
	}
	if err := Use(""); err != nil {
		t.Fatal(err)
	}
	if env := Env(true); !slices.Contains(env, "ALL_PROXY=socks5h://vpn:1080") || slices.Contains(env, "SPOTIFY_CLIENT_SECRET=hush") {
		t.Errorf("online programs get %v", env)
	}
	if env := Env(false); slices.ContainsFunc(env, func(kv string) bool { return strings.Contains(kv, "vpn:1080") }) {
		t.Errorf("offline programs get %v", env)
	}
	if got := Redact("cannot reach socks5h://me:p@ss@vpn:1080 now"); got != "cannot reach socks5h://…@vpn:1080 now" {
		t.Error(got)
	}
}

func TestRedact(t *testing.T) {
	defer Use("")
	if err := Use("http://me:p%2Fw%20d@proxy.example:1"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"http://me:p%2Fw%20d@proxy.example:1 failed", "login me:p/w d refused", "login me:p%2Fw%20d refused"} {
		if got := Redact(s); strings.Contains(got, "p/w d") || strings.Contains(got, "p%2Fw") {
			t.Error(got)
		}
	}
}

// What HolyArrs gives the plugin is not for the programs it starts.
func TestProgramsGetNoToken(t *testing.T) {
	t.Setenv("HOLYARRS_PLUGIN_TOKEN", "word")
	t.Setenv("HOLYARRS_PLUGIN_SETTING_PROXY", "http://me:word@vpn:1")
	t.Setenv("SPOTIFY_CLIENT_SECRET", "word")
	for _, online := range []bool{true, false} {
		if env := strings.Join(Env(online), "\n"); strings.Contains(env, "word") {
			t.Errorf("online %v: %s", online, env)
		}
	}
}
