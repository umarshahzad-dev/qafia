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
	if isNFCFast(s) || norm.NFC.IsNormalString(s) {
		return s
	}
	return norm.NFC.String(s)
}

// isNFCFast reports whether s consists exclusively of ASCII bytes and
// non-combining Arabic base letters (U+0621..U+064A), which are always NFC.
func isNFCFast(s string) bool {
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			i++
			continue
		}
		// UTF-8 for U+0621..U+064A is 2 bytes starting with 0xD8 (0xA1..0xBF) or 0xD9 (0x80..0x8A).
		if i+1 < len(s) && ((b == 0xD8 && s[i+1] >= 0xA1) || (b == 0xD9 && s[i+1] <= 0x8A)) {
			i += 2
			continue
		}
		return false
	}
	return true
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
			if nfc[i] < utf8.RuneSelf {
				c := nfc[i]
				if c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\v' || c == '\f' {
					i++
					continue
				}
				break
			}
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
			if nfc[i] < utf8.RuneSelf {
				c := nfc[i]
				if c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\v' || c == '\f' {
					break
				}
				i++
				continue
			}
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

		if (lang == LangAR || lang == LangUR) {
			if pureAR, needsFold := inspectArabicBlockToken(tok); pureAR {
				if !first {
					b.WriteByte(' ')
				}
				first = false
				if !needsFold {
					b.WriteString(tok)
				} else {
					writeFoldedArabicToken(&b, tok, true)
				}
				continue
			}
		}

		normTok, maybeTurkish := normalizeSearchTokenFast(lang, tok, false)
		if normTok == "" {
			continue
		}
		if !first {
			b.WriteByte(' ')
		}
		first = false
		b.WriteString(normTok)

		if lang == LangTR || (maybeTurkish && containsTurkishChar(tok)) {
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
		nfc = normalizeArabicProsody(nfc)
	case LangBN:
		nfc = foldBengali(nfc, false)
	default:
		nfc = lowerLatinSafe(nfc)
	}

	var b strings.Builder
	b.Grow(len(nfc))
	lineStart := true
	pendingSpace := false
	runStart := -1
	flushRun := func(end int) {
		if runStart >= 0 && end > runStart {
			if pendingSpace {
				b.WriteByte(' ')
				pendingSpace = false
			}
			b.WriteString(nfc[runStart:end])
			lineStart = false
		}
		runStart = -1
	}
	for i := 0; i < len(nfc); {
		c := nfc[i]
		if c == '\r' {
			flushRun(i)
			if i+1 < len(nfc) && nfc[i+1] == '\n' {
				i++
			}
			b.WriteByte('\n')
			lineStart = true
			pendingSpace = false
			i++
			continue
		}
		if c == '\n' {
			flushRun(i)
			b.WriteByte('\n')
			lineStart = true
			pendingSpace = false
			i++
			continue
		}
		if c < utf8.RuneSelf {
			if c == ' ' || c == '\t' || c == '\v' || c == '\f' {
				flushRun(i)
				if !lineStart {
					pendingSpace = true
				}
				i++
				continue
			}
			if runStart < 0 {
				runStart = i
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(nfc[i:])
		if (r < 0x0600 || r > 0x06FF) && unicode.IsSpace(r) {
			flushRun(i)
			if !lineStart {
				pendingSpace = true
			}
			i += size
			continue
		}
		if runStart < 0 {
			runStart = i
		}
		i += size
	}
	flushRun(len(nfc))
	return b.String()
}

func normalizeSearchToken(lang, tok string, foldTurkish bool) string {
	normTok, _ := normalizeSearchTokenFast(lang, tok, foldTurkish)
	return normTok
}

func normalizeSearchTokenFast(lang, tok string, foldTurkish bool) (string, bool) {
	if (lang == LangAR || lang == LangUR) && !foldTurkish {
		if pureAR, needsFold := inspectArabicBlockToken(tok); pureAR {
			if !needsFold {
				return tok, false
			}
			return foldArabicUrdu(tok, true), false
		}
	}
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
	return s, true
}

func inspectArabicBlockToken(s string) (pureAR bool, needsFold bool) {
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			return false, false
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r < 0x0600 || r > 0x06FF {
			return false, false
		}
		if (r >= 0x064B && r <= 0x065F) || r == 0x0670 || r == 0x0640 {
			needsFold = true
		} else {
			switch r {
			case 'أ', 'إ', 'آ', 'ٱ', 'ى', 'ی', 'ے', 'ك', 'ة', 'ہ', 'ۀ', 'ۂ':
				needsFold = true
			}
		}
		i += size
	}
	return true, needsFold
}

// lowerLatinSafe lowercases text while mapping Turkish capital İ (\u0130) to 'i'
// without leaving a combining dot above, while keeping ASCII 'I' -> 'i'.
func lowerLatinSafe(s string) string {
	hasUpper := false
	hasDotI := false
	for _, r := range s {
		if r == '\u0130' {
			hasDotI = true
			hasUpper = true
			break
		}
		if (r >= 'A' && r <= 'Z') || (r >= 0x80 && unicode.IsUpper(r)) {
			hasUpper = true
		}
	}
	if !hasUpper {
		return s
	}
	if !hasDotI {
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

// normalizeArabicProsody strips harakat and tatweel, normalizes Alef variants
// to bare Alef, and folds Persian/Urdu Kaf ('ک') and Yeh ('ی') to Arabic
// forms ('ك', 'ي') while keeping 'ى' distinct from 'ي' and 'ة' distinct from 'ه'.
func normalizeArabicProsody(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 0x064B && r <= 0x065F) || r == 0x0670 || r == 0x0640 {
			continue
		}
		switch r {
		case 'أ', 'إ', 'آ', 'ٱ':
			b.WriteRune('ا')
		case 'ک':
			b.WriteRune('ك')
		case 'ی':
			b.WriteRune('ي')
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
func writeFoldedArabicToken(b *strings.Builder, s string, unifyYeh bool) {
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
}

func foldArabicUrdu(s string, unifyYeh bool) string {
	needsFold := false
	for _, r := range s {
		if (r >= 0x064B && r <= 0x065F) || r == 0x0670 || r == 0x0640 {
			needsFold = true
			break
		}
		switch r {
		case 'أ', 'إ', 'آ', 'ٱ', 'ى', 'ی', 'ے', 'ك', 'ة', 'ہ', 'ۀ', 'ۂ':
			needsFold = true
		case 'ي':
			if !unifyYeh {
				needsFold = true
			}
		}
		if needsFold {
			break
		}
	}
	if !needsFold {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	writeFoldedArabicToken(&b, s, unifyYeh)
	return b.String()
}

// foldBengali strips ZWJ/ZWNJ (\u200C/\u200D) and, when foldNukta is true,
// folds precomposed or NFC-decomposed Nukta consonants: য়→য, ড়→র, ঢ়→ঢ.
func foldBengali(s string, foldNukta bool) string {
	needsFold := false
	for _, r := range s {
		if r == '\u200C' || r == '\u200D' {
			needsFold = true
			break
		}
		if foldNukta && (r == '\u09DF' || r == '\u09DC' || r == '\u09DD' || r == '\u09BC') {
			needsFold = true
			break
		}
	}
	if !needsFold {
		return s
	}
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
