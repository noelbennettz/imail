package email

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/i18n"
	"github.com/noelbennettz/imail/services/api"
	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

func json2string(d any) string {
	by, _ := json.Marshal(d)
	return string(by)
}

// writeMailopsError maps the shared compose errors to the web client's
// response envelope. The business logic itself lives in services/mailops and is
// also called by the MCP/API layer.
func writeMailopsError(ctx *context.Context, w http.ResponseWriter, err error) {
	switch mailops.KindOf(err) {
	case mailops.KindInvalid, mailops.KindConflict, mailops.KindNotFound:
		response.NewErrorResponse(response.ParamsError, err.Error(), "").FPrint(w)
	case mailops.KindForbidden:
		response.NewErrorResponse(response.NoAccessPrivileges, err.Error(), "").FPrint(w)
	default:
		log.WithContext(ctx).Errorf("%+v", err)
		response.NewErrorResponse(response.ServerError, i18n.GetText(ctx.Lang, "unknowError"), "").FPrint(w)
	}
}

// writeAPIError maps a shared operation error onto the web envelope.
func writeAPIError(ctx *context.Context, w http.ResponseWriter, err error) {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict:
			response.NewErrorResponse(response.ParamsError, apiErr.Message, "").FPrint(w)
			return
		case http.StatusForbidden:
			response.NewErrorResponse(response.NoAccessPrivileges, apiErr.Message, "").FPrint(w)
			return
		}
	}
	writeMailopsError(ctx, w, err)
}
