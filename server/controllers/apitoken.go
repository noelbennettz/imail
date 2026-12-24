package controllers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/i18n"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/apitoken"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

func tokenError(ctx *context.Context, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, apitoken.ErrInvalid), errors.Is(err, apitoken.ErrLimit):
		response.NewErrorResponse(response.ParamsError, err.Error(), "").FPrint(w)
	case errors.Is(err, apitoken.ErrNotFound):
		response.NewErrorResponse(response.ParamsError, "token not found", "").FPrint(w)
	case errors.Is(err, apitoken.ErrDenied):
		response.NewErrorResponse(response.NoAccessPrivileges, err.Error(), "").FPrint(w)
	default:
		log.WithContext(ctx).Errorf("api token: %v", err)
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
	}
}

// ApiSettingsInfo reports whether the administrator allows MCP/API access and
// whether this account opted in, plus its tokens. Nothing about tokens is
// returned while the server-wide switch is off.
func ApiSettingsInfo(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	global := config.ApiAccessEnabled()
	var user models.User
	_, _ = db.Instance.ID(ctx.UserID).Get(&user)
	info := map[string]any{
		"global_enabled": global,
		"enabled":        false,
		"tokens":         []apitoken.TokenView{},
		"scopes":         apitoken.Scopes,
		"max_tokens":     apitoken.MaxPerUser,
	}
	if !global {
		response.NewSuccessResponse(info).FPrint(w)
		return
	}
	info["enabled"] = user.ApiEnabled == 1
	tokens, err := apitoken.List(ctx.UserID)
	if err != nil {
		log.WithContext(ctx).Errorf("list api tokens: %v", err)
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
		return
	}
	info["tokens"] = tokens
	response.NewSuccessResponse(info).FPrint(w)
}

// SetApiEnabled toggles this account's opt-in switch. Tokens are kept when it
// is turned off and simply stop authenticating.
func SetApiEnabled(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, err.Error(), "").FPrint(w)
		return
	}
	var payload struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Enabled == nil {
		response.NewErrorResponse(response.ParamsError, "enabled is required", "").FPrint(w)
		return
	}
	enabled := *payload.Enabled
	if enabled && !config.ApiAccessEnabled() {
		response.NewErrorResponse(response.NoAccessPrivileges, "API access is disabled by the administrator", "").FPrint(w)
		return
	}
	value := int8(0)
	if enabled {
		value = 1
	}
	if _, err := db.Instance.Table(&models.User{}).Where("id = ?", ctx.UserID).
		Update(map[string]any{"api_enabled": value}); err != nil {
		log.WithContext(ctx).Errorf("update api switch: %v", err)
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
		return
	}
	response.NewSuccessResponse(map[string]any{"enabled": enabled}).FPrint(w)
}

// CreateApiToken issues a token once. The plaintext only appears in this
// response; only its SHA-256 is stored.
func CreateApiToken(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	if !config.ApiAccessEnabled() {
		response.NewErrorResponse(response.NoAccessPrivileges, "API access is disabled by the administrator", "").FPrint(w)
		return
	}
	var user models.User
	found, err := db.Instance.ID(ctx.UserID).Get(&user)
	if err != nil || !found {
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
		return
	}
	if user.ApiEnabled != 1 {
		response.NewErrorResponse(response.NoAccessPrivileges, "enable MCP/API access for this account first", "").FPrint(w)
		return
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, err.Error(), "").FPrint(w)
		return
	}
	var payload struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		ExpiresInDays int      `json:"expires_in_days"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		response.NewErrorResponse(response.ParamsError, "params error: "+err.Error(), "").FPrint(w)
		return
	}
	view, secret, err := apitoken.Create(ctx.UserID, payload.Name, payload.Scopes, payload.ExpiresInDays)
	if err != nil {
		tokenError(ctx, w, err)
		return
	}
	response.NewSuccessResponse(map[string]any{
		"token":  secret,
		"record": view,
	}).FPrint(w)
}

// DeleteApiToken revokes one of the caller's own tokens.
func DeleteApiToken(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, err.Error(), "").FPrint(w)
		return
	}
	var payload struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.ID <= 0 {
		response.NewErrorResponse(response.ParamsError, "id is required", "").FPrint(w)
		return
	}
	if err := apitoken.Delete(ctx.UserID, payload.ID); err != nil {
		tokenError(ctx, w, err)
		return
	}
	response.NewSuccessResponse(map[string]any{"deleted": payload.ID}).FPrint(w)
}

// AdminApiSettings reports the server-wide switch to an administrator.
func AdminApiSettings(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	if !ctx.IsAdmin {
		response.NewErrorResponse(response.NoAccessPrivileges, "No access privileges", "").FPrint(w)
		return
	}
	response.NewSuccessResponse(map[string]any{"enabled": config.ApiAccessEnabled()}).FPrint(w)
}

// SaveAdminApiSettings persists the server-wide switch. Turning it off hides
// the user option and rejects every token without deleting anything; turning
// it back on restores access for accounts that had opted in.
func SaveAdminApiSettings(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	if !ctx.IsAdmin {
		response.NewErrorResponse(response.NoAccessPrivileges, "No access privileges", "").FPrint(w)
		return
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, err.Error(), "").FPrint(w)
		return
	}
	var payload struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Enabled == nil {
		response.NewErrorResponse(response.ParamsError, "enabled is required", "").FPrint(w)
		return
	}
	enabled := *payload.Enabled

	securitySettingsMu.Lock()
	defer securitySettingsMu.Unlock()
	cfg, err := config.ReadConfig()
	if err != nil {
		response.NewErrorResponse(response.ServerError, "Unable to read configuration", "").FPrint(w)
		return
	}
	cfg.ApiAccessEnabled = &enabled
	if err := config.WriteConfig(cfg); err != nil {
		response.NewErrorResponse(response.ServerError, "Unable to save configuration", "").FPrint(w)
		return
	}
	config.Instance.ApiAccessEnabled = cfg.ApiAccessEnabled
	config.SetApiAccessEnabled(enabled)
	log.Infof("MCP/API access set to %t", enabled)
	response.NewSuccessResponse(map[string]any{"enabled": enabled}).FPrint(w)
}
