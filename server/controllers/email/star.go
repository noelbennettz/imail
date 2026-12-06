package email

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/detail"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

type setStarredRequest struct {
	IDs []int `json:"ids"`
	// Starred is a pointer so an older client that only sends ids still works:
	// it stars the selection. false clears the star.
	Starred *bool `json:"starred"`
}

// SetStarred turns the star on or off for the user's own copies.
func SetStarred(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("ReadError:%v", err)
	}
	var reqData setStarredRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	if len(reqData.IDs) == 0 {
		response.NewErrorResponse(response.ParamsError, "invalid ID", "").FPrint(w)
		return
	}
	starred := reqData.Starred == nil || *reqData.Starred
	if err := detail.SetStarred(ctx, reqData.IDs, starred); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	response.NewSuccessResponse("success").FPrint(w)
}

type downloadEmlRequest struct {
	ID int `json:"id"`
}

// DownloadEml serves one message as an .eml attachment, which is the only way
// to take a message out of the mailbox in a form other clients can import. It
// is a GET so it can be a plain link and the browser handles the download.
func DownloadEml(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	id := 0
	if _, err := fmt.Sscanf(strings.TrimPrefix(req.URL.Path, "/api/email/eml/"), "%d", &id); err != nil || id <= 0 {
		response.NewErrorResponse(response.ParamsError, "invalid ID", "").FPrint(w)
		return
	}
	source, filename, err := detail.RawSource(ctx, id)
	if err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	w.Header().Set("Content-Type", "message/rfc822")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(source)
}
