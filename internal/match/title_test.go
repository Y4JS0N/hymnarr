package match

import "testing"

// Pairs by one artist. They are compared both ways, without lengths and with
// the same length, so that only the names tell them apart. Uploads and
// longer names are only ever what is found, not what is wanted.
func TestNames(t *testing.T) {
	const never, always, sameLength, upload = "never", "always", "same length", "upload"
	for _, c := range []struct{ a, b, same string }{
		{"Love Story", "Love Story (Taylor's Version)", never},
		{"Love Story (Taylor's Version)", "Love Story - Taylor’s Version", always},
		{"Song of Mine", "Song of Mine (Spanish Version)", never},
		{"Song of Mine (Spanish Version)", "Song of Mine (Swiss Version)", never},
		{"Song of Mine (2008 Version)", "Song of Mine (2009 Version)", never},
		{"Blue Gangsta", "Blue Gangsta (Original Version)", never},
		{"Loveland", "Loveland (Studio Version)", never},
		{"Boss' Life (Album Version (Explicit))", "LAX (Album Version (Explicit))", never},
		{"Boss' Life (Album Version (Explicit))", "Boss' Life", always},
		{"Boss' Life (Album Version (Explicit)", "Boss' Life", always},
		{"Frauenüberfluss (feat. Nico (K.I.Z))", "Frauenüberfluss", always},
		{"SENTO - Super Slowed", "SENTO - Ultra Slowed", never},
		{"SENTO - Super Slowed", "SENTO (super slowed)", always},
		{"SENTO - Slowed", "SENTO - Super Slowed", never},
		{"It's Time (Live London Sessions / 2013)", "Demons (Live London Sessions / 2013)", never},
		{"Smells Like Teen Spirit", "Smells Like Teen Spirit (Demo)", never},
		{"Someone Like You", "Someone Like You (Piano)", never},
		{"Someone Like You", "Someone Like You - Crazy Piano Version", never},
		{"Someone Like You", "Someone Like You (Orchestral Version)", never},
		{"Someone Like You", "Someone Like You - Acapella", never},
		{"Danke Mami", "Danke Mami - Sing mit", never},
		{"Bohemian Rhapsody", "Bohemian Rhapsody Live", never},
		{"Bohemian Rhapsody", "Bohemian Rhapsody (Live)", never},
		{"Illuminati", "Illuminati - Live aus Leipzig", never},
		{"Welcome Home", "Welcome Home Again", never},
		{"Little Talks", "Little Talks - Louder Mix", never},
		{"Are You With Me", "Are You", never},
		{"Dancing With A Stranger", "Dancing With The Devil", never},
		{"Dancing With A Stranger (with Someone)", "Dancing With A Stranger", always},
		{"Only Dance with You (feat The Strokes)", "Only Dance with You", always},
		{"Heartbreak Anthem with The Band", "Heartbreak Anthem", always},
		{"Mein Kiez prod. by Someone", "Mein Kiez", always},
		{"Mein Kiez (prod. Someone)", "Mein Kiez", always},
		{"Heartbreak Anthem with The Band (Remix)", "Heartbreak Anthem", never},
		{"Airplanes (feat. Hayley Williams) - The Band", "Airplanes", always},
		// still one and the same song
		{"Piano Man", "The Band - Piano Man", upload},
		{"Blinding Lights Remix", "The Band - Blinding Lights Remix", upload},
		{"Long Live", "Long Live (Official Video)", always},
		{"Where I Live", "The Band - Where I Live [HD]", upload},
		{"Blinding Lights", "Blinding Lights Official Video", sameLength},
		{"Bohemian Rhapsody", "The Bohemian Rhapsody", always},
		{"Heroes", "Heroes (Original Mix)", always},
		{"Heroes", "Heroes (Album Version)", always},
		{"Heroes", "Heroes (Deluxe Edition)", always},
		{"Falling Down", "Falling Down - Bonus Track", always},
		{"Skyfall Song", `Skyfall Song (From "Skyfall")`, always},
		{"Skyfall Song", "Skyfall Song (From the Movie Skyfall)", always},
		{"Everybody Hurts", "Everbody Hurts", always},
		// a subtitle may be left out, but only the length can tell
		{"I Got It", "I Got It (part. Brooke Candy)", sameLength},
		{"Never Forget You", "Never Forget You - Someone & MNEK", sameLength},
	} {
		for _, p := range [][2]string{{c.a, c.b}, {c.b, c.a}} {
			if (c.same == upload || c.same == sameLength) && p[0] == c.b {
				continue
			}
			for _, sec := range []float64{0, 200} {
				a := Song{Title: p[0], Artists: []string{"The Band"}, Seconds: sec}
				b := Song{Title: p[1], Artists: []string{"The Band"}, Seconds: sec}
				want := c.same == always || c.same == upload || c.same == sameLength && sec > 0
				if s := Score(a, b); (s >= Accept) != want {
					t.Errorf("%q and %q, %.0f seconds: %.2f, want same=%v", p[0], p[1], sec, s, want)
				}
			}
		}
	}
}

func TestWords(t *testing.T) {
	for s, want := range map[string]bool{
		"Leo Walt Remix": true, "slowed": true, "Taylor's Version": true, "Piano": true, "2005 Demo": true,
		"Sing mit": true, "Live": true, "Album Version": false, "Song (Album Version)": false,
		"Official Video": false, "Bonus Track": false,
	} {
		if IsVersion(s) != want {
			t.Errorf("%s is a version: %v", s, !want)
		}
	}
}

// A guest who is only in the list of artists of one of the two.
func TestWithGuest(t *testing.T) {
	want := Song{Title: "Startin Something", Artists: []string{"Michael", "Akon"}}
	for title, same := range map[string]bool{
		"Startin Something with Akon": true, "Startin Something with Akon (Remix)": false, "Startin Something with You": false,
	} {
		if s := Score(want, Song{Title: title, Artists: []string{"Michael"}}); (s >= Accept) != same {
			t.Errorf("%s: %.2f, want same=%v", title, s, same)
		}
	}
	// The library leaves an empty place where a file was removed.
	if i, _ := Best(want, make([]Prepared, 1)); i != -1 {
		t.Error("found a removed song")
	}
}
