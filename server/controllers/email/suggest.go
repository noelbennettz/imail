package email

import (
	"net/http"

	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/api"
	"github.com/noelbennettz/imail/utils/context"
)

// SuggestRecipients returns addresses the mailbox has written to or received
// from, most recent first. The logic lives with the other shared account
// queries so the suggest_recipients tool returns the same list.
func SuggestRecipients(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query().Get("q")
	suggestions, err := api.SuggestRecipients(ctx, q)
	if err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	response.NewSuccessResponse(suggestions).FPrint(w)
}
