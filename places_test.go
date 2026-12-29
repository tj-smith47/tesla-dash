package main

import (
	"slices"
	"testing"
)

func TestPatternsMatchWholeWordsAndPlurals(t *testing.T) {
	for in, want := range map[string][]string{
		"Tony’s Tacos": {`\mtonys?\M`, `\m(tacos?|tacos\w*)\M`},
		"starb":        {`\m(starbs?|starb\w*)\M`},
		"gas":          {`\m(gass?|gas\w*)\M`},
		"  ":           nil,
	} {
		if got := patterns(in); !slices.Equal(got, want) {
			t.Errorf("patterns(%q) = %q, want %q", in, got, want)
		}
	}
}
