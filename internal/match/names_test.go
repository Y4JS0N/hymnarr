package match

import (
	"strings"
	"testing"
)

// Names that are easily folded too far, or not far enough. The lengths are
// unknown, the same, and ten seconds apart.
func TestSmallDifferences(t *testing.T) {
	const never, always, sameLength = "never", "always", "same length"
	for _, c := range []struct{ a, b, same string }{
		{"Thing", "Thin", never},
		{"Poet", "Pot", never},
		{"Guest", "Gust", never},
		{"Toe", "To", never},
		{"Mourning", "Morning", sameLength},
		{"Fourth", "Forth", sameLength},
		{"Good Mourning World", "Good Morning World", sameLength},
		{"Raisin", "Raising", sameLength},
		{"Begin", "Being", never},
		{"Within", "Wishing", never},
		{"****", "Love", never},
		{"**** You", "Miss You", never},
		{"Pure Whisperin", "Pure Whispering", always},
		{"Für immer & ewig", "Fur immer und ewig", always},
		{"Für immer & ewig", "Fuer immer und ewig", always},
		{"Für immer Pt. 2", "Fur immer Part 2", always},
		{"Das schöne Mädchen", "Schone Madchen", always},
		{"Rivers", "Rivers 4K", always},
		{"Rivers (Slowed)", "Rivers (Slowed) 4K", always},
		{"Rivers (Slowed + Reverb)", "Rivers (Slowed and Reverb)", always},
		{"Rivers (Marlo & Tim Remix)", "Rivers (Marlo and Tim Remix)", always},
		{"Rivers (Live at Old Hall)", "Rivers (Live from the Old Hall)", always},
		{"Stick Around Here", "Stuck Around Here", sameLength},
		{"Plan A", "Plan", never},
		{"Vitamin N", "Vitamin", never},
		{"The Beginning", "A Beginning", sameLength},
		{"The Beginning", "Beginning", always},
		{"And I Miss Her", "I Miss Her", sameLength},
		{"Never Quit The Music", "Never Quit", never},
		{"Part of Me", "Of Me", never},
		{"Never Quit Official Music Video", "Never Quit", sameLength},
		{"Favourite Neighbours", "Favorite Neighbors", always},
		{"Livin Easy", "Living Easy", always},
		{"Goin' Home", "Going Home", always},
		{"Rock'n'Roll Kid", "Rock & Roll Kid", always},
		{"Rock 'N Roll Kid", "Rock and Roll Kid", always},
		{"Rock n Roll Kid", "Rock and Roll Kid", always},
		{"Ma\u0308dchen", "Maedchen", always},
		{"Some Long Title Part 2", "Some Long Title 2", always},
		{"Sh*t's Easy", "Shit's Easy", always},
		{"حَبِيبِي", "حبيبي", always},
		{"✈ (Remix)", "✈", never},
		{"??? (Karaoke)", "???", never},
		{"✈ (Remix)", "✈ - Remix", always},
		{"Rivers (Марло Remix)", "Rivers (Карло Remix)", never},
	} {
		for _, p := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			for _, sec := range [][2]float64{{0, 0}, {200, 200}, {200, 210}} {
				a := Song{Title: p[0], Artists: []string{"The Band"}, Seconds: sec[0]}
				b := Song{Title: p[1], Artists: []string{"The Band"}, Seconds: sec[1]}
				want := c.same == always || c.same == sameLength && sec[1] == 200
				if s := Score(a, b); (s >= Accept) != want {
					t.Errorf("%q and %q, lengths %v: %.2f, want same=%v", p[0], p[1], sec, s, want)
				}
			}
		}
	}
}

// Channels put words around the name of a band.
func TestChannels(t *testing.T) {
	for _, c := range []struct{ want, have string }{
		{"The Someones", "The Someones - Topic"}, {"The Someones", "The Someones Official"},
		{"The Someones", "TheSomeonesVEVO"}, {"The Someones", "SomeonesVEVO"}, {"The Someones", "Someones - Topic"},
		{"Someones", "The Someones - Topic"}, {"The Someones", "The Someones Official Music"},
		{"Someone & Other", "Someone - Topic"}, {"Someone, Other", "SomeoneVEVO"},
		{"The Someones", "TheSomeonesOfficial"}, {"Someone", "SomeoneMusic"}, {"Someone and Other", "Someone"},
	} {
		for _, sec := range []float64{0, 200, 212} {
			s := Score(Song{Title: "Closer", Artists: []string{c.want}, Seconds: 200}, Song{Title: "Closer", Artists: []string{c.have}, Seconds: sec})
			if s < Accept {
				t.Errorf("%s and %s, %.0f seconds: %.2f", c.want, c.have, sec, s)
			}
		}
	}
	// Nothing speaks against a part of the name if the length is unknown.
	if s := Score(Song{Title: "Closer", Artists: []string{"Marla and the Pearls"}}, Song{Title: "Closer", Artists: []string{"Marla"}}); s < Accept {
		t.Errorf("shorter name, no length: %.2f", s)
	}
}

// The upload has the artist in front of the title.
func TestArtistInTitle(t *testing.T) {
	for _, c := range []struct{ artist, want, have string }{
		{"Level 5", "Livin' Easy", "Level 5 Living Easy"},
		{"Level 5", "All My Rivers", "Level 5 All My Rivers Official Video"},
		{"The Band", "Livin' Easy", "The Band Living Easy"},
		{"The Band", "Rock and Roll Kid", "The Band Rock'n'Roll Kid"},
		{"The Band", "Being Alone", "The Band Bein' Alone"},
		{"The Band", "Fuer Immer", "The Band Für Immer"},
		{"The Band", "Fur Immer", "The Band - Für Immer"},
		{"The Band", "The Band - Fuer Immer", "Für Immer"},
		{"The Band", "The Band: Fuer Immer", "Für Immer"},
		{"The Band", "Never Die HD", "Never Die"},
		{"The BandOfficial", "The Band - Never Die HD", "Never Die"},
		{"The Band", "The Band - Live at Old Hall", "The Band (Live at Old Hall)"},
	} {
		s := Score(Song{Title: c.want, Artists: []string{c.artist}, Seconds: 200}, Song{Title: c.have, Artists: []string{c.artist}, Seconds: 201})
		if s < Accept {
			t.Errorf("%s: %.2f", c.have, s)
		}
	}
}

func TestEmptyCode(t *testing.T) {
	if s := Score(Song{Title: "Rivers", ISRC: "-"}, Song{Title: "Mountains", ISRC: "-"}); s >= Accept {
		t.Errorf("a dash is no code: %.2f", s)
	}
}

// A channel may be called after the kind of version it makes.
func TestVersionChannels(t *testing.T) {
	for _, c := range []struct{ title, channel string }{
		{"Karaoke - The Someones - Closer", "Karaoke Channel"},
		{"Instrumental - The Someones - Closer", "Instrumental Music"},
		{"Nightcore - The Someones - Closer", "Nightcore Music"},
		{"Closer", "The Someones Karaoke"},
		{"Closer", "Karaoke The Someones"},
		{"Closer", "The Someones Nightcore"},
	} {
		s := Score(Song{Title: "Closer", Artists: []string{"The Someones"}, Seconds: 200}, Song{Title: c.title, Artists: []string{c.channel}, Seconds: 200})
		if s >= Accept {
			t.Errorf("%s: %.2f", c.title, s)
		}
	}
}

// "Kings of Marlo" are not Marlo, whether or not the title names them.
func TestPartOfAName(t *testing.T) {
	want := Song{Title: "Closer", Artists: []string{"Marlo"}, Seconds: 200}
	if s := Score(want, Song{Title: "Kings of Marlo - Closer", Artists: []string{"Kings of Marlo"}, Seconds: 210}); s >= Accept {
		t.Errorf("another artist: %.2f", s)
	}
	if s := Score(want, Song{Title: "Marlo - Closer", Artists: []string{"Kings of Marlo"}, Seconds: 210}); s < Accept {
		t.Errorf("the title says it: %.2f", s)
	}
}

// A song by such a channel is still the same song as itself.
func TestVersionChannelItself(t *testing.T) {
	a := Song{Title: "Closer", Artists: []string{"Someones Karaoke"}, Seconds: 200}
	if s := Score(a, a); s < Accept {
		t.Errorf("%.2f", s)
	}
}

// The title may say what the channel's name says.
func TestVersionInTitleAndChannel(t *testing.T) {
	for _, c := range []struct{ title, one, other string }{
		{"Closer (Karaoke Version)", "Sing Someones", "Sing Someones Karaoke"},
		{"Closer (Nightcore)", "Someones", "Someones Nightcore"},
	} {
		a := Song{Title: c.title, Artists: []string{c.one}, Seconds: 200}
		b := Song{Title: c.title, Artists: []string{c.other}, Seconds: 200}
		if x, y := Score(a, b), Score(b, a); x < Accept || y < Accept {
			t.Errorf("%s: %.2f and %.2f", c.title, x, y)
		}
	}
}

// Acts named after the artist do not say in each title that it is a cover.
func TestActsNamedAfterTheArtist(t *testing.T) {
	want := Song{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}
	for _, act := range []string{"Marla Tribute Band", "Piano Tribute to Marla", "Marla Cover Band", "Marla Covers", "Sped Up Marla", "Marla 8D", "Karaokes Marla", "Marla Slowed"} {
		have := Song{Title: "Closer", Artists: []string{act}, Seconds: 200}
		if s := Score(want, have); s >= Accept {
			t.Errorf("%s counts as Marla: %.2f", act, s)
		}
		both := have
		if both.Artists = []string{"Marla", act}; Score(want, both) >= Accept {
			t.Errorf("Marla and %s count as Marla", act)
		}
		titled := Song{Title: "Marla - Closer", Artists: []string{"Piano Tribute Players"}, Seconds: 200}
		if Score(want, titled) >= Accept {
			t.Error("a tribute act that names Marla in the title counts as Marla")
		}
		if Score(have, want) >= Accept {
			t.Errorf("Marla counts as %s", act)
		}
		if s := Score(have, have); s < Accept {
			t.Errorf("%s is not itself: %.2f", act, s)
		}
	}
	for _, c := range [][2]Song{
		{{Title: "Closer (Sped Up)", Artists: []string{"Marla"}, Seconds: 160}, {Title: "Closer (Sped Up)", Artists: []string{"Marla", "Sped Up Songs"}, Seconds: 160}},
		// These are the names of real acts, or a dedication.
		{{Title: "Closer", Artists: []string{"Marla", "Cover Drive"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla", "Cover Drive"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Cover Drive"}, Seconds: 200}, {Title: "Closer", Artists: []string{"CoverDriveVEVO"}, Seconds: 201}},
		{{Title: "Closer", Artists: []string{"Cover Drive"}, Seconds: 200}, {Title: "Cover Drive - Closer (Official Video)", Artists: []string{"Some Label"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla", "Cover Drive"}, Seconds: 200}, {Title: "Marla - Closer", Artists: []string{"Some Label"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla & Cover Drive"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla & Cover Drive"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla & Cover Drive"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla", "Cover Drive"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Simon & Garth"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Simon & Garth", "Cover Drive"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Simon & Garth"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Simon & Garth & Cover Drive"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Cover Drive"}, Seconds: 200}, {Title: "Cover Drive - Closer", Artists: []string{"Red Lion"}, Seconds: 200}},
		{{Title: "Cover My Marla", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Cover My Marla - Official Video", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Cover Me", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Marla - Cover Me", Artists: []string{"Red Lion"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Closer - Tribute to Paul", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla feat. Paul Tribute Band"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"The Cover Girls"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Cover Girls"}, Seconds: 201}},
		{{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Closer (Tribute to Paul)", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Tribute", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Marla - Tribute (Official Video)", Artists: []string{"MarlaVEVO"}, Seconds: 201}},
		{{Title: "Tribute", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Marla Tribute - Official Video", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Tribute", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Marla \"Tribute\" - Official Video", Artists: []string{"MarlaVEVO"}, Seconds: 200}},
		{{Title: "Tribute", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Marla Tribute - Official Video", Artists: []string{"Red Lion"}, Seconds: 200}},
		{{Title: "Tribute", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Marla Tribute (HD) - Official Video", Artists: []string{"Red Lion"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla String Quartet"}, Seconds: 200}, {Title: "Marla String Quartet Tribute to Paul - Closer", Artists: []string{"Marla String Quartet"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla", "Paul Tribute Band"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla", "Paul Tribute Band"}, Seconds: 200}},
		{{Title: "Closer", Artists: []string{"Marla", "The Cover Band"}, Seconds: 200}, {Title: "Closer", Artists: []string{"Marla"}, Seconds: 200}},
	} {
		if s := Score(c[0], c[1]); s < Accept {
			t.Errorf("%v and %v: %.2f", c[0], c[1], s)
		}
	}
}

// A sign in the artist's name does not hide that an act is named after it.
func TestActsNamedAfterTwo(t *testing.T) {
	for _, artist := range []string{"Simon & Garth", "Earth, Rain & Sky", "Flora + The Mill", "Tyra, the Maker"} {
		want := Song{Title: "Closer", Artists: []string{artist}, Seconds: 200}
		for _, act := range []string{artist + " Tribute Band", "Piano Tribute to " + artist, artist + " Covers", strings.ReplaceAll(artist, "&", "and") + " Tribute"} {
			have := Song{Title: "Closer", Artists: []string{act}, Seconds: 200}
			if s := Score(want, have); s >= Accept {
				t.Errorf("%s counts as %s: %.2f", act, artist, s)
			}
			if s := Score(have, want); s >= Accept {
				t.Errorf("%s counts as %s: %.2f", artist, act, s)
			}
			if s := Score(have, have); s < Accept {
				t.Errorf("%s is not itself: %.2f", act, s)
			}
		}
	}
}

// The act may stand only in the title, on a channel with any name.
func TestActsNamedInTheTitle(t *testing.T) {
	for artist, acts := range map[string][]string{
		"Marla":         {"Marla Tribute Band", "Piano Tribute to Marla", "Marla Cover Band", "Sped Up Marla", "Marla 8D", "Marla Karaoke"},
		"Simon & Garth": {"Simon & Garth Tribute Band", "Simon and Garth Tribute"},
	} {
		want := Song{Title: "Closer", Artists: []string{artist}, Seconds: 200}
		for _, act := range acts {
			for _, title := range []string{act + " - Closer", "Closer - " + act} {
				if s := Score(want, Song{Title: title, Artists: []string{"Red Lion"}, Seconds: 200}); s >= Accept {
					t.Errorf("%s counts as %s: %.2f", title, artist, s)
				}
			}
		}
	}
	want := Song{Title: "Closer", Artists: []string{"Tom Penny"}, Seconds: 200}
	have := Song{Title: "Closer", Artists: []string{"Tom Penny & The Heartmakers Tribute Band"}, Seconds: 200}
	if s := Score(want, have); s >= Accept {
		t.Errorf("a tribute band with a longer name counts as the artist: %.2f", s)
	}
}
