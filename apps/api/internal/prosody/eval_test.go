package prosody_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
)

type corpusExpected struct {
	RhymeScheme  string `json:"rhymeScheme"`
	FormHint     string `json:"formHint"`
	MeterSystem  string `json:"meterSystem"`
	MeterPattern string `json:"meterPattern"`
	Caesura      string `json:"caesura"`
	Radif        string `json:"radif"`
	IsMatla      *bool  `json:"isMatla"`
	Rawi         string `json:"rawi"`
	Redif        string `json:"redif"`
}

type corpusEntry struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Language string         `json:"language"`
	Content  string         `json:"content"`
	Expected corpusExpected `json:"expected"`
}

type langMetrics struct {
	Poems           int
	TP, FP, FN      int
	Precision       float64
	Recall          float64
	F1              float64
	FeatureCorrect  int
	FeatureTotal    int
	FeatureAccuracy float64
}

func TestProsodyCorpusEvaluation(t *testing.T) {
	langs := []string{"en", "ur", "tr", "bn", "ar"}
	totalPoems := 0
	var macroF1Sum float64
	resultsByLang := make(map[string]langMetrics, len(langs))

	for _, lang := range langs {
		path := filepath.Join("testdata", "corpus_"+lang+".json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var entries []corpusEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		if len(entries) < 15 {
			t.Fatalf("%s has %d entries, expected >= 15", path, len(entries))
		}
		totalPoems += len(entries)

		var m langMetrics
		m.Poems = len(entries)

		for _, entry := range entries {
			got := prosody.Analyze(entry.Language, entry.Content)

			expPairs := rhymePairsFromScheme(entry.Expected.RhymeScheme)
			gotPairs := rhymePairsFromScheme(got.RhymeScheme)

			tp, fp, fn := comparePairSets(expPairs, gotPairs)
			m.TP += tp
			m.FP += fp
			m.FN += fn

			// Feature accuracy checks across explicitly labeled properties.
			checkFeature := func(name string, ok bool, gotVal, wantVal any) {
				m.FeatureTotal++
				if ok {
					m.FeatureCorrect++
				} else {
					t.Logf("[%s] feature mismatch %s: got=%v want=%v (rhyme=%s meter=%+v)",
						entry.ID, name, gotVal, wantVal, got.RhymeScheme, got.Meter)
				}
			}

			if entry.Expected.RhymeScheme != "" {
				checkFeature("rhymeScheme", got.RhymeScheme == entry.Expected.RhymeScheme, got.RhymeScheme, entry.Expected.RhymeScheme)
			}
			if entry.Expected.FormHint != "" {
				checkFeature("formHint", got.FormHint == entry.Expected.FormHint, got.FormHint, entry.Expected.FormHint)
			}
			if entry.Expected.MeterSystem != "" {
				checkFeature("meterSystem", got.Meter.System == entry.Expected.MeterSystem, got.Meter.System, entry.Expected.MeterSystem)
			}
			if entry.Expected.MeterPattern != "" {
				checkFeature("meterPattern", got.Meter.Pattern == entry.Expected.MeterPattern, got.Meter.Pattern, entry.Expected.MeterPattern)
			}
			if entry.Expected.Caesura != "" {
				checkFeature("caesura", got.Meter.Caesura == entry.Expected.Caesura, got.Meter.Caesura, entry.Expected.Caesura)
			}
			if entry.Expected.Radif != "" {
				checkFeature("radif", got.Radif == entry.Expected.Radif, got.Radif, entry.Expected.Radif)
			}
			if entry.Expected.IsMatla != nil {
				checkFeature("isMatla", got.IsMatla == *entry.Expected.IsMatla, got.IsMatla, *entry.Expected.IsMatla)
			}
			if entry.Expected.Rawi != "" || entry.Language == "ar" {
				checkFeature("rawi", got.Rawi == entry.Expected.Rawi, got.Rawi, entry.Expected.Rawi)
			}
			if entry.Expected.Redif != "" {
				checkFeature("redif", got.Redif == entry.Expected.Redif, got.Redif, entry.Expected.Redif)
			}
		}

		if m.TP+m.FP > 0 {
			m.Precision = float64(m.TP) / float64(m.TP+m.FP)
		}
		if m.TP+m.FN > 0 {
			m.Recall = float64(m.TP) / float64(m.TP+m.FN)
		}
		if m.Precision+m.Recall > 0 {
			m.F1 = 2 * m.Precision * m.Recall / (m.Precision + m.Recall)
		}
		if m.FeatureTotal > 0 {
			m.FeatureAccuracy = float64(m.FeatureCorrect) / float64(m.FeatureTotal)
		}
		resultsByLang[lang] = m
		macroF1Sum += m.F1

		t.Logf("Corpus [%s]: poems=%d TP=%d FP=%d FN=%d | Precision=%.3f Recall=%.3f F1=%.3f | FeatureAcc=%d/%d (%.3f)",
			lang, m.Poems, m.TP, m.FP, m.FN, m.Precision, m.Recall, m.F1, m.FeatureCorrect, m.FeatureTotal, m.FeatureAccuracy)
	}

	if totalPoems < 75 {
		t.Fatalf("total corpus size = %d, required >= 75", totalPoems)
	}
	macroF1 := macroF1Sum / float64(len(langs))
	t.Logf("Corpus Macro Summary: totalPoems=%d MacroF1=%.3f", totalPoems, macroF1)

	for _, lang := range langs {
		m := resultsByLang[lang]
		if m.F1 < 0.80 {
			t.Errorf("language %s rhyme-pair F1 = %.3f < 0.80", lang, m.F1)
		}
		if m.FeatureAccuracy < 0.80 {
			t.Errorf("language %s feature accuracy = %.3f < 0.80", lang, m.FeatureAccuracy)
		}
	}
	if macroF1 < 0.85 {
		t.Errorf("macro rhyme-pair F1 = %.3f < 0.85", macroF1)
	}
}

type linePair struct {
	i, j int
}

func rhymePairsFromScheme(scheme string) map[linePair]struct{} {
	pairs := make(map[linePair]struct{})
	if scheme == "" || scheme == "free" {
		return pairs
	}
	compact := strings.ReplaceAll(scheme, " ", "")
	for i := 0; i < len(compact); i++ {
		if compact[i] == '?' {
			continue
		}
		for j := i + 1; j < len(compact); j++ {
			if compact[i] == compact[j] {
				pairs[linePair{i, j}] = struct{}{}
			}
		}
	}
	return pairs
}

func comparePairSets(exp, got map[linePair]struct{}) (tp, fp, fn int) {
	for p := range got {
		if _, ok := exp[p]; ok {
			tp++
		} else {
			fp++
		}
	}
	for p := range exp {
		if _, ok := got[p]; !ok {
			fn++
		}
	}
	return tp, fp, fn
}
