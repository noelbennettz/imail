package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// HTTP handlers for the token-facing surface: the MCP Streamable HTTP endpoint
// at /mcp (stateless JSON-RPC 2.0 over POST) and the plain JSON dispatcher at
// /api/v1/tools + /api/v1/call. Both use the same operation registry and scope
// checks as the manifest, so a token sees only what it can call.

const (
	mcpDefaultProtocol = "2025-06-18"
	mcpJSONRPCVersion  = "2.0"
	mcpMaxBody         = 8 << 20
)

var mcpProtocolVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

func mcpIDOrNull(id json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(id)) == 0 {
		return json.RawMessage("null")
	}
	return id
}

// ServeMCP handles one POST to /mcp. GET is answered with 405 because this
// stateless implementation offers no server-initiated SSE stream.
func ServeMCP(w http.ResponseWriter, r *http.Request, p *Principal) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": "this MCP endpoint is stateless; POST JSON-RPC 2.0 requests to it",
		})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, mcpMaxBody+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, mcpResponse{
			JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(nil),
			Error: &mcpError{Code: -32700, Message: "parse error: " + err.Error()},
		})
		return
	}
	if len(body) > mcpMaxBody {
		writeJSON(w, http.StatusRequestEntityTooLarge, mcpResponse{
			JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(nil),
			Error: &mcpError{Code: -32600, Message: "request too large"},
		})
		return
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		writeJSON(w, http.StatusOK, mcpResponse{
			JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(nil),
			Error: &mcpError{Code: -32700, Message: "parse error: empty body"},
		})
		return
	}
	if body[0] == '[' {
		var batch []mcpRequest
		if err := json.Unmarshal(body, &batch); err != nil {
			writeJSON(w, http.StatusOK, mcpResponse{
				JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(nil),
				Error: &mcpError{Code: -32700, Message: "parse error"},
			})
			return
		}
		if len(batch) == 0 {
			writeJSON(w, http.StatusOK, mcpResponse{
				JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(nil),
				Error: &mcpError{Code: -32600, Message: "invalid request: empty batch"},
			})
			return
		}
		out := make([]mcpResponse, 0, len(batch))
		for _, req := range batch {
			if resp := mcpHandle(p, req); resp != nil {
				out = append(out, *resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	var req mcpRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusOK, mcpResponse{
			JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(nil),
			Error: &mcpError{Code: -32700, Message: "parse error"},
		})
		return
	}
	resp := mcpHandle(p, req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func mcpHandle(p *Principal, req mcpRequest) *mcpResponse {
	notification := len(bytes.TrimSpace(req.ID)) == 0
	respondError := func(code int, message string) *mcpResponse {
		if notification {
			return nil
		}
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      mcpIDOrNull(req.ID),
			Error:   &mcpError{Code: code, Message: message},
		}
	}
	respondResult := func(result any) *mcpResponse {
		if notification {
			return nil
		}
		return &mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(req.ID), Result: result}
	}
	if req.JSONRPC != mcpJSONRPCVersion || req.Method == "" {
		return respondError(-32600, "invalid request")
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return respondResult(map[string]any{})
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && !bytes.Equal(bytes.TrimSpace(req.Params), []byte("null")) {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				return respondError(-32602, "invalid params")
			}
		}
		protocol := mcpDefaultProtocol
		if mcpProtocolVersions[params.ProtocolVersion] {
			protocol = params.ProtocolVersion
		}
		return respondResult(map[string]any{
			"protocolVersion": protocol,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "imail", "version": "1.0.0"},
			"instructions": "Tools operate the signed-in mailbox through this token's scopes. " +
				"List tools first; list_folders returns the folder ids and tags accepted by list_emails. " +
				"Reading tools do not change state; send_email queues a real message and returns its id " +
				"plus an optional undo window usable with cancel_send.",
		})

	case "ping":
		return respondResult(map[string]any{})

	case "tools/list":
		manifest := Manifest(p)
		tools := make([]map[string]any, 0, len(manifest))
		for _, tool := range manifest {
			tools = append(tools, map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"inputSchema": tool.InputSchema,
			})
		}
		return respondResult(map[string]any{"tools": tools})

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return respondError(-32602, "invalid params: name is required")
		}
		result, err := Invoke(p, params.Name, params.Arguments)
		if err != nil {
			_, message := statusOf(err)
			return respondResult(map[string]any{
				"content": []map[string]any{{"type": "text", "text": message}},
				"isError": true,
			})
		}
		encoded, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return respondResult(map[string]any{
				"content": []map[string]any{{"type": "text", "text": marshalErr.Error()}},
				"isError": true,
			})
		}
		return respondResult(map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(encoded)}},
			"isError": false,
		})

	default:
		return respondError(-32601, "method not found: "+req.Method)
	}
}

// ServeTools is the plain REST manifest endpoint.
func ServeTools(w http.ResponseWriter, r *http.Request, p *Principal) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "use GET"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": Manifest(p)})
}

// ServeCall is the plain REST dispatcher: POST {"name":"...","arguments":{...}}.
func ServeCall(w http.ResponseWriter, r *http.Request, p *Principal) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "use POST"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, mcpMaxBody+1))
	if err != nil || len(body) > mcpMaxBody {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "cannot read request body"})
		return
	}
	var payload struct {
		Name      string          `json:"name"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON body"})
		return
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		name = strings.TrimSpace(payload.Tool)
	}
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "name is required"})
		return
	}
	result, err := Invoke(p, name, payload.Arguments)
	if err != nil {
		status, message := statusOf(err)
		writeJSON(w, status, map[string]any{"ok": false, "error": message})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
