package textnorm

import (
	"math"
	"strings"
	"unicode"
)

// Script identifier constants returned by DetectLanguage.
const (
	ScriptLatin   = "latin"
	ScriptArabic  = "arabic"
	ScriptBengali = "bengali"
	ScriptUnknown = "unknown"
)

// Detection holds the deterministic language and script classification result.
type Detection struct {
	Language   string  `json:"language"`
	Confidence float64 `json:"confidence"`
	Script     string  `json:"script"`
}

var (
	urduStopwords = map[string]struct{}{
		"ہے": {}, "ہیں": {}, "کا": {}, "کی": {}, "کے": {}, "کو": {},
		"سے": {}, "میں": {}, "نے": {}, "پر": {}, "اور": {}, "یہ": {},
		"وہ": {}, "تھا": {}, "تھی": {}, "تھے": {}, "نہیں": {}, "بھی": {},
		"جب": {}, "اب": {}, "پھر": {}, "ہم": {}, "تم": {}, "آپ": {},
		"کیوں": {}, "کیا": {}, "مگر": {}, "اگر": {}, "کچھ": {}, "سب": {},
		"ہو": {}, "تو": {}, "جو": {},
	}

	arabicStopwords = map[string]struct{}{
		"في": {}, "من": {}, "على": {}, "إلى": {}, "الى": {}, "عن": {},
		"مع": {}, "هذا": {}, "هذه": {}, "التي": {}, "الذي": {}, "كان": {},
		"كانت": {}, "ما": {}, "لا": {}, "لم": {}, "لن": {}, "إن": {},
		"ان": {}, "أن": {}, "كل": {}, "قد": {}, "لقد": {}, "بين": {},
		"عند": {}, "ثم": {}, "أو": {}, "او": {}, "يا": {}, "أنت": {},
		"أنا": {}, "نحن": {}, "هو": {}, "هي": {}, "هم": {}, "كما": {},
		"ولكن": {},
	}

	turkishStopwords = map[string]struct{}{
		"ve": {}, "bir": {}, "bu": {}, "da": {}, "de": {}, "ile": {},
		"için": {}, "icin": {}, "gibi": {}, "ben": {}, "sen": {}, "biz": {},
		"siz": {}, "ne": {}, "ki": {}, "ama": {}, "fakat": {}, "çok": {},
		"cok": {}, "her": {}, "var": {}, "yok": {}, "değil": {}, "degil": {},
		"kadar": {}, "olan": {}, "olarak": {}, "mi": {}, "mı": {}, "mu": {},
		"mü": {}, "neden": {}, "nasıl": {}, "nasil": {}, "artık": {}, "artik": {},
		"belki": {}, "sadece": {}, "daha": {}, "şimdi": {}, "simdi": {},
	}

	englishStopwords = map[string]struct{}{
		"the": {}, "and": {}, "of": {}, "to": {}, "in": {}, "is": {},
		"that": {}, "it": {}, "for": {}, "with": {}, "as": {}, "was": {},
		"on": {}, "are": {}, "they": {}, "be": {}, "at": {}, "this": {},
		"have": {}, "from": {}, "or": {}, "by": {}, "not": {}, "but": {},
		"what": {}, "all": {}, "were": {}, "when": {}, "we": {}, "there": {},
		"can": {}, "an": {}, "your": {}, "which": {}, "their": {}, "if": {},
		"will": {}, "would": {}, "she": {}, "he": {}, "my": {}, "you": {},
		"our": {}, "his": {}, "her": {}, "into": {}, "through": {}, "like": {},
		"where": {}, "who": {}, "upon": {},
	}
)

// DetectLanguage deterministically classifies text into one of Qafia's 5
// supported languages (en, ur, bn, tr, ar) using Unicode script counts and
// language-specific character and stopword tie-breakers.
func DetectLanguage(text string) Detection {
	nfc := NormalizeNFC(text)
	var latCount, arCount, bnCount int

	for _, r := range nfc {
		switch {
		case unicode.In(r, unicode.Bengali):
			bnCount++
		case unicode.In(r, unicode.Arabic):
			arCount++
		case unicode.In(r, unicode.Latin):
			latCount++
		}
	}

	total := latCount + arCount + bnCount
	if total == 0 {
		return Detection{
			Language:   LangEN,
			Confidence: 0,
			Script:     ScriptUnknown,
		}
	}

	if bnCount >= arCount && bnCount >= latCount {
		return Detection{
			Language:   LangBN,
			Confidence: roundConfidence(float64(bnCount) / float64(total)),
			Script:     ScriptBengali,
		}
	}

	if arCount >= latCount && arCount >= bnCount {
		lang, subConf := classifyArabicScript(nfc)
		ratio := float64(arCount) / float64(total)
		return Detection{
			Language:   lang,
			Confidence: roundConfidence(ratio * subConf),
			Script:     ScriptArabic,
		}
	}

	lang, subConf := classifyLatinScript(nfc)
	ratio := float64(latCount) / float64(total)
	return Detection{
		Language:   lang,
		Confidence: roundConfidence(ratio * subConf),
		Script:     ScriptLatin,
	}
}

func classifyArabicScript(nfc string) (string, float64) {
	var urScore, arScore int

	for _, r := range nfc {
		switch r {
		case 'ٹ', 'پ', 'چ', 'ڈ', 'ڑ', 'ژ', 'گ', 'ں', 'ھ', 'ہ', 'ۂ', 'ے', 'ۓ', 'ی':
			urScore += 3
		case 'ة', 'ي', 'ى', 'ك', 'أ', 'إ':
			arScore += 3
		}
	}

	for _, tok := range tokenizeWords(nfc) {
		cleaned := foldArabicUrdu(tok, false)
		if _, ok := urduStopwords[cleaned]; ok {
			urScore += 4
		}
		if _, ok := arabicStopwords[tok]; ok {
			arScore += 4
		}
		if strings.HasPrefix(tok, "ال") && len([]rune(tok)) > 3 {
			arScore += 2
		}
	}

	if urScore == 0 && arScore == 0 {
		return LangAR, 0.55
	}
	if urScore > arScore {
		margin := float64(urScore-arScore) / float64(urScore+arScore)
		return LangUR, 0.65 + 0.35*margin
	}
	if arScore > urScore {
		margin := float64(arScore-urScore) / float64(urScore+arScore)
		return LangAR, 0.65 + 0.35*margin
	}
	return LangAR, 0.55
}

func classifyLatinScript(nfc string) (string, float64) {
	var trScore, enScore int

	for _, r := range nfc {
		switch r {
		case 'ğ', 'Ğ', 'ş', 'Ş', 'ı', 'İ', 'ç', 'Ç', 'ö', 'Ö', 'ü', 'Ü':
			trScore += 3
		}
	}

	lowerTR := LowerTurkish(nfc)
	for _, tok := range tokenizeWords(lowerTR) {
		if _, ok := turkishStopwords[tok]; ok {
			trScore += 3
		}
	}

	lowerEN := lowerLatinSafe(nfc)
	for _, tok := range tokenizeWords(lowerEN) {
		if _, ok := englishStopwords[tok]; ok {
			enScore += 3
		}
	}

	if trScore > enScore {
		margin := float64(trScore-enScore) / float64(trScore+enScore)
		return LangTR, 0.65 + 0.35*margin
	}
	if enScore > trScore {
		margin := float64(enScore-trScore) / float64(trScore+enScore)
		return LangEN, 0.65 + 0.35*margin
	}
	return LangEN, 0.75
}

func tokenizeWords(s string) []string {
	raw := strings.Fields(s)
	words := make([]string, 0, len(raw))
	for _, r := range raw {
		trimmed := strings.TrimFunc(r, func(c rune) bool {
			return !unicode.IsLetter(c) && !unicode.IsMark(c) && !unicode.IsNumber(c)
		})
		if trimmed != "" {
			words = append(words, trimmed)
		}
	}
	return words
}

func roundConfidence(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*1000) / 1000
}
