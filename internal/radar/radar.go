// Package radar defines the Tech Radar document and the rules that keep one
// honest.
//
// The document is the whole product: data/radar.json is the radar, and every
// other package in this module reads, renders, compares or serves that one
// structure. Nothing here knows about HTTP, MCP or terminals.
package radar

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Radar is a whole radar document. It mirrors data/radar.json one-to-one.
//
// Quadrants and rings are free-form strings: consumers derive geometry, colour
// and precedence from their position in these slices, never from their text.
// Renaming "Adopt" to "Use" or adding a fifth quadrant needs no code change.
type Radar struct {
	// Optional and ignored. It exists so authors can point an editor at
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

// RingDoc is the prose shown in a viewer's "what do the rings mean?" panel.
// Optional: omit the whole ringMeanings array and the panel disappears.
type RingDoc struct {
	Ring     string `json:"ring"`
	Tagline  string `json:"tagline,omitempty"`
	Headline string `json:"headline,omitempty"`
	Body     string `json:"body,omitempty"`
	Action   string `json:"action,omitempty"`
	Endorsed string `json:"endorsed,omitempty"`
}

// Blip is one entry on the radar.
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
// (somebody said it) or "observed" (an artefact in a repository proves it).
type Evidence struct {
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"`
	Path   string `json:"path,omitempty"`
	Who    string `json:"who,omitempty"`
	Quote  string `json:"quote,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Movement codes. A blip states how it got to its current ring, and diff
// checks that claim against what actually happened between two editions.
const (
	MovementNew      = "NEW"
	MovementIn       = "MOVED IN"
	MovementOut      = "MOVED OUT"
	MovementNoChange = "NO CHANGE"
)

// Vocabularies the validator enforces. Exported so the schema test and the
// diff package check against the same lists rather than their own copies.
var (
	Kinds       = []string{"stated", "observed"}
	Confidences = []string{"strong", "medium", "weak"}
	Movements   = []string{MovementNew, MovementIn, MovementOut, MovementNoChange}
)

// Parse reads a radar document, rejecting unknown fields so that a mistyped
// key is an error rather than a silently ignored blip attribute.
func Parse(r io.Reader) (*Radar, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var rad Radar
	if err := dec.Decode(&rad); err != nil {
		return nil, err
	}
	return &rad, nil
}

// Load reads a radar from a file path.
func Load(path string) (*Radar, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	rad, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s does not parse: %w", path, err)
	}
	return rad, nil
}

// InnermostRing is the strongest recommendation the radar makes: the first
// entry in Rings. Deriving it from position rather than matching the word
// "Adopt" is what lets a radar rename its rings freely.
func (r *Radar) InnermostRing() string {
	if len(r.Rings) == 0 {
		return ""
	}
	return r.Rings[0]
}

// RingIndex reports how far out a ring sits, counting from zero at the centre.
// The second return is false for a ring the document does not declare.
func (r *Radar) RingIndex(name string) (int, bool) {
	for i, ring := range r.Rings {
		if ring == name {
			return i, true
		}
	}
	return 0, false
}

// Blip finds a blip by exact name.
func (r *Radar) Blip(name string) (*Blip, bool) {
	for i := range r.Blips {
		if r.Blips[i].Name == name {
			return &r.Blips[i], true
		}
	}
	return nil, false
}

// Find resolves a caller-supplied name against the radar, tolerantly: an exact
// match wins, then a unique case-insensitive match, then a unique substring
// match. Ambiguous input returns every candidate so the caller can ask rather
// than guess, which matters most when the caller is an agent.
func (r *Radar) Find(name string) (blip *Blip, candidates []string) {
	if b, ok := r.Blip(name); ok {
		return b, nil
	}

	needle := strings.ToLower(strings.TrimSpace(name))
	if needle == "" {
		return nil, nil
	}

	var exactFold, substring []int
	for i, b := range r.Blips {
		got := strings.ToLower(b.Name)
		switch {
		case got == needle:
			exactFold = append(exactFold, i)
		case strings.Contains(got, needle):
			substring = append(substring, i)
		}
	}

	for _, matches := range [][]int{exactFold, substring} {
		switch len(matches) {
		case 0:
			continue
		case 1:
			return &r.Blips[matches[0]], nil
		default:
			names := make([]string, len(matches))
			for i, idx := range matches {
				names[i] = r.Blips[idx].Name
			}
			return nil, names
		}
	}
	return nil, nil
}

// Count pairs a ring or quadrant name with how many blips sit in it.
type Count struct {
	Name string `json:"name"`
	N    int    `json:"count"`
}

// Summary counts blips per ring and per quadrant, in declared order so the
// output reads inside-out rather than alphabetically.
func (r *Radar) Summary() (byRing, byQuadrant []Count) {
	rings := map[string]int{}
	quads := map[string]int{}
	for _, b := range r.Blips {
		rings[b.Ring]++
		quads[b.Quadrant]++
	}
	for _, name := range r.Rings {
		byRing = append(byRing, Count{name, rings[name]})
	}
	for _, name := range r.Quadrants {
		byQuadrant = append(byQuadrant, Count{name, quads[name]})
	}
	return byRing, byQuadrant
}

// EditionOf reports the edition a blip last changed in, falling back to the
// edition it was added in. Absent both, it is assumed to predate edition 1
// bookkeeping and reported as edition 1.
func (b Blip) EditionOf() int {
	switch {
	case b.EditionUpdated > 0:
		return b.EditionUpdated
	case b.EditionAdded > 0:
		return b.EditionAdded
	default:
		return 1
	}
}

// HasKind reports whether a blip carries at least one evidence entry of the
// given kind.
func (b Blip) HasKind(kind string) bool {
	for _, e := range b.Evidence {
		if e.Kind == kind {
			return true
		}
	}
	return false
}
