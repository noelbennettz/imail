package controllers

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/i18n"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/session"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/noelbennettz/imail/utils/password"
	log "github.com/sirupsen/logrus"
)

type modifyPasswordRequest struct {
	OldPassword string `json:"old_password"`
	Password    string `json:"password"`
}

func ModifyPassword(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.Errorf("%+v", err)
	}
	var retData modifyPasswordRequest
	err = json.Unmarshal(reqBytes, &retData)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", "").FPrint(w)
		return
	}

	if retData.Password == "" || len(retData.Password) < 8 || len(retData.Password) > 1024 {
		response.NewErrorResponse(response.ParamsError, "Password must be between 8 and 1024 characters", "").FPrint(w)
		return
	}
	if retData.OldPassword == "" || len(retData.OldPassword) > 1024 {
		response.NewErrorResponse(response.ParamsError, "Current password is required", "").FPrint(w)
		return
	}
	var current models.User
	found, loadErr := db.Instance.ID(ctx.UserID).Get(&current)
	if loadErr != nil || !found {
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
		return
	}
	if valid, _ := password.Verify(retData.OldPassword, current.Password); !valid {
		response.NewErrorResponse(response.ParamsError, "Current password is incorrect", "").FPrint(w)
		return
	}

	if retData.Password != "" {
		encodePwd := password.Encode(retData.Password)

		_, err := db.Instance.Table("user").Where("id=?", ctx.UserID).Incr("auth_version").Update(map[string]interface{}{"password": encodePwd})
		if err != nil {
			response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
			return
		}
		// All sessions, including the one changing the password, must sign in again.
		if err := session.Instance.Destroy(req.Context()); err != nil {
			log.WithContext(ctx).Errorf("Destroy session after password change: %v", err)
			response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
			return
		}

	}

	response.NewSuccessResponse(i18n.GetText(ctx.Lang, "succ")).FPrint(w)
}

// SignOutEverywhere logs every other device out by bumping the credential
// version, then signs this session back in with the new version. It is the
// answer to "I left a laptop signed in", and it also invalidates a copied
// cookie because the token is rotated.
func SignOutEverywhere(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		response.NewErrorResponse(response.ParamsError, "use POST", "").FPrint(w)
		return
	}
	var user models.User
	found, err := db.Instance.ID(ctx.UserID).Get(&user)
	if err != nil || !found {
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
		return
	}
	if err := session.SignOutEverywhere(req.Context(), &user); err != nil {
		log.WithContext(ctx).Errorf("Sign out everywhere: %v", err)
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
		return
	}
	response.NewSuccessResponse(i18n.GetText(ctx.Lang, "succ")).FPrint(w)
}
