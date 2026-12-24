package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/spf13/cast"
)

type spamRequest struct {
	ID     int    `json:"id"`
	Action string `json:"action"` // "junk" or "not_spam"
}

// ReportSpam records the mailbox owner's verdict on one message.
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
	status, err := mailops.ReportSpam(ctx, reqData.ID, reqData.Action)
	if err != nil {
		writeMailopsError(ctx, w, err)
		return
	}
	response.NewSuccessResponse(cast.ToString(status)).FPrint(w)
}
