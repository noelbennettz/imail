package email

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cast"
)

type spamRequest struct {
	ID     int    `json:"id"`
	Action string `json:"action"` // "junk" or "not_spam"
}

// ReportSpam is the user's own verdict on one message. "junk" moves the message
// to Junk and remembers the sender as blocked; "not_spam" does the reverse and
// remembers an allowance, which then outranks the DMARC verdict for that sender.
func ReportSpam(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	var reqData spamRequest
	if err := json.Unmarshal(body, &reqData); err != nil || reqData.ID <= 0 {
		response.NewErrorResponse(response.ParamsError, "params error", "").FPrint(w)
		return
	}
	action := strings.ToLower(strings.TrimSpace(reqData.Action))
	if action != "junk" && action != "not_spam" {
		response.NewErrorResponse(response.ParamsError, "unknown action", "").FPrint(w)
		return
	}

	var ue models.UserEmail
	owned, err := db.Instance.Where("email_id = ? and user_id = ?", reqData.ID, ctx.UserID).Get(&ue)
	if err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if !owned {
		response.NewErrorResponse(response.NoAccessPrivileges, "not your message", "").FPrint(w)
		return
	}

	var email models.Email
	has, err := db.Instance.ID(reqData.ID).Get(&email)
	if err != nil || !has {
		response.NewErrorResponse(response.ServerError, "message not found", "").FPrint(w)
		return
	}

	status := consts.EmailStatusWait
	kind := models.SenderAllowed
	if action == "junk" {
		status = consts.EmailStatusJunk
		kind = models.SenderBlocked
	}

	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if _, err := session.Table(&models.UserEmail{}).Where("id = ?", ue.ID).
		Cols("status", "group_id").Update(map[string]any{"status": status, "group_id": 0}); err != nil {
		_ = session.Rollback()
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}

	address := strings.ToLower(strings.TrimSpace(email.FromAddress))
	if address != "" {
		// One entry per sender and mailbox: learning "not spam" after an earlier
		// block has to replace the block, not sit beside it.
		if _, err := session.Where("user_id = ? and address = ?", ctx.UserID, address).Delete(&models.SenderList{}); err != nil {
			_ = session.Rollback()
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
		}
		if _, err := session.Insert(&models.SenderList{UserID: ctx.UserID, Address: address, Kind: kind}); err != nil {
			_ = session.Rollback()
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
		}
	}
	if err := session.Commit(); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}

	log.WithContext(ctx).Infof("spam report: message %d action %s sender %s", reqData.ID, action, address)
	response.NewSuccessResponse(cast.ToString(status)).FPrint(w)
}
