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
		{"band and song share a name", s(380, "Black Sabbath", "Black Sabbath"), s(385, "Black Sabbath", "Type O Negative"), false},
		{"band and song share a name, right band", s(380, "Black Sabbath", "Black Sabbath"), s(382, "Black Sabbath - Black Sabbath", "Old Records"), true},
		{"artist inside a word of the title", s(200, "Walking Away", "King"), s(203, "Walking Away", "Craig David"), false},
		{"artist is a word of the title", s(200, "Love Story", "Love"), s(203, "Love Story", "Taylor Swift"), false},
		{"artist is part of a word with a dash", s(200, "Anti-Hero", "Hero"), s(203, "Anti-Hero", "Taylor Swift"), false},
		{"artist inside another artist", s(200, "Closer", "King"), s(200, "Closer", "Kings of Leon"), false},
		{"other artist inside the artist", s(200, "Closer", "Kings of Leon"), s(200, "Closer", "King"), false},
		{"upload by a stranger", s(214, "Blinding Lights", "The Weeknd"), s(216, "The Weeknd - Blinding Lights", "Lyrics Land"), true},
		{"channel in capitals", s(200, "Primo Victoria", "Sabaton"), s(200, "Primo Victoria", "SABATONVEVO"), true},
		{"channel with more words", s(200, "Hello", "Adele"), s(200, "Hello", "Adele - Topic"), true},
		{"artists in one name", s(200, "Time Is Ticking", "Dooky Mackey"), s(200, "Time Is Ticking", "Bazz Boyz, Dooky Mackey"), true},
		{"shorter name of the band", s(200, "Froot", "Marina and the Diamonds"), s(200, "Froot", "MARINA"), true},
		{"no spaces between words", s(200, "Lemon", "米津玄師"), s(200, "Lemon", "米津玄師公式"), true},
		{"a title that starts like a version", s(200, "Billy - Piano Man", "Billy"), s(200, "Piano Man", "Billy"), true},
		{"a title that starts like another version", s(200, "Band - Live Forever", "Band"), s(200, "Live Forever", "Band"), true},
		{"only a version behind the artist: Live", s(200, "Band - Live", "Band"), s(200, "Live", "Band"), false},
		{"only a version behind the artist: Demo", s(200, "Band - Demo", "Band"), s(200, "Demo", "Band"), false},
		{"only a version behind the artist: 2015 Remaster", s(200, "Band - 2015 Remaster", "Band"), s(200, "2015 Remaster", "Band"), false},
		{"only a version behind the artist: Radio Edit", s(200, "Band - Radio Edit", "Band"), s(200, "Radio Edit", "Band"), false},
		{"only a version behind the artist: Acoustic Version", s(200, "Band - Acoustic Version", "Band"), s(200, "Acoustic Version", "Band"), false},
		{"only a version behind the artist: Demo Version", s(200, "Band - Demo Version", "Band"), s(200, "Demo Version", "Band"), false},
		{"only a version behind the artist: Extended Mix", s(200, "Band - Extended Mix", "Band"), s(200, "Extended Mix", "Band"), false},
		{"only a version behind the artist: Live (Official Video)", s(200, "Band - Live (Official Video)", "Band"), s(200, "Live (Official Video)", "Band"), false},
		{"a song behind the artist: Demo Love", s(200, "Band - Demo Love", "Band"), s(200, "Demo Love", "Band"), true},
		{"a song behind the artist: Live in the Moment", s(200, "Band - Live in the Moment", "Band"), s(200, "Live in the Moment", "Band"), true},
		{"a song behind the artist: Remix to Ignition", s(200, "Band - Remix to Ignition", "Band"), s(200, "Remix to Ignition", "Band"), true},
		{"only a version behind the artist: 2015 Remaster (Official Video)", s(200, "Band - 2015 Remaster (Official Video)", "Band"), s(200, "2015 Remaster", "Band"), false},
		{"only a version behind the artist: Bonus Track (HD)", s(200, "Band - Bonus Track (HD)", "Band"), s(200, "Bonus Track", "Band"), false},
		{"only a version behind the artist: 2015 Remaster [Official Video]", s(200, "Band - 2015 Remaster [Official Video]", "Band"), s(200, "2015 Remaster", "Band"), false},
		{"only a version behind the artist: Demo (Audio HD)", s(200, "Band - Demo (Audio HD)", "Band"), s(200, "Demo", "Band"), false},
		{"only a version behind the artist: (Official Video) Live 2015 Remaster", s(200, "Band - (Official Video) Live 2015 Remaster", "Band"), s(200, "Live 2015 Remaster", "Band"), false},
		{"a song that is only a sign", s(53, "Band - ✨", "Band"), s(53, "✨", "Band"), true},
		{"a song that is only a number", s(59, "Band - (515)", "Band - Topic"), s(59, "(515)", "Band"), true},
		{"only a version behind the artist: Live 2015 Remaster", s(200, "Band - Live 2015 Remaster", "Band"), s(200, "Live 2015 Remaster", "Band"), false},
		{"only a version behind the artist: Original Version", s(200, "Band - Original Version", "Band"), s(200, "Original Version", "Band"), false},
		{"only a version behind the artist: Album Version (Explicit)", s(200, "Band - Album Version (Explicit)", "Band"), s(200, "Album Version", "Band"), false},
		{"only a version behind the artist: En Vivo", s(200, "Band - En Vivo", "Band"), s(200, "En Vivo", "Band"), false},
		{"only a version behind the artist: Ao Vivo", s(200, "Band - Ao Vivo", "Band"), s(200, "Ao Vivo", "Band"), false},
		{"only a version behind the artist: Dal Vivo", s(200, "Band - Dal Vivo", "Band"), s(200, "Dal Vivo", "Band"), false},
		{"only a version behind the artist: Versión Acústica", s(200, "Band - Versión Acústica", "Band"), s(200, "Versión Acústica", "Band"), false},
		{"only a version behind the artist: Remasterizado", s(200, "Band - Remasterizado", "Band"), s(200, "Remasterizado", "Band"), false},
		{"only a version behind the artist: Japanese Ver.", s(200, "Band - Japanese Ver.", "Band"), s(200, "Japanese Ver.", "Band"), false},
		{"only a version behind the artist: Japanese Version", s(200, "Band - Japanese Version", "Band"), s(200, "Japanese Version", "Band"), false},
		{"only a version behind the artist: En Vivo (Video Oficial)", s(200, "Band - En Vivo (Video Oficial)", "Band"), s(200, "En Vivo (Video Oficial)", "Band"), false},
		{"a song of one word behind the artist: Stripped", s(231, "Band - Stripped", "Band"), s(231, "Stripped", "Band"), true},
		{"a song of one word behind the artist: Audio", s(231, "Band - Audio", "Band"), s(231, "Audio", "Band"), true},
		{"a song of one word behind the artist: Video", s(231, "Band - Video", "Band"), s(231, "Video", "Band"), true},
		{"a song of one word behind the artist: Clean", s(231, "Band - Clean", "Band"), s(231, "Clean", "Band"), true},
		{"a song of one word behind the artist: Cover", s(231, "Band - Cover", "Band"), s(231, "Cover", "Band"), true},
		{"a song of one word behind the artist: Reprise", s(231, "Band - Reprise", "Band"), s(231, "Reprise", "Band"), true},
		{"a song of one word behind the artist: Piano", s(231, "Band - Piano", "Band"), s(231, "Piano", "Band"), true},
		{"a song of one word with a video note", s(231, "Band - Stripped (Official Video)", "Band"), s(231, "Stripped", "Band"), true},
		{"a song of one word, live", s(231, "Band - Stripped (Live)", "Band"), s(231, "Stripped", "Band"), false},
		{"a song called like a language", s(231, "Band - English", "Band"), s(231, "English", "Band"), true},
		{"a song that starts with a version in Spanish", s(231, "Band - Vivo en el Limbo", "Band"), s(231, "Vivo en el Limbo", "Band"), true},
		{"an upload of a song called En Vivo", s(200, "En Vivo", "Band"), s(200, "Band - En Vivo", "Band"), true},
		{"a song behind another spelling of the artist: Single", s(231, "Band - Single", "Band & Guest"), s(231, "Single", "Band"), true},
		{"a file with another spelling of the artist: Single", s(231, "Single", "The Killers"), s(231, "Killers - Single", "The Killers"), true},
		{"a song behind another spelling of the artist: Studio", s(231, "Band - Studio", "Band & Guest"), s(231, "Studio", "Band"), true},
		{"a file with another spelling of the artist: Studio", s(231, "Studio", "The Killers"), s(231, "Killers - Studio", "The Killers"), true},
		{"a song behind another spelling of the artist: Edit", s(231, "Band - Edit", "Band & Guest"), s(231, "Edit", "Band"), true},
		{"a file with another spelling of the artist: Edit", s(231, "Edit", "The Killers"), s(231, "Killers - Edit", "The Killers"), true},
		{"a song behind another spelling of the artist: Original", s(231, "Band - Original", "Band & Guest"), s(231, "Original", "Band"), true},
		{"a file with another spelling of the artist: Original", s(231, "Original", "The Killers"), s(231, "Killers - Original", "The Killers"), true},
		{"a song behind another spelling of the artist: Studio 54", s(231, "Band - Studio 54", "Band & Guest"), s(231, "Studio 54", "Band"), true},
		{"a file with another spelling of the artist: Studio 54", s(231, "Studio 54", "The Killers"), s(231, "Killers - Studio 54", "The Killers"), true},
		{"a song behind another spelling of the artist: Karaoke", s(231, "Band - Karaoke", "Band & Guest"), s(231, "Karaoke", "Band"), true},
		{"a song behind another spelling of the artist: Sing Along", s(231, "Band - Sing Along", "Band & Guest"), s(231, "Sing Along", "Band"), true},
		{"a song like a version, behind the artist: Karaoke", s(231, "Band - Karaoke", "Band"), s(231, "Karaoke", "Band"), true},
		{"a file with its name in square brackets", s(231, "[Untitled]", "The Killers"), s(231, "Killers - [Untitled]", "The Killers"), true},
		{"a file with its name in square brackets, without them", s(231, "Untitled", "The Killers"), s(231, "Killers - [Untitled]", "The Killers"), true},
		{"a file with a note in front of its name", s(231, "Love", "The Killers"), s(231, "Killers - [Official Video] Love", "The Killers"), true},
		{"a file with a part of its name in brackets", s(231, "[Intro] Love", "The Killers"), s(231, "Killers - [Intro] Love", "The Killers"), true},
		{"only a version in brackets behind the artist", s(200, "Band - [Live]", "Band"), s(200, "Live", "Band"), false},
		{"a song of version words behind the artist: Orchestra", s(231, "Band - Orchestra", "Band"), s(231, "Orchestra", "Band"), true},
		{"a song of version words behind the artist: 4K", s(231, "Band - 4K", "Band"), s(231, "4K", "Band"), true},
		{"a song of version words behind the artist: Piano Piano", s(231, "Band - Piano Piano", "Band"), s(231, "Piano Piano", "Band"), true},
		{"a song of version words behind the artist: Stripped 2000", s(231, "Band - Stripped 2000", "Band"), s(231, "Stripped 2000", "Band"), true},
		{"a song of version words behind the artist: Hardstyle 24/7", s(231, "Band - Hardstyle 24/7", "Band"), s(231, "Hardstyle 24/7", "Band"), true},
		{"a song of version words behind the artist: \"Stripped\"", s(231, "Band - \"Stripped\"", "Band"), s(231, "Stripped", "Band"), true},
		{"a song of version words behind the artist: “Stripped” (Official Video)", s(231, "Band - “Stripped” (Official Video)", "Band"), s(231, "Stripped", "Band"), true},
		{"a song of version words behind the artist: \"Karaoke\"", s(231, "Band - \"Karaoke\"", "Band"), s(231, "Karaoke", "Band"), true},
		{"a song of version words behind the artist: Piano!", s(231, "Band - Piano!", "Band"), s(231, "Piano", "Band"), true},
		{"a song of version words behind the artist: Live On", s(231, "Band - Live On", "Band"), s(231, "Live On", "Band"), true},
		{"a song of version words behind the artist: Live In", s(231, "Band - Live In", "Band"), s(231, "Live In", "Band"), true},
		{"a song of version words behind the artist: \"Live On\"", s(231, "Band - \"Live On\"", "Band"), s(231, "Live On", "Band"), true},
		{"a song of version words behind the artist: Playback", s(231, "Band - Playback", "Band"), s(231, "Playback", "Band"), true},
		{"a song of version words behind the artist: Speed Up", s(231, "Band - Speed Up", "Band"), s(231, "Speed Up", "Band"), true},
		{"a song of version words behind the artist: 085 RMX", s(231, "Band - 085 RMX", "Band"), s(231, "085 RMX", "Band"), true},
		{"only a version in quotes behind the artist", s(200, "Band - \"Live\"", "Band"), s(200, "Live", "Band"), false},
		{"only a version behind the artist: Stripped Version", s(200, "Band - Stripped Version", "Band"), s(200, "Stripped Version", "Band"), false},
		{"a song called like its artist, (Lyric Video)", s(231, "Band - (Lyric Video)", "Band"), s(231, "Band", "Band"), true},
		{"an upload of a song called like its artist, (Lyric Video)", s(231, "Band", "Band"), s(231, "Band - (Lyric Video)", "Band"), true},
		{"a song called like its artist, (Audio)", s(231, "Band - (Audio)", "Band"), s(231, "Band", "Band"), true},
		{"an upload of a song called like its artist, (Audio)", s(231, "Band", "Band"), s(231, "Band - (Audio)", "Band"), true},
		{"a song called like its artist, (Lyrics)", s(231, "Band - (Lyrics)", "Band"), s(231, "Band", "Band"), true},
		{"an upload of a song called like its artist, (Lyrics)", s(231, "Band", "Band"), s(231, "Band - (Lyrics)", "Band"), true},
		{"a song called like its artist, (HD)", s(231, "Band - (HD)", "Band"), s(231, "Band", "Band"), true},
		{"an upload of a song called like its artist, (HD)", s(231, "Band", "Band"), s(231, "Band - (HD)", "Band"), true},
		{"a song called like its artist, (feat. Marla)", s(231, "Band - (feat. Marla)", "Band"), s(231, "Band", "Band"), true},
		{"an upload of a song called like its artist, (feat. Marla)", s(231, "Band", "Band"), s(231, "Band - (feat. Marla)", "Band"), true},
		{"a song called like its artist, [Official Video]", s(231, "Band - [Official Video]", "Band"), s(231, "Band", "Band"), true},
		{"an upload of a song called like its artist, [Official Video]", s(231, "Band", "Band"), s(231, "Band - [Official Video]", "Band"), true},
		{"a song behind another spelling of the artist: Official", s(231, "Band - Official", "Band & Marla"), s(231, "Official", "Band"), true},
		{"only a version behind the artist: Single Edit", s(200, "Band - Single Edit", "Band"), s(200, "Single Edit", "Band"), false},
		{"only a version behind the artist: Studio Mix", s(200, "Band - Studio Mix", "Band"), s(200, "Studio Mix", "Band"), false},
		{"only a version behind the artist: Club Mix", s(200, "Band - Club Mix", "Band"), s(200, "Club Mix", "Band"), false},
		{"only a version behind the artist: Album Edit", s(200, "Band - Album Edit", "Band"), s(200, "Album Edit", "Band"), false},
		{"only a version behind the artist: Original Mix", s(200, "Band - Original Mix", "Band"), s(200, "Original Mix", "Band"), false},
		{"artist and song in front of a version: Live", s(355, "Queen: Bohemian Rhapsody - Live", "Queen"), s(355, "Bohemian Rhapsody (Live)", "Queen"), true},
		{"artist and song in front of a version: 2011 Remaster", s(355, "Queen: Bohemian Rhapsody - 2011 Remaster", "Queen"), s(355, "Bohemian Rhapsody", "Queen"), true},
		{"artist and song in front of a version: Single Edit", s(355, "Queen Bohemian Rhapsody - Single Edit", "Queen"), s(355, "Bohemian Rhapsody - Single Edit", "Queen"), true},
		{"artist and song in front of another version", s(355, "Queen: Bohemian Rhapsody - Live", "Queen"), s(355, "Bohemian Rhapsody", "Queen"), false},
		{"an upload of a song called live", s(200, "Live", "Band"), s(200, "Band - Live", "Band"), true},
		{"Vamos a ver. is no version", s(200, "Rivers", "Band"), s(200, "Rivers (Vamos a ver.)", "Band"), true},
		{"Déjame ver. is no version", s(200, "Rivers", "Band"), s(200, "Rivers (Déjame ver.)", "Band"), true},
		{"Ver. del Álbum is no version", s(200, "Rivers", "Band"), s(200, "Rivers (Ver. del Álbum)", "Band"), true},
		{"ven a ver. is no version", s(200, "Rivers", "Band"), s(200, "Rivers (Ven a ver.)", "Band"), true},
		{"type a ver. is a version", s(200, "Rivers", "Band"), s(200, "Rivers (Type A Ver.)", "Band"), false},
		{"type a ver. and version", s(200, "Rivers (Type A Version)", "Band"), s(200, "Rivers (Type A Ver.)", "Band"), true},
		{"still a piano version", s(200, "Rivers - Piano Version", "Billy"), s(200, "Rivers", "Billy"), false},
		{"a film and a version in one note", s(200, "Rivers", "Band"), s(200, `Rivers - From "Winter"/Instrumental`, "Band"), false},
		{"a film and a language in one note", s(200, "Rivers", "Band"), s(200, `Rivers - From "Winter"/French Version`, "Band"), false},
		{"a film twice in one note", s(200, `Rivers - From "Winter"/Soundtrack Version`, "Band"), s(200, "Rivers", "Band"), true},
		{"a film twice in one note, both ways", s(200, `Rivers (From "Winter")`, "Band"), s(200, `Rivers - From "Winter" / Film Version`, "Band"), true},
		{"only a film", s(200, "Rivers", "Band"), s(200, `Rivers - From "The Instrumental"`, "Band"), true},
		{"ver. is a version", s(200, "Rivers", "Band"), s(200, "Rivers (Japanese Ver.)", "Band"), false},
		{"ver. and version", s(200, "Rivers (Japanese Version)", "Band"), s(200, "Rivers (Japanese Ver.)", "Band"), true},
		{"an artist named like the channels", s(200, "Rivers", "Topic"), s(200, "Rivers", "Other Band - Topic"), false},
		{"the channel of that artist", s(200, "Rivers", "Topic"), s(200, "Rivers", "Topic - Topic"), true},
		{"short name before the dash", s(200, "Rivers", "ABC"), s(200, "ABC - Rivers (Official Video)", "Big Label"), true},
		{"another short name before the dash", s(200, "Rivers", "ABC"), s(200, "ABD - Rivers (Official Video)", "Big Label"), false},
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
