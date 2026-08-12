package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bfrackowiak/techradar/internal/radar"
)

func testRadar() *radar.Radar {
	return &radar.Radar{
		Title:     "Test Radar",
		Edition:   4,
		Date:      "2026-01-01",
		Author:    "Architecture Guild",
		Quadrants: []string{"Techniques", "Tools"},
		Rings:     []string{"Adopt", "Trial", "Assess", "Hold"},
		RingMeaning: []radar.RingDoc{
			{Ring: "Adopt", Tagline: "Use it.", Action: "Apply it on new work."},
		},
		Blips: []radar.Blip{
			{
				Name: "Trunk-Based Development", Ring: "Adopt", Quadrant: "Techniques",
				Confidence: "strong", Movement: radar.MovementNoChange,
				What:         "Everyone commits to one shared branch daily.",
				Reasoning:    "Every team that moved off release branches said the same thing.",
				Risks:        "Depends on a trustworthy pipeline.",
				EditionAdded: 1, EditionUpdated: 3,
				Evidence: []radar.Evidence{
					{Kind: "stated", Source: "interviews.md", Who: "Staff Engineer", Quote: "We stopped scheduling merge days."},
					{Kind: "observed", Path: "platform/ci.yml", Note: "Rejects branches older than 72 hours."},
				},
			},
			{Name: "Contract Testing", Ring: "Trial", Quadrant: "Techniques", What: "Consumers publish expectations."},
			{Name: "Contract Testing at Boundaries", Ring: "Hold", Quadrant: "Tools", What: "The older variant."},
			{Name: "Managed Database", Ring: "Adopt", Quadrant: "Tools", What: "Provider-run storage."},
		},
	}
}

func newTestServer() *Server {
	return NewServer(func() (*radar.Radar, error) { return testRadar(), nil }, "test")
}

// session drives a server over an in-memory stream and returns one decoded
// response per request, which is how every protocol test below reads.
func session(t *testing.T, s *Server, requests ...string) []map[string]any {
	t.Helper()

	in := strings.NewReader(strings.Join(requests, "\n") + "\n")
	var out strings.Builder
	if err := s.Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	var replies []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("reply is not JSON: %v\n%s", err, line)
		}
		replies = append(replies, m)
	}
	return replies
}

// callTool runs one tool and returns its text content, asserting success.
func callTool(t *testing.T, name string, args map[string]any) string {
	t.Helper()

	params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatal(err)
	}
	req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + string(params) + `}`

	replies := session(t, newTestServer(), req)
	if len(replies) != 1 {
		t.Fatalf("expected exactly one reply, got %d", len(replies))
	}
	text, isErr := toolResult(t, replies[0])
	if isErr {
		t.Fatalf("tool %s reported an error: %s", name, text)
	}
	return text
}

func toolResult(t *testing.T, reply map[string]any) (text string, isError bool) {
	t.Helper()

	result, ok := reply["result"].(map[string]any)
	if !ok {
		t.Fatalf("reply has no result object: %v", reply)
	}
	if e, ok := result["isError"].(bool); ok {
		isError = e
	}
	content, ok := result["content"].([]any)
	if !ok || len(content) == 0 {
		t.Fatalf("result has no content: %v", result)
	}
	first, ok := content[0].(map[string]any)
	if !ok {
		t.Fatalf("content entry is not an object: %v", content[0])
	}
	if got := first["type"]; got != "text" {
		t.Errorf("content type = %v, want text", got)
	}
	s, _ := first["text"].(string)
	return s, isError
}

// ---------------------------------------------------------------- protocol

func TestInitializeHandshake(t *testing.T) {
	replies := session(t, newTestServer(),
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientInfo":{"name":"c","version":"1"}}}`)

	if len(replies) != 1 {
		t.Fatalf("expected one reply, got %d", len(replies))
	}
	result, ok := replies[0]["result"].(map[string]any)
	if !ok {
		t.Fatalf("initialize returned no result: %v", replies[0])
	}
	if got := result["protocolVersion"]; got != "2024-11-05" {
		t.Errorf("protocolVersion = %v, want the version the client asked for", got)
	}
	caps, ok := result["capabilities"].(map[string]any)
	if !ok || caps["tools"] == nil {
		t.Errorf("server must advertise the tools capability, got %v", result["capabilities"])
	}
	info, ok := result["serverInfo"].(map[string]any)
	if !ok || info["name"] != "techradar" {
		t.Errorf("serverInfo = %v", result["serverInfo"])
	}
	if _, ok := result["instructions"].(string); !ok {
		t.Error("instructions should tell the agent when to consult the radar")
	}
}

func TestInitializeFallsBackForAnUnknownProtocolVersion(t *testing.T) {
	replies := session(t, newTestServer(),
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)

	result := replies[0]["result"].(map[string]any)
	if got := result["protocolVersion"]; got != ProtocolVersion {
		t.Errorf("protocolVersion = %v, want the server's own %q", got, ProtocolVersion)
	}
}

// A notification carries no id, and replying to one corrupts the stream.
func TestNotificationsAreNotAnswered(t *testing.T) {
	replies := session(t, newTestServer(),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":7,"method":"ping"}`)

	if len(replies) != 1 {
		t.Fatalf("expected only the ping to be answered, got %d replies: %v", len(replies), replies)
	}
	if got := replies[0]["id"]; got != float64(7) {
		t.Errorf("reply id = %v, want 7", got)
	}
}

func TestToolsListDescribesEveryTool(t *testing.T) {
	replies := session(t, newTestServer(), `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)

	result := replies[0]["result"].(map[string]any)
	listed, ok := result["tools"].([]any)
	if !ok {
		t.Fatalf("tools/list returned no array: %v", result)
	}
	if len(listed) != len(tools) {
		t.Fatalf("listed %d tools, registry has %d", len(listed), len(tools))
	}

	for _, entry := range listed {
		tool := entry.(map[string]any)
		name, _ := tool["name"].(string)
		if name == "" {
			t.Errorf("tool without a name: %v", tool)
		}
		if desc, _ := tool["description"].(string); desc == "" {
			t.Errorf("tool %q has no description; an agent chooses by description", name)
		}
		schema, ok := tool["inputSchema"].(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Errorf("tool %q has no object input schema: %v", name, tool["inputSchema"])
		}
	}
}

func TestUnknownMethodReturnsAnError(t *testing.T) {
	replies := session(t, newTestServer(), `{"jsonrpc":"2.0","id":1,"method":"does/not/exist"}`)

	errObj, ok := replies[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected an error object, got %v", replies[0])
	}
	if got := errObj["code"]; got != float64(codeMethodNotFound) {
		t.Errorf("error code = %v, want %d", got, codeMethodNotFound)
	}
}

func TestMalformedJSONGetsAParseError(t *testing.T) {
	replies := session(t, newTestServer(), `{"jsonrpc":"2.0",`)

	errObj, ok := replies[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected an error object, got %v", replies[0])
	}
	if got := errObj["code"]; got != float64(codeParseError) {
		t.Errorf("error code = %v, want %d", got, codeParseError)
	}
	// The reply must still be addressable, so a null id is required.
	if replies[0]["id"] != nil {
		t.Errorf("a parse error must answer with a null id, got %v", replies[0]["id"])
	}
}

func TestBlankLinesAreIgnored(t *testing.T) {
	replies := session(t, newTestServer(), ``, `   `, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if len(replies) != 1 {
		t.Errorf("blank lines should be skipped, got %d replies", len(replies))
	}
}

func TestServeStopsOnACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
	var out strings.Builder
	if err := newTestServer().Serve(ctx, in, &out); !errors.Is(err, context.Canceled) {
		t.Errorf("Serve returned %v, want context.Canceled", err)
	}
}

// A radar that will not load is the operator's problem. The agent should be
// told so it can explain itself, not disconnected mid-task.
func TestUnreadableRadarIsAToolErrorNotAProtocolError(t *testing.T) {
	s := NewServer(func() (*radar.Radar, error) { return nil, errors.New("disk on fire") }, "test")
	replies := session(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"radar_summary","arguments":{}}}`)

	if replies[0]["error"] != nil {
		t.Fatalf("expected a tool error, not a protocol error: %v", replies[0])
	}
	text, isErr := toolResult(t, replies[0])
	if !isErr {
		t.Error("the tool result should be flagged isError")
	}
	if !strings.Contains(text, "disk on fire") {
		t.Errorf("the cause should reach the agent, got %q", text)
	}
}

func TestUnknownToolIsAProtocolError(t *testing.T) {
	replies := session(t, newTestServer(),
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"radar_nope","arguments":{}}}`)

	errObj, ok := replies[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected an error object, got %v", replies[0])
	}
	if got := errObj["code"]; got != float64(codeMethodNotFound) {
		t.Errorf("error code = %v, want %d", got, codeMethodNotFound)
	}
}

// ---------------------------------------------------------------- tools

func TestRadarPosition(t *testing.T) {
	text := callTool(t, "radar_position", map[string]any{"name": "Trunk-Based Development"})

	for _, want := range []string{
		"Trunk-Based Development",
		"RING: Adopt (ring 1 of 4, counting from the centre)",
		"QUADRANT: Techniques",
		"CONFIDENCE: strong",
		"WHAT THIS RING MEANS: Apply it on new work.",
		"WHAT IT IS:",
		"WHY THIS RING:",
		"WATCH OUT:",
		"edition 4",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("position output is missing %q\n---\n%s", want, text)
		}
	}
}

func TestRadarPositionResolvesLoosely(t *testing.T) {
	for _, query := range []string{"trunk-based development", "Trunk"} {
		t.Run(query, func(t *testing.T) {
			if text := callTool(t, "radar_position", map[string]any{"name": query}); !strings.Contains(text, "RING: Adopt") {
				t.Errorf("expected a match for %q, got %q", query, text)
			}
		})
	}
}

// An ambiguous name must produce a question, not a confident wrong answer.
func TestAmbiguousNameAsksRatherThanGuesses(t *testing.T) {
	params, _ := json.Marshal(map[string]any{"name": "radar_position", "arguments": map[string]any{"name": "contract"}})
	replies := session(t, newTestServer(), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+string(params)+`}`)

	text, isErr := toolResult(t, replies[0])
	if !isErr {
		t.Error("an ambiguous lookup should be flagged as an error")
	}
	if !strings.Contains(text, "matches 2 blips") {
		t.Errorf("the agent should be told how many matched, got %q", text)
	}
	for _, name := range []string{"Contract Testing", "Contract Testing at Boundaries"} {
		if !strings.Contains(text, name) {
			t.Errorf("candidate %q should be listed, got %q", name, text)
		}
	}
}

func TestMissingRequiredArgumentIsAToolError(t *testing.T) {
	replies := session(t, newTestServer(),
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"radar_position","arguments":{}}}`)

	text, isErr := toolResult(t, replies[0])
	if !isErr || !strings.Contains(text, `"name" is required`) {
		t.Errorf("expected a required-argument error, got %q", text)
	}
}

func TestRadarBlipIncludesEvidence(t *testing.T) {
	text := callTool(t, "radar_blip", map[string]any{"name": "Trunk-Based Development"})

	for _, want := range []string{
		"EVIDENCE (2)",
		"[STATED] interviews.md — Staff Engineer",
		"We stopped scheduling merge days.",
		"[OBSERVED] platform/ci.yml",
		"Rejects branches older than 72 hours.",
		"Added in edition 1, last updated in edition 3.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("briefing is missing %q\n---\n%s", want, text)
		}
	}
}

func TestRadarSearch(t *testing.T) {
	t.Run("by text", func(t *testing.T) {
		text := callTool(t, "radar_search", map[string]any{"query": "contract"})
		if !strings.Contains(text, "2 of 4 blips match") {
			t.Errorf("unexpected match count: %s", text)
		}
	})
	t.Run("groups by ring in declared order", func(t *testing.T) {
		text := callTool(t, "radar_search", map[string]any{})
		adopt, hold := strings.Index(text, "ADOPT"), strings.Index(text, "HOLD")
		if adopt < 0 || hold < 0 || adopt > hold {
			t.Errorf("rings should be listed innermost first:\n%s", text)
		}
	})
	t.Run("filter by ring", func(t *testing.T) {
		text := callTool(t, "radar_search", map[string]any{"ring": "Adopt"})
		if !strings.Contains(text, "2 of 4") || strings.Contains(text, "Contract Testing at Boundaries") {
			t.Errorf("ring filter did not apply:\n%s", text)
		}
	})
	t.Run("filter by quadrant", func(t *testing.T) {
		text := callTool(t, "radar_search", map[string]any{"quadrant": "Tools"})
		if !strings.Contains(text, "2 of 4") {
			t.Errorf("quadrant filter did not apply:\n%s", text)
		}
	})
	t.Run("no match explains the radar", func(t *testing.T) {
		text := callTool(t, "radar_search", map[string]any{"query": "quantum blockchain"})
		if !strings.Contains(text, "No blips match") || !strings.Contains(text, "4 blips") {
			t.Errorf("an empty result should still orient the agent, got %q", text)
		}
	})
}

func TestSearchRejectsAnUnknownFilter(t *testing.T) {
	for _, tc := range []struct{ key, value, want string }{
		{"ring", "Ghost", `unknown ring "Ghost"`},
		{"quadrant", "Nowhere", `unknown quadrant "Nowhere"`},
	} {
		t.Run(tc.key, func(t *testing.T) {
			params, _ := json.Marshal(map[string]any{"name": "radar_search", "arguments": map[string]any{tc.key: tc.value}})
			replies := session(t, newTestServer(), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+string(params)+`}`)

			text, isErr := toolResult(t, replies[0])
			if !isErr || !strings.Contains(text, tc.want) {
				t.Errorf("expected %q, got %q", tc.want, text)
			}
		})
	}
}

func TestRadarSummary(t *testing.T) {
	text := callTool(t, "radar_summary", nil)

	for _, want := range []string{"Test Radar", "Edition 4", "Architecture Guild", "4 blips", "Adopt", "Apply it on new work."} {
		if !strings.Contains(text, want) {
			t.Errorf("summary is missing %q\n---\n%s", want, text)
		}
	}
}

func TestToolDocsMatchTheRegistry(t *testing.T) {
	docs, names := ToolDocs(), ToolNames()
	if len(docs) != len(tools) || len(names) != len(tools) {
		t.Fatalf("ToolDocs/%d and ToolNames/%d must match the registry/%d", len(docs), len(names), len(tools))
	}
	for i, d := range docs {
		if d.Name != tools[i].name || d.Description != tools[i].description {
			t.Errorf("ToolDocs[%d] = %+v, registry has %q", i, d, tools[i].name)
		}
	}
}

// The load function runs per call, which is what lets an agent see an edit
// without the server being restarted.
func TestRadarIsReloadedPerCall(t *testing.T) {
	calls := 0
	s := NewServer(func() (*radar.Radar, error) {
		calls++
		return testRadar(), nil
	}, "test")

	session(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"radar_summary","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"radar_summary","arguments":{}}}`)

	if calls != 2 {
		t.Errorf("the radar was loaded %d times for 2 calls; it must be reloaded per call", calls)
	}
}
