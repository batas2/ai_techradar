# Contributing

Two quite different kinds of contribution land here, and they have different bars.

## Changing your own radar

If you are using this tool to run a radar, the interesting workflow is the one inside *your* repository, not this one. What works:

1. **Branch.** One change per branch — `radar/promote-contract-testing`.
2. **Edit `data/radar.json`.** That single file is the radar.
3. **Validate.**
   ```bash
   techradar validate -strict
   ```
4. **Check what you actually changed.**
   ```bash
   techradar diff -git HEAD -fail-on-problems
   ```
   This is the one a reviewer cannot do by eye: it compares your file against the last committed edition and fails when the two disagree with what the radar says about itself.
5. **Check it renders.** `techradar serve`, then click the blip you changed and read the briefing as a stranger would.
6. **Open a pull request** describing what moved, from which ring to which, and what new evidence justifies it. `techradar diff -format markdown` writes that summary for you.

Reviewers should check, in order: the file validates; the diff is clean; the evidence supports the ring under the promotion rule; the `movement` note names an actual trigger; and the reasoning is a sentence only this blip could have.

The rules behind those checks are in [docs/METHOD.md](docs/METHOD.md).

## Changing this tool

Issues and pull requests are welcome. A few things to know before you start.

### Run the checks

```bash
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

CI runs exactly these, plus `techradar validate -strict` against the bundled sample.

### Design constraints

These are deliberate. A pull request that breaks one needs to argue the case first — please open an issue rather than a surprise PR.

**No dependencies.** Standard library only, in both the Go and the browser. `go.sum` should stay absent. The whole value proposition is that a downloaded binary works and there is nothing to audit. That includes the MCP server: JSON-RPC over stdio is a hundred lines, and taking a framework for it would cost more than it saves.

**`main` stays thin.** It parses flags and dispatches. Logic lives in `internal/radar` (the document and its rules), `internal/diff` (comparison and rendering), `internal/mcp` (the protocol) and `internal/web` (HTTP). If a command function grows a decision worth testing, that decision belongs in a package.

**No build step for the viewer.** `web/index.html` is hand-written and self-contained: no bundler, no framework, no CDN, no external fonts. It must open and work as a plain file served over HTTP.

**Nothing about a radar is hard-coded.** Ring names, quadrant names, their counts, and their colours all come from the data. If you find yourself writing `if ring === "Adopt"` in the viewer, that is the bug. The one exception is the strict promotion rule, which by definition is about the innermost ring.

**`data/radar.json` stays fictional.** The bundled sample is invented. Do not add real organisations, real people, or content from a real internal radar — including your own employer's.

**The data path is a contract.** The viewer fetches `data/radar.json` relative to the page. That is what lets the same file work under `techradar serve` and on a static host with no build step. There is a test pinning it.

### Tests

New behaviour needs a test. The existing ones are worth skimming first — they lean on table-driven cases in `radar_test.go` and `httptest` in `main_test.go`, and they test the rules rather than the implementation.

### Commit messages

Imperative subject under about 70 characters, and a body explaining *why* when the reason is not obvious from the diff. `Fix ring label placement for odd sector counts` rather than `fix bug`.
