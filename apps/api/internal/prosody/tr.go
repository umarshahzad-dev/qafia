package prosody

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

var turkishRedifSuffixes = []string{
	"larımda", "lerimde", "larından", "lerinden",
	"larım", "lerim", "ların", "lerin", "larda", "lerde", "lardan", "lerden",
	"ları", "leri", "lara", "lere", "ımız", "imiz", "umuz", "ümüz",
	"lar", "ler",
	"ıyor", "iyor", "uyor", "üyor",
	"acak", "ecek",
	"ınca", "ince", "unca", "ünce",
	"dığım", "diğim", "duğum", "düğüm",
	"tım", "tim", "tum", "tüm",
	"dım", "dim", "dum", "düm",
	"mış", "miş", "muş", "müş",
	"sın", "sin", "sun", "sün",
	"sız", "siz", "suz", "süz",
	"lık", "lik", "luk", "lük",
	"dan", "den", "tan", "ten",
	"dır", "dir", "dur", "dür",
	"yor", "cak", "cek",
	"ım", "im", "um", "üm",
	"ın", "in", "un", "ün",
	"da", "de", "ta", "te",
	"dı", "di", "du", "dü",
	"ca", "ce", "ça", "çe",
	"la", "le", "mı", "mi", "mu", "mü",
}

func analyzeTR(stanzas [][]string, lineCount, stanzaCount int) Result {
	lines := flattenStanzas(stanzas)
	lineWords := make([][]string, len(lines))
	syllables := make([]int, len(lines))

	for i, line := range lines {
		lineWords[i] = tokenizeLineWords(line)
		syllables[i] = countTurkishVowels(line)
	}

	mode, ratio := modeWithinTolerance(syllables, 0)
	pattern := "free"
	caesura := ""
	if ratio >= 0.70 && mode >= 5 {
		pattern = strconv.Itoa(mode)
		caesura = detectDurakTR(lineWords, mode)
	}

	// Detect word-level redif across lines if present.
	redifWords := detectWordRedifTR(lineWords)
	keys := make([]string, len(lines))
	endWords := make([]string, len(lines))

	for i, words := range lineWords {
		if len(words) == 0 {
			continue
		}
		if len(redifWords) > 0 && hasTrailingWords(words, redifWords) && len(words) > len(redifWords) {
			w := words[len(words)-len(redifWords)-1]
			endWords[i] = w
			keys[i] = "R:" + rhymeKeyTR(w)
		} else if len(redifWords) > 0 {
			w := words[len(words)-1]
			endWords[i] = w
			keys[i] = "N:" + rhymeKeyTR(w)
		} else {
			w := words[len(words)-1]
			endWords[i] = w
			keys[i] = rhymeKeyTR(w)
		}
	}

	rhymeScheme := assignRhymeScheme(stanzas, keys)
	redif := strings.Join(redifWords, " ")
	var uyakStems []string

	if rhymeScheme != "free" {
		primaryKey := selectPrimaryKeyTR(keys)
		var groupWords []string
		seen := make(map[string]struct{})
		for i, k := range keys {
			if k == primaryKey && endWords[i] != "" {
				if _, ok := seen[endWords[i]]; !ok {
					seen[endWords[i]] = struct{}{}
					groupWords = append(groupWords, endWords[i])
				}
			}
		}
		if redif == "" && len(groupWords) >= 2 {
			suffixRedif, stems := splitSuffixRedifTR(groupWords)
			if suffixRedif != "" {
				redif = suffixRedif
				uyakStems = stems
			} else {
				uyakStems = groupWords
			}
		} else {
			uyakStems = groupWords
		}
	}

	formHint := detectFormHintTR(stanzas, rhymeScheme, pattern)

	return Result{
		Language:    textnorm.LangTR,
		LineCount:   lineCount,
		StanzaCount: stanzaCount,
		RhymeScheme: rhymeScheme,
		FormHint:    formHint,
		Redif:       redif,
		UyakStems:   uyakStems,
		Meter: Meter{
			System:           "hece",
			Pattern:          pattern,
			Caesura:          caesura,
			SyllablesPerLine: syllables,
		},
	}
}

func detectWordRedifTR(lineWords [][]string) []string {
	if len(lineWords) < 2 {
		return nil
	}
	// Check common patterns: (0,1), (1,3), (0,2)
	pairs := [][2]int{{0, 1}}
	if len(lineWords) >= 4 {
		pairs = append(pairs, [2]int{1, 3}, [2]int{0, 2})
	}
	for _, p := range pairs {
		a, b := lineWords[p[0]], lineWords[p[1]]
		k := commonWordSuffixLen(a, b)
		for tryK := k; tryK >= 1; tryK-- {
			if len(a) <= tryK || len(b) <= tryK {
				continue
			}
			prevA := a[len(a)-tryK-1]
			prevB := b[len(b)-tryK-1]
			if prevA != prevB && (rhymeKeyTR(prevA) == rhymeKeyTR(prevB) || lastRuneTR(prevA) == lastRuneTR(prevB)) {
				return a[len(a)-tryK:]
			}
		}
	}
	return nil
}

func splitSuffixRedifTR(words []string) (string, []string) {
	if len(words) < 2 {
		return "", words
	}
	// Find longest common rune suffix across all words in the group.
	runesList := make([][]rune, len(words))
	minLen := len([]rune(words[0]))
	for i, w := range words {
		r := []rune(w)
		runesList[i] = r
		if len(r) < minLen {
			minLen = len(r)
		}
	}

	commonLen := 0
	for pos := 1; pos <= minLen; pos++ {
		target := runesList[0][len(runesList[0])-pos]
		match := true
		for i := 1; i < len(runesList); i++ {
			if runesList[i][len(runesList[i])-pos] != target {
				match = false
				break
			}
		}
		if !match {
			break
		}
		commonLen = pos
	}
	if commonLen < 2 {
		return "", words
	}

	commonSuffix := string(runesList[0][len(runesList[0])-commonLen:])
	for _, suf := range turkishRedifSuffixes {
		sufRunes := []rune(suf)
		if len(sufRunes) > commonLen || !strings.HasSuffix(commonSuffix, suf) {
			continue
		}
		// Ensure each remaining stem has >= 2 runes and still shares >= 1 trailing sound.
		stems := make([]string, len(runesList))
		valid := true
		for i, r := range runesList {
			stemRunes := r[:len(r)-len(sufRunes)]
			if len(stemRunes) < 2 {
				valid = false
				break
			}
			stems[i] = string(stemRunes)
		}
		if !valid {
			continue
		}
		// Check that stems themselves rhyme (share last rune or Turkish rhyme key).
		lastStemRune := []rune(stems[0])[len([]rune(stems[0]))-1]
		stemsRhyme := true
		for i := 1; i < len(stems); i++ {
			sr := []rune(stems[i])
			if sr[len(sr)-1] != lastStemRune {
				stemsRhyme = false
				break
			}
		}
		if stemsRhyme {
			return "-" + suf, stems
		}
	}
	return "", words
}

func selectPrimaryKeyTR(keys []string) string {
	counts := make(map[string]int, len(keys))
	bestKey := ""
	bestCount := 0
	for _, k := range keys {
		if k == "" {
			continue
		}
		counts[k]++
		if counts[k] > bestCount {
			bestCount = counts[k]
			bestKey = k
		}
	}
	return bestKey
}

func detectFormHintTR(stanzas [][]string, rhymeScheme, pattern string) string {
	if rhymeScheme == "free" && pattern == "free" {
		return "free"
	}
	switch pattern {
	case "7", "8", "11", "14":
		return "hece_" + pattern
	}
	if allStanzasLen(stanzas, 4) && rhymeScheme != "free" {
		return "quatrain"
	}
	if rhymeScheme != "free" {
		return "rhymed"
	}
	return "free"
}

func countTurkishVowels(s string) int {
	count := 0
	for _, r := range s {
		if isTurkishVowel(r) {
			count++
		}
	}
	return count
}

func isTurkishVowel(r rune) bool {
	switch r {
	case 'a', 'e', 'ı', 'i', 'o', 'ö', 'u', 'ü', 'â', 'î', 'û':
		return true
	default:
		return false
	}
}

func detectDurakTR(lineWords [][]string, meter int) string {
	hasWordBoundaryAt := func(words []string, target int) bool {
		cum := 0
		for i, w := range words {
			cum += countTurkishVowels(w)
			if cum == target && i < len(words)-1 {
				return true
			}
		}
		return false
	}

	countBoundary := func(targets ...int) int {
		hits := 0
		for _, words := range lineWords {
			ok := true
			for _, t := range targets {
				if !hasWordBoundaryAt(words, t) {
					ok = false
					break
				}
			}
			if ok {
				hits++
			}
		}
		return hits
	}

	switch meter {
	case 7:
		if countBoundary(3) > countBoundary(4) {
			return "3+4"
		}
		return "4+3"
	case 8:
		if countBoundary(5) > countBoundary(4) {
			return "5+3"
		}
		return "4+4"
	case 11:
		c65 := countBoundary(6)
		c443 := countBoundary(4, 8)
		if c443 > c65 {
			return "4+4+3"
		}
		return "6+5"
	case 14:
		return "7+7"
	default:
		return ""
	}
}

func lastRuneTR(word string) rune {
	var last rune
	for _, r := range word {
		if unicode.IsLetter(r) {
			last = r
		}
	}
	return last
}

func rhymeKeyTR(word string) string {
	runes := make([]rune, 0, len(word))
	for _, r := range word {
		if unicode.IsLetter(r) {
			runes = append(runes, r)
		}
	}
	if len(runes) == 0 {
		return ""
	}

	lastVIdx := -1
	for i := len(runes) - 1; i >= 0; i-- {
		if isTurkishVowel(runes[i]) {
			lastVIdx = i
			break
		}
	}
	if lastVIdx == -1 {
		return string(runes)
	}
	// Open syllable ending on a vowel (e.g. "gece"/"hece", "kara"/"yara").
	if lastVIdx == len(runes)-1 {
		if len(runes) >= 2 {
			return string(runes[len(runes)-2:])
		}
		return string(runes)
	}
	// Closed syllable: from last vowel through trailing consonants.
	return string(runes[lastVIdx:])
}
