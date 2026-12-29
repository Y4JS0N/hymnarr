package match

import "testing"

// For each language: what must never pass for the song, and what is still it.
func TestLanguages(t *testing.T) {
	other := map[string][]string{
		"Spanish": {
			"En Vivo", "En Vivo Desde Bogotá", "En Directo", "En Concierto", "Acústico", "Versión Acústica", "Voz y Guitarra", "Remezcla",
			"Remixado", "Instrumental", "Sin Voz", "Karaoke", "Versión Karaoke", "Acelerada", "Versión Rápida", "Ralentizado", "Versión Radio",
			"Edición de Radio", "Versión Extendida", "Versión Salsa", "Versión Original", "Maqueta", "Regrabación", "Versión Sinfónica", "En Inglés", "Cover",
			"Version Disco", "Banda Sonora Instrumental", "Banda Sonora Piano Version", "De la Película Rivera En Vivo", "Sinfónico", "Orquestal",
		},
		"Portuguese": {
			"Ao Vivo", "Ao Vivo Em São Paulo", "ao vivo no Rio", "Acústico", "Versão Acústica", "Voz e Violão", "Remixada", "Playback", "Sem Voz",
			"Karaokê", "Acelerado", "Versão Lenta", "Desacelerado", "Versão Rádio", "Edição para Rádio", "Versão Estendida", "Versão Forró",
			"Regravação", "Em Espanhol", "Cantada em Espanhol", "Em Inglês", "Orquestral", "Trilha Sonora Instrumental", "Do Filme X Ao Vivo", "Do Filme X Ao Vivo em Lisboa", "Do Filme X Live", "Trilha Sonora Orquestral", "Trilha Sonora Instrumental do Filme X", "Versão Disco",
		},
		"French": {
			"En Direct", "En Concert", "En Public", "Live au Zénith", "Acoustique", "Version Acoustique", "Guitare-Voix", "Remixé", "Instrumentale", "Sans Paroles",
			"Karaoké", "Accéléré", "Version Accélérée", "Ralenti", "Ralentie", "Version Radio", "Edit Radio", "Version Longue", "Version Symphonique",
			"Version Française", "Maquette", "En Anglais", "En Espagnol", "Orchestrale", "Bande Originale Instrumentale", "Bande Originale Version Française",
		},
		"Italian": {
			"Dal Vivo", "Dal Vivo a Milano", "In Concerto", "Acustico", "Versione Acustica", "Chitarra e Voce", "Remixata", "Strumentale", "Versione Strumentale",
			"Base Musicale", "Velocizzata", "Accelerato", "Rallentata", "Versione Radiofonica", "Versione Estesa", "Versione Spagnola", "In Inglese", "In Spagnolo", "Orchestrale", "Sinfonico", "Colonna Sonora Strumentale", "Colonna Sonora Demo",
		},
		"German": {
			"Live im Stadion", "Liveversion", "Livemitschnitt", "Akustik", "Akustikversion", "Akustische Version", "Instrumentalversion",
			"Ohne Gesang", "Karaokeversion", "Beschleunigt", "Schnelle Version", "Verlangsamt", "Radioversion", "Radio-Edit", "Lange Version",
			"Langfassung", "Coverversion", "Klavierversion", "Pianoversion", "Am Klavier", "Auf Spanisch", "Mit Orchester", "Neue Fassung", "Neuaufnahme", "Auf Englisch", "Zum Mitsingen",
		},
	}
	still := map[string][]string{
		"Spanish": {
			"Video Oficial", "Videoclip Oficial", "Audio Oficial", "Vídeo Musical", "Lyric Video Oficial", "Video con Letra", "Oficial Video HD",
			"Remasterizado", "Remasterizado en 2011", "Versión Remasterizada", "Edición Deluxe", "Pista Adicional", "Versión del Álbum", "Versión del Disco", "Versión Deluxe", "Versión Super Deluxe", "Versión Limpia", "Versión Limpia 2019", "Version Clean Remastered", "Versión Full", "Versión Lyrics", "Versión Explicit", "Versión Single Remasterizada", "Versión del Álbum Remasterizada", "Versión Video Oficial", "Versión Lyric Video", "De la Película \"En Vivo\"",
			"De la Película \"Rivera\"", "Banda Sonora Original",
		},
		"Portuguese": {
			"Clipe Oficial", "Vídeo Oficial", "Videoclipe Oficial", "Áudio Oficial", "Remasterizada", "Edição de Luxo", "Faixa Bônus", "Versão do Álbum", "Versão Deluxe", "Versão Limpa", "Versão Limpa HD", "Versão Remaster",
			"Do Filme Rivera", "Trilha Sonora",
		},
		"French": {
			"Clip Officiel", "Vidéo Officielle", "Audio Officiel", "Vidéoclip", "Clip Officiel HD", "Remastérisé", "Remastérisé en 2011", "Version Remastérisée",
			"Édition Deluxe", "Titre Bonus", "Version de l'album", "Version Single", "Extrait du Film Rivera", "Bande Originale du Film",
		},
		"Italian": {
			"Video Ufficiale", "Videoclip Ufficiale", "Audio Ufficiale", "Rimasterizzato", "Rimasterizzato nel 2011", "Edizione Deluxe",
			"Traccia Bonus", "Versione dell'album", "Dal Film Rivera", "Colonna Sonora",
		},
		"German": {
			"Offizielles Video", "Offizielles Musikvideo", "Musikvideo", "Offizielles Audio", "Remasterisiert", "Albumversion", "Singleversion",
			"Aus dem Film Rivera",
		},
	}
	song := func(title string) Song { return Song{Title: title, Artists: []string{"Marla"}, Seconds: 200} }
	check := func(language, a, b string, same bool) {
		t.Helper()
		for _, p := range [][2]string{{a, b}, {b, a}} {
			if s := Score(song(p[0]), song(p[1])); (s >= Accept) != same {
				t.Errorf("%s: %q and %q: %.2f, want same=%v", language, p[0], p[1], s, same)
			}
		}
	}
	for language, notes := range other {
		for _, n := range notes {
			check(language, "Rivera", "Rivera ("+n+")", false)
			check(language, "Rivera", "Rivera - "+n, false)
			check(language, "Rivera - "+n, "Rivera ["+n+"]", true)
			if !IsVersion(n) {
				t.Errorf("%s: %q is no version", language, n)
			}
		}
	}
	for language, notes := range still {
		for _, n := range notes {
			check(language, "Rivera", "Rivera ("+n+")", true)
			check(language, "Rivera", "Rivera - "+n, true)
			if !IsNoise(n) || IsVersion(n) {
				t.Errorf("%s: %q says something", language, n)
			}
		}
	}
}

// One version named in two languages, and two that only look alike.
func TestTranslated(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"Rivera - Ao Vivo", "Rivera (Live)", true},
		{"Rivera - En Vivo", "Rivera - Ao Vivo", true},
		{"Rivera - Dal Vivo a Milano", "Rivera (Live at Milano)", true},
		{"Rivera - Ao Vivo em Milano", "Rivera (En Vivo Desde Bogotá)", false},
		{"Rivera (Versión Acústica)", "Rivera - Acoustic", true},
		{"Rivera (Akustikversion)", "Rivera (Acoustic Version)", true},
		{"Rivera - Version Radio", "Rivera (Radio Edit)", true},
		{"Rivera (Remix de Alok)", "Rivera (Remix de Kiko)", false},
		{"Rivera (Remix de Alok)", "Rivera (Alok Remix)", true},
		{"Rivera (En Español)", "Rivera (En Inglés)", false},
		{"Rivera (Versión en Español)", "Rivera (Versión en Inglés)", false},
		{"Rivera (Versione Italiana)", "Rivera (Version Française)", false},
		{"Rivera En Vivo", "Rivera (En Vivo)", true},
		{"Rivera", "Rivera Clip Officiel", true},
		{"Rivera (Ao Vivo)", "Rivera (Clipe Oficial Ao Vivo)", true},
		{"Rivera (En Vivo)", "Rivera (En Vivo Video Oficial)", true},
		{"Rivera (Kiko Remix)", "Rivera (Kiko Remix Audio Oficial)", true},
		{"Rivera (Kiko Remix)", "Rivera (Zed Remix Video Oficial)", false},
		// The name of a film is no version.
		{"Rivera", "Rivera (From the Motion Picture Cover Girl)", true},
		{"Rivera", "Rivera (From the Movie 'Cover Girl')", true},
		{"Rivera", "Rivera (From the Movie ‘Karaoke’)", true},
		{"Rivera", "Rivera (From the Movie The Piano)", true},
		{"Rivera", "Rivera (From the Movie Live at Dawn)", true},
		{"Rivera", "Rivera (From the Movie Karaoke)", true},
		{"Rivera", "Rivera (Du Film \"Cover Girl\")", true},
		{"Rivera", "Rivera (From \"Cover Girl\")", true},
		{"Rivera", "Rivera (Banda Sonora Louder Mix)", false},
		// The artist in front of what is wanted.
		{"Marla - Klavier im Regen", "Klavier im Regen", true},
		{"Marla - Playback Girl", "Playback Girl", true},
		{"Marla - En Directo al Sol", "En Directo al Sol", true},
		{"Marla - Klavier", "Klavier", true},
		{"Marla - Acustico Girl", "Acustico Girl", true},
		{"Marla - Banda Sonora de Amor", "Banda Sonora de Amor", true},
		{"Marla - Video Oficial", "Marla", true},
		{"Rivera", "Rivera (Spanish Version Video)", false},
		{"Rivera", "Rivera (Version Single en Anglais)", false},
		{"Rivera", "Rivera (Colonna Sonora Instrumental dal Film X)", false},
		{"Rivera", "Rivera (Banda Sonora Original Instrumental de X)", false},
		{"Rivera", "Rivera (Do Filme X Remix 2019)", false},
		{"Marla - En Directo", "Marla", false},
		{"Rivera", "Rivera Clipe Oficial", true},
		{"Rivera", "Rivera Video Oficial", true},
		{"Paper Doll", "Paper Doll Clip", false},
		{"Rivera Acu\u0301stico", "Rivera (Acústico)", true},
		// Titles with these words in them.
		{"Vivo en Directo al Sol", "Vivo en Directo al Sol (Video Oficial)", true},
		{"En Directo", "En Directo (Audio Oficial)", true},
		{"Playback Girl", "Playback Girl (Clip Officiel)", true},
		{"Klavier im Regen", "Klavier im Regen (Offizielles Video)", true},
		{"Mas Lento", "Más Lento", true},
		{"La Radio Vieja", "La Radio Vieja [Letra]", true},
		{"Fassung", "Fassung (Musikvideo)", true},
		{"Paroles", "Paroles (Paroles)", true},
		{"Testo", "Testo (Video Ufficiale)", true},
		{"Letra", "Marla - Letra", true},
		{"Clip", "Marla - Clip", true},
		{"Tributo", "Tributo (Audio Oficial)", true},
	} {
		a, b := Song{Title: c.a, Artists: []string{"Marla"}, Seconds: 200}, Song{Title: c.b, Artists: []string{"Marla"}, Seconds: 200}
		if s := Score(a, b); (s >= Accept) != c.same {
			t.Errorf("%q and %q: %.2f, want same=%v", c.a, c.b, s, c.same)
		}
	}
	for _, name := range []string{"En Directo", "Klavier im Regen", "Playback", "Fassung", "Clip", "Mitten im Konzert"} {
		if k := Kinds(name); k != nil {
			t.Errorf("%q is %v", name, k)
		}
	}
}

// Acts that copy an artist, and channels that belong to one.
func TestActsAbroad(t *testing.T) {
	want := Song{Title: "Rivera", Artists: []string{"Marla Montez"}, Seconds: 200}
	for artist, same := range map[string]bool{
		"Tributo a Marla Montez": false, "Homenaje a Marla Montez": false, "Hommage à Marla Montez": false, "Omaggio a Marla Montez": false,
		"Marla Montez Tributeband": false, "Marla Montez Coverband": false, "Karaokê Marla Montez": false,
		"Marla Montez Oficial": true, "Marla Montez Officiel": true, "Marla Montez Ufficiale": true, "MarlaMontezOficial": true,
	} {
		if s := Score(want, Song{Title: "Rivera", Artists: []string{artist}, Seconds: 200}); (s >= Accept) != same {
			t.Errorf("%s: %.2f, want same=%v", artist, s, same)
		}
	}
}
