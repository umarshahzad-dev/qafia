package prosody

import (
	"strings"
	"unicode"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

var pronominalSuffixesAR = []struct {
	label string
	runes []rune
}{
	{"هما", []rune("هما")},
	{"ها", []rune("ها")},
	{"هم", []rune("هم")},
	{"هن", []rune("هن")},
}

func analyzeAR(stanzas [][]string, lineCount, stanzaCount int) Result {
	lines := flattenStanzas(stanzas)
	syllables := make([]int, len(lines))
	keys := make([]string, len(lines))
	rawis := make([]string, len(lines))
	endWords := make([]string, len(lines))

	for i, line := range lines {
		syllables[i] = countLineSyllablesAR(line)
		endWord := lastWord(line)
		if endWord == "" {
			continue
		}
		endWords[i] = endWord
		rawis[i], keys[i] = extractRawiAndKeyAR(endWord)
	}

	rhymeScheme := assignRhymeScheme(stanzas, keys)
	isMatla := lineCount >= 2 && keys[0] != "" && keys[0] == keys[1]

	var dominantRawi string
	var qafiaStems []string
	if rhymeScheme != "free" {
		primaryKey := selectPrimaryKeyAR(keys, isMatla)
		seen := make(map[string]struct{})
		for i, k := range keys {
			if k == primaryKey {
				if dominantRawi == "" && rawis[i] != "" {
					dominantRawi = rawis[i]
				}
				if endWords[i] != "" {
					if _, ok := seen[endWords[i]]; !ok {
						seen[endWords[i]] = struct{}{}
						qafiaStems = append(qafiaStems, endWords[i])
					}
				}
			}
		}
	}

	formHint := detectFormHintAR(stanzas, keys, lineCount, rhymeScheme, isMatla)

	return Result{
		Language:    textnorm.LangAR,
		LineCount:   lineCount,
		StanzaCount: stanzaCount,
		RhymeScheme: rhymeScheme,
		FormHint:    formHint,
		QafiaStems:  qafiaStems,
		IsMatla:     isMatla,
		Rawi:        dominantRawi,
		Meter: Meter{
			System:           "qafiya_rawi",
			SyllablesPerLine: syllables,
		},
	}
}

// extractRawiAndKeyAR extracts the classical Arabic rawi consonant and
// qafiya rhyme key from the normalized line-final word.
func extractRawiAndKeyAR(word string) (string, string) {
	runes := cleanArabicScriptRunes(word)
	n := len(runes)
	if n == 0 {
		return "", ""
	}
	if n == 1 {
		ch := string(runes[0])
		return ch, ch
	}

	if rawi, key, ok := extractPronominalWaslAR(runes); ok {
		return rawi, key
	}

	last := runes[n-1]

	// Feminine ta marbuta (-ة) resolves rawi to the preceding consonant/base.
	if last == 'ة' && n >= 3 {
		prev := string(runes[n-2])
		return prev, prev + ":ة"
	}

	// Plural verb -وا (alif al-fariqa) resolves to preceding consonant + و.
	if n >= 4 && runes[n-2] == 'و' && last == 'ا' && !isArabicLongVowel(runes[n-3]) {
		c := string(runes[n-3])
		return c, c + ":و"
	}

	// Trailing wasl long vowels (ا, و, ي, ى) preceded by a consonant.
	// 'و' before 'ى' (e.g. هوى) and 'ي' before 'ا' (e.g. دنيا) act as consonants.
	if isArabicLongVowel(last) {
		prev := runes[n-2]
		if !isArabicLongVowel(prev) || (prev == 'و' && last == 'ى') || (prev == 'ي' && last == 'ا') {
			vowel := last
			if vowel == 'ى' {
				vowel = 'ا'
			}
			return string(prev), string(prev) + ":" + string(vowel)
		}
	}

	ch := string(last)
	return ch, ch
}

func extractPronominalWaslAR(runes []rune) (rawi, key string, ok bool) {
	n := len(runes)
	for _, suf := range pronominalSuffixesAR {
		slen := len(suf.runes)
		if n-slen < 2 {
			continue
		}
		if runesEqual(runes[n-slen:], suf.runes) {
			stemLast := runes[n-slen-1]
			if isArabicLongVowel(stemLast) {
				// Long vowel before pronominal -ها/-هم (e.g. ضحاها): ه acts as rawi anchor.
				return "ه", string(stemLast) + ":" + suf.label, true
			}
			c := string(stemLast)
			return c, c + ":" + suf.label, true
		}
	}

	// Single trailing -ه attached to a consonant-final stem of length >= 2;
	// radical -ه after a long vowel (e.g. مياه, شفاه, وجوه) retains ه as rawi.
	if runes[n-1] == 'ه' && n >= 3 {
		stemLast := runes[n-2]
		if !isArabicLongVowel(stemLast) {
			c := string(stemLast)
			return c, c + ":ه", true
		}
	}

	return "", "", false
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isArabicLongVowel(r rune) bool {
	switch r {
	case 'ا', 'و', 'ي', 'ى':
		return true
	default:
		return false
	}
}

func selectPrimaryKeyAR(keys []string, isMatla bool) string {
	if isMatla && len(keys) > 0 && keys[0] != "" {
		return keys[0]
	}
	counts := make(map[string]int, len(keys))
	for _, k := range keys {
		if k != "" {
			counts[k]++
		}
	}
	bestKey := ""
	bestCount := 0
	for _, k := range keys {
		if k == "" {
			continue
		}
		if counts[k] > bestCount {
			bestCount = counts[k]
			bestKey = k
		}
	}
	return bestKey
}

func detectFormHintAR(stanzas [][]string, keys []string, lineCount int, rhymeScheme string, isMatla bool) string {
	if rhymeScheme == "free" {
		return "free"
	}
	if lineCount == 4 && len(stanzas) == 1 && (rhymeScheme == "AABA" || rhymeScheme == "AAAA") {
		return "rubai"
	}
	if lineCount == 2 && isMatla {
		return "qasida"
	}
	if isAllMonorhymeAR(keys) {
		return "qasida"
	}
	if !strings.HasPrefix(rhymeScheme, "ABAB") && isEvenCoupletMonorhymeAR(keys) {
		if isMatla || lineCount >= 6 {
			return "qasida"
		}
		return "qita"
	}
	return "stanzaic"
}

func isAllMonorhymeAR(keys []string) bool {
	if len(keys) < 2 || keys[0] == "" {
		return false
	}
	for _, k := range keys[1:] {
		if k != keys[0] {
			return false
		}
	}
	return true
}

func isEvenCoupletMonorhymeAR(keys []string) bool {
	if len(keys) < 4 || len(keys)%2 != 0 || keys[1] == "" {
		return false
	}
	anchor := keys[1]
	for i := 3; i < len(keys); i += 2 {
		if keys[i] != anchor {
			return false
		}
	}
	return true
}

func countLineSyllablesAR(line string) int {
	total := 0
	longVowels := 0
	consonants := 0
	inWord := false

	flushWord := func() {
		if !inWord {
			return
		}
		est := longVowels + (consonants+1)/2
		if est < 1 {
			est = 1
		}
		total += est
		longVowels = 0
		consonants = 0
		inWord = false
	}

	for _, r := range line {
		if (r >= 0x0600 && r <= 0x06FF) || (r >= 0x0750 && r <= 0x077F) || (r >= 0x08A0 && r <= 0x08FF) {
			inWord = true
			if isArabicLongVowel(r) {
				longVowels++
			} else {
				consonants++
			}
			continue
		}
		if r == ' ' || r == '\t' || unicode.IsSpace(r) {
			flushWord()
		}
	}
	flushWord()
	return total
}
