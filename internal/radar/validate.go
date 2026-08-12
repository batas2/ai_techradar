package radar

import (
	"fmt"
	"sort"
	"strings"
)

// Problem is one validation failure, addressed to a specific place in the file
// so the author can go straight there.
type Problem struct {
	Where   string `json:"where"`
	Message string `json:"message"`
}

func (p Problem) String() string { return p.Where + ": " + p.Message }

// problems accumulates failures without the caller threading a slice through
// every check.
type problems []Problem

func (p *problems) add(where, format string, args ...any) {
	*p = append(*p, Problem{Where: where, Message: fmt.Sprintf(format, args...)})
}

// Validate checks structure and, when strict is set, the evidence rules that
// make a radar trustworthy rather than merely well-formed.
//
// The split matters: structural failures mean the file will not render, while
// strict failures mean it will render a claim nobody has to believe.
func (r *Radar) Validate(strict bool) []Problem {
	var probs problems

	r.checkDocument(&probs)

	rings := set(r.Rings)
	quads := set(r.Quadrants)

	for _, rd := range r.RingMeaning {
		if !rings[rd.Ring] {
			probs.add("ringMeanings", "%q is not one of the declared rings", rd.Ring)
		}
	}

	seen := map[string]int{}
	for i, b := range r.Blips {
		where := fmt.Sprintf("blips[%d] %q", i, b.Name)
		r.checkBlip(&probs, where, i, b, rings, quads, seen)
		if strict {
			r.checkBlipStrictly(&probs, where, b)
		}
	}
	return probs
}

func (r *Radar) checkDocument(probs *problems) {
	if strings.TrimSpace(r.Title) == "" {
		probs.add("document", "title is empty")
	}
	if r.Edition < 1 {
		probs.add("document", "edition must be >= 1, got %d", r.Edition)
	}
	if len(r.Quadrants) < 2 {
		probs.add("document", "need at least 2 quadrants, got %d", len(r.Quadrants))
	}
	if len(r.Rings) < 2 {
		probs.add("document", "need at least 2 rings, got %d", len(r.Rings))
	}
	if n := len(r.RingColors); n != 0 && n != len(r.Rings) {
		probs.add("document", "ringColors has %d entries but there are %d rings", n, len(r.Rings))
	}
	if len(r.Blips) == 0 {
		probs.add("document", "no blips")
	}
}

func (r *Radar) checkBlip(probs *problems, where string, i int, b Blip, rings, quads map[string]bool, seen map[string]int) {
	if strings.TrimSpace(b.Name) == "" {
		probs.add(where, "name is empty")
	}
	key := strings.ToLower(b.Name)
	if prev, dup := seen[key]; dup {
		probs.add(where, "duplicate name, already used by blips[%d]", prev)
	} else {
		seen[key] = i
	}

	if !rings[b.Ring] {
		probs.add(where, "ring %q is not one of %s", b.Ring, quoteList(r.Rings))
	}
	if !quads[b.Quadrant] {
		probs.add(where, "quadrant %q is not one of %s", b.Quadrant, quoteList(r.Quadrants))
	}
	if b.Confidence != "" && !oneOf(b.Confidence, Confidences) {
		probs.add(where, "confidence %q is not one of %s", b.Confidence, quoteList(Confidences))
	}
	if b.Movement != "" && !oneOf(strings.ToUpper(b.Movement), Movements) {
		probs.add(where, "movement %q is not one of %s", b.Movement, quoteList(Movements))
	}
	if b.EditionAdded > r.Edition {
		probs.add(where, "editionAdded %d is after the document edition %d", b.EditionAdded, r.Edition)
	}
	if b.EditionUpdated > r.Edition {
		probs.add(where, "editionUpdated %d is after the document edition %d", b.EditionUpdated, r.Edition)
	}
	if b.EditionUpdated != 0 && b.EditionAdded != 0 && b.EditionUpdated < b.EditionAdded {
		probs.add(where, "editionUpdated %d precedes editionAdded %d", b.EditionUpdated, b.EditionAdded)
	}

	for j, e := range b.Evidence {
		ew := fmt.Sprintf("%s evidence[%d]", where, j)
		if !oneOf(e.Kind, Kinds) {
			probs.add(ew, "kind %q is not one of %s", e.Kind, quoteList(Kinds))
		}
		if e.Kind == "observed" && strings.TrimSpace(e.Path) == "" {
			probs.add(ew, "observed evidence needs a path to the artefact")
		}
		if e.Kind == "stated" && strings.TrimSpace(e.Source) == "" {
			probs.add(ew, "stated evidence needs a source document")
		}
	}
}

// checkBlipStrictly enforces the rules that carry the method rather than the
// format.
func (r *Radar) checkBlipStrictly(probs *problems, where string, b Blip) {
	// Cite or it did not happen.
	if len(b.Evidence) == 0 {
		probs.add(where, "no evidence (strict)")
	}
	for _, missing := range missingProse(b) {
		probs.add(where, "%s is empty (strict)", missing)
	}

	// The promotion rule. The innermost ring is a recommendation the whole
	// organisation is expected to follow, so it needs both somebody who says
	// they rely on it and an artefact proving they do.
	if innermost := r.InnermostRing(); b.Ring == innermost {
		if !b.HasKind("stated") || !b.HasKind("observed") {
			probs.add(where, "ring %q requires both stated and observed evidence (strict)", innermost)
		}
	}
}

// missingProse lists the narrative fields a blip must fill to be actionable,
// sorted so the output is stable across runs.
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

func set(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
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

func quoteList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = `"` + x + `"`
	}
	return strings.Join(q, ", ")
}
