package diff

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"strings"
	"text/tabwriter"
)

// Format names an output shape.
type Format string

// staleLinesInText caps the terminal list. The full set always reaches the
// markdown, HTML and JSON reports.
const staleLinesInText = 12

const (
	FormatText     Format = "text"     // aligned terminal report
	FormatMarkdown Format = "markdown" // changelog for a pull request or release note
	FormatHTML     Format = "html"     // self-contained page, styled like the viewer
	FormatJSON     Format = "json"     // the Result verbatim, for other tools
)

// Formats lists every supported output, for flag help and validation.
var Formats = []Format{FormatText, FormatMarkdown, FormatHTML, FormatJSON}

// Render writes the result in the requested format.
func Render(w io.Writer, r *Result, f Format) error {
	switch f {
	case FormatText:
		return renderText(w, r)
	case FormatMarkdown:
		return renderMarkdown(w, r)
	case FormatHTML:
		return renderHTML(w, r)
	case FormatJSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	default:
		return fmt.Errorf("unknown format %q (want one of %s)", f, joinFormats())
	}
}

func joinFormats() string {
	names := make([]string, len(Formats))
	for i, f := range Formats {
		names[i] = string(f)
	}
	return strings.Join(names, ", ")
}

// ringColor resolves a ring to its colour, falling back to a neutral grey so a
// radar that declares no colours still renders.
func (r *Result) ringColor(ring string) string {
	for i, name := range r.Rings {
		if name == ring && i < len(r.RingColors) && r.RingColors[i] != "" {
			return r.RingColors[i]
		}
	}
	return "#6b6b6b"
}

// header is the one line that says what was compared.
func (r *Result) header() string {
	from, to := editionLabel(r.FromEdition, r.FromDate), editionLabel(r.ToEdition, r.ToDate)
	return fmt.Sprintf("%s   %s -> %s", r.Title, from, to)
}

func editionLabel(edition int, date string) string {
	if date == "" {
		return fmt.Sprintf("edition %d", edition)
	}
	return fmt.Sprintf("edition %d (%s)", edition, date)
}

// ---------------------------------------------------------------- text

func renderText(w io.Writer, r *Result) error {
	added, retired, moved, revised := r.Counts()

	fmt.Fprintf(w, "\n%s\n\n", r.header())
	fmt.Fprintf(w, "  %d added   %d ring moves   %d retired   %d revised\n", added, moved, retired, revised)

	section := func(title string, changes []Change, line func(*tabwriter.Writer, Change)) {
		if len(changes) == 0 {
			return
		}
		fmt.Fprintf(w, "\n%s\n", title)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, c := range changes {
			line(tw, c)
		}
		tw.Flush()
	}

	section("NEW", r.ByKind(Added), func(tw *tabwriter.Writer, c Change) {
		fmt.Fprintf(tw, "  +\t%s\t%s\t%s\n", c.Name, c.ToRing, c.Quadrant)
	})
	section("RING MOVES", r.ByKind(RingMove), func(tw *tabwriter.Writer, c Change) {
		fmt.Fprintf(tw, "  %s\t%s\t%s -> %s\t%s\n", arrow(c.Direction), c.Name, c.FromRing, c.ToRing, c.Direction)
	})
	section("RETIRED", r.ByKind(Retired), func(tw *tabwriter.Writer, c Change) {
		fmt.Fprintf(tw, "  -\t%s\t%s\t%s\n", c.Name, c.FromRing, c.Quadrant)
	})
	section("REVISED", r.ByKind(Revised), func(tw *tabwriter.Writer, c Change) {
		fmt.Fprintf(tw, "  ~\t%s\t%s\t%s\n", c.Name, c.ToRing, strings.Join(c.Fields, ", "))
	})

	if len(r.Problems) > 0 {
		fmt.Fprintf(w, "\nPROBLEMS (%d)\n", len(r.Problems))
		for _, p := range r.Problems {
			fmt.Fprintf(w, "  !  %s\n", p)
		}
	}

	if len(r.Stale) > 0 {
		fmt.Fprintf(w, "\nSITTING STILL (%d)\n", len(r.Stale))
		shown := r.Stale
		if len(shown) > staleLinesInText {
			shown = shown[:staleLinesInText]
		}
		for _, s := range shown {
			fmt.Fprintf(w, "  ?  %s  [%s]  unchanged for %d editions\n", s.Name, s.Ring, s.EditionsIdle)
			if s.ExitCriteria != "" {
				fmt.Fprintf(w, "       exit: %s\n", truncate(s.ExitCriteria, 120))
			}
		}
		// Say what was left out rather than truncating silently: a hidden cap
		// reads as "that is all of them".
		if rest := len(r.Stale) - len(shown); rest > 0 {
			fmt.Fprintf(w, "  …  and %d more, longest-idle first. Use -format markdown or html for the full list.\n", rest)
		}
	}

	fmt.Fprintln(w)
	return nil
}

func arrow(d Direction) string {
	switch d {
	case Inward:
		return ">"
	case Outward:
		return "<"
	default:
		return "="
	}
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// ---------------------------------------------------------------- markdown

func renderMarkdown(w io.Writer, r *Result) error {
	added, retired, moved, revised := r.Counts()

	fmt.Fprintf(w, "# %s — edition %d\n\n", r.Title, r.ToEdition)
	fmt.Fprintf(w, "Changes since edition %d", r.FromEdition)
	if r.FromDate != "" {
		fmt.Fprintf(w, " (%s)", r.FromDate)
	}
	fmt.Fprintf(w, ": **%d added**, **%d ring moves**, %d retired, %d revised.\n", added, moved, retired, revised)

	list := func(title string, changes []Change, line func(Change) string) {
		if len(changes) == 0 {
			return
		}
		fmt.Fprintf(w, "\n## %s\n\n", title)
		for _, c := range changes {
			fmt.Fprintf(w, "- %s\n", line(c))
		}
	}

	list("New", r.ByKind(Added), func(c Change) string {
		return fmt.Sprintf("**%s** — %s, %s", c.Name, c.ToRing, c.Quadrant)
	})
	list("Ring moves", r.ByKind(RingMove), func(c Change) string {
		return fmt.Sprintf("**%s** — %s → %s (%s)", c.Name, c.FromRing, c.ToRing, c.Direction)
	})
	list("Retired", r.ByKind(Retired), func(c Change) string {
		return fmt.Sprintf("**%s** — was %s", c.Name, c.FromRing)
	})
	list("Revised", r.ByKind(Revised), func(c Change) string {
		return fmt.Sprintf("**%s** — %s (%s)", c.Name, c.ToRing, strings.Join(c.Fields, ", "))
	})

	if len(r.Problems) > 0 {
		fmt.Fprintf(w, "\n## Problems\n\n")
		for _, p := range r.Problems {
			fmt.Fprintf(w, "- **%s** — %s\n", p.Where, p.Message)
		}
	}

	if len(r.Stale) > 0 {
		fmt.Fprintf(w, "\n## Sitting still\n\n")
		fmt.Fprintf(w, "| Blip | Ring | Editions idle | Stated exit condition |\n|---|---|---:|---|\n")
		for _, s := range r.Stale {
			fmt.Fprintf(w, "| %s | %s | %d | %s |\n", s.Name, s.Ring, s.EditionsIdle, truncate(s.ExitCriteria, 160))
		}
	}
	return nil
}

// ---------------------------------------------------------------- html

// htmlView is the shape the template consumes: the result plus the few things
// a template cannot compute cleanly on its own.
type htmlView struct {
	*Result
	Added, Retired, Moved, Revised int
	Groups                         []htmlGroup
}

type htmlGroup struct {
	Title   string
	Kind    Kind
	Changes []htmlChange
}

type htmlChange struct {
	Change
	FromColor string
	ToColor   string
	Fields    string
}

func renderHTML(w io.Writer, r *Result) error {
	added, retired, moved, revised := r.Counts()
	view := htmlView{Result: r, Added: added, Retired: retired, Moved: moved, Revised: revised}

	for _, g := range []struct {
		title string
		kind  Kind
	}{
		{"New this edition", Added},
		{"Ring moves", RingMove},
		{"Retired", Retired},
		{"Revised", Revised},
	} {
		changes := r.ByKind(g.kind)
		if len(changes) == 0 {
			continue
		}
		group := htmlGroup{Title: g.title, Kind: g.kind}
		for _, c := range changes {
			group.Changes = append(group.Changes, htmlChange{
				Change:    c,
				FromColor: r.ringColor(c.FromRing),
				ToColor:   r.ringColor(c.ToRing),
				Fields:    strings.Join(c.Fields, ", "),
			})
		}
		view.Groups = append(view.Groups, group)
	}
	return htmlTemplate.Execute(w, view)
}

var htmlTemplate = template.Must(template.New("changelog").Funcs(template.FuncMap{
	// The return type is template.HTML because these are entities, not text:
	// a plain string would be escaped and render as "&rarr;" on the page.
	"arrow": func(d Direction) template.HTML {
		switch d {
		case Inward:
			return "&rarr;"
		case Outward:
			return "&larr;"
		default:
			return "&middot;"
		}
	},
}).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} — edition {{.ToEdition}} changelog</title>
<style>
  :root {
    --bg:#fafafa; --paper:#fff; --ink:#1a1a1a; --muted:#6b6b6b;
    --line:#e0e0e0; --line-strong:#c8c8c8; --accent:#1f6dbe;
    --warn-bg:#fef9e8; --warn-line:#c97a1e; --err:#b8362f; --err-bg:rgba(184,54,47,.07);
  }
  *{box-sizing:border-box}
  body{margin:0;background:var(--bg);color:var(--ink);
       font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif}
  .wrap{max-width:960px;margin:0 auto;padding:32px 24px 64px}
  header{border-bottom:1px solid var(--line);padding-bottom:18px;margin-bottom:24px}
  h1{font-size:26px;margin:0 0 6px;font-weight:600;letter-spacing:-.01em}
  .sub{color:var(--muted);font-size:15px}
  .sub b{color:var(--ink);font-weight:600}
  .tiles{display:flex;gap:10px;flex-wrap:wrap;margin:18px 0 0}
  .tile{border:1px solid var(--line);border-radius:6px;background:var(--paper);
        padding:10px 16px;min-width:110px}
  .tile .n{font-size:24px;font-weight:700;font-variant-numeric:tabular-nums;line-height:1.1}
  .tile .l{font-size:12.5px;color:var(--muted);text-transform:uppercase;letter-spacing:.08em;margin-top:2px}
  h2{font-size:13px;text-transform:uppercase;letter-spacing:.12em;color:var(--muted);
     font-weight:700;margin:32px 0 10px;padding-bottom:6px;border-bottom:1px solid var(--line)}
  ol{list-style:none;margin:0;padding:0}
  li.row{display:flex;align-items:baseline;gap:12px;flex-wrap:wrap;
         padding:11px 14px;border:1px solid var(--line);border-radius:6px;
         background:var(--paper);margin-bottom:7px}
  .name{font-weight:600;flex:1 1 260px;min-width:0}
  .pill{display:inline-flex;align-items:center;padding:2px 10px;border-radius:3px;color:#fff;
        font-size:12px;font-weight:700;letter-spacing:.07em;text-transform:uppercase;white-space:nowrap}
  .move{display:inline-flex;align-items:center;gap:8px;white-space:nowrap}
  .move .dir{color:var(--accent);font-weight:700}
  .quad,.fields{color:var(--muted);font-size:14px}
  .fields code{background:#eef3fa;padding:1px 6px;border-radius:3px;font-size:13px}
  .problems li{padding:11px 14px;border:1px solid var(--err);border-left-width:3px;
               border-radius:0 6px 6px 0;background:var(--err-bg);margin-bottom:7px}
  .problems .where{font-weight:700;color:var(--err)}
  .stale li{padding:11px 14px;border:1px solid var(--line);border-left:3px solid var(--warn-line);
            border-radius:0 6px 6px 0;background:var(--warn-bg);margin-bottom:7px}
  .stale .meta{color:var(--muted);font-size:13.5px;margin-top:2px}
  .stale .exit{font-size:14.5px;margin-top:6px}
  .stale .exit b{font-weight:600}
  .empty{color:var(--muted);font-style:italic;padding:14px 0}
  footer{margin-top:44px;padding-top:16px;border-top:1px solid var(--line);
         color:var(--muted);font-size:13px}
  footer code{background:#eef3fa;padding:2px 6px;border-radius:3px}
  @media print{body{background:#fff}.wrap{max-width:none}}
</style>
</head>
<body>
<div class="wrap">

<header>
  <h1>{{.Title}}</h1>
  <div class="sub">
    Changelog: edition <b>{{.FromEdition}}</b>{{with .FromDate}} ({{.}}){{end}}
    &rarr; edition <b>{{.ToEdition}}</b>{{with .ToDate}} ({{.}}){{end}}
  </div>
  <div class="tiles">
    <div class="tile"><div class="n">{{.Added}}</div><div class="l">Added</div></div>
    <div class="tile"><div class="n">{{.Moved}}</div><div class="l">Ring moves</div></div>
    <div class="tile"><div class="n">{{.Retired}}</div><div class="l">Retired</div></div>
    <div class="tile"><div class="n">{{.Revised}}</div><div class="l">Revised</div></div>
    <div class="tile"><div class="n">{{len .Problems}}</div><div class="l">Problems</div></div>
  </div>
</header>

{{if not .Groups}}<p class="empty">Nothing changed between these two editions.</p>{{end}}

{{range .Groups}}
<h2>{{.Title}}</h2>
<ol>
  {{range .Changes}}
  <li class="row">
    <span class="name">{{.Name}}</span>
    {{if eq .Kind "ring-move"}}
      <span class="move">
        <span class="pill" style="background:{{.FromColor}}">{{.FromRing}}</span>
        <span class="dir">{{arrow .Direction}}</span>
        <span class="pill" style="background:{{.ToColor}}">{{.ToRing}}</span>
      </span>
      <span class="quad">{{.Direction}}</span>
    {{else if eq .Kind "retired"}}
      <span class="pill" style="background:{{.FromColor}}">{{.FromRing}}</span>
      <span class="quad">{{.Quadrant}}</span>
    {{else}}
      <span class="pill" style="background:{{.ToColor}}">{{.ToRing}}</span>
      {{if .Fields}}<span class="fields"><code>{{.Fields}}</code></span>
      {{else}}<span class="quad">{{.Quadrant}}</span>{{end}}
    {{end}}
  </li>
  {{end}}
</ol>
{{end}}

{{if .Problems}}
<h2>Problems — the radar contradicts itself</h2>
<ol class="problems">
  {{range .Problems}}<li><span class="where">{{.Where}}</span> — {{.Message}}</li>{{end}}
</ol>
{{end}}

{{if .Stale}}
<h2>Sitting still</h2>
<ol class="stale">
  {{range .Stale}}
  <li>
    <div><b>{{.Name}}</b></div>
    <div class="meta">{{.Ring}} &middot; unchanged for {{.EditionsIdle}} editions (last touched in edition {{.LastEdition}})</div>
    {{with .ExitCriteria}}<div class="exit"><b>Stated exit condition:</b> {{.}}</div>{{end}}
  </li>
  {{end}}
</ol>
{{end}}

<footer>
  Generated by <code>techradar diff</code>. Problems are contradictions between what changed and
  what the radar says about itself; a clean run means the movement fields can be trusted.
</footer>

</div>
</body>
</html>
`))
