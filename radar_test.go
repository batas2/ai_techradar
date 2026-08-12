package main

import (
	"os"
	"strings"
	"testing"
)

func mustParseFile(t *testing.T, path string) *Radar {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	rad, err := Parse(f)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return rad
}

// The shipped sample is the first thing anyone sees, so it must satisfy the
// same strict rules the documentation tells contributors to satisfy.
func TestSampleRadarPassesStrictValidation(t *testing.T) {
	rad := mustParseFile(t, "data/radar.json")
	if probs := rad.Validate(true); len(probs) > 0 {
		for _, p := range probs {
			t.Errorf("sample radar: %s", p)
		}
	}
}

func TestSampleRadarExercisesEveryFeature(t *testing.T) {
	rad := mustParseFile(t, "data/radar.json")

	if rad.Edition < 2 {
		t.Error("sample should be past edition 1 so the NEW/UPDATED badges are demonstrated")
	}
	if len(rad.RingMeaning) != len(rad.Rings) {
		t.Errorf("sample should document all %d rings, documents %d", len(rad.Rings), len(rad.RingMeaning))
	}

	var sawNew, sawUpdated, sawObserved, sawQuote bool
	for _, b := range rad.Blips {
		if b.EditionAdded == rad.Edition {
			sawNew = true
		}
		if b.EditionUpdated == rad.Edition && b.EditionAdded != rad.Edition {
			sawUpdated = true
		}
		for _, e := range b.Evidence {
			if e.Kind == "observed" {
				sawObserved = true
			}
			if e.Quote != "" {
				sawQuote = true
			}
		}
	}
	for name, ok := range map[string]bool{
		"a blip new this edition":     sawNew,
		"a blip updated this edition": sawUpdated,
		"observed evidence":           sawObserved,
		"a quote":                     sawQuote,
	} {
		if !ok {
			t.Errorf("sample radar has no %s", name)
		}
	}

	// Every declared ring and quadrant should actually be populated, otherwise
	// the sample renders an empty cell.
	byRing, byQuad := rad.Summary()
	for _, c := range append(byRing, byQuad...) {
		if c.N == 0 {
			t.Errorf("sample radar has no blips in %q", c.Name)
		}
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	// A misspelled key is a silent data-loss bug: the viewer would render the
	// blip with an empty section and nobody would know why.
	const doc = `{"title":"x","edition":1,"quadrants":["A","B"],"rings":["R","S"],
	              "blips":[{"name":"n","ring":"R","quadrant":"A","reasonning":"typo"}]}`
	if _, err := Parse(strings.NewReader(doc)); err == nil {
		t.Fatal("expected an error for the misspelled key \"reasonning\"")
	}
}

func baseRadar() *Radar {
	return &Radar{
		Title:     "T",
		Edition:   1,
		Date:      "2026-01-01",
		Quadrants: []string{"A", "B"},
		Rings:     []string{"Adopt", "Hold"},
		Blips: []Blip{
			{Name: "one", Ring: "Adopt", Quadrant: "A"},
		},
	}
}

func problemsContain(probs []Problem, substr string) bool {
	for _, p := range probs {
		if strings.Contains(p.String(), substr) {
			return true
		}
	}
	return false
}

func TestValidateStructuralRules(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Radar)
		want   string
	}{
		{"unknown ring", func(r *Radar) { r.Blips[0].Ring = "Nope" }, `ring "Nope" is not one of`},
		{"unknown quadrant", func(r *Radar) { r.Blips[0].Quadrant = "Nope" }, `quadrant "Nope" is not one of`},
		{"bad confidence", func(r *Radar) { r.Blips[0].Confidence = "certain" }, `confidence "certain"`},
		{"bad movement", func(r *Radar) { r.Blips[0].Movement = "sideways" }, `movement "sideways"`},
		{"duplicate name", func(r *Radar) {
			r.Blips = append(r.Blips, Blip{Name: "ONE", Ring: "Adopt", Quadrant: "A"})
		}, "duplicate name"},
		{"empty name", func(r *Radar) { r.Blips[0].Name = "  " }, "name is empty"},
		{"no blips", func(r *Radar) { r.Blips = nil }, "no blips"},
		{"one ring", func(r *Radar) { r.Rings = []string{"Adopt"} }, "at least 2 rings"},
		{"one quadrant", func(r *Radar) { r.Quadrants = []string{"A"}; r.Blips[0].Quadrant = "A" }, "at least 2 quadrants"},
		{"edition zero", func(r *Radar) { r.Edition = 0 }, "edition must be >= 1"},
		{"ringColors length", func(r *Radar) { r.RingColors = []string{"#fff"} }, "ringColors has 1 entries"},
		{"ringMeanings unknown ring", func(r *Radar) {
			r.RingMeaning = []RingDoc{{Ring: "Ghost"}}
		}, `"Ghost" is not one of the declared rings`},
		{"editionAdded in the future", func(r *Radar) { r.Blips[0].EditionAdded = 5 }, "is after the document edition"},
		{"editionUpdated before added", func(r *Radar) {
			r.Edition = 3
			r.Blips[0].EditionAdded = 3
			r.Blips[0].EditionUpdated = 2
		}, "precedes editionAdded"},
		{"observed without path", func(r *Radar) {
			r.Blips[0].Evidence = []Evidence{{Kind: "observed"}}
		}, "observed evidence needs a path"},
		{"stated without source", func(r *Radar) {
			r.Blips[0].Evidence = []Evidence{{Kind: "stated"}}
		}, "stated evidence needs a source"},
		{"bad evidence kind", func(r *Radar) {
			r.Blips[0].Evidence = []Evidence{{Kind: "rumour"}}
		}, `kind "rumour"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := baseRadar()
			tc.mutate(r)
			probs := r.Validate(false)
			if !problemsContain(probs, tc.want) {
				t.Errorf("expected a problem containing %q, got %v", tc.want, probs)
			}
		})
	}
}

func TestValidateAcceptsAValidRadar(t *testing.T) {
	r := baseRadar()
	r.Blips[0].Evidence = []Evidence{{Kind: "stated", Source: "notes.md"}}
	if probs := r.Validate(false); len(probs) > 0 {
		t.Errorf("expected no problems, got %v", probs)
	}
}

// Strict mode carries the method: the innermost ring is an organisation-wide
// recommendation, so it needs a person who says it and an artefact that shows it.
func TestStrictRequiresBothEvidenceKindsForAdopt(t *testing.T) {
	r := baseRadar()
	b := &r.Blips[0]
	b.What, b.Reasoning, b.Risks, b.Movement = "w", "r", "k", "NEW"
	b.Evidence = []Evidence{{Kind: "stated", Source: "notes.md"}}

	probs := r.Validate(true)
	if !problemsContain(probs, "requires both stated and observed") {
		t.Errorf("Adopt with only stated evidence should fail strict mode, got %v", probs)
	}

	b.Evidence = append(b.Evidence, Evidence{Kind: "observed", Path: "repo/file.yml"})
	if probs := r.Validate(true); len(probs) > 0 {
		t.Errorf("Adopt with both kinds should pass strict mode, got %v", probs)
	}
}

func TestStrictDoesNotDemandBothKindsForOuterRings(t *testing.T) {
	r := baseRadar()
	b := &r.Blips[0]
	b.Ring = "Hold"
	b.What, b.Reasoning, b.Risks, b.Movement = "w", "r", "k", "NO CHANGE"
	b.Evidence = []Evidence{{Kind: "stated", Source: "notes.md"}}

	if probs := r.Validate(true); len(probs) > 0 {
		t.Errorf("Hold with one evidence kind should pass strict mode, got %v", probs)
	}
}

func TestStrictRequiresProseAndEvidence(t *testing.T) {
	r := baseRadar()
	r.Blips[0].Ring = "Hold"

	probs := r.Validate(true)
	for _, want := range []string{"no evidence (strict)", "what is empty", "reasoning is empty", "risks is empty", "movement is empty"} {
		if !problemsContain(probs, want) {
			t.Errorf("expected a problem containing %q, got %v", want, probs)
		}
	}
	// None of these are errors without -strict.
	if probs := r.Validate(false); len(probs) > 0 {
		t.Errorf("non-strict mode should tolerate missing prose, got %v", probs)
	}
}

func TestMovementIsCaseInsensitive(t *testing.T) {
	r := baseRadar()
	r.Blips[0].Movement = "moved in"
	if probs := r.Validate(false); problemsContain(probs, "movement") {
		t.Errorf("lowercase movement should be accepted, got %v", probs)
	}
}

func TestSummaryUsesDeclaredOrder(t *testing.T) {
	r := baseRadar()
	r.Blips = []Blip{
		{Name: "a", Ring: "Hold", Quadrant: "B"},
		{Name: "b", Ring: "Hold", Quadrant: "A"},
		{Name: "c", Ring: "Adopt", Quadrant: "A"},
	}
	byRing, byQuad := r.Summary()

	if byRing[0].Name != "Adopt" || byRing[0].N != 1 {
		t.Errorf("rings should follow declared order, got %+v", byRing)
	}
	if byRing[1].Name != "Hold" || byRing[1].N != 2 {
		t.Errorf("rings should follow declared order, got %+v", byRing)
	}
	if byQuad[0].Name != "A" || byQuad[0].N != 2 {
		t.Errorf("quadrants should follow declared order, got %+v", byQuad)
	}
}

// Ring and quadrant names are data, so a radar that renames every one of them
// must validate exactly as well as the conventional four.
func TestArbitraryRingAndQuadrantNames(t *testing.T) {
	r := &Radar{
		Title:     "Custom",
		Edition:   1,
		Quadrants: []string{"Practice", "Delivery", "Data", "People", "Security"},
		Rings:     []string{"Use", "Pilot", "Watch"},
		Blips: []Blip{
			{Name: "x", Ring: "Watch", Quadrant: "People", Evidence: []Evidence{{Kind: "stated", Source: "s.md"}}},
		},
	}
	if probs := r.Validate(false); len(probs) > 0 {
		t.Errorf("custom vocabulary should validate, got %v", probs)
	}
}
