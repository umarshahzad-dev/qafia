package prosody_test

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

func TestAnalyzeEdgeCasesAndJSONRoundTrip(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangEN, "")
		if res.LineCount != 0 || res.StanzaCount != 0 || res.Meter.System != "syllable_rhyme" {
			t.Fatalf("unexpected empty result: %+v", res)
		}
	})

	t.Run("whitespace and punctuation only", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangUR, "   \n\n  ---  \n ")
		if res.Language != textnorm.LangUR || res.Meter.System != "radif_qafia" {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("single line", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangEN, "The silver moon begins to rise")
		if res.LineCount != 1 || res.StanzaCount != 1 || res.RhymeScheme != "free" {
			t.Fatalf("unexpected single-line result: %+v", res)
		}
	})

	t.Run("arabic empty input", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangAR, "  \n\n  ")
		if res.Language != textnorm.LangAR || res.LineCount != 0 || res.StanzaCount != 0 || res.Meter.System != "qafiya_rawi" {
			t.Fatalf("unexpected empty arabic result: %+v", res)
		}
	})

	t.Run("arabic qafiya and rawi", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangAR, "قِفَا نَبْكِ مِنْ ذِكْرَى حَبِيبٍ وَمَنْزِلِ\nبِسِقْطِ اللِّوَى بَيْنَ الدَّخُولِ فَحَوْمَلِ")
		if res.Language != textnorm.LangAR || res.LineCount != 2 || res.StanzaCount != 1 || res.Meter.System != "qafiya_rawi" {
			t.Fatalf("unexpected arabic result: %+v", res)
		}
		if res.Rawi != "ل" || res.RhymeScheme != "AA" || !res.IsMatla || res.FormHint != "qasida" {
			t.Fatalf("unexpected arabic qafiya fields: %+v", res)
		}
	})

	t.Run("auto-detect arabic", func(t *testing.T) {
		res := prosody.Analyze("", "في سكون الليل يغني القمر\nعلى ضفاف النهر يسري السهر")
		if res.Language != textnorm.LangAR || res.Meter.System != "qafiya_rawi" || res.Rawi != "ر" || res.RhymeScheme != "AA" {
			t.Fatalf("unexpected auto-detected ar result: %+v", res)
		}
	})

	t.Run("auto-detect empty lang", func(t *testing.T) {
		res := prosody.Analyze("", "سوزِ پنہاں سے بھرا یہ دل ہے\nروشنی سے بھری یہ محفل ہے")
		if res.Language != textnorm.LangUR || !res.IsMatla || res.Radif != "ہے" {
			t.Fatalf("unexpected auto-detected ur result: %+v", res)
		}
	})

	t.Run("json round trip", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangUR, "دل ناداں تجھے ہوا کیا ہے\nآخر اس درد کی دوا کیا ہے")
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		var decoded prosody.Result
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if decoded.Radif != "کیا ہے" || !decoded.IsMatla || decoded.RhymeScheme != "AA" {
			t.Fatalf("unexpected decoded result: %+v", decoded)
		}
	})

	t.Run("arabic json round trip", func(t *testing.T) {
		res := prosody.Analyze(textnorm.LangAR, "كانت لنا في الحي دار قريبة\nتغفو على همس الصباح رتيبة")
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		var decoded prosody.Result
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if decoded.Rawi != "ب" || !decoded.IsMatla || decoded.RhymeScheme != "AA" || decoded.Meter.System != "qafiya_rawi" {
			t.Fatalf("unexpected decoded arabic result: %+v", decoded)
		}
	})
}

func TestArabicProsodyEdgeCases(t *testing.T) {
	// Pronominal wasl suffixes (-ها, -هم, -هن, -هما, -ه) resolve rawi to stem consonant.
	waslRes := prosody.Analyze(textnorm.LangAR, "ما بال عينك لا تجف دموعها\nوالشوق يوقظ في الدجى مسموعها")
	if waslRes.Rawi != "ع" || waslRes.RhymeScheme != "AA" {
		t.Fatalf("expected rawi ع for -ها wasl, got %+v", waslRes)
	}

	// Radical -ه after long vowel (مياه / شفاه) retains ه as rawi.
	radHehRes := prosody.Analyze(textnorm.LangAR, "عذب حديثك مثل صافي مياه\nفالشعر نور فاض من شفاه")
	if radHehRes.Rawi != "ه" || radHehRes.RhymeScheme != "AA" {
		t.Fatalf("expected rawi ه for radical ه, got %+v", radHehRes)
	}

	// Feminine -ة resolves rawi to preceding consonant and stays distinct from bare consonant.
	femRes := prosody.Analyze(textnorm.LangAR, "كانت لنا في الحي دار قريبة\nوالشمس تبدو في الدجى كالحبيب")
	if femRes.RhymeScheme != "free" {
		t.Fatalf("expected قريبة and الحبيب not to rhyme, got %+v", femRes)
	}

	// Single-letter edge word must not panic.
	shortRes := prosody.Analyze(textnorm.LangAR, "و\nب")
	if shortRes.LineCount != 2 || shortRes.RhymeScheme != "free" {
		t.Fatalf("unexpected single-letter result: %+v", shortRes)
	}
}

func TestUrduYehDistinctionAndTurkishCasingInProsody(t *testing.T) {
	// Urdu: Choti Yeh (ی) and Bari Yeh (ے) must not rhyme with each other.
	urRes := prosody.Analyze(textnorm.LangUR, "یہ شخص بڑا اچھا آدمی\nبدل گئے اب سارے زمانے")
	if urRes.IsMatla || urRes.RhymeScheme != "free" {
		t.Fatalf("expected ی and ے lines not to rhyme, got %+v", urRes)
	}

	// Turkish: ı and i must not rhyme; İstanbul / kul should rhyme.
	trNoRhyme := prosody.Analyze(textnorm.LangTR, "Bahçede açtı kırmızı\nKıyıda gördüm bir gezi")
	if trNoRhyme.RhymeScheme != "free" {
		t.Fatalf("expected ı and i endings not to rhyme, got %+v", trNoRhyme)
	}
}

func TestProsodyAndSearchLatencyUnder5ms(t *testing.T) {
	// Construct a ~15,000-character realistic multi-stanza poem.
	stanza := "The silver moon begins to rise\nAcross the quiet evening sea,\nA gentle whisper in the skies\nAwakens every sleeping tree.\n\n"
	var sb strings.Builder
	for sb.Len() < 14800 {
		sb.WriteString(stanza)
	}
	poem := sb.String()
	if len(poem) < 14500 || len(poem) > 15500 {
		t.Fatalf("unexpected poem length: %d", len(poem))
	}

	// Warm up once, then measure 20 iterations.
	_ = prosody.Analyze(textnorm.LangEN, poem)
	_ = textnorm.NormalizeSearch(textnorm.LangEN, poem)

	const iters = 20
	start := time.Now()
	for i := 0; i < iters; i++ {
		_ = prosody.Analyze(textnorm.LangEN, poem)
		_ = textnorm.NormalizeSearch(textnorm.LangEN, poem)
	}
	avg := time.Since(start) / iters
	t.Logf("15k-char Analyze + NormalizeSearch avg latency: %v", avg)
	if avg >= 5*time.Millisecond {
		t.Fatalf("expected avg latency < 5ms for 15k-char poem, got %v", avg)
	}
}

func TestArabicProsodyAndSearchLatencyUnder5ms(t *testing.T) {
	stanza := "قفا نبك من ذكرى حبيب ومنزل\nبسقط اللوى بين الدخول فحومل\nفتوضح فالمقراة لم يعف رسمها\nلما نسجتها من جنوب وشمأل\n\n"
	var sb strings.Builder
	for sb.Len() < 14800 {
		sb.WriteString(stanza)
	}
	poem := sb.String()
	if len(poem) < 14500 || len(poem) > 16000 {
		t.Fatalf("unexpected arabic poem length: %d", len(poem))
	}

	_ = prosody.Analyze(textnorm.LangAR, poem)
	_ = textnorm.NormalizeSearch(textnorm.LangAR, poem)

	const iters = 20
	start := time.Now()
	for i := 0; i < iters; i++ {
		_ = prosody.Analyze(textnorm.LangAR, poem)
		_ = textnorm.NormalizeSearch(textnorm.LangAR, poem)
	}
	avg := time.Since(start) / iters
	t.Logf("15k-char Arabic Analyze + NormalizeSearch avg latency: %v", avg)
	if avg >= arabicLatencyBudget {
		t.Fatalf("expected avg latency < %v for 15k-char Arabic poem, got %v", arabicLatencyBudget, avg)
	}
}

func TestProsodyPackageIsolation(t *testing.T) {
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

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(".", entry.Name())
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

func BenchmarkAnalyzeEN(b *testing.B) {
	poem := "The silver moon begins to rise\nAcross the quiet evening sea,\nA gentle whisper in the skies\nAwakens every sleeping tree."
	for i := 0; i < b.N; i++ {
		_ = prosody.Analyze(textnorm.LangEN, poem)
	}
}

func BenchmarkAnalyzeUR(b *testing.B) {
	poem := "دل ناداں تجھے ہوا کیا ہے\nآخر اس درد کی دوا کیا ہے\n\nہم ہیں مشتاق اور وہ بیزار\nیا الہی یہ ماجرا کیا ہے"
	for i := 0; i < b.N; i++ {
		_ = prosody.Analyze(textnorm.LangUR, poem)
	}
}

func BenchmarkAnalyzeTR(b *testing.B) {
	poem := "Yağmur yağar ağır bu eski yolda\nGözümde bir hayal kalbimde yara\nRüzgar uğulduyor şu dağda solda\nKimsesiz gezerken düştüm ben dara"
	for i := 0; i < b.N; i++ {
		_ = prosody.Analyze(textnorm.LangTR, poem)
	}
}

func BenchmarkAnalyzeBN(b *testing.B) {
	poem := "সতত, হে নদ, তুমি পড় মোর মনে\nসতত তোমার কথা ভাবি এ বিরলে\nসতত যেমতি লোক নিশার স্বপনে\nশোনে মায়া-মন্ত্রধ্বনি তব কলকলে"
	for i := 0; i < b.N; i++ {
		_ = prosody.Analyze(textnorm.LangBN, poem)
	}
}

func BenchmarkAnalyzeAR(b *testing.B) {
	poem := "قِفَا نَبْكِ مِنْ ذِكْرَى حَبِيبٍ وَمَنْزِلِ\nبِسِقْطِ اللِّوَى بَيْنَ الدَّخُولِ فَحَوْمَلِ\n\nفَتُوضِحَ فَالمِقْرَاةِ لَمْ يَعْفُ رَسْمُهَا\nلِمَا نَسَجَتْهَا مِنْ جَنُوبٍ وَشَمْأَلِ"
	for i := 0; i < b.N; i++ {
		_ = prosody.Analyze(textnorm.LangAR, poem)
	}
}
