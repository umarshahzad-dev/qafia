// Package textnorm provides pure Go 5-language Unicode normalization,
// search/query folding, tag canonicalization, and script/language detection.
package textnorm

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Supported Qafia language codes.
const (
	LangEN = "en"
	LangUR = "ur"
	LangTR = "tr"
	LangBN = "bn"
	LangAR = "ar"
)

// NormalizeNFC returns the Unicode NFC canonical form of s.
func NormalizeNFC(s string) string {
	if isASCII(s) {
		return s
	}
	return norm.NFC.String(s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// CollapseWhitespace replaces runs of Unicode whitespace with a single ASCII
// space and trims leading and trailing whitespace.
func CollapseWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		b.WriteRune(r)
		inSpace = false
	}
	out := b.String()
	return strings.TrimSuffix(out, " ")
}

// LowerTurkish applies Turkish locale-aware lowercasing (İ -> i, I -> ı)
// after NFC normalization so combining dotted I (I\u0307) also maps to i.
func LowerTurkish(s string) string {
	return strings.ToLowerSpecial(unicode.TurkishCase, NormalizeNFC(s))
}

// FoldTurkishASCII lowercases s using Turkish casing rules and folds
// Turkish-specific characters (ı, ğ, ş, ç, ö, ü, â, î, û) to ASCII equivalents.
func FoldTurkishASCII(s string) string {
	lower := LowerTurkish(s)
	var b strings.Builder
	b.Grow(len(lower))
	for _, r := range lower {
		switch r {
		case 'ı', 'î':
			b.WriteByte('i')
		case 'ğ':
			b.WriteByte('g')
		case 'ş':
			b.WriteByte('s')
		case 'ç':
			b.WriteByte('c')
		case 'ö':
			b.WriteByte('o')
		case 'ü', 'û':
			b.WriteByte('u')
		case 'â':
			b.WriteByte('a')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeSearch normalizes text for write-time indexing (poems.search_text).
// It emits lowered, script-folded tokens and appends ASCII-folded companion
// tokens for Turkish words containing diacritics so typo-tolerant queries match.
func NormalizeSearch(lang, text string) string {
	nfc := NormalizeNFC(text)
	if nfc == "" {
		return ""
	}

	var b strings.Builder
	b.Grow(len(nfc))
	first := true
	i := 0
	n := len(nfc)
	for i < n {
		// Skip whitespace
		for i < n {
			r, size := utf8.DecodeRuneInString(nfc[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += size
		}
		if i >= n {
			break
		}
		start := i
		for i < n {
			r, size := utf8.DecodeRuneInString(nfc[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += size
		}
		tok := nfc[start:i]
		if isASCII(tok) {
			if !first {
				b.WriteByte(' ')
			}
			first = false
			if lang == LangTR {
				hasCapI := false
				for j := 0; j < len(tok); j++ {
					c := tok[j]
					if c == 'I' {
						b.WriteString("ı")
						hasCapI = true
					} else if c >= 'A' && c <= 'Z' {
						b.WriteByte(c + ('a' - 'A'))
					} else {
						b.WriteByte(c)
					}
				}
				if hasCapI {
					b.WriteByte(' ')
					for j := 0; j < len(tok); j++ {
						c := tok[j]
						if c >= 'A' && c <= 'Z' {
							b.WriteByte(c + ('a' - 'A'))
						} else {
							b.WriteByte(c)
						}
					}
				}
			} else {
				for j := 0; j < len(tok); j++ {
					c := tok[j]
					if c >= 'A' && c <= 'Z' {
						b.WriteByte(c + ('a' - 'A'))
					} else {
						b.WriteByte(c)
					}
				}
			}
			continue
		}

		normTok := normalizeSearchToken(lang, tok, false)
		if normTok == "" {
			continue
		}
		if !first {
			b.WriteByte(' ')
		}
		first = false
		b.WriteString(normTok)

		if lang == LangTR || containsTurkishChar(tok) {
			asciiTok := FoldTurkishASCII(normTok)
			if asciiTok != "" && asciiTok != normTok {
				b.WriteByte(' ')
				b.WriteString(asciiTok)
			}
		}
	}
	return b.String()
}

// NormalizeQuery normalizes a search query at query time. It emits one folded
// token per input word so PostgreSQL plainto_tsquery AND-clauses remain compatible
// with indexed search_text across both diacritic and ASCII-folded Turkish queries.
func NormalizeQuery(lang, query string) string {
	nfc := NormalizeNFC(query)
	fields := strings.Fields(nfc)
	if len(fields) == 0 {
		return ""
	}

	out := make([]string, 0, len(fields))
	for _, tok := range fields {
		normTok := normalizeSearchToken(lang, tok, true)
		if normTok != "" {
			out = append(out, normTok)
		}
	}
	return strings.Join(out, " ")
}

// NormalizeTag normalizes a hashtag into a lowercase 1..30 rune identifier
// with leading '#' characters and whitespace removed.
func NormalizeTag(tag string) string {
	s := NormalizeNFC(tag)
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "#")
	if s == "" {
		return ""
	}

	// Remove any remaining whitespace or '#' inside the tag.
	var compact strings.Builder
	compact.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) || r == '#' {
			continue
		}
		compact.WriteRune(r)
	}
	cleaned := compact.String()
	if cleaned == "" {
		return ""
	}

	if containsTurkishChar(cleaned) {
		cleaned = LowerTurkish(cleaned)
	} else {
		cleaned = lowerLatinSafe(cleaned)
	}
	cleaned = foldArabicUrdu(cleaned, true)
	cleaned = foldBengali(cleaned, true)

	if utf8.RuneCountInString(cleaned) > 30 {
		runes := []rune(cleaned)
		cleaned = string(runes[:30])
	}
	return cleaned
}

// NormalizeForProsody prepares poem content for deterministic prosody analysis.
// It preserves line breaks and blank-line stanza boundaries while normalizing
// Unicode NFC, horizontal whitespace, and script forms. For Urdu ("ur"),
// Choti Yeh ('ی') and Bari Yeh ('ے') are kept distinct.
func NormalizeForProsody(lang, text string) string {
	nfc := NormalizeNFC(text)
	switch lang {
	case LangTR:
		nfc = LowerTurkish(nfc)
	case LangUR:
		nfc = normalizeUrduProsody(nfc)
	case LangAR:
		nfc = foldArabicUrdu(nfc, true)
	case LangBN:
		nfc = foldBengali(nfc, false)
	default:
		nfc = lowerLatinSafe(nfc)
	}

	var b strings.Builder
	b.Grow(len(nfc))
	lineStart := true
	pendingSpace := false
	for i := 0; i < len(nfc); i++ {
		c := nfc[i]
		if c == '\r' {
			if i+1 < len(nfc) && nfc[i+1] == '\n' {
				i++
			}
			b.WriteByte('\n')
			lineStart = true
			pendingSpace = false
			continue
		}
		if c == '\n' {
			b.WriteByte('\n')
			lineStart = true
			pendingSpace = false
			continue
		}
		if c < utf8.RuneSelf {
			if c == ' ' || c == '\t' || c == '\v' || c == '\f' {
				if !lineStart {
					pendingSpace = true
				}
				continue
			}
			if pendingSpace {
				b.WriteByte(' ')
				pendingSpace = false
			}
			b.WriteByte(c)
			lineStart = false
			continue
		}
		r, size := utf8.DecodeRuneInString(nfc[i:])
		i += size - 1
		if unicode.IsSpace(r) {
			if !lineStart {
				pendingSpace = true
			}
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
		lineStart = false
	}
	return b.String()
}

func normalizeSearchToken(lang, tok string, foldTurkish bool) string {
	var s string
	if foldTurkish {
		s = FoldTurkishASCII(tok)
	} else if lang == LangTR || containsTurkishChar(tok) {
		s = LowerTurkish(tok)
	} else {
		s = lowerLatinSafe(tok)
	}
	if !isASCII(s) {
		s = foldArabicUrdu(s, true)
		s = foldBengali(s, true)
	}
	return s
}

// lowerLatinSafe lowercases text while mapping Turkish capital İ (\u0130) to 'i'
// without leaving a combining dot above, while keeping ASCII 'I' -> 'i'.
func lowerLatinSafe(s string) string {
	if !strings.ContainsRune(s, '\u0130') {
		return strings.ToLower(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\u0130' {
			b.WriteByte('i')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func containsTurkishChar(s string) bool {
	for _, r := range s {
		switch r {
		case 'ğ', 'Ğ', 'ş', 'Ş', 'ı', 'İ', 'ç', 'Ç', 'ö', 'Ö', 'ü', 'Ü':
			return true
		}
	}
	return false
}

// normalizeUrduProsody strips harakat and tatweel and normalizes Arabic Kaf/Yeh/Heh
// variants to standard Urdu script while preserving 'آ', 'ہ', 'ی', and 'ے' distinct.
func normalizeUrduProsody(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 0x064B && r <= 0x065F) || r == 0x0670 || r == 0x0640 {
			continue
		}
		switch r {
		case 'أ', 'إ', 'ٱ':
			b.WriteRune('ا')
		case 'ي', 'ى':
			b.WriteRune('ی')
		case 'ك':
			b.WriteRune('ک')
		case 'ة', 'ه', 'ۀ', 'ۂ':
			b.WriteRune('ہ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldArabicUrdu strips harakat (\u064B-\u065F, \u0670) and tatweel (\u0640),
// and unifies Alef, Kaf, and Heh/Ta Marbuta forms. When unifyYeh is true,
// all Yeh forms (ي ى ی ے) fold to 'ي'; when false (Urdu prosody), 'ي'/'ى'
// normalize to 'ی' while keeping 'ی' (\u06CC) and 'ے' (\u06D2) distinct.
func foldArabicUrdu(s string, unifyYeh bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 0x064B && r <= 0x065F) || r == 0x0670 || r == 0x0640 {
			continue
		}
		switch r {
		case 'أ', 'إ', 'آ', 'ٱ':
			b.WriteRune('ا')
		case 'ي', 'ى', 'ی', 'ے':
			if unifyYeh {
				b.WriteRune('ي')
			} else if r == 'ے' {
				b.WriteRune('ے')
			} else {
				b.WriteRune('ی')
			}
		case 'ك':
			b.WriteRune('ک')
		case 'ة', 'ه', 'ہ', 'ۀ', 'ۂ':
			b.WriteRune('ه')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldBengali strips ZWJ/ZWNJ (\u200C/\u200D) and, when foldNukta is true,
// folds precomposed or NFC-decomposed Nukta consonants: য়→য, ড়→র, ঢ়→ঢ.
func foldBengali(s string, foldNukta bool) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\u200C' || r == '\u200D' {
			continue
		}
		if foldNukta {
			switch r {
			case '\u09DF':
				b.WriteRune('য')
				continue
			case '\u09DC':
				b.WriteRune('র')
				continue
			case '\u09DD':
				b.WriteRune('ঢ')
				continue
			}
			if i+1 < len(runes) && runes[i+1] == '\u09BC' {
				switch r {
				case 'য':
					b.WriteRune('য')
					i++
					continue
				case 'ড':
					b.WriteRune('র')
					i++
					continue
				case 'ঢ':
					b.WriteRune('ঢ')
					i++
					continue
				}
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}
