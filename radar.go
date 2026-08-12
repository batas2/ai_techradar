package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Radar is the whole document. It mirrors data/radar.json one-to-one.
//
// Quadrants and rings are free-form strings: the viewer derives geometry and
// colour from their position in these slices, never from their text. Renaming
// "Adopt" to "Use" or swapping in a fifth quadrant needs no code change.
type Radar struct {
	// Optional, and ignored: it exists so authors can point their editor at
	// schema/radar.schema.json for completion and inline errors.
	Schema string `json:"$schema,omitempty"`

	Title       string    `json:"title"`
	Edition     int       `json:"edition"`
	Date        string    `json:"date"`
	Author      string    `json:"author"`
	Quadrants   []string  `json:"quadrants"`
	Rings       []string  `json:"rings"`
	RingColors  []string  `json:"ringColors,omitempty"`
	RingMeaning []RingDoc `json:"ringMeanings,omitempty"`
	Blips       []Blip    `json:"blips"`
}

// RingDoc is the prose shown in the viewer's "What do the rings mean?" panel.
// Optional: omit the whole ringMeanings array and the panel button disappears.
type RingDoc struct {
	Ring     string `json:"ring"`
	Tagline  string `json:"tagline,omitempty"`
	Headline string `json:"headline,omitempty"`
	Body     string `json:"body,omitempty"`
	Action   string `json:"action,omitempty"`
	Endorsed string `json:"endorsed,omitempty"`
}

type Blip struct {
	Name           string     `json:"name"`
	Ring           string     `json:"ring"`
	Quadrant       string     `json:"quadrant"`
	Confidence     string     `json:"confidence,omitempty"`
	What           string     `json:"what,omitempty"`
	Reasoning      string     `json:"reasoning,omitempty"`
	Movement       string     `json:"movement,omitempty"`
	MovementNote   string     `json:"movementNote,omitempty"`
	Risks          string     `json:"risks,omitempty"`
	EditionAdded   int        `json:"editionAdded,omitempty"`
	EditionUpdated int        `json:"editionUpdated,omitempty"`
	Evidence       []Evidence `json:"evidence,omitempty"`
}

// Evidence is the unit the whole method rests on. Kind is either "stated"
// (somebody told you) or "observed" (it is checked into a repository).
type Evidence struct {
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"`
	Path   string `json:"path,omitempty"`
	Who    string `json:"who,omitempty"`
	Quote  string `json:"quote,omitempty"`
	Note   string `json:"note,omitempty"`
}

var (
	validKinds       = []string{"stated", "observed"}
	validConfidence  = []string{"strong", "medium", "weak"}
	validMovement    = []string{"NEW", "MOVED IN", "MOVED OUT", "NO CHANGE"}
	strictRingByName = "Adopt" // only enforced by the --strict promotion rule
)

// Problem is one validation failure, addressed to a specific place in the file.
type Problem struct {
	Where   string
	Message string
}

func (p Problem) String() string { return p.Where + ": " + p.Message }

// Parse reads a radar document, rejecting unknown fields so that a typo in a
// key name is an error rather than a silently ignored blip attribute.
func Parse(r io.Reader) (*Radar, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var rad Radar
	if err := dec.Decode(&rad); err != nil {
		return nil, err
	}
	return &rad, nil
}

// Validate checks structure and, when strict is set, the evidence rules that
// make the radar trustworthy rather than merely well-formed.
func (r *Radar) Validate(strict bool) []Problem {
	var probs []Problem
	add := func(where, format string, args ...any) {
		probs = append(probs, Problem{Where: where, Message: fmt.Sprintf(format, args...)})
	}

	if strings.TrimSpace(r.Title) == "" {
		add("document", "title is empty")
	}
	if r.Edition < 1 {
		add("document", "edition must be >= 1, got %d", r.Edition)
	}
	if len(r.Quadrants) < 2 {
		add("document", "need at least 2 quadrants, got %d", len(r.Quadrants))
	}
	if len(r.Rings) < 2 {
		add("document", "need at least 2 rings, got %d", len(r.Rings))
	}
	if n := len(r.RingColors); n != 0 && n != len(r.Rings) {
		add("document", "ringColors has %d entries but there are %d rings", n, len(r.Rings))
	}
	if len(r.Blips) == 0 {
		add("document", "no blips")
	}

	quadSet := index(r.Quadrants)
	ringSet := index(r.Rings)

	for _, rd := range r.RingMeaning {
		if _, ok := ringSet[rd.Ring]; !ok {
			add("ringMeanings", "%q is not one of the declared rings", rd.Ring)
		}
	}

	seen := map[string]int{}
	for i, b := range r.Blips {
		where := fmt.Sprintf("blips[%d] %q", i, b.Name)

		if strings.TrimSpace(b.Name) == "" {
			add(where, "name is empty")
		}
		if prev, dup := seen[strings.ToLower(b.Name)]; dup {
			add(where, "duplicate name, already used by blips[%d]", prev)
		} else {
			seen[strings.ToLower(b.Name)] = i
		}
		if _, ok := ringSet[b.Ring]; !ok {
			add(where, "ring %q is not one of %s", b.Ring, quote(r.Rings))
		}
		if _, ok := quadSet[b.Quadrant]; !ok {
			add(where, "quadrant %q is not one of %s", b.Quadrant, quote(r.Quadrants))
		}
		if b.Confidence != "" && !oneOf(b.Confidence, validConfidence) {
			add(where, "confidence %q is not one of %s", b.Confidence, quote(validConfidence))
		}
		if b.Movement != "" && !oneOf(strings.ToUpper(b.Movement), validMovement) {
			add(where, "movement %q is not one of %s", b.Movement, quote(validMovement))
		}
		if b.EditionAdded > r.Edition {
			add(where, "editionAdded %d is after the document edition %d", b.EditionAdded, r.Edition)
		}
		if b.EditionUpdated != 0 && b.EditionAdded != 0 && b.EditionUpdated < b.EditionAdded {
			add(where, "editionUpdated %d precedes editionAdded %d", b.EditionUpdated, b.EditionAdded)
		}

		for j, e := range b.Evidence {
			ew := fmt.Sprintf("%s evidence[%d]", where, j)
			if !oneOf(e.Kind, validKinds) {
				add(ew, "kind %q is not one of %s", e.Kind, quote(validKinds))
			}
			if e.Kind == "observed" && strings.TrimSpace(e.Path) == "" {
				add(ew, "observed evidence needs a path to the artefact")
			}
			if e.Kind == "stated" && strings.TrimSpace(e.Source) == "" {
				add(ew, "stated evidence needs a source document")
			}
		}

		if !strict {
			continue
		}

		// Cite or it did not happen.
		if len(b.Evidence) == 0 {
			add(where, "no evidence (strict)")
		}
		for _, missing := range missingProse(b) {
			add(where, "%s is empty (strict)", missing)
		}
		// The promotion rule: the innermost ring is a recommendation the whole
		// organisation is expected to follow, so it needs both a person who
		// says they do it and an artefact proving they do.
		if b.Ring == strictRingByName {
			if !hasKind(b.Evidence, "stated") || !hasKind(b.Evidence, "observed") {
				add(where, "ring %q requires both stated and observed evidence (strict)", strictRingByName)
			}
		}
	}
	return probs
}

// Summary counts blips per ring and per quadrant, in declared order.
func (r *Radar) Summary() (byRing, byQuadrant []Count) {
	rc := map[string]int{}
	qc := map[string]int{}
	for _, b := range r.Blips {
		rc[b.Ring]++
		qc[b.Quadrant]++
	}
	for _, name := range r.Rings {
		byRing = append(byRing, Count{name, rc[name]})
	}
	for _, name := range r.Quadrants {
		byQuadrant = append(byQuadrant, Count{name, qc[name]})
	}
	return byRing, byQuadrant
}

type Count struct {
	Name string
	N    int
}

func missingProse(b Blip) []string {
	var out []string
	for name, val := range map[string]string{
		"what":      b.What,
		"reasoning": b.Reasoning,
		"risks":     b.Risks,
		"movement":  b.Movement,
	} {
		if strings.TrimSpace(val) == "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func hasKind(ev []Evidence, kind string) bool {
	for _, e := range ev {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

func index(xs []string) map[string]int {
	m := make(map[string]int, len(xs))
	for i, x := range xs {
		m[x] = i
	}
	return m
}

func oneOf(v string, xs []string) bool {
	for _, x := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func quote(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = `"` + x + `"`
	}
	return strings.Join(q, ", ")
}
