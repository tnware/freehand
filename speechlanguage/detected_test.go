package speechlanguage

import (
	"reflect"
	"slices"
	"testing"
)

func TestDetectedLanguagesKeepEarlierTurnsAndBoundOverflow(t *testing.T) {
	first := []string{"fr-FR"}
	got := MergeDetected(first, []string{"auto", "en-US", "fr-FR", "in\nvalid"})
	if !reflect.DeepEqual(first, []string{"fr-FR"}) || !reflect.DeepEqual(got, []string{"fr-FR", "en-US"}) {
		t.Fatalf("language evidence lost or mutated: %v", got)
	}
	got = MergeDetected(got, []string{"de-DE", "it-IT", "es-ES", "pt-PT", "nl-NL", "ja-JP", "ko-KR"})
	if len(got) != 8 || got[7] != "mul" || English(got[7]) {
		t.Fatalf("overflow was not bounded multilingual evidence: %v", got)
	}
}

func TestMergeDetectedNormalizesAndBoundsBothInputs(t *testing.T) {
	for _, fixture := range []struct {
		name        string
		left, right []string
		want        []string
	}{
		{"empty", nil, nil, nil},
		{"left normalization", []string{" auto ", " en-US ", "en-US", "bad\nvalue"}, nil, []string{"en-US"}},
		{"both normalization", []string{"fr-FR", " unknown "}, []string{" fr-FR ", "en-US"}, []string{"fr-FR", "en-US"}},
		{"left overflow", []string{"en", "fr", "de", "it", "es", "pt", "nl", "ja", "ko"}, nil, []string{"en", "fr", "de", "it", "es", "pt", "nl", "mul"}},
		{"existing overflow marker", []string{"mul", "en", "fr", "de", "it", "es", "pt", "ja", "ko"}, nil, []string{"mul", "en", "fr", "de", "it", "es", "pt", "ja"}},
		{"combined overflow", []string{"en", "fr", "de", "it", "es", "pt", "nl"}, []string{"ja", "ko"}, []string{"en", "fr", "de", "it", "es", "pt", "nl", "mul"}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			left, right := slices.Clone(fixture.left), slices.Clone(fixture.right)
			got := MergeDetected(left, right)
			if !slices.Equal(got, fixture.want) {
				t.Fatalf("languages = %v, want %v", got, fixture.want)
			}
			if !slices.Equal(left, fixture.left) || !slices.Equal(right, fixture.right) {
				t.Fatal("merge mutated an input")
			}
			if len(got) > 0 {
				got[0] = "changed"
				if !slices.Equal(left, fixture.left) || !slices.Equal(right, fixture.right) {
					t.Fatal("result aliases an input")
				}
			}
		})
	}
}
