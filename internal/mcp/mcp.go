// Package mcp serves a radar to AI agents over the Model Context Protocol.
//
// A ring is an instruction: "Adopt" means stop evaluating alternatives and use
// this. That instruction only does any work if it reaches the moment a choice
// is made. Today it reaches a document somebody reads once a quarter. This
// package puts it where an agent can ask for it mid-task.
//
// The transport is MCP's stdio binding: JSON-RPC 2.0 messages, one per line,
// on stdin and stdout. Nothing here writes to stdout except protocol replies,
// because anything else corrupts the stream.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/bfrackowiak/techradar/internal/radar"
)

// ProtocolVersion is the MCP revision this server implements. A client asking
// for a version we know gets that version echoed back; anything else gets ours
// and may decide for itself whether to continue.
const ProtocolVersion = "2024-11-05"

var supportedVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

// JSON-RPC error codes, from the specification.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// maxMessageBytes bounds a single JSON-RPC line. Large enough for any radar
// query, small enough that a malformed stream cannot exhaust memory.
const maxMessageBytes = 4 << 20

// LoadFunc returns the current radar. It is called per request rather than
// once at startup, so an agent sees edits to data/radar.json without the
// server being restarted — the same contract the HTTP viewer offers.
type LoadFunc func() (*radar.Radar, error)

// Server answers MCP requests about one radar.
type Server struct {
	load    LoadFunc
	version string

	mu          sync.Mutex
	initialized bool
}

// NewServer builds a server. Version is reported to the client during the
// handshake and is only ever informational.
func NewServer(load LoadFunc, version string) *Server {
	return &Server{load: load, version: version}
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// isNotification reports whether the peer expects no reply. JSON-RPC says a
// message without an id is a notification, and replying to one is an error.
func (r request) isNotification() bool { return len(r.ID) == 0 }

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

func errf(code int, format string, args ...any) *rpcError {
	return &rpcError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Serve reads requests until the input ends or the context is cancelled.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), maxMessageBytes)

	enc := json.NewEncoder(out)

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := scanner.Bytes()
		if len(trimSpace(line)) == 0 {
			continue
		}

		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			// A parse failure has no id to answer against, so reply with the
			// null id the specification reserves for exactly this case.
			if err := enc.Encode(response{
				JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: errf(codeParseError, "invalid JSON: %v", err),
			}); err != nil {
				return err
			}
			continue
		}

		result, rpcErr := s.dispatch(ctx, req)
		if req.isNotification() {
			continue // notifications are answered with silence
		}
		if err := enc.Encode(response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading requests: %w", err)
	}
	return nil
}

func (s *Server) dispatch(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.handleInitialize(req.Params)
	case "notifications/initialized":
		s.mu.Lock()
		s.initialized = true
		s.mu.Unlock()
		return nil, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolSchemas()}, nil
	case "tools/call":
		return s.handleToolCall(ctx, req.Params)
	default:
		return nil, errf(codeMethodNotFound, "unknown method %q", req.Method)
	}
}

func (s *Server) handleInitialize(params json.RawMessage) (any, *rpcError) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(params) > 0 {
		// A malformed initialize is not fatal: fall through with our own
		// version rather than refusing to start.
		_ = json.Unmarshal(params, &p)
	}

	version := ProtocolVersion
	if supportedVersions[p.ProtocolVersion] {
		version = p.ProtocolVersion
	}

	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": "techradar", "version": s.version},
		"instructions": "Query the team's Tech Radar before choosing a technique, tool or platform. " +
			"radar_position answers what the ring is and what to do about it; radar_blip returns the " +
			"full briefing with evidence. A ring is a decision the organisation already made.",
	}, nil
}

func (s *Server) handleToolCall(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, errf(codeInvalidParams, "invalid tool call: %v", err)
	}

	t, ok := lookupTool(p.Name)
	if !ok {
		return nil, errf(codeMethodNotFound, "unknown tool %q", p.Name)
	}

	rad, err := s.load()
	if err != nil {
		// The radar being unreadable is the operator's problem, not a
		// protocol violation, so report it as a failed tool rather than a
		// broken server: the agent can carry on and say why it could not
		// answer.
		return toolError("cannot read the radar: %v", err), nil
	}

	text, err := t.run(ctx, rad, p.Arguments)
	if err != nil {
		return toolError("%v", err), nil
	}
	return toolText(text), nil
}

func toolText(text string) map[string]any {
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": text}},
	}
}

func toolError(format string, args ...any) map[string]any {
	res := toolText(fmt.Sprintf(format, args...))
	res["isError"] = true
	return res
}

func trimSpace(b []byte) []byte {
	start, end := 0, len(b)
	for start < end && isSpace(b[start]) {
		start++
	}
	for end > start && isSpace(b[end-1]) {
		end--
	}
	return b[start:end]
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
