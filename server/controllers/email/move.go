package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/api"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

type moveRequest struct {
	GroupId   int    `json:"group_id"`
	GroupName string `json:"group_name"`
	IDs       []int  `json:"ids"`
}

func Move(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	var reqData moveRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	if len(reqData.IDs) <= 0 {
		response.NewErrorResponse(response.ParamsError, "invalid ID", "").FPrint(w)
		return
	}
	if err := api.MoveEmails(ctx, reqData.IDs, reqData.GroupId, reqData.GroupName); err != nil {
		writeAPIError(ctx, w, err)
		return
	}
	response.NewSuccessResponse("success").FPrint(w)
}
