// Package apitoken manages account-scoped MCP/API credentials: creation,
// revocation and Bearer authentication. Only SHA-256 hashes are stored.
package apitoken

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/models"
)

const (
	TokenPrefix = "imail_"
	MaxPerUser  = 50
	MaxNameLen  = 64
)

const (
	ScopeAccountRead  = "account:read"
	ScopeAccountWrite = "account:write"
	ScopeMailRead     = "mail:read"
	ScopeMailWrite    = "mail:write"
	ScopeMailSend     = "mail:send"
)

type ScopeInfo struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// Scopes is the catalog returned to the settings page. It mirrors the constants
// used by the operation registry.
var Scopes = []ScopeInfo{
	{ScopeAccountRead, "Read the account profile, quota and allowed domains."},
	{ScopeAccountWrite, "Change the display name and signature."},
	{ScopeMailRead, "List folders and read messages, threads, sources and drafts."},
	{ScopeMailWrite, "Change mailbox state: read/star flags, moves, deletes, spam reports, drafts and folders."},
	{ScopeMailSend, "Send messages and cancel a held send."},
}

var (
	ErrInvalid  = errors.New("invalid token request")
	ErrNotFound = errors.New("token not found")
	ErrDenied   = errors.New("token authentication failed")
	ErrLimit    = errors.New("too many tokens")
)

func KnownScope(id string) bool {
	for _, scope := range Scopes {
		if scope.ID == id {
			return true
		}
	}
	return false
}

// TokenView is the API shape of a token: never the hash or the secret.
type TokenView struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Scopes     []string `json:"scopes"`
	CreatedAt  int64    `json:"created_at"`
	LastUsedAt int64    `json:"last_used_at"`
	ExpiresAt  int64    `json:"expires_at"`
	Expired    bool     `json:"expired"`
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if utf8.RuneCountInString(name) > MaxNameLen {
		return "", fmt.Errorf("%w: name must be at most %d characters", ErrInvalid, MaxNameLen)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: name cannot contain control characters", ErrInvalid)
		}
	}
	return name, nil
}

func cleanScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, fmt.Errorf("%w: choose at least one scope", ErrInvalid)
	}
	seen := make(map[string]bool, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if !KnownScope(scope) {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrInvalid, scope)
		}
		if !seen[scope] {
			seen[scope] = true
			out = append(out, scope)
		}
	}
	return out, nil
}

// ParseScopes decodes the JSON column, ignoring unknown values so a stored
// token cannot gain a scope the running build does not know.
func ParseScopes(stored string) []string {
	var scopes []string
	if err := json.Unmarshal([]byte(stored), &scopes); err != nil {
		return nil
	}
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		if KnownScope(scope) {
			out = append(out, scope)
		}
	}
	return out
}

func toView(token models.ApiToken, now time.Time) TokenView {
	scopes := ParseScopes(token.Scopes)
	if scopes == nil {
		scopes = []string{}
	}
	return TokenView{
		ID:         token.ID,
		Name:       token.Name,
		Scopes:     scopes,
		CreatedAt:  token.CreatedAt.Unix(),
		LastUsedAt: token.LastUsedAt,
		ExpiresAt:  token.ExpiresAt,
		Expired:    token.ExpiresAt > 0 && now.Unix() >= token.ExpiresAt,
	}
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func newSecret() (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(random), nil
}

// Create stores a token and returns its view plus the one-time plaintext.
// expiresInDays <= 0 means the token never expires.
func Create(userID int, name string, scopes []string, expiresInDays int) (TokenView, string, error) {
	cleanNameValue, err := cleanName(name)
	if err != nil {
		return TokenView{}, "", err
	}
	cleanScopesValue, err := cleanScopes(scopes)
	if err != nil {
		return TokenView{}, "", err
	}
	if expiresInDays < 0 || expiresInDays > 3650 {
		return TokenView{}, "", fmt.Errorf("%w: expiry must be between 0 and 3650 days", ErrInvalid)
	}
	var user models.User
	found, err := db.Instance.ID(userID).Get(&user)
	if err != nil {
		return TokenView{}, "", err
	}
	if !found || user.Disabled != 0 || user.ApiEnabled != 1 {
		return TokenView{}, "", fmt.Errorf("%w: account is not active or API access is off", ErrDenied)
	}
	count, err := db.Instance.Where("user_id = ?", userID).Count(&models.ApiToken{})
	if err != nil {
		return TokenView{}, "", err
	}
	if count >= MaxPerUser {
		return TokenView{}, "", fmt.Errorf("%w: at most %d tokens per account", ErrLimit, MaxPerUser)
	}
	now := time.Now()
	var expiresAt int64
	if expiresInDays > 0 {
		expiresAt = now.Add(time.Duration(expiresInDays) * 24 * time.Hour).Unix()
	}
	secret, err := newSecret()
	if err != nil {
		return TokenView{}, "", err
	}
	encodedScopes, err := json.Marshal(cleanScopesValue)
	if err != nil {
		return TokenView{}, "", err
	}
	row := models.ApiToken{
		UserID:    userID,
		Name:      cleanNameValue,
		Hash:      hashSecret(secret),
		Scopes:    string(encodedScopes),
		CreatedAt: now,
		ExpiresAt: expiresAt,
	}
	if _, err := db.Instance.Insert(&row); err != nil {
		return TokenView{}, "", err
	}
	return toView(row, now), secret, nil
}

// List returns the user's tokens, newest first.
func List(userID int) ([]TokenView, error) {
	var rows []models.ApiToken
	if err := db.Instance.Where("user_id = ?", userID).OrderBy("id desc").Find(&rows); err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]TokenView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toView(row, now))
	}
	return out, nil
}

// Delete revokes one token owned by userID.
func Delete(userID, tokenID int) error {
	affected, err := db.Instance.Where("id = ? and user_id = ?", tokenID, userID).Delete(&models.ApiToken{})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// Authenticate validates a Bearer secret. The administrator's switch and the
// owner's own switch are both checked on every call, so disabling either takes
// effect immediately without deleting tokens.
func Authenticate(secret string) (*models.User, *models.ApiToken, error) {
	if !config.ApiAccessEnabled() {
		return nil, nil, fmt.Errorf("%w: API access is disabled", ErrDenied)
	}
	secret = strings.TrimSpace(secret)
	if !strings.HasPrefix(secret, TokenPrefix) || len(secret) > 200 {
		return nil, nil, ErrDenied
	}
	hash := hashSecret(secret)
	var token models.ApiToken
	found, err := db.Instance.Where("hash = ?", hash).Get(&token)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, ErrDenied
	}
	// Constant-time comparison is redundant with the indexed hash lookup but
	// keeps the check unambiguous if the query ever changes.
	if subtle.ConstantTimeCompare([]byte(token.Hash), []byte(hash)) != 1 {
		return nil, nil, ErrDenied
	}
	now := time.Now()
	if token.ExpiresAt > 0 && now.Unix() >= token.ExpiresAt {
		return nil, nil, fmt.Errorf("%w: token expired", ErrDenied)
	}
	var user models.User
	found, err = db.Instance.ID(token.UserID).Get(&user)
	if err != nil {
		return nil, nil, err
	}
	if !found || user.Disabled != 0 || user.ApiEnabled != 1 {
		return nil, nil, fmt.Errorf("%w: API access is off for this account", ErrDenied)
	}
	// Record usage at most once a minute so a polling client does not turn every
	// request into a write.
	if now.Unix()-token.LastUsedAt >= 60 {
		_, _ = db.Instance.Table(&models.ApiToken{}).Where("id = ?", token.ID).
			Update(map[string]any{"last_used_at": now.Unix()})
		token.LastUsedAt = now.Unix()
	}
	return &user, &token, nil
}
