package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

// Send hands the composer payload to the shared mail operation; the same one
// is exposed to MCP and the token API.
func Send(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	var reqData mailops.SendRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	log.WithContext(ctx).Infof("Sending email")
	result, err := mailops.Send(ctx, reqData)
	if err != nil {
		writeMailopsError(ctx, w, err)
		return
	}
	response.NewSuccessResponse(result).FPrint(w)
}
