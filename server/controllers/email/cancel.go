package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
)

type cancelSendRequest struct {
	ID int `json:"id"`
}

// CancelSend withdraws a held message.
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
	if err := mailops.CancelSend(ctx, reqData.ID); err != nil {
		writeMailopsError(ctx, w, err)
		return
	}
	response.NewSuccessResponse("cancelled").FPrint(w)
}
