package match

import (
	"regexp"
	"strings"
	"unicode"
)

// Titles in Spanish, Portuguese, French, Italian and German name versions in
// their own words. They are turned into the English ones first, so that the
// rules for versions are needed only once, and "Ao Vivo" is the same as "Live".

// bare drops the accents and keeps all else, as Fold does for single letters.
// The words below are written without accents.
func bare(s string) string {
	var b strings.Builder
	for _, r := range s {
		if to, ok := accents[unicode.ToLower(r)]; ok {
			if unicode.IsUpper(r) {
				to = strings.ToUpper(to)
			}
			b.WriteString(to)
		} else if !unicode.In(r, unicode.Inherited) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type phrase struct {
	re *regexp.Regexp
	to string
}

func phrases(list ...[2]string) (out []phrase) {
	for _, w := range list {
		out = append(out, phrase{regexp.MustCompile(`(?i)` + w[0]), w[1]})
	}
	return out
}

const (
	// form is the word for version in any of the languages.
	form = `(version|versione|versao|fassung|edicion|edicao)`
	// official is that word in any of them.
	official = `(official|oficial|officiel(le)?|ufficiale|offizielle[rs]?)`
	// film is what a video is called.
	film = `((music\s+|lyrics?\s+|musik)?video(\s*clip[es]?)?(\s+(musical|lyrics?))?|clipe?|audio|visuali[sz]ador)`
	// room is the place where a concert was, after "live".
	room = `(em|no|na|nos|nas|en|desde|a|al|alla|nel|in|im|dal|da|do|au|aus|vom|beim?|auf)`
)

// anywhere are words that name a version wherever they are in a title.
var anywhere = phrases(
	[2]string{`\b(ao|en|dal)\s+vivo\s+` + room + `\b`, "live at"},
	[2]string{`\b(ao|en|dal)\s+vivo\b`, "live version"},
	[2]string{`\blive\s+(im|vom|beim?|auf|au|en|nel|dal|em|desde)\b`, "live at"},
	[2]string{`\b(acoustique|acustic[oa]s?|akusti(k|sche?[rs]?)([\s-]*(version|fassung))?)\b`, "acoustic"},
	[2]string{`\b(instrumental(e|es|[\s-]*fassung|version)|strumentale)\b`, "instrumental"},
	[2]string{`\bkaraoke-?(version|fassung)\b`, "karaoke version"},
	[2]string{`\b(remezcla(d[oa])?|remescla|remixad[oa]|remixat[oa]|remixee?)\b`, "remix"},
	[2]string{`\bradio(-?(edit|mix)|[\s-]*(version|fassung|edicion))\b`, "radio edit"},
	[2]string{`\b(` + form + `|edit|edition)\s+((de|para|da|do|per|pour)\s+(la\s+|a\s+)?)?radio(fonica)?\b`, "radio edit"},
	[2]string{`\b` + form + `\s+(extendida|estendida|larga|longa|longue|lunga|estesa)\b`, "extended version"},
	[2]string{`\b(extendid[oa]|estendid[oa]|langfassung|(verlangerte|langere|lange)\s+` + form + `)\b`, "extended version"},
	[2]string{`\b` + form + `\s+(acelerada|acceleree|accelerata|velocizzata|rapida|rapide|veloce)\b|\b(schnelle(re)?|beschleunigte)\s+` + form + `\b`, "sped up version"},
	[2]string{`\b` + form + `\s+(ralentizada|desacelerada|ralentie|rallentata|lenta|lente)\b|\b(langsame(re)?|verlangsamte)\s+` + form + `\b`, "slowed version"},
	[2]string{`\bcover-?(version|fassung)\b`, "cover version"},
	[2]string{`\b(cover|tribute)-?band\b`, "$1 band"},
	[2]string{`\bbanda\s+(de\s+)?(tributo|cover)\b`, "tribute band"},
	[2]string{`\b(tributo|homenaje|homenagem|omaggio|hommage)\s+(a|al|ao|aux?|an)\b`, "tribute to"},
	[2]string{`\b(tributo|homenaje|homenagem|omaggio|hommage)\b`, "tribute"},
)

// inNote are words that are also normal parts of a title, and name a version
// only in brackets or behind a dash.
var inNote = phrases(
	// "Ven a ver." is Spanish for "come and see", but "Type A Ver." is a version.
	[2]string{`\b(ir|ven(ga|gan|go|ir)?|vienes?|vienen|vamos|voy|vas?|van|vaya|vayan|vuelv[eo]|volver)\s+a\s+ver\.`, "$1 a ver"},
	[2]string{`\b(para|dejame|quier[eo]s?|pued[eo]s?)\s+ver\.`, "$1 ver"},
	[2]string{`\bver\.(\s|$)`, "version$1"},
	[2]string{`\ben\s+(directo|direct|concierto|concert|public)\b|\bin\s+concerto\b|\bim\s+konzert\b`, "live version"},
	[2]string{`\blive-?(version|mitschnitt|aufnahme|fassung)\b`, "live version"},
	[2]string{`\b(voz|violao|guitarra)\s+[ey]\s+(voz|violao|guitarra)\b|\bguitare[\s-]+voix\b|\b(chitarra|voce)\s+e\s+(chitarra|voce)\b`, "acoustic"},
	[2]string{`\binst(\.|\s*$)`, "instrumental "},
	[2]string{`\b(sin|sem)\s+voz\b|\bsans\s+(voix|paroles)\b|\bsenza\s+voce\b|\bohne\s+gesang\b|\bplayback\b|\bbase\s+musicale\b`, "instrumental"},
	[2]string{`\b(acelerad[oa]|acceleree?|accelerat[oa]|velocizzat[oa]|beschleunigt)\b`, "sped up"},
	[2]string{`\b(ralentizad[oa]|desacelerad[oa]|ralentie?|rallentat[oa]|verlangsamt)\b`, "slowed"},
	[2]string{`^\s*remix\s+(de|di|do|da|por|par|von|by)\s+(.+?)\s*$`, "$2 remix"},
	[2]string{`\bverlangert\b`, "extended"},
	[2]string{`\b(maqueta|maquette|demo-?(version|aufnahme))\b`, "demo"},
	[2]string{`\bklavier\b|\b(klavier|piano)-?(version|fassung)\b`, "piano version"},
	[2]string{`\b(orquestr?al|orchestrale|orquestrad[oa]|orquestad[oa]|symphonique|orchester-?(version|fassung))\b|\b` + form + `\s+sinfonic[oa]\b|^\s*sinfonic[oa]\s*$|\bsinfonische?\b`, "orchestral"},
	[2]string{`\b(con|com|avec|mit)\s+(\S+\s+)?(orquestra|orquesta|orchestre|orchester|orchestra)\b`, "orchestral"},
	[2]string{`\b(regravacao|regravad[oa]|regrabacion|regrabad[oa]|reenregistree?|neuaufnahme|neu\s+aufgenommen)\b`, "re-recorded"},
	[2]string{`\b(a\s?cap+ela)\b`, "a cappella"},
	[2]string{`\b(zum\s+mitsingen|para\s+cantar|pour\s+chanter|da\s+cantare)\b`, "sing along"},
	// Sung in another language, often to the same music.
	[2]string{`^\s*(cantad[oa]\s+)?(en|em|in|auf)\s+(espanol|espanhol|castellano|castelhano|spagnolo|espagnol|spanisch|ingles|inglese|anglais|englisch|` +
		`portugues|portoghese|portugais|portugiesisch|frances|francese|francais|franzosisch|italiano|italien|italienisch|aleman|alemao|tedesco|allemand|deutsch)\s*$`, "$3 version"},
	// What says nothing about the recording.
	[2]string{`\b` + form + `\s+(remasterizada|remasterisee|rimasterizzata)\b`, "remastered version"},
	[2]string{`\b(remasteri[sz]ad[oa]|remasterisee?|rimasterizzat[oa]|remasterisiert|remasterizacion|remasterizacao)(\s+(en|em|nel|in|de))?\b`, "remastered"},
	[2]string{`\b(edicion|edicao|edition|edizione)\s+(super\s+)?(deluxe|de\s+lujo|de\s+luxo|de\s+luxe)\b`, "deluxe edition"},
	[2]string{`\b(pista|faixa|titre|piste|traccia|tema)\s+(bonus|extra|adicional)\b`, "bonus track"},
	[2]string{`\b(album|single|video)-?(version|fassung)\b`, "$1 version"},
	[2]string{`^\s*` + form + `\s+(clean|limpi?a)(\s+(remaster(ed)?|\d{4}|hd|hq|4k))*\s*$`, "clean version"},
	[2]string{`^\s*` + form + `\s+((del?|do|da|dell)\b\s*(l?['’]\s*|la\s+)?|d['’])?(album|single|sencillo|singolo|(lyrics?\s+)?video(clip)?(\s+oficial)?|oficial|officielle|ufficiale|completa|complete|integrale?|explicit[ae]?|full|lyrics?|lp|(super\s+)?deluxe|remaster(ed)?)(\s+(remaster(ed)?|\d{4}|hd|hq|4k))*\s*$`, "album version"},
	// Without "del" it is the style.
	[2]string{`^\s*` + form + `\s+(del|do)\s+disco\s*$`, "album version"},
	[2]string{`\b(original|kurz|neu|studio|club|film)-?fassung\b|\b(original|kurz|studio|club|film)version\b`, "$1$2 version"},
	[2]string{`\b(versione|versao|fassung)\b`, "version"},
	// Without the dot it is Spanish for "see".
	[2]string{`\b(japanese|korean|chinese|english|spanish|album|single|short|full|tv)\s+ver\s*$`, "$1 version"},
	[2]string{`^\s*((tema|musica|cancion|extrait|tire|titelsong)\s+)?(de|del|do|da|du|dal|dalla|aus\s+de[mr])\s+(la\s+)?(pelicula|filme?|novela|telenovela|serie|musical)\b`, "from the movie"},
	[2]string{`^\s*(banda\s+sonora|bso|trilha\s+sonora|bande\s+originale|colonna\s+sonora)\b`, "from the soundtrack"},
	[2]string{`^\s*(` + official + `\s+` + film + `|` + film + `\s+` + official + `|video\s*(clip[es]?|musical)|musikvideo|` +
		film + `\s+(con|com|avec|mit|col)\s+(letra|paroles|testo|text))(\s+(en\s+)?(hd|hq|4k))?\s*$`, "official video"},
)

// written tells of the words on the screen. These are names of songs as well,
// so they count in brackets only: "Artist - Paroles" is a song.
var written = regexp.MustCompile(`(?i)^\s*((con|com|avec|mit|col|\+)\s+)?(letras?|paroles|testo|songtext|legendad[oa]|subtitulad[oa]|clipe?)` +
	`(\s*[/+&-]\s*(lyrics?|letra|paroles|testo|traducao|traduccion|traduction|legendado))?\s*$`)

func translate(s string, lists ...[]phrase) string {
	s = bare(s)
	for _, list := range lists {
		for _, w := range list {
			s = w.re.ReplaceAllString(s, w.to)
		}
	}
	return s
}

// English puts the words for versions in a note, that is what stands in
// brackets or behind a dash, into English.
func English(note string) string { return translate(note, anywhere, inNote) }
