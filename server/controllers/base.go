package controllers

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/utils/context"
)

type HandlerFunc func(*context.Context, http.ResponseWriter, *http.Request)

// AllowStateChange gates endpoints that change account or server state. POST is
// always accepted (the context interceptor already checks Origin for unsafe
// methods); GET is accepted for scripts and compatibility only when the request
// is not cross-site, so a plain link cannot trigger the action through a Lax
// session cookie.
func AllowStateChange(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		response.NewErrorResponse(response.ParamsError, "use GET or POST", "").FPrint(w)
		return false
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		response.NewErrorResponse(response.ParamsError, "cross-site request rejected", "").FPrint(w)
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host) {
			response.NewErrorResponse(response.ParamsError, "cross-site request rejected", "").FPrint(w)
			return false
		}
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		parsed, err := url.Parse(referer)
		if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host) {
			response.NewErrorResponse(response.ParamsError, "cross-site request rejected", "").FPrint(w)
			return false
		}
	}
	return true
}
