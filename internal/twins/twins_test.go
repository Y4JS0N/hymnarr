package twins

import (
	"crypto/md5"
	"fmt"
	"testing"

	"github.com/Y4JS0N/hymnarr/internal/library"
)

func file(path, title string, seconds float64, artists ...string) library.File {
	return library.File{Path: path, Title: title, Seconds: seconds, Artists: artists, Size: 5}
}

func TestFind(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b library.File
		same bool
	}{
		{"single and album", file("Tate/greedy/01 greedy.opus", "greedy", 131.9, "Tate"), file("Tate/THINK LATER/02 greedy.opus", "greedy", 129.7, "Tate"), true},
		{"guest named once", file("a/1", "Symphony (feat. Zara Larsson)", 212, "Clean Bandit, Zara Larsson"), file("b/1", "Symphony", 212, "Clean Bandit"), true},
		{"guest before a dash", file("a/1", "Lean On feat. MØ - Remix", 176, "Major Lazer"), file("b/1", "Lean On (Remix)", 176, "Major Lazer"), true},
		{"brackets or dash", file("a/1", "DotA - Radio Edit", 200, "Basshunter"), file("b/1", "Dota (Radio Edit)", 201, "Basshunter"), true},
		{"noise", file("a/1", "Hello (Official Video)", 200, "Adele"), file("b/1", "Hello", 200, "Adele"), true},
		{"longer album", file("P (2015)/04 Lean On.opus", "Lean On", 176, "Major Lazer"), file("P (Extended) (2015)/04 Lean On.opus", "Lean On", 176, "Major Lazer"), true},
		{"two formats in one folder", file("a/10 Song.mp3", "Song", 162, "Band"), file("a/11 Song.opus", "Song", 162, "Band"), true},
		{"length off", file("a/1", "Hello", 200, "Adele"), file("b/1", "Hello", 203.1, "Adele"), false},
		{"length unknown", file("a/1", "Hello", 200, "Adele"), file("b/1", "Hello", 0, "Adele"), false},
		{"both lengths unknown", file("a/1", "Hello", 0, "Adele"), file("b/1", "Hello", 0, "Adele"), false},
		{"other artist", file("a/1", "Judas", 249, "Lady Gaga"), file("b/1", "Judas", 248, "Big Freedia"), false},
		{"instrumental", file("a/1", "Numb (Instrumental)", 200, "Band"), file("b/1", "Numb", 200, "Band"), false},
		{"sped up", file("a/1", "Numb - Sped Up", 200, "Band"), file("b/1", "Numb", 200, "Band"), false},
		{"two remixes", file("a/1", "It's Time (Penguin Prison Remix)", 200, "Band"), file("b/1", "It's Time (JailBreaks Remix)", 200, "Band"), false},
		{"live album", file("Band/Live at Home/1", "Numb", 200, "Band"), file("Band/Studio/1", "Numb", 200, "Band"), false},
		{"sung anew", file("a/1", "Welcome To New York", 212, "Taylor Swift"), file("b/1", "Welcome To New York (Taylor's Version)", 212, "Taylor Swift"), false},
		{"sung with someone", file("a/1", "Easy On Me", 224, "Adele"), file("b/1", "Easy On Me (With Chris Stapleton)", 224, "Adele"), false},
		{"with is part of the title", file("a/1", "Dancing With The Devil", 200, "Band"), file("b/1", "Dancing With A Stranger", 200, "Band"), false},
		{"demo", file("a/1", "Blue Gangsta", 254, "Michael Jackson"), file("b/1", "Blue Gangsta (Original Version)", 257, "Michael Jackson"), false},
		{"clean", file("a/1", "Psst! (Clean)", 254, "Band"), file("b/1", "Psst! (Explicit)", 254, "Band"), false},
		{"clean in Spanish", file("a/1", "Psst! (Versión Limpia)", 254, "Band"), file("b/1", "Psst! (Explicit)", 254, "Band"), false},
		{"clean in Portuguese", file("a/1", "Psst! (Versão Limpa 2019)", 254, "Band"), file("b/1", "Psst!", 254, "Band"), false},
		{"both clean", file("a/1", "Psst! (Versión Limpia)", 254, "Band"), file("b/1", "Psst! (Versión Limpia)", 254, "Band"), true},
		{"noise in Spanish", file("a/1", "Hello (Versión del Álbum)", 200, "Adele"), file("b/1", "Hello", 200, "Adele"), true},
		{"two songs of one album", file("a/14 The Greatest.mp3", "The Greatest", 210, "Sia"), file("a/19 The Greatest.mp3", "The Greatest (feat. Kendrick Lamar)", 210, "Sia"), false},
	} {
		if got := Find([]library.File{c.a, c.b}); (len(got) == 1) != c.same {
			t.Errorf("%s: %+v, want same=%v", c.name, got, c.same)
		}
	}
}

// Whole albums carry the name of a website as their ISRC.
func TestISRC(t *testing.T) {
	a, b := file("a/1", "Intro", 100, "Lorde"), file("b/1", "Intro", 100, "Robin Schulz")
	a.ISRC, b.ISRC = "WEBSITE", "WEBSITE"
	if got := Find([]library.File{a, b}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestGroup(t *testing.T) {
	got := Find([]library.File{
		file("z/1", "Song", 104, "Band"), file("c/1", "Song", 100, "Band"), file("a/1", "Song", 102, "Band"), file("b/1", "Song", 103, "Band"),
	})
	if len(got) != 1 || len(got[0].Files) != 3 || got[0].Files[0] != (File{Path: "a/1", Seconds: 102, Size: 5}) || got[0].Files[2].Path != "c/1" {
		t.Errorf("lengths crept up, or the order is off: %+v", got)
	}
}

// The work is counted, not timed, so a busy machine does not fail the test.
func TestLarge(t *testing.T) {
	var files []library.File
	for i := range 10_000 {
		title := fmt.Sprintf("Song %d", i)
		if i%50 == 0 {
			title = "Intro" // 200 of these, by different artists
		}
		files = append(files, file(fmt.Sprintf("a/%d", i), title, 60+float64(i%200), fmt.Sprintf("%x", md5.Sum([]byte{byte(i), byte(i >> 8)}))))
	}
	for i := 1; i <= 300; i++ {
		f := files[i]
		f.Path = "b" + f.Path
		files = append(files, f)
	}
	groups, compared := find(files)
	if len(groups) != 300 {
		t.Errorf("%d groups, want 300", len(groups))
	}
	if compared > 2*len(files) {
		t.Errorf("%d files took %d comparisons", len(files), compared)
	}
}
