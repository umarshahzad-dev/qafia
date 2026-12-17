package textnorm_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

func TestNormalizeNFCAndCollapseWhitespace(t *testing.T) {
	// NFD e + combining acute vs NFC é
	nfd := "cafe\u0301   night\t\n  rain"
	if got := textnorm.NormalizeNFC("cafe\u0301"); got != "café" {
		t.Fatalf("NormalizeNFC = %q, want %q", got, "café")
	}
	if got := textnorm.CollapseWhitespace(nfd); got != "cafe\u0301 night rain" {
		t.Fatalf("CollapseWhitespace = %q", got)
	}
	if got := textnorm.CollapseWhitespace(textnorm.NormalizeNFC(nfd)); got != "café night rain" {
		t.Fatalf("NFC+CollapseWhitespace = %q", got)
	}
}

func TestTurkishCasingAndASCIIFolding(t *testing.T) {
	tests := []struct {
		in        string
		wantLower string
		wantASCII string
	}{
		{"İSTANBUL", "istanbul", "istanbul"},
		{"IĞDIR", "ığdır", "igdir"},
		{"I\u0307stanbul", "istanbul", "istanbul"},
		{"Güneş Çiçek Ömür", "güneş çiçek ömür", "gunes cicek omur"},
		{"Âşık", "âşık", "asik"},
	}

	for _, tc := range tests {
		if got := textnorm.LowerTurkish(tc.in); got != tc.wantLower {
			t.Errorf("LowerTurkish(%q) = %q, want %q", tc.in, got, tc.wantLower)
		}
		if got := textnorm.FoldTurkishASCII(tc.in); got != tc.wantASCII {
			t.Errorf("FoldTurkishASCII(%q) = %q, want %q", tc.in, got, tc.wantASCII)
		}
	}
}

func TestNormalizeSearchAndQuery(t *testing.T) {
	tests := []struct {
		name      string
		lang      string
		indexText string
		queryLang string
		query     string
		wantIndex string
		wantQuery string
	}{
		{
			name:      "turkish companion tokens match ascii and diacritic queries",
			lang:      textnorm.LangTR,
			indexText: "Akşam Güneş İstanbul",
			queryLang: textnorm.LangTR,
			query:     "Güneş",
			wantIndex: "akşam aksam güneş gunes istanbul",
			wantQuery: "gunes",
		},
		{
			name:      "turkish ascii query matches indexed text",
			lang:      textnorm.LangTR,
			indexText: "IĞDIR Şiir",
			queryLang: "",
			query:     "igdir siir",
			wantIndex: "ığdır igdir şiir siir",
			wantQuery: "igdir siir",
		},
		{
			name:      "urdu harakat tatweel and yeh unification",
			lang:      textnorm.LangUR,
			indexText: "دِلِ نـاداں ہے",
			queryLang: "",
			query:     "دل ہے",
			wantIndex: "دل ناداں هي",
			wantQuery: "دل هي",
		},
		{
			name:      "arabic alef kaf heh ta-marbuta folding",
			lang:      textnorm.LangAR,
			indexText: "أحمد إكرام آفاق شاعرة",
			queryLang: textnorm.LangAR,
			query:     "احمد اكرام افاق شاعره",
			wantIndex: "احمد اکرام افاق شاعره",
			wantQuery: "احمد اکرام افاق شاعره",
		},
		{
			name:      "bengali zwj zwnj and nukta folding",
			lang:      textnorm.LangBN,
			indexText: "হৃদয়\u200D ও\u200C বাড়ি ঢ়াকা",
			queryLang: textnorm.LangBN,
			query:     "হৃদয ও বারি ঢাকা",
			wantIndex: "হৃদয ও বারি ঢাকা",
			wantQuery: "হৃদয ও বারি ঢাকা",
		},
		{
			name:      "english basic folding",
			lang:      textnorm.LangEN,
			indexText: "Silent   Rivers",
			queryLang: textnorm.LangEN,
			query:     "silent rivers",
			wantIndex: "silent rivers",
			wantQuery: "silent rivers",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotIndex := textnorm.NormalizeSearch(tc.lang, tc.indexText)
			if gotIndex != tc.wantIndex {
				t.Fatalf("NormalizeSearch(%q, %q) = %q, want %q", tc.lang, tc.indexText, gotIndex, tc.wantIndex)
			}
			gotQuery := textnorm.NormalizeQuery(tc.queryLang, tc.query)
			if gotQuery != tc.wantQuery {
				t.Fatalf("NormalizeQuery(%q, %q) = %q, want %q", tc.queryLang, tc.query, gotQuery, tc.wantQuery)
			}
			// Verify every query token is present in the indexed search_text.
			indexSet := make(map[string]struct{})
			for _, tok := range strings.Fields(gotIndex) {
				indexSet[tok] = struct{}{}
			}
			for _, qTok := range strings.Fields(gotQuery) {
				if _, ok := indexSet[qTok]; !ok {
					t.Fatalf("query token %q missing from indexed tokens %q", qTok, gotIndex)
				}
			}
		})
	}
}

func TestNormalizeTag(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"##Ghazal", "ghazal"},
		{"  #Imagery  ", "imagery"},
		{"#İstanbul", "istanbul"},
		{"#Şiir", "şiir"},
		{"#غَزَل", "غزل"},
		{"#হৃদয়", "হৃদয"},
		{"###   ", ""},
		{"#" + strings.Repeat("a", 45), strings.Repeat("a", 30)},
	}

	for _, tc := range tests {
		got := textnorm.NormalizeTag(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeTag(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if utf8.RuneCountInString(got) > 30 {
			t.Errorf("NormalizeTag(%q) exceeded 30 runes: %d", tc.in, utf8.RuneCountInString(got))
		}
	}
}

func TestNormalizeForProsodyPreservesUrduYehDistinctionAndLines(t *testing.T) {
	ur := "دِلِ نـاداں تجھے ہوا کیا ہے\r\nآخر اس درد کی دوا کیا ہے\n\nشام کے سائے"
	gotUR := textnorm.NormalizeForProsody(textnorm.LangUR, ur)
	if !strings.Contains(gotUR, "\n\n") {
		t.Fatalf("expected stanza break preserved in %q", gotUR)
	}
	// Choti Yeh (ی) and Bari Yeh (ے) must stay distinct in Urdu prosody.
	pair := textnorm.NormalizeForProsody(textnorm.LangUR, "آدمی\nزمانے\nعربي")
	lines := strings.Split(pair, "\n")
	if lines[0] != "ادمی" && !strings.HasSuffix(lines[0], "ی") {
		t.Fatalf("expected ی preserved in %q", lines[0])
	}
	if !strings.HasSuffix(lines[1], "ے") {
		t.Fatalf("expected ے preserved in %q", lines[1])
	}
	if !strings.HasSuffix(lines[2], "ی") {
		t.Fatalf("expected Arabic ي normalized to ی in Urdu prosody, got %q", lines[2])
	}

	// Turkish prosody preserves ı/i distinction.
	tr := textnorm.NormalizeForProsody(textnorm.LangTR, "IŞIK\nİNCİ")
	if tr != "ışık\ninci" {
		t.Fatalf("NormalizeForProsody(tr) = %q, want %q", tr, "ışık\ninci")
	}

	// Arabic prosody strips harakat/tatweel, unifies Alef and Persian/Urdu ک/ی,
	// and preserves Arabic ك, ى vs ي, and ة vs ه.
	ar := "أَحْمَدُ\u0640 إِكْرام آفاق ٱلْـمَدى\r\nقَريبَةٌ وَقَلْبُهُ وَكتاب کريم\n\nشاطي"
	gotAR := textnorm.NormalizeForProsody(textnorm.LangAR, ar)
	wantAR := "احمد اكرام افاق المدى\nقريبة وقلبه وكتاب كريم\n\nشاطي"
	if gotAR != wantAR {
		t.Fatalf("NormalizeForProsody(ar) = %q, want %q", gotAR, wantAR)
	}
	// Verify NormalizeSearch still folds ك->ک, ى->ي, and ة->ه as before.
	if gotSearch := textnorm.NormalizeSearch(textnorm.LangAR, "قريبة مدى كتاب"); gotSearch != "قريبه مدي کتاب" {
		t.Fatalf("NormalizeSearch(ar) = %q, want %q", gotSearch, "قريبه مدي کتاب")
	}
}

func TestDetectLanguage(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		wantLang   string
		wantScript string
		zeroConf   bool
	}{
		{
			name:       "empty string",
			text:       "",
			wantLang:   textnorm.LangEN,
			wantScript: textnorm.ScriptUnknown,
			zeroConf:   true,
		},
		{
			name:       "symbols and digits only",
			text:       "12345 !@# ---",
			wantLang:   textnorm.LangEN,
			wantScript: textnorm.ScriptUnknown,
			zeroConf:   true,
		},
		{
			name:       "english poem",
			text:       "The night is quiet and the stars are bright upon the hill.",
			wantLang:   textnorm.LangEN,
			wantScript: textnorm.ScriptLatin,
		},
		{
			name:       "turkish with diacritics",
			text:       "Bir akşam vakti yağmur yağar İstanbul sokaklarına.",
			wantLang:   textnorm.LangTR,
			wantScript: textnorm.ScriptLatin,
		},
		{
			name:       "turkish ascii without diacritics",
			text:       "Bir gece sen ve ben icin bu yol cok uzun degil",
			wantLang:   textnorm.LangTR,
			wantScript: textnorm.ScriptLatin,
		},
		{
			name:       "urdu ghazal",
			text:       "دل ناداں تجھے ہوا کیا ہے\nآخر اس درد کی دوا کیا ہے",
			wantLang:   textnorm.LangUR,
			wantScript: textnorm.ScriptArabic,
		},
		{
			name:       "arabic verse",
			text:       "في ليلة هادئة والنجوم تضيء السماء والبحر",
			wantLang:   textnorm.LangAR,
			wantScript: textnorm.ScriptArabic,
		},
		{
			name:       "bengali poem",
			text:       "আকাশ ভরা সূর্য তারা বিশ্বভরা প্রাণ",
			wantLang:   textnorm.LangBN,
			wantScript: textnorm.ScriptBengali,
		},
		{
			name:       "mixed script dominant urdu",
			text:       "محبت اور سکون کی یہ شام بہت خوبصورت ہے love",
			wantLang:   textnorm.LangUR,
			wantScript: textnorm.ScriptArabic,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := textnorm.DetectLanguage(tc.text)
			if got.Language != tc.wantLang || got.Script != tc.wantScript {
				t.Fatalf("DetectLanguage = %+v, want lang=%s script=%s", got, tc.wantLang, tc.wantScript)
			}
			if tc.zeroConf && got.Confidence != 0 {
				t.Fatalf("expected 0 confidence, got %v", got.Confidence)
			}
			if !tc.zeroConf && (got.Confidence <= 0 || got.Confidence > 1) {
				t.Fatalf("expected confidence in (0, 1], got %v", got.Confidence)
			}
		})
	}
}

func TestTextnormPackageIsolation(t *testing.T) {
	assertPureGoImports(t, ".")
}

func assertPureGoImports(t *testing.T, dir string) {
	t.Helper()
	forbidden := []string{
		"database/sql",
		"net/http",
		"net",
		"github.com/jackc/pgx",
		"github.com/redis/go-redis",
		"github.com/hibiken/asynq",
		"github.com/umarshahzad-dev/qafia/apps/api/internal/platform",
		"github.com/umarshahzad-dev/qafia/apps/api/internal/db",
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("ParseFile(%s): %v", path, err)
		}
		for _, imp := range file.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if impPath == bad || strings.HasPrefix(impPath, bad+"/") {
					t.Fatalf("file %s imports forbidden package %q", path, impPath)
				}
			}
		}
	}
}

func BenchmarkNormalizeSearch(b *testing.B) {
	sample := strings.Repeat("Akşam güneşi İstanbul ufuklarında parlıyor\n", 300)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = textnorm.NormalizeSearch(textnorm.LangTR, sample)
	}
}
