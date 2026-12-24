package http_server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/services/api"
	"github.com/noelbennettz/imail/services/apitoken"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/noelbennettz/imail/utils/id"
)

type tokenHandler func(w http.ResponseWriter, r *http.Request, p *api.Principal)

// tokenInterceptor authenticates Bearer credentials for /mcp and /api/v1/*.
// Browser cookies are not accepted here; these paths are for API clients only.
func tokenInterceptor(next tokenHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if config.Instance != nil && config.Instance.HttpsEnabled != 2 {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		w.Header().Set("Cache-Control", "no-store")

		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < 7 || !strings.EqualFold(header[:7], "Bearer ") {
			writeTokenError(w, http.StatusUnauthorized, "missing Bearer token")
			return
		}
		secret := strings.TrimSpace(header[7:])
		user, token, err := apitoken.Authenticate(secret)
		if err != nil {
			status := http.StatusUnauthorized
			if !errors.Is(err, apitoken.ErrDenied) {
				status = http.StatusInternalServerError
			}
			writeTokenError(w, status, "invalid or disabled token")
			return
		}
		scopes := make(map[string]bool)
		for _, scope := range apitoken.ParseScopes(token.Scopes) {
			scopes[scope] = true
		}
		c := &context.Context{}
		c.Context = r.Context()
		c.SetValue(context.LogID, id.GenLogID())
		c.UserID = user.ID
		c.UserAccount = user.Account
		c.UserName = user.Name
		c.UserDomain = user.Domain
		// A token is always scoped to its owner's own mailbox and profile, even
		// when that account is an administrator. Keeping IsAdmin false closes
		// the admin bypass in message detail/source and the cross-domain
		// sender rules; administration stays in the signed-in console.
		c.IsAdmin = false
		c.Lang = r.Header.Get("Lang")
		if c.Lang == "" {
			c.Lang = "en"
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		}
		principal := &api.Principal{Ctx: c, Scopes: scopes, TokenID: token.ID, TokenName: token.Name}
		next(w, r, principal)
	}
}

func writeTokenError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("WWW-Authenticate", `Bearer realm="imail"`)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": message})
}
