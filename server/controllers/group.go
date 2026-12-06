package controllers

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/i18n"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/group"
	"github.com/noelbennettz/imail/utils/array"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

func GetUserGroupList(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	defaultGroup := []*models.Group{
		{ID: models.INBOX, Name: i18n.GetText(ctx.Lang, "inbox"), FullPath: "/"},     // Inbox
		{ID: models.Junk, Name: i18n.GetText(ctx.Lang, "junk"), FullPath: "/"},       // Junk
		{ID: models.Deleted, Name: i18n.GetText(ctx.Lang, "deleted"), FullPath: "/"}, // Deleted
	}

	infos := group.GetGroupList(ctx)

	response.NewSuccessResponse(append(defaultGroup, infos...)).FPrint(w)
}

func GetUserGroup(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	retData := []*group.GroupItem{
		{
			Label: i18n.GetText(ctx.Lang, "inbox"),
			Tag:   dto.SearchTag{Type: 0, Status: -1, GroupId: 0}.ToString(),
		},
		{
			// Starred is a view, not a folder: it spans every mailbox the user
			// owns and never moves a message.
			Label: i18n.GetText(ctx.Lang, "starred"),
			Tag:   dto.SearchTag{Type: -1, Status: -1, GroupId: -1, Starred: 1}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "outbox"),
			Tag:   dto.SearchTag{Type: 1, Status: -1}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "sketch"),
			Tag:   dto.SearchTag{Type: 0, Status: 4}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "junk"),
			Tag:   dto.SearchTag{Type: -1, Status: 5}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "deleted"),
			Tag:   dto.SearchTag{Type: -1, Status: 3}.ToString(),
		},
	}

	retData = array.Merge(retData, group.GetGroupInfoList(ctx))

	// Badges are computed after the folders are assembled so the client only
	// needs one request to draw the sidebar.
	for _, item := range retData {
		var tag dto.SearchTag
		if err := json.Unmarshal([]byte(item.Tag), &tag); err != nil {
			continue
		}
		item.Unread = group.UnreadForTag(ctx, tag)
	}

	response.NewSuccessResponse(retData).FPrint(w)
}

type addGroupRequest struct {
	Name     string `json:"name"`
	ParentId int    `json:"parent_id"`
}

func AddGroup(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	var reqData addGroupRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}

	newGroup, err := group.CreateGroup(ctx, reqData.Name, reqData.ParentId)
	if err != nil {
		response.NewErrorResponse(response.ServerError, "DBError", err.Error()).FPrint(w)
		return
	}

	response.NewSuccessResponse(newGroup.ID).FPrint(w)
}

type delGroupRequest struct {
	Id int `json:"id"`
}

func DelGroup(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("%+v", err)
	}
	var reqData delGroupRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	succ, err := group.DelGroup(ctx, reqData.Id)
	if err != nil {
		response.NewErrorResponse(response.ServerError, "DBError", err.Error()).FPrint(w)
		return
	}
	response.NewSuccessResponse(succ).FPrint(w)
}
