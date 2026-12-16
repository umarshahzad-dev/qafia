// Package prosody provides deterministic, pure Go poetry prosody analysis
// across English (en), Urdu (ur), Turkish (tr), and Bengali (bn), plus a
// minimal M1 fallback for Arabic (ar).
package prosody

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

// Meter describes the rhythmic/syllabic structure detected for a poem.
type Meter struct {
	System           string `json:"system"`
	Pattern          string `json:"pattern,omitempty"`
	Caesura          string `json:"caesura,omitempty"`
	SyllablesPerLine []int  `json:"syllablesPerLine,omitempty"`
}

// Result is the deterministic prosody breakdown stored on poems.prosody_result.
type Result struct {
	Language    string   `json:"language"`
	LineCount   int      `json:"lineCount"`
	StanzaCount int      `json:"stanzaCount"`
	RhymeScheme string   `json:"rhymeScheme"`
	FormHint    string   `json:"formHint,omitempty"`
	Radif       string   `json:"radif,omitempty"`
	QafiaStems  []string `json:"qafiaStems,omitempty"`
	IsMatla     bool     `json:"isMatla,omitempty"`
	Redif       string   `json:"redif,omitempty"`
	UyakStems   []string `json:"uyakStems,omitempty"`
	Meter       Meter    `json:"meter"`
}

// Analyze runs deterministic prosody analysis on content in the specified
// language (auto-detected if empty) and always returns a valid Result.
func Analyze(lang, content string) Result {
	normLang := strings.ToLower(strings.TrimSpace(lang))
	if normLang == "" {
		normLang = textnorm.DetectLanguage(content).Language
	}
	switch normLang {
	case textnorm.LangEN, textnorm.LangUR, textnorm.LangTR, textnorm.LangBN, textnorm.LangAR:
	default:
		normLang = textnorm.LangEN
	}

	normalized := textnorm.NormalizeForProsody(normLang, content)
	stanzas := splitStanzas(normalized)
	lineCount := countLines(stanzas)
	stanzaCount := len(stanzas)

	if normLang == textnorm.LangAR {
		return Result{
			Language:    textnorm.LangAR,
			LineCount:   lineCount,
			StanzaCount: stanzaCount,
			RhymeScheme: "",
			Meter:       Meter{System: "pending_m2"},
		}
	}

	if lineCount == 0 {
		return Result{
			Language:    normLang,
			LineCount:   0,
			StanzaCount: 0,
			RhymeScheme: "",
			Meter:       Meter{System: systemForLang(normLang)},
		}
	}

	switch normLang {
	case textnorm.LangUR:
		return analyzeUR(stanzas, lineCount, stanzaCount)
	case textnorm.LangTR:
		return analyzeTR(stanzas, lineCount, stanzaCount)
	case textnorm.LangBN:
		return analyzeBN(stanzas, lineCount, stanzaCount)
	default:
		return analyzeEN(stanzas, lineCount, stanzaCount)
	}
}

func systemForLang(lang string) string {
	switch lang {
	case textnorm.LangUR:
		return "radif_qafia"
	case textnorm.LangTR:
		return "hece"
	case textnorm.LangBN:
		return "matra"
	case textnorm.LangAR:
		return "pending_m2"
	default:
		return "syllable_rhyme"
	}
}

func splitStanzas(normalized string) [][]string {
	if strings.TrimSpace(normalized) == "" {
		return nil
	}
	rawLines := strings.Split(normalized, "\n")
	var stanzas [][]string
	var cur []string
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(cur) > 0 {
				stanzas = append(stanzas, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, trimmed)
	}
	if len(cur) > 0 {
		stanzas = append(stanzas, cur)
	}
	return stanzas
}

func countLines(stanzas [][]string) int {
	total := 0
	for _, st := range stanzas {
		total += len(st)
	}
	return total
}

func flattenStanzas(stanzas [][]string) []string {
	lines := make([]string, 0, countLines(stanzas))
	for _, st := range stanzas {
		lines = append(lines, st...)
	}
	return lines
}

// assignRhymeScheme maps per-line rhyme keys to canonical stanza-grouped
// letters (e.g. "AABB", "ABAB CDCD", "AA BA CA") or "free" when no meaningful
// rhyme structure exists.
func assignRhymeScheme(stanzas [][]string, keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	if len(keys) == 1 {
		return "free"
	}

	resolved := make([]string, len(keys))
	counts := make(map[string]int, len(keys))
	for i, k := range keys {
		if k == "" {
			k = "_empty_" + strconv.Itoa(i)
		}
		resolved[i] = k
		counts[k]++
	}

	rhymingLines := 0
	for _, k := range resolved {
		if counts[k] >= 2 {
			rhymingLines++
		}
	}
	if rhymingLines == 0 {
		return "free"
	}
	if len(keys) >= 6 && float64(rhymingLines)/float64(len(keys)) < 0.34 {
		return "free"
	}
	// In a 4-line poem, a single coincidental rhyme on lines 0 and 3 (ABCA) is not a standard stanzaic rhyme.
	if len(keys) == 4 && rhymingLines == 2 && resolved[0] == resolved[3] && resolved[1] != resolved[2] {
		return "free"
	}

	labels := make(map[string]byte, len(counts))
	nextLabel := byte('A')
	var parts []string
	idx := 0
	for _, st := range stanzas {
		var sb strings.Builder
		sb.Grow(len(st))
		for range st {
			k := resolved[idx]
			idx++
			ch, ok := labels[k]
			if !ok {
				if nextLabel <= 'Z' {
					ch = nextLabel
					nextLabel++
				} else {
					ch = '?'
				}
				labels[k] = ch
			}
			sb.WriteByte(ch)
		}
		parts = append(parts, sb.String())
	}
	return strings.Join(parts, " ")
}

func tokenizeLineWords(line string) []string {
	fields := strings.Fields(line)
	words := make([]string, 0, len(fields))
	for _, f := range fields {
		w := strings.TrimFunc(f, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsNumber(r)
		})
		if w != "" {
			words = append(words, w)
		}
	}
	return words
}

func lastWord(line string) string {
	end := len(line)
	for end > 0 {
		r, size := lastRuneInString(line[:end])
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) {
			break
		}
		end -= size
	}
	if end == 0 {
		return ""
	}
	start := end
	for start > 0 {
		r, size := lastRuneInString(line[:start])
		if unicode.IsSpace(r) {
			break
		}
		start -= size
	}
	return strings.TrimFunc(line[start:end], func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsNumber(r)
	})
}

func lastRuneInString(s string) (rune, int) {
	if len(s) == 0 {
		return 0, 0
	}
	b := s[len(s)-1]
	if b < 0x80 {
		return rune(b), 1
	}
	// Walk back at most 4 bytes for UTF-8 rune start.
	i := len(s) - 1
	for i > 0 && (s[i]&0xC0) == 0x80 {
		i--
	}
	for _, r := range s[i:] {
		return r, len(s) - i
	}
	return rune(b), 1
}

func modeWithinTolerance(values []int, tol int) (mode int, ratio float64) {
	if len(values) == 0 {
		return 0, 0
	}
	freq := make(map[int]int, len(values))
	bestCount := 0
	for _, v := range values {
		if v <= 0 {
			continue
		}
		freq[v]++
		if freq[v] > bestCount || (freq[v] == bestCount && v < mode) {
			bestCount = freq[v]
			mode = v
		}
	}
	if mode == 0 {
		return 0, 0
	}
	matched := 0
	for _, v := range values {
		diff := v - mode
		if diff < 0 {
			diff = -diff
		}
		if diff <= tol {
			matched++
		}
	}
	return mode, float64(matched) / float64(len(values))
}
