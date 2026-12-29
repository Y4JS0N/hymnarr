package brainz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Y4JS0N/hymnarr/internal/match"
)

func recording(id string, ms int, codes string) string {
	return fmt.Sprintf(`{"id":%q,"length":%d,"isrcs":[%s]}`, id, ms, codes)
}

func TestOneRecordingMustFit(t *testing.T) {
	const codes = `"AABBB2600001","AABBB2600002"`
	for _, c := range []struct {
		what, body, want string
		status           int
		seconds          float64
	}{
		{"one fits", recording("one", 201000, codes), "one", 200, 200},
		{"two codes in one, only one is as long", recording("one", 201000, codes) + "," + recording("two", 300000, codes), "one", 200, 200},
		{"two are as long", recording("one", 201000, codes) + "," + recording("two", 199000, codes), "", 200, 200},
		{"another may be as long", recording("one", 201000, codes) + `,{"id":"two","length":null}`, "", 200, 200},
		{"no length", `{"id":"one","length":null}`, "", 200, 200},
		{"wrong length", recording("one", 230000, codes), "", 200, 200},
		{"a video", `{"id":"one","length":200000,"video":true}`, "", 200, 200},
		{"not known there", "", "", 404, 200},
	} {
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/ws/2/isrc/AABBB2600001" || !strings.HasPrefix(r.UserAgent(), "hymnarr") {
				t.Errorf("asked for %s as %s", r.URL, r.UserAgent())
			}
			w.WriteHeader(c.status)
			fmt.Fprintf(w, `{"recordings":[%s]}`, c.body)
		}))
		client := &Client{HTTP: site.Client(), Base: site.URL, Pause: time.Microsecond}
		got, err := client.Of(context.Background(), match.Song{ISRC: "aa-bbb-26-00001", Seconds: c.seconds})
		site.Close()
		if err != nil || got.ID != c.want || c.want != "" && len(got.Codes) != 2 {
			t.Errorf("%s: %+v, %v", c.what, got, err)
		}
	}
}

func TestOnlyAskedWhenItCanHelp(t *testing.T) {
	c := &Client{} // would panic when asked
	for _, s := range []match.Song{{Seconds: 200}, {ISRC: "PMEDIA", Seconds: 200}, {ISRC: "../../../x", Seconds: 200}, {ISRC: "AABBB2600001"}} {
		if got, err := c.Of(context.Background(), s); got.ID != "" || err != nil {
			t.Errorf("%+v: %+v, %v", s, got, err)
		}
	}
}

func TestGivesUpWhenRefused(t *testing.T) {
	asked, refuse := 0, true
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked++; refuse {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `{"recordings":[`+recording("one", 200000, "")+`]}`)
	}))
	defer site.Close()
	c := &Client{HTTP: site.Client(), Base: site.URL, Pause: time.Microsecond}
	want := match.Song{ISRC: "AABBB2600001", Seconds: 200}
	of := func() (string, error) { r, err := c.Of(context.Background(), want); return r.ID, err }
	of()
	of()
	refuse = false
	if id, err := of(); id != "one" || err != nil { // an answer starts the count anew
		t.Fatal(id, err)
	}
	refuse, asked = true, 0
	of()
	of()
	if _, err := of(); !errors.Is(err, ErrAway) || asked != 6 {
		t.Fatalf("asked %d times: %v", asked, err)
	}
	if _, err := of(); !errors.Is(err, ErrAway) || asked != 6 {
		t.Fatalf("asked again, %d times: %v", asked, err)
	}
	// A run that is stopped does not wait.
	ctx, stop := context.WithCancel(context.Background())
	stop()
	slow := &Client{HTTP: site.Client(), Base: site.URL, Pause: time.Hour, last: time.Now()}
	if _, err := slow.Of(ctx, want); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
