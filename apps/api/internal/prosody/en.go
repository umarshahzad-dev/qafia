package prosody

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

var irregularRimesEN = map[string]string{
	"love": "uv", "dove": "uv", "above": "uv", "glove": "uv", "shove": "uv",
	"move": "uuv", "prove": "uuv", "improve": "uuv", "remove": "uuv",
	"come": "um", "some": "um", "become": "um",
	"home": "oum", "roam": "oum", "foam": "oum", "dome": "oum",
	"one": "un", "done": "un", "none": "un", "sun": "un", "run": "un", "fun": "un", "son": "un", "won": "un", "begun": "un",
	"stone": "oun", "alone": "oun", "bone": "oun", "tone": "oun", "own": "oun", "known": "oun", "shown": "oun", "grown": "oun", "blown": "oun", "flown": "oun", "throne": "oun",
	"gone": "on", "upon": "on", "dawn": "on", "drawn": "on", "lawn": "on",
	"eye": "ai", "sky": "ai", "fly": "ai", "high": "ai", "sigh": "ai", "die": "ai", "lie": "ai", "tie": "ai", "by": "ai", "my": "ai", "why": "ai", "cry": "ai", "dry": "ai", "try": "ai", "shy": "ai", "nigh": "ai", "skyward": "ard",
	"said": "ed", "head": "ed", "dead": "ed", "bed": "ed", "red": "ed", "bread": "ed", "lead": "ed", "read": "ed", "thread": "ed", "tread": "ed", "instead": "ed", "spread": "ed",
	"great": "eit", "wait": "eit", "late": "eit", "fate": "eit", "gate": "eit", "state": "eit", "weight": "eit", "eight": "eit", "straight": "eit",
	"heart": "art", "part": "art", "art": "art", "start": "art", "apart": "art", "depart": "art",
	"storm": "orm", "warm": "orm", "swarm": "orm", "form": "orm", "dorm": "orm",
	"bear": "eir", "wear": "eir", "tear": "eir", "swear": "eir", "care": "eir", "fair": "eir", "air": "eir", "there": "eir", "where": "eir", "hair": "eir", "pair": "eir", "stare": "eir", "share": "eir", "prayer": "eir", "despair": "eir",
	"here": "ir", "near": "ir", "clear": "ir", "fear": "ir", "year": "ir", "dear": "ir", "hear": "ir", "ear": "ir", "appear": "ir", "sphere": "ir",
	"word": "ird", "bird": "ird", "heard": "ird", "third": "ird",
	"door": "or", "more": "or", "floor": "or", "shore": "or", "before": "or", "core": "or", "roar": "or", "pour": "or", "four": "or", "war": "or", "for": "or", "nor": "or", "lore": "or",
	"know": "ou", "go": "ou", "no": "ou", "so": "ou", "slow": "ou", "snow": "ou", "flow": "ou", "glow": "ou", "show": "ou", "grow": "ou", "below": "ou", "throw": "ou", "toe": "ou", "woe": "ou", "shadow": "ou", "window": "ou",
	"blue": "uu", "true": "uu", "you": "uu", "through": "uu", "new": "uu", "dew": "uu", "few": "uu", "view": "uu", "knew": "uu", "grew": "uu", "flew": "uu", "do": "uu", "to": "uu", "two": "uu", "who": "uu", "too": "uu",
	"star": "ar", "far": "ar", "are": "ar", "car": "ar", "scar": "ar", "ajar": "ar",
	"now": "au", "how": "au", "cow": "au", "brow": "au", "bow": "au", "bough": "au", "vow": "au", "allow": "au",
	"earth": "irth", "birth": "irth", "worth": "irth", "mirth": "irth",
	"wind": "ind", "find": "ind", "mind": "ind", "kind": "ind", "blind": "ind", "behind": "ind",
	"song": "ong", "long": "ong", "strong": "ong", "wrong": "ong", "along": "ong", "belong": "ong",
	"they": "ei", "grey": "ei", "gray": "ei", "way": "ei", "day": "ei", "say": "ei", "may": "ei", "play": "ei", "stay": "ei", "away": "ei", "today": "ei", "obey": "ei",
	"sea": "ii", "tree": "ii", "free": "ii", "me": "ii", "be": "ii", "we": "ii", "he": "ii", "she": "ii", "see": "ii", "thee": "ii", "key": "ii", "tea": "ii", "flee": "ii", "degree": "ii", "memory": "ii",
	"trees": "iiz", "breeze": "iiz", "seas": "iiz", "please": "iiz", "freeze": "iiz", "keys": "iiz",
	"skies": "aiz", "rise": "aiz", "eyes": "aiz", "flies": "aiz", "sighs": "aiz", "lies": "aiz", "ties": "aiz", "dies": "aiz", "cries": "aiz", "wise": "aiz",
	"soul": "oul", "goal": "oul", "roll": "oul", "toll": "oul", "whole": "oul",
	"fire": "air", "desire": "air", "choir": "air", "higher": "air",
	"breath": "eth", "death": "eth", "beneath": "iith",
	"friend": "end", "end": "end", "send": "end", "mend": "end", "bend": "end", "defend": "end",
	"blood": "ud", "flood": "ud", "mud": "ud",
	"good": "uud", "wood": "uud", "stood": "uud", "hood": "uud",
	"rain": "ein", "pain": "ein", "vain": "ein", "again": "en",
	"been": "in", "in": "in", "thin": "in", "sin": "in", "within": "in", "begin": "in",
	"seen": "iin", "green": "iin", "queen": "iin", "between": "iin", "clean": "iin",
	"moon": "uun", "soon": "uun", "noon": "uun", "tune": "uun", "june": "uun",
	"heaven": "even", "seven": "even",
}

func analyzeEN(stanzas [][]string, lineCount, stanzaCount int) Result {
	lines := flattenStanzas(stanzas)
	syllables := make([]int, len(lines))
	keys := make([]string, len(lines))

	for i, line := range lines {
		syllables[i] = countLineSyllablesEN(line)
		keys[i] = rhymeKeyEN(lastWord(line))
	}

	rhymeScheme := assignRhymeScheme(stanzas, keys)
	mode, ratio := modeWithinTolerance(syllables, 1)

	pattern := "free"
	if lineCount == 3 && syllables[0] >= 4 && syllables[0] <= 6 && syllables[1] >= 6 && syllables[1] <= 8 && syllables[2] >= 4 && syllables[2] <= 6 && rhymeScheme == "free" {
		pattern = "haiku"
	} else if ratio >= 0.70 && mode > 0 {
		pattern = strconv.Itoa(mode)
	}

	formHint := detectFormHintEN(stanzas, lineCount, rhymeScheme, pattern)

	return Result{
		Language:    textnorm.LangEN,
		LineCount:   lineCount,
		StanzaCount: stanzaCount,
		RhymeScheme: rhymeScheme,
		FormHint:    formHint,
		Meter: Meter{
			System:           "syllable_rhyme",
			Pattern:          pattern,
			SyllablesPerLine: syllables,
		},
	}
}

func detectFormHintEN(stanzas [][]string, lineCount int, rhymeScheme, pattern string) string {
	if pattern == "haiku" {
		return "haiku"
	}
	if rhymeScheme == "free" {
		return "free"
	}
	if lineCount == 14 && (strings.Contains(rhymeScheme, "GG") || len(stanzas) == 4 || len(stanzas) == 2 || len(stanzas) == 1) {
		return "sonnet"
	}
	if lineCount == 5 && rhymeScheme == "AABBA" {
		return "limerick"
	}
	if allStanzasLen(stanzas, 2) {
		return "couplet"
	}
	if lineCount == 4 || (len(stanzas) >= 1 && allStanzasLen(stanzas, 4)) {
		return "quatrain"
	}
	if allStanzasLen(stanzas, 3) {
		return "tercet"
	}
	return "rhymed"
}

func allStanzasLen(stanzas [][]string, n int) bool {
	if len(stanzas) == 0 {
		return false
	}
	for _, st := range stanzas {
		if len(st) != n {
			return false
		}
	}
	return true
}

func countLineSyllablesEN(line string) int {
	total := 0
	i := 0
	n := len(line)
	for i < n {
		for i < n && line[i] == ' ' {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && line[i] != ' ' {
			i++
		}
		total += countWordSyllablesEN(line[start:i])
	}
	return total
}

func countWordSyllablesEN(word string) int {
	clean := cleanAlphaEN(word)
	if clean == "" {
		return 0
	}
	if len(clean) <= 3 {
		return 1
	}

	count := 0
	prevVowel := false
	for i := 0; i < len(clean); i++ {
		v := isVowelEN(clean[i])
		if v && !prevVowel {
			count++
		}
		prevVowel = v
	}

	// Silent trailing 'e' (excluding consonant+'le' like "little"/"sparkle" and "ee"/"oe"/"ye").
	if strings.HasSuffix(clean, "e") && !strings.HasSuffix(clean, "ee") && !strings.HasSuffix(clean, "oe") && !strings.HasSuffix(clean, "ye") {
		isConsonantLE := len(clean) >= 3 && strings.HasSuffix(clean, "le") && !isVowelEN(clean[len(clean)-3])
		if !isConsonantLE && count > 1 {
			count--
		}
	}

	// Silent "-ed" after consonants other than 't' or 'd'.
	if strings.HasSuffix(clean, "ed") && len(clean) > 3 {
		prev := clean[len(clean)-3]
		if prev != 't' && prev != 'd' && !isVowelEN(prev) && count > 1 {
			count--
		}
	}

	// Silent "-es" after consonants other than sibilants/palatals.
	if strings.HasSuffix(clean, "es") && len(clean) > 3 {
		prev := clean[len(clean)-3]
		if prev != 's' && prev != 'z' && prev != 'x' && prev != 'c' && prev != 'g' && prev != 'h' && !isVowelEN(prev) && count > 1 {
			count--
		}
	}

	// Hiatuses like "poem", "poet", "lion" (note "quiet" is already 2 syllables: qu + iet).
	if strings.Contains(clean, "poem") || strings.Contains(clean, "poet") || strings.Contains(clean, "lion") {
		count++
	}

	if count < 1 {
		return 1
	}
	return count
}

func rhymeKeyEN(word string) string {
	w := cleanAlphaEN(word)
	if w == "" {
		return ""
	}
	if rime, ok := irregularRimesEN[w]; ok {
		return rime
	}

	// Common multi-syllable unstressed suffixes that preserve exact rhyme.
	for _, suf := range []string{"tion", "sion", "ness", "less", "ment", "ing", "ight", "ough"} {
		if strings.HasSuffix(w, suf) {
			switch suf {
			case "ight":
				return "ait"
			case "tion", "sion":
				return "shun"
			case "ing":
				return "ing"
			default:
				return suf
			}
		}
	}

	// Check silent trailing 'e' (V + C + 'e' pattern).
	silentE := false
	base := w
	if len(w) >= 3 && strings.HasSuffix(w, "e") && !strings.HasSuffix(w, "ee") && !strings.HasSuffix(w, "ie") && !strings.HasSuffix(w, "ye") && !strings.HasSuffix(w, "oe") {
		if !isVowelEN(w[len(w)-2]) && isVowelEN(w[len(w)-3]) {
			silentE = true
			base = w[:len(w)-1]
		}
	}

	// Find last vowel group in base.
	lastVEnd := -1
	for i := len(base) - 1; i >= 0; i-- {
		if isVowelEN(base[i]) {
			lastVEnd = i
			break
		}
	}
	if lastVEnd == -1 {
		return base
	}
	lastVStart := lastVEnd
	for lastVStart > 0 && isVowelEN(base[lastVStart-1]) {
		lastVStart--
	}

	vowel := base[lastVStart : lastVEnd+1]
	coda := canonicalCodaEN(base[lastVEnd+1:])
	phonVowel := canonicalVowelEN(vowel, silentE)
	return phonVowel + coda
}

func canonicalVowelEN(v string, silentE bool) string {
	if silentE {
		switch v {
		case "a":
			return "ei"
		case "e":
			return "ii"
		case "i", "y":
			return "ai"
		case "o":
			return "ou"
		case "u":
			return "uu"
		}
	}
	switch v {
	case "ai", "ay", "ei", "ey":
		return "ei"
	case "ee", "ea", "ie":
		return "ii"
	case "oa":
		return "ou"
	case "oo", "ue", "ew", "ui":
		return "uu"
	case "au", "aw":
		return "oo"
	case "oi", "oy":
		return "oi"
	case "ou", "ow":
		return "au"
	case "y":
		return "i"
	default:
		return v
	}
}

func canonicalCodaEN(coda string) string {
	if coda == "" {
		return ""
	}
	coda = strings.ReplaceAll(coda, "ck", "k")
	coda = strings.ReplaceAll(coda, "ph", "f")
	if len(coda) >= 2 && coda[len(coda)-1] == coda[len(coda)-2] {
		coda = coda[:len(coda)-1]
	}
	return coda
}

func cleanAlphaEN(word string) string {
	// Fast path: trim leading/trailing ASCII non-letters; if interior is all 'a'..'z', return slice directly.
	start := 0
	end := len(word)
	for start < end && word[start] < 0x80 && !isASCIIAlpha(word[start]) {
		start++
	}
	for end > start && word[end-1] < 0x80 && !isASCIIAlpha(word[end-1]) {
		end--
	}
	sub := word[start:end]
	allLowerASCII := true
	for i := 0; i < len(sub); i++ {
		if sub[i] < 'a' || sub[i] > 'z' {
			allLowerASCII = false
			break
		}
	}
	if allLowerASCII {
		return sub
	}

	var b strings.Builder
	b.Grow(len(sub))
	for _, r := range strings.ToLower(sub) {
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		} else if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isVowelEN(c byte) bool {
	switch c {
	case 'a', 'e', 'i', 'o', 'u', 'y':
		return true
	default:
		return false
	}
}
