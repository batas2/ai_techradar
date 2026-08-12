package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/bfrackowiak/techradar/internal/radar"
)

// tool is one capability exposed to an agent. Keeping the schema next to the
// implementation means the two cannot drift.
type tool struct {
	name        string
	description string
	schema      map[string]any
	run         func(context.Context, *radar.Radar, map[string]any) (string, error)
}

// tools is the whole surface. It is deliberately small: four questions cover
// what an agent needs mid-task, and every extra tool is one more thing for a
// model to choose wrongly between.
var tools = []tool{
	{
		name: "radar_position",
		description: "The team's position on one technique, tool or platform: its ring, what that ring " +
			"instructs you to do, and why. Ask this before choosing an approach.",
		schema: objectSchema(
			map[string]any{
				"name": stringProp("Blip name. Case-insensitive; a distinctive substring is enough."),
			},
			"name",
		),
		run: runPosition,
	},
	{
		name: "radar_search",
		description: "Find blips by free text, optionally filtered by ring or quadrant. Searches names, " +
			"descriptions, reasoning and evidence.",
		schema: objectSchema(
			map[string]any{
				"query":    stringProp("Text to look for. Omit to list everything matching the filters."),
				"ring":     stringProp("Restrict to one ring, e.g. Adopt."),
				"quadrant": stringProp("Restrict to one quadrant."),
			},
		),
		run: runSearch,
	},
	{
		name: "radar_blip",
		description: "The full briefing for one blip: definition, reasoning, risks, movement and every " +
			"piece of evidence with its source.",
		schema: objectSchema(
			map[string]any{"name": stringProp("Blip name.")},
			"name",
		),
		run: runBlip,
	},
	{
		name:        "radar_summary",
		description: "What this radar is: title, edition, date, and how many blips sit in each ring and quadrant.",
		schema:      objectSchema(map[string]any{}),
		run:         runSummary,
	},
}

func lookupTool(name string) (tool, bool) {
	for _, t := range tools {
		if t.name == name {
			return t, true
		}
	}
	return tool{}, false
}

// toolSchemas renders the registry into the shape tools/list must return.
func toolSchemas() []map[string]any {
	out := make([]map[string]any, len(tools))
	for i, t := range tools {
		out[i] = map[string]any{
			"name":        t.name,
			"description": t.description,
			"inputSchema": t.schema,
		}
	}
	return out
}

// ToolNames lists the exposed tools, for documentation and for the viewer's
// "connect an agent" panel.
func ToolNames() []string {
	out := make([]string, len(tools))
	for i, t := range tools {
		out[i] = t.name
	}
	return out
}

// ToolDoc describes one tool for human-facing surfaces.
type ToolDoc struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolDocs returns the registry in a form the HTTP server can publish.
func ToolDocs() []ToolDoc {
	out := make([]ToolDoc, len(tools))
	for i, t := range tools {
		out[i] = ToolDoc{Name: t.name, Description: t.description}
	}
	return out
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// ---------------------------------------------------------------- handlers

func runPosition(_ context.Context, rad *radar.Radar, args map[string]any) (string, error) {
	name, err := requireString(args, "name")
	if err != nil {
		return "", err
	}

	b, candidates, err := resolve(rad, name)
	if err != nil {
		return "", err
	}
	_ = candidates

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s\n", b.Name)
	fmt.Fprintf(&sb, "RING: %s%s\n", b.Ring, ringPlacement(rad, b.Ring))
	fmt.Fprintf(&sb, "QUADRANT: %s\n", b.Quadrant)
	if b.Confidence != "" {
		fmt.Fprintf(&sb, "CONFIDENCE: %s\n", b.Confidence)
	}
	if b.Movement != "" {
		fmt.Fprintf(&sb, "MOVEMENT: %s\n", b.Movement)
	}

	// The ring's own instruction is the actionable part, so lead with it.
	if action := ringAction(rad, b.Ring); action != "" {
		fmt.Fprintf(&sb, "\nWHAT THIS RING MEANS: %s\n", action)
	}
	if b.What != "" {
		fmt.Fprintf(&sb, "\nWHAT IT IS: %s\n", b.What)
	}
	if b.Reasoning != "" {
		fmt.Fprintf(&sb, "\nWHY THIS RING: %s\n", b.Reasoning)
	}
	if b.Risks != "" {
		fmt.Fprintf(&sb, "\nWATCH OUT: %s\n", b.Risks)
	}
	fmt.Fprintf(&sb, "\n(%s, edition %d. Use radar_blip for the evidence behind this.)", rad.Title, rad.Edition)
	return sb.String(), nil
}

func runBlip(_ context.Context, rad *radar.Radar, args map[string]any) (string, error) {
	name, err := requireString(args, "name")
	if err != nil {
		return "", err
	}
	b, _, err := resolve(rad, name)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s\n%s\n", b.Name, strings.Repeat("=", len(b.Name)))
	fmt.Fprintf(&sb, "Ring: %s%s | Quadrant: %s", b.Ring, ringPlacement(rad, b.Ring), b.Quadrant)
	if b.Confidence != "" {
		fmt.Fprintf(&sb, " | Confidence: %s", b.Confidence)
	}
	sb.WriteString("\n")

	section := func(title, body string) {
		if strings.TrimSpace(body) != "" {
			fmt.Fprintf(&sb, "\n%s\n%s\n", title, body)
		}
	}
	section("WHAT IT IS", b.What)
	section("WHY THIS RING", b.Reasoning)
	section("RISKS AND EXIT CONDITION", b.Risks)

	if b.Movement != "" || b.MovementNote != "" {
		fmt.Fprintf(&sb, "\nMOVEMENT\n%s", b.Movement)
		if b.MovementNote != "" {
			fmt.Fprintf(&sb, " — %s", b.MovementNote)
		}
		sb.WriteString("\n")
	}
	if b.EditionAdded > 0 {
		fmt.Fprintf(&sb, "\nAdded in edition %d", b.EditionAdded)
		if b.EditionUpdated > b.EditionAdded {
			fmt.Fprintf(&sb, ", last updated in edition %d", b.EditionUpdated)
		}
		sb.WriteString(".\n")
	}

	if len(b.Evidence) > 0 {
		fmt.Fprintf(&sb, "\nEVIDENCE (%d)\n", len(b.Evidence))
		for _, e := range b.Evidence {
			fmt.Fprintf(&sb, "  [%s] ", strings.ToUpper(orDash(e.Kind)))
			switch {
			case e.Path != "":
				fmt.Fprintf(&sb, "%s", e.Path)
			case e.Source != "":
				fmt.Fprintf(&sb, "%s", e.Source)
			}
			if e.Who != "" {
				fmt.Fprintf(&sb, " — %s", e.Who)
			}
			sb.WriteString("\n")
			if e.Quote != "" {
				fmt.Fprintf(&sb, "      %q\n", e.Quote)
			}
			if e.Note != "" {
				fmt.Fprintf(&sb, "      %s\n", e.Note)
			}
		}
	}
	return sb.String(), nil
}

func runSearch(_ context.Context, rad *radar.Radar, args map[string]any) (string, error) {
	query := strings.ToLower(strings.TrimSpace(optionalString(args, "query")))
	ring := strings.TrimSpace(optionalString(args, "ring"))
	quadrant := strings.TrimSpace(optionalString(args, "quadrant"))

	if ring != "" {
		if _, ok := rad.RingIndex(ring); !ok {
			return "", fmt.Errorf("unknown ring %q; this radar declares %s", ring, strings.Join(rad.Rings, ", "))
		}
	}
	if quadrant != "" && !contains(rad.Quadrants, quadrant) {
		return "", fmt.Errorf("unknown quadrant %q; this radar declares %s", quadrant, strings.Join(rad.Quadrants, ", "))
	}

	var hits []radar.Blip
	for _, b := range rad.Blips {
		if ring != "" && b.Ring != ring {
			continue
		}
		if quadrant != "" && b.Quadrant != quadrant {
			continue
		}
		if query != "" && !matches(b, query) {
			continue
		}
		hits = append(hits, b)
	}

	if len(hits) == 0 {
		return fmt.Sprintf("No blips match. This radar has %d blips across rings %s.",
			len(rad.Blips), strings.Join(rad.Rings, ", ")), nil
	}

	// Group by ring in declared order so the strongest recommendations lead.
	byRing := map[string][]radar.Blip{}
	for _, b := range hits {
		byRing[b.Ring] = append(byRing[b.Ring], b)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%d of %d blips match.\n", len(hits), len(rad.Blips))
	for _, r := range rad.Rings {
		group := byRing[r]
		if len(group) == 0 {
			continue
		}
		sort.Slice(group, func(i, j int) bool { return group[i].Name < group[j].Name })
		fmt.Fprintf(&sb, "\n%s\n", strings.ToUpper(r))
		for _, b := range group {
			fmt.Fprintf(&sb, "  %s  (%s)\n", b.Name, b.Quadrant)
		}
	}
	sb.WriteString("\nUse radar_position for the recommendation on any of these.")
	return sb.String(), nil
}

func runSummary(_ context.Context, rad *radar.Radar, _ map[string]any) (string, error) {
	byRing, byQuad := rad.Summary()

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s\n", rad.Title)
	fmt.Fprintf(&sb, "Edition %d", rad.Edition)
	if rad.Date != "" {
		fmt.Fprintf(&sb, ", %s", rad.Date)
	}
	if rad.Author != "" {
		fmt.Fprintf(&sb, ", by %s", rad.Author)
	}
	fmt.Fprintf(&sb, "\n%d blips.\n\nRINGS (innermost first)\n", len(rad.Blips))
	for _, c := range byRing {
		fmt.Fprintf(&sb, "  %-14s %3d", c.Name, c.N)
		if action := ringAction(rad, c.Name); action != "" {
			fmt.Fprintf(&sb, "  — %s", action)
		}
		sb.WriteString("\n")
	}
	sb.WriteString("\nQUADRANTS\n")
	for _, c := range byQuad {
		fmt.Fprintf(&sb, "  %-30s %3d\n", c.Name, c.N)
	}
	return sb.String(), nil
}

// ---------------------------------------------------------------- helpers

// resolve turns caller input into one blip, or an error that tells the agent
// how to ask again. Ambiguity is reported rather than guessed at, because a
// silently wrong blip is a wrong recommendation delivered with confidence.
func resolve(rad *radar.Radar, name string) (*radar.Blip, []string, error) {
	b, candidates := rad.Find(name)
	switch {
	case b != nil:
		return b, nil, nil
	case len(candidates) > 0:
		return nil, candidates, fmt.Errorf("%q matches %d blips: %s. Ask again with a full name",
			name, len(candidates), strings.Join(candidates, "; "))
	default:
		return nil, nil, fmt.Errorf("no blip called %q. Use radar_search to find one", name)
	}
}

// ringPlacement renders where a ring sits, so an agent that has never seen
// this radar's vocabulary still understands the strength of the claim.
func ringPlacement(rad *radar.Radar, ring string) string {
	idx, ok := rad.RingIndex(ring)
	if !ok {
		return ""
	}
	return fmt.Sprintf(" (ring %d of %d, counting from the centre)", idx+1, len(rad.Rings))
}

func ringAction(rad *radar.Radar, ring string) string {
	for _, m := range rad.RingMeaning {
		if m.Ring != ring {
			continue
		}
		if m.Action != "" {
			return m.Action
		}
		return m.Tagline
	}
	return ""
}

func matches(b radar.Blip, query string) bool {
	for _, f := range []string{b.Name, b.Quadrant, b.Ring, b.What, b.Reasoning, b.Risks, b.MovementNote} {
		if strings.Contains(strings.ToLower(f), query) {
			return true
		}
	}
	for _, e := range b.Evidence {
		for _, f := range []string{e.Who, e.Quote, e.Note, e.Source, e.Path} {
			if strings.Contains(strings.ToLower(f), query) {
				return true
			}
		}
	}
	return false
}

func requireString(args map[string]any, key string) (string, error) {
	v := optionalString(args, key)
	if strings.TrimSpace(v) == "" {
		return "", fmt.Errorf("%q is required", key)
	}
	return v, nil
}

func optionalString(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	if s, ok := args[key].(string); ok {
		return s
	}
	return ""
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
