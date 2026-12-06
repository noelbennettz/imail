package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/detail"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

type markReadRequest struct {
	IDs []int `json:"ids"`
	// Read defaults to true so a client written before the flag existed keeps
	// marking mail as read; false is the new "mark as unread" action.
	Read *bool `json:"read"`
}

func MarkRead(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	var reqData markReadRequest
	err = json.Unmarshal(reqBytes, &reqData)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}

	if len(reqData.IDs) <= 0 {
		response.NewErrorResponse(response.ParamsError, "invalid ID", "").FPrint(w)
		return
	}

	read := reqData.Read == nil || *reqData.Read
	for _, id := range reqData.IDs {
		if err := detail.SetRead(ctx, id, read); err != nil {
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
		}
	}
	response.NewSuccessResponse("success").FPrint(w)
}
