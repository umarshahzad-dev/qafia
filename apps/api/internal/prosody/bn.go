package prosody

import (
	"unicode"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

func analyzeBN(stanzas [][]string, lineCount, stanzaCount int) Result {
	lines := flattenStanzas(stanzas)
	syllables := make([]int, len(lines))
	keys := make([]string, len(lines))

	for i, line := range lines {
		syllables[i] = countLineAksharBN(line)
		keys[i] = rhymeKeyBN(lastWord(line))
	}

	rhymeScheme := assignRhymeScheme(stanzas, keys)
	pattern, caesura := classifyMeterBN(stanzas, syllables, rhymeScheme)

	formHint := pattern
	if formHint == "" {
		formHint = "free"
	}

	return Result{
		Language:    textnorm.LangBN,
		LineCount:   lineCount,
		StanzaCount: stanzaCount,
		RhymeScheme: rhymeScheme,
		FormHint:    formHint,
		Meter: Meter{
			System:           "matra",
			Pattern:          pattern,
			Caesura:          caesura,
			SyllablesPerLine: syllables,
		},
	}
}

func classifyMeterBN(stanzas [][]string, syllables []int, rhymeScheme string) (pattern, caesura string) {
	if len(syllables) == 0 {
		return "free", ""
	}

	// Check Payar (14 akshar/matra, 8+6 caesura)
	payarHits := 0
	for _, s := range syllables {
		if s >= 13 && s <= 15 {
			payarHits++
		}
	}
	if rhymeScheme != "free" && float64(payarHits)/float64(len(syllables)) >= 0.60 {
		return "payar", "8+6"
	}

	// Check Tripadi: either long lines (~20 = 6+6+8 or ~26 = 8+8+10) or
	// 3-line / 6-line stanzas with AAB-style rhyme and short-short-long counts.
	tripadiHits20 := 0
	tripadiHits26 := 0
	for _, s := range syllables {
		if s >= 19 && s <= 21 {
			tripadiHits20++
		} else if s >= 25 && s <= 27 {
			tripadiHits26++
		}
	}
	if rhymeScheme != "free" && float64(tripadiHits20)/float64(len(syllables)) >= 0.60 {
		return "tripadi", "6+6+8"
	}
	if rhymeScheme != "free" && float64(tripadiHits26)/float64(len(syllables)) >= 0.60 {
		return "tripadi", "8+8+10"
	}
	if isThreeLineTripadi(stanzas, syllables, rhymeScheme) {
		return "tripadi", "6+6+8"
	}

	// Check general Aksharbritta (consistent syllable/akshar count or rhymed regular verse)
	if rhymeScheme != "free" {
		return "aksharbritta", ""
	}
	mode, ratio := modeWithinTolerance(syllables, 0)
	if mode >= 6 && ratio >= 0.75 {
		return "aksharbritta", ""
	}
	return "free", ""
}

func isThreeLineTripadi(stanzas [][]string, syllables []int, rhymeScheme string) bool {
	if rhymeScheme == "free" || len(syllables) < 3 || len(syllables)%3 != 0 {
		return false
	}
	// Check short-short-long pattern across 3-line units (e.g. 6-8, 6-8, 8-12).
	units := len(syllables) / 3
	hits := 0
	for u := 0; u < units; u++ {
		a, b, c := syllables[u*3], syllables[u*3+1], syllables[u*3+2]
		if a >= 5 && a <= 9 && b >= 5 && b <= 9 && c >= a+1 && c <= 13 {
			hits++
		}
	}
	return hits == units && (len(stanzas) == units || allStanzasLen(stanzas, 3) || len(syllables) == 6)
}

// countLineAksharBN counts Bengali orthographic akshar/matra units in a line.
// Each consonant cluster (C + ্ + C...) counts as 1, each independent vowel
// counts as 1, and coda marks (ং, ঃ, ৎ) count as 1.
func countLineAksharBN(line string) int {
	runes := []rune(line)
	count := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if !unicode.In(r, unicode.Bengali) {
			continue
		}
		// Skip combining modifiers/vowel signs attached to preceding consonant.
		if isBengaliKar(r) || r == '\u09BC' || r == '\u0981' || r == '\u09D7' || r == '\u09CD' {
			continue
		}
		if isBengaliIndependentVowel(r) || r == '\u0982' || r == '\u0983' || r == '\u09CE' {
			count++
			continue
		}
		if isBengaliConsonant(r) {
			count++
			// Consume any hasanta-joined consonants (e.g. C1 + ্ + C2) as one cluster.
			for {
				nextIdx := i + 1
				if nextIdx < len(runes) && runes[nextIdx] == '\u09BC' {
					nextIdx++
				}
				if nextIdx+1 < len(runes) && runes[nextIdx] == '\u09CD' && isBengaliConsonant(runes[nextIdx+1]) {
					i = nextIdx + 1
					continue
				}
				break
			}
		}
	}
	return count
}

type bnSyllable struct {
	vowel     rune // independent vowel, kar, or 'অ' inherent
	consonant rune // onset or coda consonant
}

func rhymeKeyBN(word string) string {
	runes := make([]rune, 0, len(word))
	for _, r := range word {
		if unicode.In(r, unicode.Bengali) && r != '\u09F7' && r != '\u0964' && r != '\u0965' && r != '\u0981' {
			runes = append(runes, r)
		}
	}
	if len(runes) == 0 {
		return ""
	}

	// Build sequence of normalized phonetic units (consonant + vowel).
	var units []bnSyllable
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if isBengaliIndependentVowel(r) {
			units = append(units, bnSyllable{vowel: foldVowelBN(r)})
			continue
		}
		if r == '\u0982' || r == '\u0983' || r == '\u09CE' {
			c := r
			if r == '\u09CE' {
				c = 'ত'
			}
			units = append(units, bnSyllable{consonant: c, vowel: 0})
			continue
		}
		if isBengaliConsonant(r) {
			// Check for nukta modifier (ড+় -> ড়, ঢ+় -> ঢ়, য+় -> য়).
			c := r
			if i+1 < len(runes) && runes[i+1] == '\u09BC' {
				switch r {
				case 'ড':
					c = '\u09DC'
				case 'ঢ':
					c = '\u09DD'
				case 'য':
					c = '\u09DF'
				}
				i++
			}
			c = foldConsonantBN(c)

			// Consume conjunct cluster consonants; keep final consonant of cluster for rime.
			for i+2 < len(runes) && runes[i+1] == '\u09CD' && isBengaliConsonant(runes[i+2]) {
				c = foldConsonantBN(runes[i+2])
				i += 2
				if i+1 < len(runes) && runes[i+1] == '\u09BC' {
					i++
				}
			}

			// Trailing explicit hasanta without following consonant.
			if i+1 < len(runes) && runes[i+1] == '\u09CD' {
				units = append(units, bnSyllable{consonant: c, vowel: 0})
				i++
				continue
			}

			// Check for explicit kar vowel sign.
			if i+1 < len(runes) && isBengaliKar(runes[i+1]) {
				units = append(units, bnSyllable{consonant: c, vowel: foldVowelBN(runes[i+1])})
				i++
				continue
			}

			// Inherent 'অ' vowel.
			units = append(units, bnSyllable{consonant: c, vowel: 'অ'})
		}
	}

	if len(units) == 0 {
		return ""
	}

	last := units[len(units)-1]
	// Case 1: Word ends in consonant with inherent 'অ' (typically silent coda in Bengali, e.g. রতন, দিন, ভয়).
	if last.consonant != 0 && last.vowel == 'অ' && len(units) >= 2 {
		prev := units[len(units)-2]
		if prev.vowel != 0 {
			return string([]rune{prev.vowel, last.consonant})
		}
		return string(last.consonant)
	}
	// Case 2: Word ends in explicit vowelless coda (ৎ, ং, ঃ).
	if last.vowel == 0 && len(units) >= 2 {
		prev := units[len(units)-2]
		if prev.vowel != 0 {
			return string([]rune{prev.vowel, last.consonant})
		}
		return string(last.consonant)
	}
	// Case 3: Word ends in explicit vowel / kar (e.g. মনে, বিরলে, বাণী, নদী, বাড়ি).
	if len(units) >= 2 {
		prev := units[len(units)-2]
		if prev.vowel != 0 && last.consonant != 0 {
			return string([]rune{prev.vowel, last.consonant, last.vowel})
		}
	}
	if last.consonant != 0 {
		return string([]rune{last.consonant, last.vowel})
	}
	return string(last.vowel)
}

func foldVowelBN(r rune) rune {
	switch r {
	case 'া', 'আ':
		return 'া'
	case 'ি', 'ী', 'ই', 'ঈ':
		return 'ি'
	case 'ু', 'ূ', 'উ', 'ঊ':
		return 'ু'
	case 'ৃ', 'ঋ':
		return 'ৃ'
	case 'ে', 'এ':
		return 'ে'
	case 'ৈ', 'ঐ':
		return 'ৈ'
	case 'ো', 'ও', 'অ':
		return 'ো'
	case 'ৌ', 'ঔ':
		return 'ৌ'
	default:
		return r
	}
}

func foldConsonantBN(r rune) rune {
	switch r {
	case 'ণ':
		return 'ন'
	case 'শ', 'ষ':
		return 'স'
	case 'য':
		return 'জ'
	default:
		return r
	}
}

func isBengaliIndependentVowel(r rune) bool {
	return r >= '\u0985' && r <= '\u0994'
}

func isBengaliConsonant(r rune) bool {
	return (r >= '\u0995' && r <= '\u09B9') || r == '\u09DC' || r == '\u09DD' || r == '\u09DF'
}

func isBengaliKar(r rune) bool {
	return (r >= '\u09BE' && r <= '\u09CC')
}
