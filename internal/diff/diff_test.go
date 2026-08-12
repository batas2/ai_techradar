package diff

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bfrackowiak/techradar/internal/radar"
)

// edition builds a radar with the conventional four rings and the given blips.
func edition(n int, blips ...radar.Blip) *radar.Radar {
	return &radar.Radar{
		Title:      "Test Radar",
		Edition:    n,
		Date:       "2026-01-01",
		Quadrants:  []string{"Techniques", "Tools"},
		Rings:      []string{"Adopt", "Trial", "Assess", "Hold"},
		RingColors: []string{"#4a8c3d", "#1f6dbe", "#c97a1e", "#b8362f"},
		Blips:      blips,
	}
}

func blip(name, ring, movement string) radar.Blip {
	return radar.Blip{Name: name, Ring: ring, Quadrant: "Techniques", Movement: movement}
}

func problems(r *Result) string {
	var sb strings.Builder
	for _, p := range r.Problems {
		sb.WriteString(p.String())
		sb.WriteString("\n")
	}
	return sb.String()
}

func hasProblem(r *Result, substr string) bool {
	return strings.Contains(problems(r), substr)
}

// The reason this package exists: a ring that moved and a movement field that
// denies it must not both survive a run.
func TestRingMoveContradictingMovementIsAProblem(t *testing.T) {
	from := edition(1, blip("X", "Trial", radar.MovementNoChange))
	moved := blip("X", "Adopt", radar.MovementNoChange)
	moved.EditionUpdated = 2
	to := edition(2, moved)

	res := Compare(from, to, Options{})
	if !hasProblem(res, "moved Trial -> Adopt but movement says NO CHANGE") {
		t.Errorf("expected the contradiction to be reported, got:\n%s", problems(res))
	}
}

func TestMovementDirectionMustMatchTheRingMove(t *testing.T) {
	cases := []struct {
		name         string
		fromRing     string
		toRing       string
		movement     string
		wantProblem  string
		wantNoIssues bool
	}{
		{name: "inward claimed correctly", fromRing: "Trial", toRing: "Adopt",
			movement: radar.MovementIn, wantNoIssues: true},
		{name: "outward claimed correctly", fromRing: "Trial", toRing: "Hold",
			movement: radar.MovementOut, wantNoIssues: true},
		{name: "inward claimed as outward", fromRing: "Assess", toRing: "Trial",
			movement: radar.MovementOut, wantProblem: `moved inward Assess -> Trial but movement says "MOVED OUT"`},
		{name: "outward claimed as inward", fromRing: "Adopt", toRing: "Assess",
			movement: radar.MovementIn, wantProblem: `moved outward Adopt -> Assess but movement says "MOVED IN"`},
		{name: "move with no movement field", fromRing: "Trial", toRing: "Adopt",
			movement: "", wantProblem: `moved inward Trial -> Adopt but movement says "(empty)"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			from := edition(1, blip("X", tc.fromRing, radar.MovementNoChange))
			b := blip("X", tc.toRing, tc.movement)
			b.EditionUpdated = 2
			to := edition(2, b)

			res := Compare(from, to, Options{})
			if tc.wantNoIssues {
				if len(res.Problems) > 0 {
					t.Errorf("expected a clean comparison, got:\n%s", problems(res))
				}
				return
			}
			if !hasProblem(res, tc.wantProblem) {
				t.Errorf("expected %q, got:\n%s", tc.wantProblem, problems(res))
			}
		})
	}
}

// The most common bookkeeping error: last edition's movement carried forward.
func TestStaleMovementOnAnUnmovedBlipIsAProblem(t *testing.T) {
	from := edition(1, blip("X", "Adopt", radar.MovementIn))
	stale := blip("X", "Adopt", radar.MovementIn)
	stale.EditionUpdated = 2 // claims to have changed now, but nothing did
	to := edition(2, stale)

	res := Compare(from, to, Options{})
	if !hasProblem(res, "nothing changed; it is carried over") {
		t.Errorf("expected a stale-movement problem, got:\n%s", problems(res))
	}
}

func TestStaleMovementOnARevisedBlipIsAProblem(t *testing.T) {
	from := edition(1, blip("X", "Adopt", radar.MovementIn))
	revised := blip("X", "Adopt", radar.MovementIn)
	revised.What = "changed"
	revised.EditionUpdated = 2
	to := edition(2, revised)

	res := Compare(from, to, Options{})
	if !hasProblem(res, "the ring did not change; it is carried over") {
		t.Errorf("expected a stale-movement problem, got:\n%s", problems(res))
	}
}

func TestAddedBlipMustClaimNew(t *testing.T) {
	from := edition(1)
	b := blip("X", "Assess", radar.MovementNoChange)
	b.EditionAdded = 2
	to := edition(2, b)

	res := Compare(from, to, Options{})
	if !hasProblem(res, `movement says "NO CHANGE"; a blip that did not exist last edition is NEW`) {
		t.Errorf("expected a NEW-claim problem, got:\n%s", problems(res))
	}
	if got := res.ByKind(Added); len(got) != 1 {
		t.Errorf("expected one added change, got %v", got)
	}
}

func TestAddedBlipMustCarryTheCurrentEdition(t *testing.T) {
	from := edition(1)
	b := blip("X", "Assess", radar.MovementNew)
	b.EditionAdded = 1 // wrong: it did not exist in edition 1
	to := edition(2, b)

	if res := Compare(from, to, Options{}); !hasProblem(res, "editionAdded is 1, not 2") {
		t.Errorf("expected an editionAdded problem, got:\n%s", problems(res))
	}
}

func TestExistingBlipMustNotClaimNew(t *testing.T) {
	from := edition(1, blip("X", "Trial", radar.MovementNew))
	b := blip("X", "Trial", radar.MovementNew)
	b.EditionUpdated = 2
	to := edition(2, b)

	if res := Compare(from, to, Options{}); !hasProblem(res, "claims NEW but it was already on the radar") {
		t.Errorf("expected a stale-NEW problem, got:\n%s", problems(res))
	}
}

// A movement claim describes the edition the blip says it last changed in.
// Judging every old claim against every new comparison would bury each real
// finding under years of correct bookkeeping.
func TestMovementClaimIsScopedToTheEditionItNames(t *testing.T) {
	settled := blip("X", "Adopt", radar.MovementIn)
	settled.EditionAdded, settled.EditionUpdated = 1, 4 // moved inward back in edition 4

	from := edition(7, settled)
	to := edition(8, settled)

	if res := Compare(from, to, Options{}); len(res.Problems) > 0 {
		t.Errorf("a movement claim about an earlier edition is not this diff's business, got:\n%s", problems(res))
	}
}

// A change nobody marks is a change no reader will find.
func TestChangedBlipMustBumpEditionUpdated(t *testing.T) {
	from := edition(1, blip("X", "Trial", radar.MovementNoChange))
	revised := blip("X", "Trial", radar.MovementNoChange)
	revised.Reasoning = "new argument"
	to := edition(2, revised)

	res := Compare(from, to, Options{})
	if !hasProblem(res, "editionUpdated is 0, not 2") {
		t.Errorf("expected an editionUpdated problem, got:\n%s", problems(res))
	}
}

func TestUnchangedBlipIsQuiet(t *testing.T) {
	from := edition(1, blip("X", "Trial", radar.MovementNoChange))
	to := edition(2, blip("X", "Trial", radar.MovementNoChange))

	res := Compare(from, to, Options{})
	if len(res.Problems) > 0 {
		t.Errorf("expected no problems, got:\n%s", problems(res))
	}
	if got := res.ByKind(Unchanged); len(got) != 1 {
		t.Errorf("expected one unchanged entry, got %v", got)
	}
}

// Movement bookkeeping alone must not demand an editionUpdated bump, or authors
// learn to ignore this tool.
func TestResettingMovementIsNotARevision(t *testing.T) {
	from := edition(1, blip("X", "Adopt", radar.MovementIn))
	to := edition(2, blip("X", "Adopt", radar.MovementNoChange))

	res := Compare(from, to, Options{})
	if len(res.Problems) > 0 {
		t.Errorf("resetting movement should be quiet, got:\n%s", problems(res))
	}
	if got := res.ByKind(Unchanged); len(got) != 1 {
		t.Errorf("a movement reset is not a revision, got %v", res.Changes)
	}
}

func TestRetiredBlipIsReportedButNotAnError(t *testing.T) {
	from := edition(1, blip("X", "Hold", radar.MovementNoChange))
	to := edition(2)

	res := Compare(from, to, Options{})
	retired := res.ByKind(Retired)
	if len(retired) != 1 || retired[0].Name != "X" || retired[0].FromRing != "Hold" {
		t.Fatalf("expected X reported as retired from Hold, got %+v", retired)
	}
	if len(res.Problems) > 0 {
		t.Errorf("retiring a blip is legitimate and should not be an error, got:\n%s", problems(res))
	}
}

func TestEvidenceChangeCountsAsARevision(t *testing.T) {
	from := edition(1, blip("X", "Trial", radar.MovementNoChange))
	revised := blip("X", "Trial", radar.MovementNoChange)
	revised.Evidence = []radar.Evidence{{Kind: "stated", Source: "s.md"}}
	revised.EditionUpdated = 2
	to := edition(2, revised)

	res := Compare(from, to, Options{})
	got := res.ByKind(Revised)
	if len(got) != 1 || len(got[0].Fields) != 1 || got[0].Fields[0] != "evidence" {
		t.Errorf("expected a revision naming the evidence field, got %+v", got)
	}
}

func TestEditionGoingBackwardsIsAProblem(t *testing.T) {
	from := edition(5, blip("X", "Trial", radar.MovementNoChange))
	to := edition(3, blip("X", "Trial", radar.MovementNoChange))

	if res := Compare(from, to, Options{}); !hasProblem(res, "edition went backwards: 5 -> 3") {
		t.Errorf("expected a backwards-edition problem, got:\n%s", problems(res))
	}
}

// The project's own rule: more than five moves is a publication.
func TestManyChangesWithoutAnEditionBumpIsAProblem(t *testing.T) {
	var oldBlips, newBlips []radar.Blip
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		oldBlips = append(oldBlips, blip(name, "Trial", radar.MovementNoChange))
		newBlips = append(newBlips, blip(name, "Adopt", radar.MovementIn))
	}
	res := Compare(edition(4, oldBlips...), edition(4, newBlips...), Options{})

	if !hasProblem(res, "6 blips changed but the edition is still 4") {
		t.Errorf("expected an edition-bump problem, got:\n%s", problems(res))
	}
}

// A renamed ring list makes "inward" mean two different things, so direction
// checks must stand down rather than produce confident nonsense.
func TestRenamedRingsSuppressDirectionChecks(t *testing.T) {
	from := edition(1, blip("X", "Trial", radar.MovementNoChange))
	to := &radar.Radar{
		Title: "Test Radar", Edition: 2,
		Quadrants: []string{"Techniques", "Tools"},
		Rings:     []string{"Use", "Pilot", "Watch", "Avoid"},
		Blips:     []radar.Blip{{Name: "X", Ring: "Pilot", Quadrant: "Techniques", Movement: radar.MovementIn, EditionUpdated: 2}},
	}

	res := Compare(from, to, Options{})
	if !hasProblem(res, "the ring list changed between editions") {
		t.Errorf("expected the ring-list warning, got:\n%s", problems(res))
	}
	if hasProblem(res, "moved inward") || hasProblem(res, "moved outward") {
		t.Errorf("direction must not be judged across renamed rings, got:\n%s", problems(res))
	}
}

func TestStaleReporting(t *testing.T) {
	fresh := blip("Fresh", "Trial", radar.MovementNoChange)
	fresh.EditionAdded, fresh.EditionUpdated = 1, 8

	parked := blip("Parked", "Assess", radar.MovementNoChange)
	parked.EditionAdded, parked.EditionUpdated = 1, 2
	parked.Risks = "Moves inward when somebody runs the spike."

	to := edition(8, fresh, parked)
	res := Compare(edition(8, fresh, parked), to, Options{})

	if len(res.Stale) != 1 {
		t.Fatalf("expected exactly one stale blip, got %+v", res.Stale)
	}
	got := res.Stale[0]
	if got.Name != "Parked" || got.EditionsIdle != 6 || got.LastEdition != 2 {
		t.Errorf("unexpected stale entry: %+v", got)
	}
	if got.ExitCriteria == "" {
		t.Error("the stale report should reproduce the blip's own exit condition")
	}

	t.Run("threshold is configurable", func(t *testing.T) {
		if res := Compare(to, to, Options{StaleAfter: 7}); len(res.Stale) != 0 {
			t.Errorf("a higher threshold should report nothing, got %+v", res.Stale)
		}
	})
	t.Run("negative disables", func(t *testing.T) {
		if res := Compare(to, to, Options{StaleAfter: -1}); res.Stale != nil {
			t.Errorf("staleness should be disabled, got %+v", res.Stale)
		}
	})
}

func TestCountsAndSorting(t *testing.T) {
	from := edition(1,
		blip("keep", "Trial", radar.MovementNoChange),
		blip("gone", "Hold", radar.MovementNoChange),
		blip("move", "Assess", radar.MovementNoChange),
	)
	moved := blip("move", "Trial", radar.MovementIn)
	moved.EditionUpdated = 2
	added := blip("brand new", "Assess", radar.MovementNew)
	added.EditionAdded = 2
	to := edition(2, blip("keep", "Trial", radar.MovementNoChange), moved, added)

	res := Compare(from, to, Options{})
	a, r, m, rev := res.Counts()
	if a != 1 || r != 1 || m != 1 || rev != 0 {
		t.Errorf("counts = added %d, retired %d, moved %d, revised %d; want 1,1,1,0", a, r, m, rev)
	}

	// Added first, then ring moves, then retirements: strongest news first.
	wantOrder := []Kind{Added, RingMove, Retired, Unchanged}
	for i, want := range wantOrder {
		if res.Changes[i].Kind != want {
			t.Errorf("changes[%d].Kind = %q, want %q (order: %+v)", i, res.Changes[i].Kind, want, res.Changes)
		}
	}
}

func TestDirectionString(t *testing.T) {
	for d, want := range map[Direction]string{Inward: "inward", Outward: "outward", Still: "no move"} {
		if got := d.String(); got != want {
			t.Errorf("Direction(%d).String() = %q, want %q", d, got, want)
		}
	}
}

// ---------------------------------------------------------------- renderers

func sampleResult(t *testing.T) *Result {
	t.Helper()
	from := edition(1,
		blip("Stays put", "Trial", radar.MovementNoChange),
		blip("Goes away", "Hold", radar.MovementNoChange),
		blip("Climbs", "Assess", radar.MovementNoChange),
	)
	climbed := blip("Climbs", "Trial", radar.MovementIn)
	climbed.EditionUpdated = 2
	fresh := blip("Arrives", "Assess", radar.MovementNew)
	fresh.EditionAdded = 2
	fresh.Risks = "Moves inward once a second team runs it."
	stale := blip("Stays put", "Trial", radar.MovementNoChange)
	stale.EditionAdded = 1

	to := edition(2, stale, climbed, fresh)
	return Compare(from, to, Options{StaleAfter: 1})
}

func TestRenderersProduceTheExpectedShape(t *testing.T) {
	res := sampleResult(t)

	cases := []struct {
		format Format
		want   []string
	}{
		{FormatText, []string{"Test Radar", "NEW", "RING MOVES", "RETIRED", "Arrives", "Assess -> Trial", "SITTING STILL"}},
		{FormatMarkdown, []string{"# Test Radar — edition 2", "## New", "## Ring moves", "**Climbs**", "| Blip | Ring |"}},
		{FormatHTML, []string{"<!doctype html>", "Arrives", "Climbs", "Sitting still", "&rarr;", "</html>"}},
	}

	for _, tc := range cases {
		t.Run(string(tc.format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := Render(&buf, res, tc.format); err != nil {
				t.Fatalf("Render: %v", err)
			}
			got := buf.String()
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("output is missing %q\n---\n%s", want, got)
				}
			}
		})
	}
}

func TestRenderJSONRoundTrips(t *testing.T) {
	res := sampleResult(t)

	var buf bytes.Buffer
	if err := Render(&buf, res, FormatJSON); err != nil {
		t.Fatalf("Render: %v", err)
	}

	var back Result
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatalf("the JSON output must be machine-readable: %v", err)
	}
	if back.ToEdition != res.ToEdition || len(back.Changes) != len(res.Changes) {
		t.Errorf("round trip lost data: %+v", back)
	}
}

// The HTML report is a shop window, and blip names come from user data, so
// escaping is not optional.
func TestHTMLEscapesBlipNames(t *testing.T) {
	from := edition(1)
	evil := blip(`<script>alert("x")</script>`, "Assess", radar.MovementNew)
	evil.EditionAdded = 2
	res := Compare(from, edition(2, evil), Options{})

	var buf bytes.Buffer
	if err := Render(&buf, res, FormatHTML); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(buf.String(), "<script>alert") {
		t.Error("blip names must be escaped in the HTML report")
	}
	if !strings.Contains(buf.String(), "&lt;script&gt;") {
		t.Error("expected the escaped name to appear")
	}
}

// Direction arrows are HTML entities. Returning them as plain text from a
// template function escapes them, and the page shows "&rarr;" to the reader.
func TestHTMLRendersArrowsAsEntitiesNotText(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, sampleResult(t), FormatHTML); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(buf.String(), "&amp;rarr;") {
		t.Error("the arrow entity was escaped and will render as literal text")
	}
}

func TestRenderRejectsAnUnknownFormat(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, sampleResult(t), Format("pdf")); err == nil {
		t.Error("expected an error for an unsupported format")
	}
}

func TestRingColorFallsBackWhenUndeclared(t *testing.T) {
	res := &Result{Rings: []string{"A", "B"}}
	if got := res.ringColor("A"); got != "#6b6b6b" {
		t.Errorf("expected the neutral fallback, got %q", got)
	}
}
