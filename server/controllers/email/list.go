package email

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/services/api"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

type emailRequest struct {
	Keyword     string `json:"keyword"`
	Tag         string `json:"tag"`
	CurrentPage int    `json:"current_page"`
	PageSize    int    `json:"page_size"`
}

// EmailList is the web adapter over the shared mailbox listing. The same
// function powers the list_emails MCP tool.
func EmailList(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	var retData emailRequest
	if err := json.Unmarshal(reqBytes, &retData); err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}

	tagInfo := dto.SearchTag{Type: -1, Status: -1, GroupId: -1}
	_ = json.Unmarshal([]byte(retData.Tag), &tagInfo)

	result, err := api.ListEmails(ctx, api.ListEmailsRequest{
		Keyword:     retData.Keyword,
		Tag:         tagInfo,
		CurrentPage: retData.CurrentPage,
		PageSize:    retData.PageSize,
	})
	if err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	response.NewSuccessResponse(result).FPrint(w)
}
