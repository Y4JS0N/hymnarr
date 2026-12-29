package match

import "testing"

// Pairs by one artist, compared both ways and at three lengths: unknown, the
// same, and ten seconds apart, as uploads often are.
func TestSpelling(t *testing.T) {
	const never, always, sameLength = "never", "always", "same length"
	for _, c := range []struct{ a, b, same string }{
		{"Calling", "Falling", never},
		{"Hold Me", "Told Me", never},
		{"Love", "Live", never},
		{"Video", "Music", never},
		{"Baby Come Home", "Baby Came Home", never},
		{"Stranger", "Strangers", sameLength},
		{"Stranger", "Stronger", sameLength},
		{"Heat Haze Hardstyle", "Melodies Hardstyle", never},
		{"Dancing In The Morning", "Dancing In The Evening", never},
		{"Dancing In The Morning", "Dancing Alone In The Morning", never},
		{"Rivers Part 1", "Rivers Part 2", never},
		{"Rivers Part One", "Rivers Part Two", never},
		{"Rivers, Pt. II", "Rivers, Pt. III", never},
		{"Rivers of Stone", "Rivers of Stone II", never},
		{"Rivers of Stone", "Rivers of Stone (Part Two)", never},
		{"Rivers Act IV", "Rivers Act V", never},
		{"Rivers, Pt. II", "Rivers (Part 2)", always},
		{"Rivers Part One", "Rivers Pt.1", always},
		{"Rivers Vol. 3", "Rivers Volume 3", always},
		{"Colour of Rain", "Color of Rain", always},
		{"Livin' Easy", "Living Easy", always},
		{"Don't Go", "Dont Go", always},
		{"Don’t Go", "Don't Go", always},
		{"You & I", "You and I", always},
		{"Rock 'n' Roll", "Rock and Roll", always},
		{"Me and U", "Me & You", always},
		{"All Nite", "All Night", always},
		{"Mädchen", "Maedchen", always},
		{"Sh*t Day", "Shit Day", always},
		{"Sh*t Day", "Shut Down", never},
		{"Rivers Are Alright", "Rivers Are All Right", always},
		{"All Rivers", "Alright Rivers", never},
		{"Mr. Rivers", "Mister Rivers", always},
		{"Ms. Rivers", "Miss Rivers", always},
		{"Mr. Rivers", "Mrs. Rivers", never},
		{"I Want to See Rivers", "I Wanna See Rivers", always},
		{"Whole Lotta Rivers", "Whole Lot of Rivers", always},
		{"Sgt. Rivers", "Sergeant Rivers", always},
		{"Bennie and the Rivers", "Benny and the Rivers", always},
		{"Proud Marie", "Proud Mary", never},
		{"Sweet Rivers O' Mine", "Sweet Rivers of Mine", always},
		{"Good Ol' Rivers", "Good Old Rivers", always},
		{"'Cause I Got Rivers", "Because I Got Rivers", always},
		{"Lil' Red Rivers", "Little Red Rivers", always},
		{"I Am the River", "I'm the River", always},
		{"I Am the River", "Im the River", always},
		{"Cannot Help the Rivers", "Can’t Help the Rivers", always},
		{"Can Not Help the Rivers", "Cant Help the Rivers", always},
		{"Can't Stop Rivers", "Can Stop Rivers", never},
		{"Do Not Go", "Don't Go", always},
		{"Don't Go", "Do Go", never},
		{"Let Us See Rivers", "Let's See Rivers", always},
		{"What Is a River", "What's a River", always},
		{"You Are Rivers", "You're Rivers", always},
		{"Gimme Rivers", "Give Me Rivers", always},
		{"Lemme See Rivers", "Let Me See Rivers", always},
		{"Send 'Em Up", "Send Them Up", always},
		{"Send 'Em Up", "Send Me Up", never},
		{"Get Ur Rivers On", "Get Your Rivers On", always},
		{"Thinkin Bout You", "Thinking About You", always},
		{"St. Rivers' Fire", "Saint Rivers' Fire", always},
		{"River St.", "River Saint", never},
		{"River St", "River St 4K", always},
		{"River St", "River St. Official Video", sameLength},
		{"Ooh La La", "Oh La La", always},
		{"Ooh La La", "Ooh La", never},
		{"Crazy in Luv", "Crazy in Love", always},
		{"Crazy in Luv", "Crazy in Live", never},
		{"I'll Go", "I Go", never},
		{"The Harbour", "Harbor", sameLength},
		{"Yesterdays Garden", "Yestrdays Garden", always},
		{"Yesterday", "Yestreday", sameLength},
		{"Metamorphosis", "Metamorfosis", sameLength},
		{"Washing Day", "Wishing Dry", never},
		{"The Lights", "Light", never},
		{"Rivers of Stone", "Rivers of Stone - Phonk", never},
		// other alphabets
		{"夜の海", "夜の空", never},
		{"長い夜の海の歌", "長い夜の空の歌", never},
		{"काला", "कील", never},
		{"काला", "काला", always},
		{"มา", "มี", never},
		{"Мой край", "Мои\u0306 край", always},
		{"Ｓｋｙ", "Sky", always},
		// no letters at all
		{"???", "!!!", never},
		{"✈", "♥", never},
		{"✈ (feat. Someone)", "♥ (feat. Someone)", never},
		{"✈ (feat. Someone)", "✈️", always},
		// versions
		{"Rivers (VIP Remix)", "Rivers (Remix)", sameLength},
		{"Rivers (Slowed 2)", "Rivers (Slowed)", never},
		{"Rivers (Marlo Remix)", "Rivers (Carlo Remix)", never},
		{"Rivers (Marlo Remix)", "Rivers (DJ Marlo Remix)", always},
		{"Rivers (DJ Marlo Remix)", "Rivers (DJ Carlo Remix)", never},
		{"Rivers (Sped Up)", "Rivers - Sped Up Version", always},
		{"Rivers (Acoustic)", "Rivers - Acoustic Version", always},
		{"Rivers of Stone", "Rivers of Stone - but you're in another room", never},
		{"Rivers of Stone", "Rivers of Stone (Re-Recorded)", never},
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

func TestArtists(t *testing.T) {
	for _, c := range []struct {
		want, have []string
		off        float64
		same       bool
	}{
		{[]string{"Leon"}, []string{"Queens of Leon"}, 10, false},
		{[]string{"Queens of Leon"}, []string{"Leon"}, 10, false},
		{[]string{"Marla and the Pearls"}, []string{"MARLA"}, 1, true},
		{[]string{"Band 18"}, []string{"Band 19"}, 0, false},
		{[]string{"Someone", "Other"}, []string{"Other", "Someone"}, 10, true},
		{[]string{"Someone", "Other"}, []string{"Someone/Other"}, 10, true},
		{[]string{"One / Two"}, []string{"One / Two/Other"}, 14, true},
		{[]string{"Longestnamezz"}, []string{"Longestnamez"}, 14, true},
		{[]string{"Ida"}, []string{"Ida & Other"}, 10, true},
		{[]string{"The Someones"}, []string{"Someones"}, 10, true},
		{[]string{"Someone"}, []string{"SomeoneVEVO"}, 10, true},
		{[]string{"Someone"}, []string{"Someone - Topic"}, 10, true},
		{[]string{"!!!"}, []string{"!!!"}, 10, true},
		{[]string{"!!!"}, []string{"???"}, 0, false},
	} {
		s := Score(Song{Title: "Closer", Artists: c.want, Seconds: 200}, Song{Title: "Closer", Artists: c.have, Seconds: 200 + c.off})
		if (s >= Accept) != c.same {
			t.Errorf("%q and %q, %.0f seconds apart: %.2f, want same=%v", c.want, c.have, c.off, s, c.same)
		}
	}
}

// Many albums of one artist have an intro.
func TestIntro(t *testing.T) {
	for _, name := range []string{"Intro", "Prolog", "Prologue", "Epilog", "Epilogue"} {
		a := Song{Title: name, Artists: []string{"Band"}, Seconds: 121}
		b := a
		if b.Seconds = 129; Score(a, b) >= Accept {
			t.Errorf("two songs called %s count as one", name)
		}
		if b.Seconds = 122; Score(a, b) < Accept {
			t.Errorf("one %s counts as two", name)
		}
	}
}

func TestCodes(t *testing.T) {
	for _, c := range []struct {
		code, title string
		same        bool
	}{
		{"AB-CDE-20-12345", "Something Else", true},
		{"XXYYY2000001;abcde2012345", "Something Else", true},
		{"ABCDE2012346", "Something Else", false},
		{"ABCDE2012345", "Rivers (Karaoke)", false},
	} {
		a := Song{Title: "Rivers", Artists: []string{"Band"}, Seconds: 200, ISRC: "ABCDE2012345"}
		b := Song{Title: c.title, Artists: []string{"Band"}, Seconds: 200, ISRC: c.code}
		if s := Score(a, b); (s >= Accept) != c.same {
			t.Errorf("%s, %s: %.2f, want same=%v", c.code, c.title, s, c.same)
		}
	}
}

// Of two copies that fit as well, the one of the right length is the song.
func TestBestLength(t *testing.T) {
	song := func(sec float64) Song { return Song{Title: "Rivers", Artists: []string{"Band"}, Seconds: sec} }
	library := []Prepared{Prepare(song(210)), Prepare(song(200)), Prepare(song(191))}
	if i, _ := Best(song(201), library); i != 1 {
		t.Errorf("got %d, want 1", i)
	}
}
