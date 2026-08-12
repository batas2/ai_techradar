// Package diff compares two editions of a radar and checks what changed
// against what the radar claims about itself.
//
// The validator in package radar can only judge a snapshot. Every rule it
// enforces holds inside one file at one moment. But the part of the method
// that keeps a radar alive lives between editions: movement, exit conditions,
// promotion when a stated condition is met. A `movement` field is prose the
// author types, nothing stops it being wrong, and it is the field a reader
// trusts most. This package is what makes that claim checkable.
package diff

import (
	"fmt"
	"sort"
	"strings"

	"github.com/bfrackowiak/techradar/internal/radar"
)

// Kind classifies what happened to one blip between two editions.
type Kind string

const (
	Added     Kind = "added"     // not present in the older edition
	Retired   Kind = "retired"   // present then, absent now
	RingMove  Kind = "ring-move" // the recommendation itself changed
	Revised   Kind = "revised"   // same ring, different content
	Unchanged Kind = "unchanged"
)

// Direction reports which way a blip crossed the rings. Inward means a
// stronger recommendation, which is the move that needs the most evidence.
type Direction int

const (
	Outward Direction = 1
	Still   Direction = 0
	Inward  Direction = -1
)

func (d Direction) String() string {
	switch d {
	case Inward:
		return "inward"
	case Outward:
		return "outward"
	default:
		return "no move"
	}
}

// Change is one blip's story between two editions.
type Change struct {
	Kind      Kind      `json:"kind"`
	Name      string    `json:"name"`
	FromRing  string    `json:"fromRing,omitempty"`
	ToRing    string    `json:"toRing,omitempty"`
	Direction Direction `json:"direction,omitempty"`
	Quadrant  string    `json:"quadrant,omitempty"`

	// Movement is what the newer edition claims happened. Comparing it with
	// Kind and Direction is the whole point of this package.
	Movement string `json:"movement,omitempty"`

	// Fields lists the content fields that differ, sorted. Empty for a pure
	// ring move or a retirement.
	Fields []string `json:"fields,omitempty"`
}

// Stale is a blip that has not changed for several editions. The method says
// a blip parked in an outer ring is being avoided rather than assessed, so
// the exit condition it wrote for itself is reproduced here to make the next
// decision cheap.
type Stale struct {
	Name         string `json:"name"`
	Ring         string `json:"ring"`
	LastEdition  int    `json:"lastEdition"`
	EditionsIdle int    `json:"editionsIdle"`
	ExitCriteria string `json:"exitCriteria,omitempty"`
}

// Result is a full comparison: what moved, what the radar got wrong about
// itself, and what has been sitting still.
type Result struct {
	FromEdition int      `json:"fromEdition"`
	ToEdition   int      `json:"toEdition"`
	FromDate    string   `json:"fromDate,omitempty"`
	ToDate      string   `json:"toDate,omitempty"`
	Title       string   `json:"title"`
	Changes     []Change `json:"changes"`

	// Rings and RingColors travel with the result so a renderer can draw ring
	// pills without being handed the radar as well.
	Rings      []string `json:"rings,omitempty"`
	RingColors []string `json:"ringColors,omitempty"`

	// Problems are contradictions between the diff and the radar's own
	// claims. A non-empty list is what fails a build.
	Problems []radar.Problem `json:"problems,omitempty"`

	Stale []Stale `json:"stale,omitempty"`
}

// DefaultStaleAfter is how many editions a blip may sit unchanged before the
// report asks about it. Three is the point at which "we are assessing this"
// stops being credible.
const DefaultStaleAfter = 3

// Options tunes a comparison.
type Options struct {
	// StaleAfter overrides DefaultStaleAfter. Zero means the default;
	// negative disables staleness reporting.
	StaleAfter int
}

func (o Options) staleAfter() int {
	if o.StaleAfter == 0 {
		return DefaultStaleAfter
	}
	return o.StaleAfter
}

// contentFields are the fields whose change means the blip was genuinely
// revised, so the edition bookkeeping must record it.
//
// Movement is deliberately excluded: resetting it from "MOVED IN" to
// "NO CHANGE" at the start of an edition is bookkeeping, not revision, and
// demanding an editionUpdated bump for it would train authors to ignore this
// tool.
func contentFields(a, b radar.Blip) []string {
	var out []string
	for name, pair := range map[string][2]string{
		"what":         {a.What, b.What},
		"reasoning":    {a.Reasoning, b.Reasoning},
		"risks":        {a.Risks, b.Risks},
		"movementNote": {a.MovementNote, b.MovementNote},
		"confidence":   {a.Confidence, b.Confidence},
		"quadrant":     {a.Quadrant, b.Quadrant},
	} {
		if pair[0] != pair[1] {
			out = append(out, name)
		}
	}
	if !sameEvidence(a.Evidence, b.Evidence) {
		out = append(out, "evidence")
	}
	sort.Strings(out)
	return out
}

func sameEvidence(a, b []radar.Evidence) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Compare produces the full report. Neither argument is modified.
func Compare(from, to *radar.Radar, opts Options) *Result {
	res := &Result{
		FromEdition: from.Edition,
		ToEdition:   to.Edition,
		FromDate:    from.Date,
		ToDate:      to.Date,
		Title:       to.Title,
		Rings:       to.Rings,
		RingColors:  to.RingColors,
	}
	var probs []radar.Problem
	add := func(where, format string, args ...any) {
		probs = append(probs, radar.Problem{Where: where, Message: fmt.Sprintf(format, args...)})
	}

	// Ring order is the frame of reference for every direction claim below.
	// If it changed, "inward" means something different in each document and
	// comparing the two would produce confident nonsense.
	comparableRings := equal(from.Rings, to.Rings)
	if !comparableRings {
		add("document", "the ring list changed between editions (%s -> %s); movement direction cannot be compared",
			strings.Join(from.Rings, ", "), strings.Join(to.Rings, ", "))
	}
	if to.Edition < from.Edition {
		add("document", "edition went backwards: %d -> %d", from.Edition, to.Edition)
	}

	for _, b := range to.Blips {
		old, existed := from.Blip(b.Name)
		if !existed {
			res.Changes = append(res.Changes, compareAdded(b, to, add))
			continue
		}
		res.Changes = append(res.Changes, compareExisting(*old, b, from, to, comparableRings, add))
	}

	// Anything in the old edition and not the new one was retired. Silent
	// removal is how a radar quietly rewrites its own history, so it is
	// always reported even though it is not by itself an error.
	for _, b := range from.Blips {
		if _, still := to.Blip(b.Name); !still {
			res.Changes = append(res.Changes, Change{
				Kind: Retired, Name: b.Name, FromRing: b.Ring, Quadrant: b.Quadrant,
			})
		}
	}

	// The project's own convention: a revision that moves more than a handful
	// of blips is a publication and gets an edition number.
	if to.Edition == from.Edition {
		if n := len(res.substantive()); n > 5 {
			add("document", "%d blips changed but the edition is still %d; more than five moves is a new edition", n, to.Edition)
		}
	}

	sortChanges(res.Changes)
	res.Problems = probs
	res.Stale = findStale(to, opts.staleAfter())
	return res
}

func compareAdded(b radar.Blip, to *radar.Radar, add func(string, string, ...any)) Change {
	where := fmt.Sprintf("blip %q", b.Name)
	if m := strings.ToUpper(b.Movement); m != "" && m != radar.MovementNew {
		add(where, "is new in this edition but movement says %q; a blip that did not exist last edition is %s",
			b.Movement, radar.MovementNew)
	}
	if b.EditionAdded != 0 && b.EditionAdded != to.Edition {
		add(where, "is new in this edition but editionAdded is %d, not %d", b.EditionAdded, to.Edition)
	}
	return Change{Kind: Added, Name: b.Name, ToRing: b.Ring, Quadrant: b.Quadrant, Movement: b.Movement}
}

func compareExisting(old, b radar.Blip, from, to *radar.Radar, comparableRings bool, add func(string, string, ...any)) Change {
	where := fmt.Sprintf("blip %q", b.Name)
	movement := strings.ToUpper(b.Movement)
	fields := contentFields(old, b)
	moved := old.Ring != b.Ring

	ch := Change{
		Name: b.Name, FromRing: old.Ring, ToRing: b.Ring,
		Quadrant: b.Quadrant, Movement: b.Movement, Fields: fields,
	}

	// A movement claim is scoped to the edition the blip says it last changed
	// in. "MOVED IN" on a blip whose editionUpdated is 4 describes edition 4
	// and is none of this comparison's business; the same words on a blip
	// claiming to have changed now are a statement about this diff, and must
	// match it. Without this scoping the report drowns every real finding in
	// decade-old bookkeeping.
	claimsThisEdition := b.EditionOf() == to.Edition

	switch {
	case moved:
		ch.Kind = RingMove
		ch.Direction = direction(from, to, old.Ring, b.Ring, comparableRings)
		if claimsThisEdition {
			checkMoveClaim(where, ch, movement, comparableRings, add)
		}
	case len(fields) > 0:
		ch.Kind = Revised
		checkStillnessClaim(where, b, movement, claimsThisEdition, "the ring did not change", add)
	default:
		ch.Kind = Unchanged
		checkStillnessClaim(where, b, movement, claimsThisEdition, "nothing changed", add)
	}

	if claimsThisEdition && movement == radar.MovementNew {
		add(where, "claims %s but it was already on the radar in edition %d", radar.MovementNew, from.Edition)
	}

	// Content changed, so the reader needs the badge that says so. This fires
	// before the movement checks become meaningful, which is deliberate: fix
	// the edition bookkeeping first and the movement claim becomes judgeable.
	if (moved || len(fields) > 0) && to.Edition != from.Edition && b.EditionUpdated != to.Edition {
		add(where, "changed in this edition but editionUpdated is %d, not %d; the change will not be marked for readers",
			b.EditionUpdated, to.Edition)
	}
	return ch
}

// checkStillnessClaim catches the most common bookkeeping error: a movement
// field carried over from the edition in which the blip actually moved.
func checkStillnessClaim(where string, b radar.Blip, movement string, claimsThisEdition bool, what string, add func(string, string, ...any)) {
	if !claimsThisEdition {
		return
	}
	if movement == radar.MovementIn || movement == radar.MovementOut {
		add(where, "movement says %q but %s; it is carried over from an earlier edition", b.Movement, what)
	}
}

// checkMoveClaim is the check the whole package exists for: a ring move and
// the sentence the radar tells its readers about that move must agree.
func checkMoveClaim(where string, ch Change, movement string, comparableRings bool, add func(string, string, ...any)) {
	if movement == radar.MovementNoChange {
		add(where, "moved %s -> %s but movement says %s", ch.FromRing, ch.ToRing, radar.MovementNoChange)
		return
	}
	if !comparableRings {
		return // direction is meaningless across a renamed ring list
	}
	switch ch.Direction {
	case Inward:
		if movement != radar.MovementIn {
			add(where, "moved inward %s -> %s but movement says %q", ch.FromRing, ch.ToRing, orNone(movement))
		}
	case Outward:
		if movement != radar.MovementOut {
			add(where, "moved outward %s -> %s but movement says %q", ch.FromRing, ch.ToRing, orNone(movement))
		}
	}
}

func direction(from, to *radar.Radar, oldRing, newRing string, comparableRings bool) Direction {
	if !comparableRings {
		return Still
	}
	oldIdx, okOld := from.RingIndex(oldRing)
	newIdx, okNew := to.RingIndex(newRing)
	if !okOld || !okNew {
		return Still
	}
	switch {
	case newIdx < oldIdx:
		return Inward
	case newIdx > oldIdx:
		return Outward
	default:
		return Still
	}
}

// findStale reports blips whose last recorded change is several editions back.
//
// The innermost ring is excluded on purpose. A blip parked in an outer ring is
// being avoided rather than assessed, which is the failure the method names.
// A settled recommendation sitting still is the opposite: it is the radar
// working, and reporting it as a problem would train people to ignore this
// section.
func findStale(r *radar.Radar, after int) []Stale {
	if after < 0 {
		return nil
	}
	innermost := r.InnermostRing()

	var out []Stale
	for _, b := range r.Blips {
		if b.Ring == innermost {
			continue
		}
		last := b.EditionOf()
		if idle := r.Edition - last; idle >= after {
			out = append(out, Stale{
				Name: b.Name, Ring: b.Ring, LastEdition: last,
				EditionsIdle: idle, ExitCriteria: b.Risks,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].EditionsIdle != out[j].EditionsIdle {
			return out[i].EditionsIdle > out[j].EditionsIdle
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// substantive returns the changes that count toward the edition-bump rule:
// anything a reader would notice.
func (r *Result) substantive() []Change {
	var out []Change
	for _, c := range r.Changes {
		if c.Kind != Unchanged {
			out = append(out, c)
		}
	}
	return out
}

// Counts summarises the comparison for a header line.
func (r *Result) Counts() (added, retired, moved, revised int) {
	for _, c := range r.Changes {
		switch c.Kind {
		case Added:
			added++
		case Retired:
			retired++
		case RingMove:
			moved++
		case Revised:
			revised++
		}
	}
	return
}

// ByKind groups changes, preserving the sorted order within each group.
func (r *Result) ByKind(k Kind) []Change {
	var out []Change
	for _, c := range r.Changes {
		if c.Kind == k {
			out = append(out, c)
		}
	}
	return out
}

// sortChanges orders the report the way a reader wants it: the strongest
// recommendations first, then alphabetically for stability.
func sortChanges(cs []Change) {
	rank := map[Kind]int{Added: 0, RingMove: 1, Retired: 2, Revised: 3, Unchanged: 4}
	sort.SliceStable(cs, func(i, j int) bool {
		if rank[cs[i].Kind] != rank[cs[j].Kind] {
			return rank[cs[i].Kind] < rank[cs[j].Kind]
		}
		return cs[i].Name < cs[j].Name
	})
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func orNone(s string) string {
	if s == "" {
		return "(empty)"
	}
	return s
}
