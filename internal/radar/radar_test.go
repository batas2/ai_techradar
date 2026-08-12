package radar

import (
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot is where the module lives, relative to this package. Tests read the
// shipped sample and schema from there rather than keeping a second copy that
// could drift.
const repoRoot = "../.."

func repoFile(parts ...string) string {
	return filepath.Join(append([]string{repoRoot}, parts...)...)
}

func loadSample(t *testing.T) *Radar {
	t.Helper()
	rad, err := Load(repoFile("data", "radar.json"))
	if err != nil {
		t.Fatalf("load sample: %v", err)
	}
	return rad
}

// The shipped sample is the first thing anyone sees, so it must satisfy the
// same strict rules the documentation asks contributors to satisfy.
func TestSampleRadarPassesStrictValidation(t *testing.T) {
	rad := loadSample(t)
	for _, p := range rad.Validate(true) {
		t.Errorf("sample radar: %s", p)
	}
}

func TestSampleRadarExercisesEveryFeature(t *testing.T) {
	rad := loadSample(t)

	if rad.Edition < 2 {
		t.Error("sample should be past edition 1 so the NEW/UPDATED badges are demonstrated")
	}
	if len(rad.RingMeaning) != len(rad.Rings) {
		t.Errorf("sample should document all %d rings, documents %d", len(rad.Rings), len(rad.RingMeaning))
	}

	var sawNew, sawUpdated, sawObserved, sawQuote, sawMovedIn, sawMovedOut bool
	for _, b := range rad.Blips {
		switch {
		case b.EditionAdded == rad.Edition:
			sawNew = true
		case b.EditionUpdated == rad.Edition:
			sawUpdated = true
		}
		switch strings.ToUpper(b.Movement) {
		case MovementIn:
			sawMovedIn = true
		case MovementOut:
			sawMovedOut = true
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
		"a blip that moved inward":    sawMovedIn,
		"a blip that moved outward":   sawMovedOut,
	} {
		if !ok {
			t.Errorf("sample radar has no %s", name)
		}
	}

	// Every declared ring and quadrant should be populated, otherwise the
	// sample renders an empty cell.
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
		t.Fatal(`expected an error for the misspelled key "reasonning"`)
	}
}

func TestLoadReportsMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Error("expected an error for a missing file")
	}
}

func baseRadar() *Radar {
	return &Radar{
		Title:     "T",
		Edition:   1,
		Date:      "2026-01-01",
		Quadrants: []string{"A", "B"},
		Rings:     []string{"Adopt", "Hold"},
		Blips:     []Blip{{Name: "one", Ring: "Adopt", Quadrant: "A"}},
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
		{"empty title", func(r *Radar) { r.Title = " " }, "title is empty"},
		{"no blips", func(r *Radar) { r.Blips = nil }, "no blips"},
		{"one ring", func(r *Radar) { r.Rings = []string{"Adopt"} }, "at least 2 rings"},
		{"one quadrant", func(r *Radar) { r.Quadrants = []string{"A"} }, "at least 2 quadrants"},
		{"edition zero", func(r *Radar) { r.Edition = 0 }, "edition must be >= 1"},
		{"ringColors length", func(r *Radar) { r.RingColors = []string{"#fff"} }, "ringColors has 1 entries"},
		{"ringMeanings unknown ring", func(r *Radar) {
			r.RingMeaning = []RingDoc{{Ring: "Ghost"}}
		}, `"Ghost" is not one of the declared rings`},
		{"editionAdded in the future", func(r *Radar) { r.Blips[0].EditionAdded = 5 }, "editionAdded 5 is after"},
		{"editionUpdated in the future", func(r *Radar) { r.Blips[0].EditionUpdated = 9 }, "editionUpdated 9 is after"},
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
			if probs := r.Validate(false); !problemsContain(probs, tc.want) {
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
// recommendation, so it needs somebody who says it and an artefact that shows it.
func TestStrictRequiresBothEvidenceKindsForInnermostRing(t *testing.T) {
	r := baseRadar()
	b := &r.Blips[0]
	b.What, b.Reasoning, b.Risks, b.Movement = "w", "r", "k", MovementNew
	b.Evidence = []Evidence{{Kind: "stated", Source: "notes.md"}}

	if probs := r.Validate(true); !problemsContain(probs, "requires both stated and observed") {
		t.Errorf("innermost ring with only stated evidence should fail strict mode, got %v", probs)
	}

	b.Evidence = append(b.Evidence, Evidence{Kind: "observed", Path: "repo/file.yml"})
	if probs := r.Validate(true); len(probs) > 0 {
		t.Errorf("innermost ring with both kinds should pass strict mode, got %v", probs)
	}
}

// The rule follows position, not the word "Adopt": a radar that renames its
// rings gets exactly the same enforcement.
func TestStrictPromotionRuleFollowsRingOrderNotRingName(t *testing.T) {
	r := &Radar{
		Title: "Custom", Edition: 1,
		Quadrants: []string{"A", "B"},
		Rings:     []string{"Use", "Pilot", "Watch"},
		Blips: []Blip{{
			Name: "x", Ring: "Use", Quadrant: "A",
			What: "w", Reasoning: "r", Risks: "k", Movement: MovementNew,
			Evidence: []Evidence{{Kind: "stated", Source: "s.md"}},
		}},
	}
	if got := r.InnermostRing(); got != "Use" {
		t.Fatalf("InnermostRing() = %q, want %q", got, "Use")
	}
	if probs := r.Validate(true); !problemsContain(probs, `ring "Use" requires both`) {
		t.Errorf("the promotion rule should apply to the first declared ring, got %v", probs)
	}
}

func TestStrictDoesNotDemandBothKindsForOuterRings(t *testing.T) {
	r := baseRadar()
	b := &r.Blips[0]
	b.Ring = "Hold"
	b.What, b.Reasoning, b.Risks, b.Movement = "w", "r", "k", MovementNoChange
	b.Evidence = []Evidence{{Kind: "stated", Source: "notes.md"}}

	if probs := r.Validate(true); len(probs) > 0 {
		t.Errorf("an outer ring with one evidence kind should pass strict mode, got %v", probs)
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

	want := []Count{{"Adopt", 1}, {"Hold", 2}}
	for i, w := range want {
		if byRing[i] != w {
			t.Errorf("byRing[%d] = %+v, want %+v", i, byRing[i], w)
		}
	}
	if byQuad[0] != (Count{"A", 2}) {
		t.Errorf("quadrants should follow declared order, got %+v", byQuad)
	}
}

func TestRingIndex(t *testing.T) {
	r := baseRadar()
	if i, ok := r.RingIndex("Hold"); !ok || i != 1 {
		t.Errorf("RingIndex(Hold) = %d, %v; want 1, true", i, ok)
	}
	if _, ok := r.RingIndex("Ghost"); ok {
		t.Error("RingIndex should report false for an undeclared ring")
	}
}

// Find is what an agent calls, so ambiguity must surface as candidates rather
// than as a confidently wrong answer.
func TestFind(t *testing.T) {
	r := baseRadar()
	r.Blips = []Blip{
		{Name: "Trunk-Based Development", Ring: "Adopt", Quadrant: "A"},
		{Name: "Contract Testing", Ring: "Adopt", Quadrant: "A"},
		{Name: "Contract Testing at Boundaries", Ring: "Hold", Quadrant: "B"},
	}

	t.Run("exact", func(t *testing.T) {
		b, cand := r.Find("Contract Testing")
		if b == nil || b.Name != "Contract Testing" {
			t.Fatalf("exact match should win over the substring match, got %v / %v", b, cand)
		}
	})
	t.Run("case-insensitive", func(t *testing.T) {
		if b, _ := r.Find("trunk-based development"); b == nil {
			t.Error("expected a case-insensitive match")
		}
	})
	t.Run("unique substring", func(t *testing.T) {
		if b, _ := r.Find("Trunk"); b == nil {
			t.Error("expected a unique substring match")
		}
	})
	t.Run("ambiguous substring returns candidates", func(t *testing.T) {
		b, cand := r.Find("contract")
		if b != nil {
			t.Fatalf("ambiguous input must not resolve, got %q", b.Name)
		}
		if len(cand) != 2 {
			t.Errorf("expected 2 candidates, got %v", cand)
		}
	})
	t.Run("no match", func(t *testing.T) {
		if b, cand := r.Find("nothing like this"); b != nil || cand != nil {
			t.Errorf("expected no match, got %v / %v", b, cand)
		}
	})
	t.Run("empty", func(t *testing.T) {
		if b, _ := r.Find("   "); b != nil {
			t.Error("empty input must not match")
		}
	})
}

func TestEditionOf(t *testing.T) {
	cases := []struct {
		name string
		blip Blip
		want int
	}{
		{"updated wins", Blip{EditionAdded: 2, EditionUpdated: 5}, 5},
		{"falls back to added", Blip{EditionAdded: 3}, 3},
		{"defaults to one", Blip{}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.blip.EditionOf(); got != tc.want {
				t.Errorf("EditionOf() = %d, want %d", got, tc.want)
			}
		})
	}
}

// Ring and quadrant names are data, so a radar that renames every one of them
// must validate exactly as well as the conventional four.
func TestArbitraryRingAndQuadrantNames(t *testing.T) {
	r := &Radar{
		Title: "Custom", Edition: 1,
		Quadrants: []string{"Practice", "Delivery", "Data", "People", "Security"},
		Rings:     []string{"Use", "Pilot", "Watch"},
		Blips: []Blip{{
			Name: "x", Ring: "Watch", Quadrant: "People",
			Evidence: []Evidence{{Kind: "stated", Source: "s.md"}},
		}},
	}
	if probs := r.Validate(false); len(probs) > 0 {
		t.Errorf("custom vocabulary should validate, got %v", probs)
	}
}
