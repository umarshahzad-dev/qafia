package prosody

import (
	"strings"
	"unicode"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

func analyzeUR(stanzas [][]string, lineCount, stanzaCount int) Result {
	lines := flattenStanzas(stanzas)
	lineWords := make([][]string, len(lines))
	syllables := make([]int, len(lines))

	for i, line := range lines {
		lineWords[i] = tokenizeLineWords(line)
		syllables[i] = countLineSyllablesUR(lineWords[i])
	}

	radifWords, anchorIndices := detectRadifUR(lineWords)
	radif := strings.Join(radifWords, " ")

	keys := make([]string, len(lines))
	qafiaByLine := make([]string, len(lines))

	for i, words := range lineWords {
		if len(words) == 0 {
			continue
		}
		if len(radifWords) > 0 && hasTrailingWords(words, radifWords) && len(words) > len(radifWords) {
			qWord := words[len(words)-len(radifWords)-1]
			qafiaByLine[i] = qWord
			keys[i] = "R:" + qafiaKeyUR(qWord)
		} else if len(radifWords) > 0 {
			keys[i] = "N:" + qafiaKeyUR(words[len(words)-1])
		} else {
			qWord := words[len(words)-1]
			qafiaByLine[i] = qWord
			keys[i] = qafiaKeyUR(qWord)
		}
	}

	rhymeScheme := assignRhymeScheme(stanzas, keys)
	isMatla := lineCount >= 2 && keys[0] != "" && keys[0] == keys[1]

	var qafiaStems []string
	if rhymeScheme != "free" {
		primaryKey := selectPrimaryRhymeKeyUR(keys, anchorIndices, isMatla)
		seen := make(map[string]struct{})
		for i, k := range keys {
			if k == primaryKey && qafiaByLine[i] != "" {
				if _, ok := seen[qafiaByLine[i]]; !ok {
					seen[qafiaByLine[i]] = struct{}{}
					qafiaStems = append(qafiaStems, qafiaByLine[i])
				}
			}
		}
	}

	formHint := detectFormHintUR(stanzas, lineCount, rhymeScheme, isMatla, radif)

	return Result{
		Language:    textnorm.LangUR,
		LineCount:   lineCount,
		StanzaCount: stanzaCount,
		RhymeScheme: rhymeScheme,
		FormHint:    formHint,
		Radif:       radif,
		QafiaStems:  qafiaStems,
		IsMatla:     isMatla,
		Meter: Meter{
			System:           "radif_qafia",
			SyllablesPerLine: syllables,
		},
	}
}

func detectRadifUR(lineWords [][]string) (radifWords []string, anchorIndices []int) {
	n := len(lineWords)
	if n < 2 {
		return nil, nil
	}

	// Candidate 1: Ghazal cadence (lines 0, 1, and every 2nd line 3, 5, ...).
	if k := commonWordSuffixLen(lineWords[0], lineWords[1]); k > 0 {
		// Verify that at least one more even-couple-end line matches if n >= 4,
		// OR accept for 2-line matla sher; if n >= 4 and line 3 has different ending,
		// check if it's AABB masnavi rather than ghazal radif.
		matchesEvenChain := n < 4 || hasTrailingWords(lineWords[3], lineWords[0][len(lineWords[0])-k:])
		if matchesEvenChain {
			bestK := findValidRadifLen(lineWords[0], lineWords[1], k)
			if bestK > 0 {
				radifWords = lineWords[0][len(lineWords[0])-bestK:]
				anchors := []int{0, 1}
				for idx := 3; idx < n; idx += 2 {
					if hasTrailingWords(lineWords[idx], radifWords) {
						anchors = append(anchors, idx)
					}
				}
				return radifWords, anchors
			}
		}
	}

	// Candidate 2: Ghazal without matla / Qita (lines 1, 3, 5, ...).
	if n >= 4 {
		if k := commonWordSuffixLen(lineWords[1], lineWords[3]); k > 0 {
			bestK := findValidRadifLen(lineWords[1], lineWords[3], k)
			if bestK > 0 {
				radifWords = lineWords[1][len(lineWords[1])-bestK:]
				anchors := []int{1, 3}
				for idx := 5; idx < n; idx += 2 {
					if hasTrailingWords(lineWords[idx], radifWords) {
						anchors = append(anchors, idx)
					}
				}
				return radifWords, anchors
			}
		}
	}

	// Candidate 3: Line 0 & 2 or 0 & 3 (e.g., ABAB or ABBA) with identical radif.
	if n >= 4 {
		for _, pair := range [][2]int{{0, 2}, {0, 3}} {
			a, b := pair[0], pair[1]
			if k := commonWordSuffixLen(lineWords[a], lineWords[b]); k > 0 {
				bestK := findValidRadifLen(lineWords[a], lineWords[b], k)
				if bestK > 0 {
					return lineWords[a][len(lineWords[a])-bestK:], []int{a, b}
				}
			}
		}
	}

	return nil, nil
}

func findValidRadifLen(a, b []string, maxK int) int {
	for k := maxK; k >= 1; k-- {
		if len(a) <= k || len(b) <= k {
			continue
		}
		prevA := a[len(a)-k-1]
		prevB := b[len(b)-k-1]
		if prevA != prevB && qafiaKeyUR(prevA) == qafiaKeyUR(prevB) {
			return k
		}
	}
	return 0
}

func commonWordSuffixLen(a, b []string) int {
	k := 0
	for i, j := len(a)-1, len(b)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
		if a[i] != b[j] {
			break
		}
		k++
	}
	return k
}

func hasTrailingWords(words, suffix []string) bool {
	if len(words) < len(suffix) || len(suffix) == 0 {
		return false
	}
	offset := len(words) - len(suffix)
	for i := range suffix {
		if words[offset+i] != suffix[i] {
			return false
		}
	}
	return true
}

func selectPrimaryRhymeKeyUR(keys []string, anchors []int, isMatla bool) string {
	if isMatla && len(keys) > 0 {
		return keys[0]
	}
	if len(anchors) > 0 && anchors[0] < len(keys) {
		return keys[anchors[0]]
	}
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

func detectFormHintUR(stanzas [][]string, lineCount int, rhymeScheme string, isMatla bool, radif string) string {
	if rhymeScheme == "free" {
		return "free"
	}
	if lineCount == 2 && isMatla {
		return "ghazal"
	}
	if lineCount == 4 && (rhymeScheme == "AAAA" || rhymeScheme == "AABA") {
		return "rubai"
	}
	if isMatla && lineCount >= 4 {
		// Check whether even-couplet pattern (AA BA CA or AAAA) holds vs AABB masnavi.
		if !allStanzasLen(stanzas, 2) || !strings.HasPrefix(rhymeScheme, "AA BB") {
			return "ghazal"
		}
		if radif != "" {
			return "ghazal"
		}
		return "masnavi"
	}
	if !isMatla && lineCount >= 4 {
		return "qita"
	}
	return "nazm"
}

// qafiaKeyUR extracts the Urdu phonetic qafia rhyme tail while keeping
// Choti Yeh ('ی') and Bari Yeh ('ے') distinct.
func qafiaKeyUR(word string) string {
	runes := cleanArabicScriptRunes(word)
	if len(runes) == 0 {
		return ""
	}

	last := normalizeURConsonant(runes[len(runes)-1])
	if last == 'ں' {
		if len(runes) >= 2 {
			prev := runes[len(runes)-2]
			if isLongVowelUR(prev) {
				return string([]rune{prev, 'ں'})
			}
			return string([]rune{normalizeURConsonant(prev), 'ں'})
		}
		return "ں"
	}

	// Silent final Heh-e-Mukhtafi (e.g. پتہ, زمانہ) rhymes with Alif (ا) when preceded by a consonant.
	if last == 'ہ' && len(runes) >= 3 && !isLongVowelUR(runes[len(runes)-2]) {
		return "ا"
	}

	if isLongVowelUR(last) {
		if len(runes) >= 2 && runes[len(runes)-2] == 'ئ' {
			return string([]rune{'ئ', last})
		}
		return string(last)
	}

	if len(runes) >= 2 && isLongVowelUR(runes[len(runes)-2]) {
		return string([]rune{runes[len(runes)-2], last})
	}
	return string(last)
}

func cleanArabicScriptRunes(word string) []rune {
	out := make([]rune, 0, len(word))
	for _, r := range word {
		if unicode.In(r, unicode.Arabic) {
			out = append(out, r)
		}
	}
	return out
}

func isLongVowelUR(r rune) bool {
	switch r {
	case 'ا', 'آ', 'و', 'ی', 'ے':
		return true
	default:
		return false
	}
}

func normalizeURConsonant(r rune) rune {
	switch r {
	case 'ذ', 'ض', 'ظ':
		return 'ز'
	case 'ث', 'ص':
		return 'س'
	case 'ط':
		return 'ت'
	case 'ح':
		return 'ہ'
	default:
		return r
	}
}

func countLineSyllablesUR(words []string) int {
	total := 0
	for _, w := range words {
		runes := cleanArabicScriptRunes(w)
		if len(runes) == 0 {
			continue
		}
		longVowels := 0
		consonants := 0
		for _, r := range runes {
			if r == 'ں' {
				continue
			}
			if isLongVowelUR(r) || r == 'ئ' || r == 'ؤ' {
				longVowels++
			} else {
				consonants++
			}
		}
		// Estimate short-vowel syllables alongside long vowels.
		est := longVowels + (consonants+1)/2
		if est < 1 {
			est = 1
		}
		total += est
	}
	return total
}
