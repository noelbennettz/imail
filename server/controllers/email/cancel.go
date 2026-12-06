package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

type cancelSendRequest struct {
	ID int `json:"id"`
}

// CancelSend withdraws a message that is still inside its undo window. It only
// works while every queue row is untouched: once a worker has started delivering
// to any recipient, part of the world already has the message and cancelling
// would be a lie.
func CancelSend(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	var reqData cancelSendRequest
	if err := json.Unmarshal(body, &reqData); err != nil || reqData.ID <= 0 {
		response.NewErrorResponse(response.ParamsError, "params error", "").FPrint(w)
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

	var rows []models.EmailQueue
	if err := db.Instance.Where("email_id = ?", reqData.ID).Find(&rows); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if len(rows) == 0 {
		response.NewErrorResponse(response.ParamsError, "already delivered", "").FPrint(w)
		return
	}
	for _, row := range rows {
		if row.State != models.EmailQueuePending {
			response.NewErrorResponse(response.ParamsError, "already delivered", "").FPrint(w)
			return
		}
	}

	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	// Conditional on the pending state: a worker that claimed a row between the
	// check above and this statement must win, and the cancel must fail.
	affected, err := session.Where("email_id = ? and state = ?", reqData.ID, models.EmailQueuePending).
		Delete(&models.EmailQueue{})
	if err != nil {
		_ = session.Rollback()
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if affected != int64(len(rows)) {
		_ = session.Rollback()
		response.NewErrorResponse(response.ParamsError, "already delivered", "").FPrint(w)
		return
	}
	if _, err := session.Where("email_id = ? and user_id = ?", reqData.ID, ctx.UserID).Delete(&models.UserEmail{}); err != nil {
		_ = session.Rollback()
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if _, err := session.ID(reqData.ID).Delete(&models.Email{}); err != nil {
		_ = session.Rollback()
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if err := session.Commit(); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}

	log.WithContext(ctx).Infof("send cancelled: message %d", reqData.ID)
	response.NewSuccessResponse("cancelled").FPrint(w)
}
