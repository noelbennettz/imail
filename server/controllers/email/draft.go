package email

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
)

// SaveDraft stores the composer state as a server-side draft.
func SaveDraft(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	var reqData mailops.DraftRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	id, err := mailops.SaveDraft(ctx, reqData)
	if err != nil {
		writeMailopsError(ctx, w, err)
		return
	}
	response.NewSuccessResponse(map[string]any{"id": id}).FPrint(w)
}

// GetDraft returns the composer payload of one draft.
func GetDraft(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	id := 0
	if _, err := fmt.Sscanf(strings.TrimPrefix(req.URL.Path, "/api/email/draft/"), "%d", &id); err != nil || id <= 0 {
		response.NewErrorResponse(response.ParamsError, "invalid ID", "").FPrint(w)
		return
	}
	view, err := mailops.GetDraft(ctx, id)
	if err != nil {
		writeMailopsError(ctx, w, err)
		return
	}
	response.NewSuccessResponse(view).FPrint(w)
}
