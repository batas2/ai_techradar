// Command techradar serves and validates a Tech Radar defined by a single
// JSON file.
//
// The radar is data, not code: data/radar.json is the whole radar, web/index.html
// renders whatever it finds there, and this binary is the glue that serves the
// two together and tells you when the data is wrong.
//
//	techradar serve                 # open http://localhost:8080
//	techradar validate --strict     # enforce the evidence rules
//	techradar init my-radar         # scaffold a new radar
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The viewer and the sample radar are compiled into the binary, so a single
// downloaded file is a working radar with nothing else to install.
//
//go:embed web/index.html data/radar.json
var embedded embed.FS

const usage = `techradar — serve and validate a Tech Radar

Usage:
  techradar serve     [-port N] [-dir PATH] [-open=false]
  techradar validate  [-strict] [PATH]
  techradar init      [DIR]
  techradar version

Commands:
  serve      Serve the viewer over HTTP. Reads ./web and ./data when they
             exist, otherwise falls back to the copies built into the binary.
  validate   Check a radar file. Exits non-zero if it has problems.
             -strict also enforces the evidence rules (see docs/METHOD.md).
  init       Write a starter radar.json and viewer into DIR (default ".").
  version    Print the build version.
`

var version = "dev" // overridden at release time via -ldflags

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

	src, origin, err := resolveSource(*dir)
	if err != nil {
		return err
	}

	// Validate up front: a radar that fails to parse should say so in the
	// terminal, not as a red banner the author only notices in the browser.
	radarStatus := "ok"
	if f, err := src.Open("data/radar.json"); err == nil {
		defer f.Close()
		if rad, err := Parse(f); err != nil {
			radarStatus = "INVALID JSON — " + err.Error()
		} else if probs := rad.Validate(false); len(probs) > 0 {
			radarStatus = fmt.Sprintf("%d validation problem(s) — run: techradar validate", len(probs))
		} else {
			radarStatus = fmt.Sprintf("%d blips, edition %d, %s", len(rad.Blips), rad.Edition, rad.Date)
		}
	} else {
		radarStatus = "data/radar.json not found"
	}

	addr := net.JoinHostPort(*host, fmt.Sprint(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w", addr, err)
	}

	srv := &http.Server{
		Handler:           handler(src),
		ReadHeaderTimeout: 5 * time.Second,
	}

	fmt.Printf("\n  Tech Radar\n")
	fmt.Printf("  viewer   http://%s/\n", addr)
	fmt.Printf("  data     http://%s/data/radar.json\n", addr)
	fmt.Printf("  serving  %s\n", origin)
	fmt.Printf("  radar    %s\n", radarStatus)
	fmt.Printf("\n  Edit data/radar.json and reload the page. Ctrl-C to stop.\n\n")

	return srv.Serve(ln)
}

// resolveSource prefers files on disk so the edit-reload loop works, and falls
// back to the embedded copies so the binary is useful on its own.
func resolveSource(dir string) (fs.FS, string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	onDisk := os.DirFS(abs)
	if _, err := fs.Stat(onDisk, "web/index.html"); err == nil {
		return onDisk, abs, nil
	}
	if dir != "." {
		return nil, "", fmt.Errorf("no web/index.html under %s", abs)
	}
	return embedded, "built-in copy (no web/index.html in the current directory)", nil
}

func handler(src fs.FS) http.Handler {
	files := http.FileServer(http.FS(src))
	mux := http.NewServeMux()

	// "/" serves the viewer directly. Keeping the viewer at the root means the
	// fetch path "data/radar.json" is identical here and on a static host, so
	// the same file works under both without a build step.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			serveFile(w, r, src, "web/index.html", "text/html; charset=utf-8")
			return
		}
		noStore(w)
		files.ServeHTTP(w, r)
	})

	// Author-facing conveniences: check the data without leaving the browser.
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		f, err := src.Open("data/radar.json")
		if err != nil {
			http.Error(w, "radar.json unreadable", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		rad, err := Parse(f)
		if err != nil {
			http.Error(w, "radar.json does not parse: "+err.Error(), http.StatusInternalServerError)
			return
		}
		probs := rad.Validate(false)
		if len(probs) > 0 {
			w.WriteHeader(http.StatusInternalServerError)
			for _, p := range probs {
				fmt.Fprintln(w, p)
			}
			return
		}
		fmt.Fprintf(w, "ok: %d blips, edition %d\n", len(rad.Blips), rad.Edition)
	})

	return mux
}

func serveFile(w http.ResponseWriter, r *http.Request, src fs.FS, name, contentType string) {
	f, err := src.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", contentType)
	noStore(w)
	if _, err := io.Copy(w, f); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		return
	}
}

// The radar is edited while the server runs, so nothing may be cached.
func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, must-revalidate")
}

// ---------------------------------------------------------------- validate

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	strict := fs.Bool("strict", false, "also enforce the evidence rules")
	quiet := fs.Bool("quiet", false, "print nothing on success")
	if err := fs.Parse(args); err != nil {
		return err
	}

	path := "data/radar.json"
	if fs.NArg() > 0 {
		path = fs.Arg(0)
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	rad, err := Parse(f)
	if err != nil {
		return fmt.Errorf("%s does not parse: %w", path, err)
	}

	probs := rad.Validate(*strict)
	if len(probs) > 0 {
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

func counts(cs []Count) string {
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = fmt.Sprintf("%s %d", c.Name, c.N)
	}
	return strings.Join(parts, " · ")
}

// ---------------------------------------------------------------- init

func cmdInit(args []string) error {
	fset := flag.NewFlagSet("init", flag.ExitOnError)
	force := fset.Bool("force", false, "overwrite existing files")
	if err := fset.Parse(args); err != nil {
		return err
	}

	dir := "."
	if fset.NArg() > 0 {
		dir = fset.Arg(0)
	}

	for _, name := range []string{"web/index.html", "data/radar.json"} {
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
	fmt.Println("\nNext: edit data/radar.json, then run `techradar serve`.")
	return nil
}
