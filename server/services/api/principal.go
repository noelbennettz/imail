package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
)

// Scope names are the unit of authorization for a token. A browser session
// never goes through this package's permission check; only Bearer tokens do.
const (
	ScopeAccountRead  = "account:read"
	ScopeAccountWrite = "account:write"
	ScopeMailRead     = "mail:read"
	ScopeMailWrite    = "mail:write"
	ScopeMailSend     = "mail:send"
)

// Principal is the authenticated account behind a token request.
type Principal struct {
	Ctx       *context.Context
	Scopes    map[string]bool
	TokenID   int
	TokenName string
}

func (p *Principal) Has(scope string) bool {
	if p == nil || p.Scopes == nil {
		return false
	}
	return p.Scopes[scope]
}

// Error carries the HTTP status an operation failure maps to.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func opError(status int, message string) error {
	return &Error{Status: status, Message: message}
}

// statusOf maps operation errors (including the shared compose errors) onto
// HTTP status codes.
func statusOf(err error) (int, string) {
	var e *Error
	if errors.As(err, &e) {
		return e.Status, e.Message
	}
	switch mailops.KindOf(err) {
	case mailops.KindInvalid:
		return http.StatusBadRequest, err.Error()
	case mailops.KindForbidden:
		return http.StatusForbidden, err.Error()
	case mailops.KindNotFound:
		return http.StatusNotFound, err.Error()
	case mailops.KindConflict:
		return http.StatusConflict, err.Error()
	}
	return http.StatusInternalServerError, err.Error()
}

// Operation is one unit of work defined once and exposed through MCP tools and
// the Bearer REST dispatcher. Existing web controllers may call the same
// exported functions directly.
type Operation struct {
	Name        string
	Description string
	Scope       string
	ReadOnly    bool
	Schema      map[string]any
	Run         func(p *Principal, args json.RawMessage) (any, error)
}

// ToolInfo is the MCP/REST manifest shape of one operation.
type ToolInfo struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Scope       string         `json:"scope"`
	ReadOnly    bool           `json:"read_only"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Registry is filled by init() in operations.go.
var registry []Operation

func register(op Operation) { registry = append(registry, op) }

func lookup(name string) (*Operation, bool) {
	for i := range registry {
		if registry[i].Name == name {
			return &registry[i], true
		}
	}
	return nil, false
}

// Manifest lists the operations the token's scopes allow.
func Manifest(p *Principal) []ToolInfo {
	out := make([]ToolInfo, 0, len(registry))
	for _, op := range registry {
		if !p.Has(op.Scope) {
			continue
		}
		out = append(out, ToolInfo{
			Name:        op.Name,
			Description: op.Description,
			Scope:       op.Scope,
			ReadOnly:    op.ReadOnly,
			InputSchema: op.Schema,
		})
	}
	return out
}

// Invoke runs one operation after checking its scope.
func Invoke(p *Principal, name string, args json.RawMessage) (any, error) {
	op, ok := lookup(name)
	if !ok {
		return nil, opError(http.StatusNotFound, "unknown tool "+name)
	}
	if !p.Has(op.Scope) {
		return nil, opError(http.StatusForbidden, "this token does not have scope "+op.Scope)
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	return op.Run(p, args)
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return opError(http.StatusBadRequest, "invalid arguments: "+err.Error())
	}
	return nil
}

func schemaObject(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intProp(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func boolProp(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func intArrayProp(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": "integer"},
	}
}
