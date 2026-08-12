// Command techradar serves and validates a Tech Radar defined by a single
// JSON file.
//
// The radar is data, not code: data/radar.json is the whole radar, this binary
// renders it and tells you when it is wrong.
//
//	techradar serve              # open http://localhost:8080
//	techradar validate -strict   # enforce the evidence rules
package main

import (
	"embed"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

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

const usage = `techradar — serve and validate a Tech Radar

Usage:
  techradar serve     [-port N] [-dir PATH] [-host H]
  techradar validate  [-strict] [-quiet] [PATH]
  techradar init      [-force] [DIR]
  techradar version

Commands:
  serve      Serve the viewer over HTTP. Reads ./web and ./data when they exist,
             otherwise falls back to the copies built into the binary.
  validate   Check one radar file. Non-zero exit if it has problems.
             -strict also enforces the evidence rules (see docs/METHOD.md).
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
		Handler:           web.Handler(src),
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
