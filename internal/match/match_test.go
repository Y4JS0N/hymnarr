package match

import "testing"

func TestScore(t *testing.T) {
	s := func(sec float64, title string, artists ...string) Song {
		return Song{Title: title, Artists: artists, Seconds: sec}
	}
	for _, c := range []struct {
		name       string
		want, have Song
		same       bool
	}{
		{"exact", s(200, "Hello", "Adele"), s(201, "Hello", "Adele"), true},
		{"feature in title", s(0, "Everyday (feat. Rod Stewart & Miguel)", "A$AP Rocky"), s(0, "Everyday", "ASAP Rocky"), true},
		{"remaster is the same song", s(0, "Heroes - 2017 Remaster", "David Bowie"), s(0, "Heroes", "David Bowie"), true},
		{"youtube upload", s(214, "Blinding Lights", "The Weeknd"), s(216, "The Weeknd - Blinding Lights (Official Audio)", "TheWeekndVEVO"), true},
		{"cyrillic is not dropped", s(0, "Бумеранг", "Второй Ка"), s(0, "Бумеранг", "Второй Ка"), true},
		{"cyrillic differs", s(0, "Хулиган", "Второй Ка"), s(0, "Бумеранг", "Второй Ка"), false},
		{"accents", s(0, "Déjà Vu", "Beyoncé"), s(0, "Deja Vu", "Beyonce"), true},
		{"remix is not the original", s(0, "Traurig - DSTRCT7 Remix", "Aditotoro"), s(0, "Traurig", "Aditotoro"), false},
		{"original is not the remix", s(0, "Traurig", "Aditotoro"), s(0, "Traurig (DSTRCT7 Remix)", "Aditotoro"), false},
		{"same remix", s(0, "Traurig - DSTRCT7 Remix", "Aditotoro"), s(0, "Traurig (DSTRCT7 Remix)", "Aditotoro"), true},
		{"two remixes", s(0, "Stay - Tiesto Remix", "Rihanna"), s(0, "Stay (Branchez Bootleg Remix)", "Rihanna"), false},
		{"sped up", s(0, "METAMORPHOSIS - Sped Up", "INTERWORLD"), s(0, "METAMORPHOSIS", "INTERWORLD"), false},
		{"live album name is fine", s(0, "Live Forever", "Oasis"), s(0, "Live Forever", "Oasis"), true},
		{"live take", s(0, "Wonderwall", "Oasis"), s(0, "Wonderwall (Live at Knebworth)", "Oasis"), false},
		{"other artist", s(0, "Kids", "Old Jim"), s(0, "Kids", "MGMT"), false},
		{"length far off", s(200, "Ghost", "Dead X"), s(3600, "Ghost", "Dead X"), false},
		{"numbered songs", s(219, "Cypher26", "Jule X"), s(242, "Cypher25", "Jule X"), false},
		{"sequel", s(137, "METAMORPHOSIS 2", "INTERWORLD"), s(142, "METAMORPHOSIS", "INTERWORLD"), false},
		{"title of signs only", s(148, "✈", "Janus"), s(143, "Hammer", "Janus"), false},
		{"words after the title", s(198, "Claude's Plan", "Jeff Guo"), s(198, "Claude’s Plan (Lyric Video) Drake’s God’s Plan Parody", "Jeff Guo"), true},
		{"words after the title, other length", s(198, "Claude's Plan", "Jeff Guo"), s(210, "Claude’s Plan Drake’s God’s Plan Parody", "Jeff Guo"), false},
		{"words after the title, other artist", s(198, "Claude's Plan", "Jeff Guo"), s(198, "Claude's Plan Unofficial Music Video", "Dave"), false},
		{"words after the title name a remix", s(198, "Claude's Plan", "Jeff Guo"), s(198, "Claude's Plan Hardstyle Remix", "Jeff Guo"), false},
		{"isrc wins", Song{Title: "A", ISRC: "USUM71703861"}, Song{Title: "B", ISRC: "usum71703861"}, true},
		{"one isrc, two songs", Song{Title: "Starships", Artists: []string{"A"}, ISRC: "X", Seconds: 211}, Song{Title: "Starships", Artists: []string{"B"}, ISRC: "X", Seconds: 166}, false},
	} {
		got := Score(c.want, c.have)
		if (got >= Accept) != c.same {
			t.Errorf("%s: score %.2f, want same=%v", c.name, got, c.same)
		}
	}
}

func TestNear(t *testing.T) {
	want := Song{Title: "SHERIFFLADROGUE - sped up mix", Artists: []string{"voydence"}, Seconds: 96}
	for _, c := range []struct {
		title, artist string
		sec           float64
		ask           bool
	}{
		{"𝐒𝐇𝐄𝐑𝐈𝐅𝐅𝐋𝐀𝐃𝐑𝐎𝐆𝐔𝐄 - (𝐒𝐩𝐞𝐞𝐝 𝐮𝐩)", "Someone", 97, true},
		{"SHERIFFLADROGUE - Remix of three songs [Sped Up]", "Someone", 97, true},
		{"SHERIFFLADROGUE", "voydence", 110, true},
		{"SHERIFFLADROGUE", "Someone", 110, false},
		{"Schweden (Sped Up)", "voydence", 96, false},
	} {
		have := Prepare(Song{Title: c.title, Artists: []string{c.artist}, Seconds: c.sec})
		if s := Prepare(want).Near(have); (s > 0) != c.ask {
			t.Errorf("%s by %s: %.2f, want a question: %v", c.title, c.artist, s, c.ask)
		}
	}
}

func TestBest(t *testing.T) {
	library := []Prepared{
		Prepare(Song{Title: "Traurig (DSTRCT7 Remix)", Artists: []string{"Aditotoro"}}),
		Prepare(Song{Title: "Traurig", Artists: []string{"Aditotoro"}}),
	}
	if i, _ := Best(Song{Title: "Traurig", Artists: []string{"Aditotoro"}}, library); i != 1 {
		t.Errorf("got %d, want the original at 1", i)
	}
	if i, _ := Best(Song{Title: "Froh", Artists: []string{"Aditotoro"}}, library); i != -1 {
		t.Errorf("got %d, want none", i)
	}
}
