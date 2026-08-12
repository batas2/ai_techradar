// Command techradar serves, validates and compares a Tech Radar defined by a
// single JSON file, and exposes it to AI agents over MCP.
//
// The radar is data, not code: data/radar.json is the whole radar, and this
// binary renders it, tells you when it is wrong, tells you what changed since
// the last edition, and answers questions about it mid-task.
//
//	techradar serve                  # open http://localhost:8080
//	techradar validate --strict      # enforce the evidence rules
//	techradar diff old.json new.json # what changed, and does the radar admit it
//	techradar mcp                    # answer agent queries over stdio
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/bfrackowiak/techradar/internal/diff"
	"github.com/bfrackowiak/techradar/internal/mcp"
	"github.com/bfrackowiak/techradar/internal/radar"
	"github.com/bfrackowiak/techradar/internal/web"
)

// The viewer and a sample radar are compiled in, so a single downloaded file
// is a working radar with nothing else to install.
//
//go:embed web/index.html data/radar.json
var embedded embed.FS

// version is overridden at release time via -ldflags.
var version = "dev"

const usage = `techradar — serve, validate and compare a Tech Radar

Usage:
  techradar serve     [-port N] [-dir PATH] [-host H]
  techradar validate  [-strict] [-quiet] [PATH]
  techradar diff      [-format F] [-o FILE] [-stale N] [-fail-on-problems] OLD NEW
  techradar diff      [-format F] -git REV [PATH]
  techradar mcp       [-dir PATH]
  techradar init      [-force] [DIR]
  techradar version

Commands:
  serve      Serve the viewer over HTTP. Reads ./web and ./data when they exist,
             otherwise falls back to the copies built into the binary.
  validate   Check one radar file. Non-zero exit if it has problems.
             -strict also enforces the evidence rules (see docs/METHOD.md).
  diff       Compare two editions and check what changed against what the radar
             claims about itself. -git compares the working file against a
             revision. Formats: text, markdown, html, json.
  mcp        Serve the radar to an AI agent over MCP on stdin/stdout.
  init       Write a starter radar and viewer into DIR.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "serve":
		err = cmdServe(os.Args[2:])
	case "validate":
		err = cmdValidate(os.Args[2:])
	case "diff":
		err = cmdDiff(os.Args[2:], os.Stdout)
	case "mcp":
		err = cmdMCP(os.Args[2:])
	case "init":
		err = cmdInit(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Println("techradar", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "techradar:", err)
		os.Exit(1)
	}
}

// ---------------------------------------------------------------- serve

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 8080, "port to listen on")
	dir := fs.String("dir", ".", "directory holding web/ and data/")
	host := fs.String("host", "localhost", "interface to bind")
	if err := fs.Parse(args); err != nil {
		return err
	}

	src, origin, err := web.Source(*dir, embedded)
	if err != nil {
		return err
	}

	// Report the data's health in the terminal rather than leaving the author
	// to discover a red banner in the browser.
	status := "ok"
	if rad, err := web.Load(src); err != nil {
		status = err.Error()
	} else if probs := rad.Validate(false); len(probs) > 0 {
		status = fmt.Sprintf("%d problem(s) — run: techradar validate", len(probs))
	} else {
		status = fmt.Sprintf("%d blips, edition %d, %s", len(rad.Blips), rad.Edition, rad.Date)
	}

	addr := net.JoinHostPort(*host, fmt.Sprint(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w", addr, err)
	}

	srv := &http.Server{
		Handler:           web.Handler(src, agentInfo(*dir)),
		ReadHeaderTimeout: 5 * time.Second,
	}

	fmt.Printf("\n  Tech Radar\n")
	fmt.Printf("  viewer   http://%s/\n", addr)
	fmt.Printf("  data     http://%s/%s\n", addr, web.DataPath)
	fmt.Printf("  serving  %s\n", origin)
	fmt.Printf("  radar    %s\n", status)
	fmt.Printf("\n  Edit %s and reload the page. Ctrl-C to stop.\n\n", web.DataPath)

	return srv.Serve(ln)
}

// agentInfo describes how to attach an agent to this radar. It is nil when the
// binary's own path cannot be resolved, which hides the panel rather than
// showing a command that will not run.
func agentInfo(dir string) *web.AgentInfo {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	return &web.AgentInfo{
		Command: exe,
		Args:    []string{"mcp", "-dir", abs},
		Tools:   mcp.ToolDocs(),
	}
}

// ---------------------------------------------------------------- validate

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	strict := fs.Bool("strict", false, "also enforce the evidence rules")
	quiet := fs.Bool("quiet", false, "print nothing on success")
	if err := fs.Parse(args); err != nil {
		return err
	}

	path := defaultPath(fs.Arg(0))
	rad, err := radar.Load(path)
	if err != nil {
		return err
	}

	if probs := rad.Validate(*strict); len(probs) > 0 {
		for _, p := range probs {
			fmt.Fprintf(os.Stderr, "  %s\n", p)
		}
		return fmt.Errorf("%s: %d problem(s)", path, len(probs))
	}

	if !*quiet {
		byRing, byQuad := rad.Summary()
		fmt.Printf("%s — edition %d, %s, %d blips\n", rad.Title, rad.Edition, rad.Date, len(rad.Blips))
		fmt.Printf("  rings      %s\n", counts(byRing))
		fmt.Printf("  quadrants  %s\n", counts(byQuad))
		if *strict {
			fmt.Println("  strict evidence rules satisfied")
		}
	}
	return nil
}

func counts(cs []radar.Count) string {
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = fmt.Sprintf("%s %d", c.Name, c.N)
	}
	return strings.Join(parts, " · ")
}

// ---------------------------------------------------------------- diff

func cmdDiff(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	format := fs.String("format", "text", "output format: text, markdown, html, json")
	out := fs.String("o", "", "write to a file instead of standard output")
	gitRev := fs.String("git", "", "compare the working file against this git revision")
	stale := fs.Int("stale", diff.DefaultStaleAfter, "flag blips unchanged for this many editions; -1 disables")
	failOn := fs.Bool("fail-on-problems", false, "exit non-zero when the radar contradicts itself")
	if err := fs.Parse(args); err != nil {
		return err
	}

	from, to, err := loadPair(fs.Args(), *gitRev)
	if err != nil {
		return err
	}

	result := diff.Compare(from, to, diff.Options{StaleAfter: *stale})

	w := stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	if err := diff.Render(w, result, diff.Format(*format)); err != nil {
		return err
	}
	if *out != "" {
		fmt.Fprintf(stdout, "wrote %s\n", *out)
	}

	if *failOn && len(result.Problems) > 0 {
		return fmt.Errorf("%d problem(s): the radar contradicts what it says about itself", len(result.Problems))
	}
	return nil
}

// loadPair resolves the two editions to compare, from either two paths or a
// git revision plus the working file.
func loadPair(args []string, gitRev string) (from, to *radar.Radar, err error) {
	if gitRev != "" {
		path := defaultPath(firstOr(args, ""))
		from, err = loadGit(gitRev, path)
		if err != nil {
			return nil, nil, err
		}
		to, err = radar.Load(path)
		return from, to, err
	}

	if len(args) != 2 {
		return nil, nil, fmt.Errorf("diff needs two files, or -git REV; got %d argument(s)", len(args))
	}
	if from, err = radar.Load(args[0]); err != nil {
		return nil, nil, err
	}
	to, err = radar.Load(args[1])
	return from, to, err
}

// loadGit reads a radar out of a git revision, which is what makes "what
// changed since the last edition" a single command in a repository.
func loadGit(rev, path string) (*radar.Radar, error) {
	rel := filepath.ToSlash(path)
	cmd := exec.Command("git", "show", rev+":"+rel)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w", rev, rel, err)
	}
	rad, err := radar.Parse(strings.NewReader(string(out)))
	if err != nil {
		return nil, fmt.Errorf("%s at %s does not parse: %w", rel, rev, err)
	}
	return rad, nil
}

// ---------------------------------------------------------------- mcp

func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	dir := fs.String("dir", ".", "directory holding data/radar.json")
	if err := fs.Parse(args); err != nil {
		return err
	}

	path := filepath.Join(*dir, filepath.FromSlash(web.DataPath))

	// Reload per request so an agent sees edits without a restart, and fall
	// back to the built-in sample so the server is useful before a radar
	// exists.
	load := func() (*radar.Radar, error) {
		if rad, err := radar.Load(path); err == nil {
			return rad, nil
		}
		f, err := embedded.Open(web.DataPath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return radar.Parse(f)
	}
	if _, err := load(); err != nil {
		return fmt.Errorf("no radar to serve: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	return mcp.NewServer(load, version).Serve(ctx, os.Stdin, os.Stdout)
}

// ---------------------------------------------------------------- init

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	force := fs.Bool("force", false, "overwrite existing files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	dir := firstOr(fs.Args(), ".")
	for _, name := range []string{"web/index.html", web.DataPath} {
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if _, err := os.Stat(dst); err == nil && !*force {
			return fmt.Errorf("%s already exists (use -force to overwrite)", dst)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		content, err := embedded.ReadFile(name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, content, 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", dst)
	}
	fmt.Printf("\nNext: edit %s, then run `techradar serve`.\n", web.DataPath)
	return nil
}

// ---------------------------------------------------------------- shared

func defaultPath(arg string) string {
	if arg != "" {
		return arg
	}
	return web.DataPath
}

func firstOr(args []string, fallback string) string {
	if len(args) > 0 {
		return args[0]
	}
	return fallback
}
