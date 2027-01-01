package match

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func table(t *testing.T, name string) (rows [][]string) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(b)) {
		rows = append(rows, strings.Split(strings.TrimSuffix(l, "\n"), "\t"))
	}
	if len(rows) < 50 {
		t.Fatalf("%s has only %d lines", name, len(rows))
	}
	return rows
}

func seconds(t *testing.T, s string) float64 {
	t.Helper()
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Real names of songs, most of them with words or signs that also name a
// version, are still the same song in the ways uploads and files write them.
func TestRealTitles(t *testing.T) {
	rows := table(t, "titles.tsv")
	const parts = 8
	for k := range parts {
		t.Run(strconv.Itoa(k), func(t *testing.T) {
			t.Parallel()
			for i := k; i < len(rows); i += parts {
				writtenBy(t, rows[i])
			}
		})
	}
}

func writtenBy(t *testing.T, r []string) {
	t.Helper()
	artist, title, length := r[0], r[1], seconds(t, r[2])
	the := "The " + strings.TrimPrefix(artist, "The ")
	for _, c := range []struct{ title, by, artist string }{
		{artist + " - " + title, artist, artist},
		{artist + " - " + title, artist + " & Zed Quux", artist},
		{strings.TrimPrefix(artist, "The ") + " - " + title, the, the},
		{artist + ` - "` + title + `"`, artist, artist},
		{artist + " - " + title + " (Official Video)", artist, artist},
		{artist + " - " + title + " [Official Video]", artist, artist},
		{artist + ": " + title + " - 2011 Remaster", artist, artist},
	} {
		as, plain := Prepare(Song{Title: c.title, Artists: []string{c.by}, Seconds: length}), Prepare(Song{Title: title, Artists: []string{c.artist}, Seconds: length})
		if s := as.Score(plain); s < Accept {
			t.Errorf("wanted %q by %s, have %q by %s: %.2f", c.title, c.by, title, c.artist, s)
		}
		if s := plain.Score(as); s < Accept {
			t.Errorf("wanted %q by %s, have %q by %s: %.2f", title, c.artist, c.title, c.by, s)
		}
	}
}

// Real songs that look alike and are two recordings.
func TestRealDifferences(t *testing.T) {
	for _, r := range table(t, "different.tsv") {
		a := Song{Title: r[1], Artists: r[:1], Seconds: seconds(t, r[2])}
		b := Song{Title: r[3], Artists: r[:1], Seconds: seconds(t, r[4])}
		if s := Score(a, b); s >= Accept {
			t.Errorf("%s: %q and %q: %.2f", r[0], a.Title, b.Title, s)
		}
	}
}
