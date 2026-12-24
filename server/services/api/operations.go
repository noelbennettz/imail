package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/del_email"
	"github.com/noelbennettz/imail/services/detail"
	"github.com/noelbennettz/imail/services/group"
	"github.com/noelbennettz/imail/services/mailops"
	"github.com/noelbennettz/imail/utils/context"
)

func init() {
	register(Operation{
		Name: "get_account", Scope: ScopeAccountRead, ReadOnly: true,
		Description: "Read the signed-in account: address, display name, admin flag, domains, quota usage and signature.",
		Schema:      schemaObject(nil),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			return AccountInfo(p.Ctx)
		},
	})
	register(Operation{
		Name: "update_profile", Scope: ScopeAccountWrite,
		Description: "Change the account display name and/or appended signature.",
		Schema: schemaObject(map[string]any{
			"name":      stringProp("Display name (max 64 characters)."),
			"signature": stringProp("Plain-text signature appended to new messages."),
		}, "name"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				Name      string `json:"name"`
				Signature string `json:"signature"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			return UpdateProfile(p.Ctx, in.Name, in.Signature)
		},
	})
	register(Operation{
		Name: "list_folders", Scope: ScopeMailRead, ReadOnly: true,
		Description: "List the sidebar folders with their tags and unread counts.",
		Schema:      schemaObject(nil),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			return ListFolders(p.Ctx), nil
		},
	})
	register(Operation{
		Name: "list_emails", Scope: ScopeMailRead, ReadOnly: true,
		Description: "List or search messages, newest first. Defaults to all folders with no filter; narrow with group_id/status/type or keyword.",
		Schema: schemaObject(map[string]any{
			"keyword":        stringProp("Case-insensitive search over subject, body, sender address and sender name."),
			"current_page":   intProp("Page number, starting at 1 (default 1)."),
			"page_size":      intProp("Rows per page, 1-100 (default 15)."),
			"type":           intProp("-1 any, 0 received, 1 sent."),
			"status":         intProp("-1 any, 0 inbox, 3 trash, 4 drafts, 5 junk."),
			"group_id":       intProp("-1 any folder, 0 default folders, >0 a custom folder id from list_folders."),
			"starred":        boolProp("Only starred messages."),
			"all_folders":    boolProp("Search across every folder when keyword is set."),
			"from":           stringProp("Filter by sender address or name substring."),
			"has_attachment": boolProp("Only messages with at least one attachment."),
		}),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				Keyword       string `json:"keyword"`
				CurrentPage   int    `json:"current_page"`
				PageSize      int    `json:"page_size"`
				Type          *int   `json:"type"`
				Status        *int   `json:"status"`
				GroupId       *int   `json:"group_id"`
				Starred       bool   `json:"starred"`
				AllFolders    bool   `json:"all_folders"`
				From          string `json:"from"`
				HasAttachment bool   `json:"has_attachment"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			tag := searchTag(in.Type, in.Status, in.GroupId, in.Starred, in.AllFolders, in.From, in.HasAttachment)
			return ListEmails(p.Ctx, ListEmailsRequest{
				Keyword: in.Keyword, Tag: tag, CurrentPage: in.CurrentPage, PageSize: in.PageSize,
			})
		},
	})
	register(Operation{
		Name: "get_email", Scope: ScopeMailRead, ReadOnly: true,
		Description: "Read one message by id, including the body and attachment metadata.",
		Schema:      schemaObject(map[string]any{"id": intProp("Message id.")}, "id"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID int `json:"id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if in.ID <= 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			email, err := detail.GetEmailDetail(p.Ctx, in.ID, false)
			return email, detailError(err)
		},
	})
	register(Operation{
		Name: "get_thread", Scope: ScopeMailRead, ReadOnly: true,
		Description: "Read the conversation containing a message, oldest first.",
		Schema: schemaObject(map[string]any{
			"id":     intProp("Message id."),
			"offset": intProp("Number of earlier messages to skip (default 0)."),
			"limit":  intProp("Messages to return, 1-50 (default 5)."),
		}, "id"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID     int `json:"id"`
				Offset int `json:"offset"`
				Limit  int `json:"limit"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if in.ID <= 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			if in.Limit <= 0 || in.Limit > 50 {
				in.Limit = 5
			}
			messages, total, err := detail.GetEmailThread(p.Ctx, in.ID, false, in.Offset, in.Limit)
			if err != nil {
				return nil, detailError(err)
			}
			return map[string]any{
				"list":     messages,
				"total":    total,
				"has_more": in.Offset+len(messages) < total,
			}, nil
		},
	})
	register(Operation{
		Name: "get_email_source", Scope: ScopeMailRead, ReadOnly: true,
		Description: "Read the RFC 822 source of one message or its faithful reconstruction.",
		Schema:      schemaObject(map[string]any{"id": intProp("Message id.")}, "id"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID int `json:"id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if in.ID <= 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			source, err := detail.GetEmailSource(p.Ctx, in.ID)
			if err != nil {
				return nil, detailError(err)
			}
			return map[string]any{"id": in.ID, "source": source}, nil
		},
	})
	register(Operation{
		Name: "suggest_recipients", Scope: ScopeMailRead, ReadOnly: true,
		Description: "Suggest recipient addresses from the mailbox's own sent and received history.",
		Schema: schemaObject(map[string]any{
			"q": stringProp("Filter substring for address or name."),
		}),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				Q string `json:"q"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			return SuggestRecipients(p.Ctx, in.Q)
		},
	})
	register(Operation{
		Name: "mark_read", Scope: ScopeMailWrite,
		Description: "Mark messages read or unread.",
		Schema: schemaObject(map[string]any{
			"ids":  intArrayProp("Message ids."),
			"read": boolProp("True to mark read (default), false for unread."),
		}, "ids"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				IDs  []int `json:"ids"`
				Read *bool `json:"read"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if len(in.IDs) == 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			read := in.Read == nil || *in.Read
			for _, id := range in.IDs {
				if err := detail.SetRead(p.Ctx, id, read); err != nil {
					return nil, detailError(err)
				}
			}
			return map[string]any{"updated": len(in.IDs)}, nil
		},
	})
	register(Operation{
		Name: "star_email", Scope: ScopeMailWrite,
		Description: "Star or unstar messages.",
		Schema: schemaObject(map[string]any{
			"ids":     intArrayProp("Message ids."),
			"starred": boolProp("True to star (default), false to clear."),
		}, "ids"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				IDs     []int `json:"ids"`
				Starred *bool `json:"starred"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if len(in.IDs) == 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			starred := in.Starred == nil || *in.Starred
			if err := detail.SetStarred(p.Ctx, in.IDs, starred); err != nil {
				return nil, err
			}
			return map[string]any{"updated": len(in.IDs)}, nil
		},
	})
	register(Operation{
		Name: "move_email", Scope: ScopeMailWrite,
		Description: "Move messages to a folder by group_id or by folder name.",
		Schema: schemaObject(map[string]any{
			"ids":        intArrayProp("Message ids."),
			"group_id":   intProp("Folder id from list_folders, or a default box code."),
			"group_name": stringProp("Folder name (Inbox, Sent, Drafts, Trash, Junk or a custom folder path); overrides group_id."),
		}, "ids"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				IDs       []int  `json:"ids"`
				GroupID   int    `json:"group_id"`
				GroupName string `json:"group_name"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if err := MoveEmails(p.Ctx, in.IDs, in.GroupID, in.GroupName); err != nil {
				return nil, err
			}
			return map[string]any{"moved": len(in.IDs)}, nil
		},
	})
	register(Operation{
		Name: "delete_email", Scope: ScopeMailWrite,
		Description: "Move messages to Trash, or permanently delete them with permanent=true.",
		Schema: schemaObject(map[string]any{
			"ids":       intArrayProp("Message ids."),
			"permanent": boolProp("Delete for good instead of moving to Trash."),
		}, "ids"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				IDs       []int `json:"ids"`
				Permanent bool  `json:"permanent"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if len(in.IDs) == 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			if err := del_email.DelEmail(p.Ctx, in.IDs, in.Permanent); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": len(in.IDs)}, nil
		},
	})
	register(Operation{
		Name: "empty_trash", Scope: ScopeMailWrite,
		Description: "Permanently delete everything in Trash.",
		Schema:      schemaObject(nil),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			count, err := del_email.EmptyTrash(p.Ctx)
			if err != nil {
				return nil, err
			}
			return map[string]any{"deleted": count}, nil
		},
	})
	register(Operation{
		Name: "report_spam", Scope: ScopeMailWrite,
		Description: "Report a message as junk (also blocks the sender) or as not spam (allows the sender).",
		Schema: schemaObject(map[string]any{
			"id":     intProp("Message id."),
			"action": stringProp("\"junk\" or \"not_spam\"."),
		}, "id", "action"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID     int    `json:"id"`
				Action string `json:"action"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			status, err := mailops.ReportSpam(p.Ctx, in.ID, in.Action)
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": in.ID, "status": status}, nil
		},
	})
	register(Operation{
		Name: "save_draft", Scope: ScopeMailWrite,
		Description: "Create or update a server-side draft. Omit id to create; pass the returned id to update the same row.",
		Schema: schemaObject(map[string]any{
			"id":      intProp("Existing draft id (0 or omitted creates a draft)."),
			"from":    map[string]any{"type": "object", "properties": map[string]any{"name": stringProp(""), "email": stringProp("")}},
			"to":      recipientProp(),
			"cc":      recipientProp(),
			"bcc":     recipientProp(),
			"subject": stringProp("Subject."),
			"text":    stringProp("Plain-text body."),
			"html":    stringProp("HTML body."),
			"attrs":   attachmentProp(),
		}),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in mailops.DraftRequest
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			id, err := mailops.SaveDraft(p.Ctx, in)
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id}, nil
		},
	})
	register(Operation{
		Name: "get_draft", Scope: ScopeMailRead, ReadOnly: true,
		Description: "Read a draft, including attachment data URLs, for editing.",
		Schema:      schemaObject(map[string]any{"id": intProp("Draft id.")}, "id"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID int `json:"id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			return mailops.GetDraft(p.Ctx, in.ID)
		},
	})
	register(Operation{
		Name: "send_email", Scope: ScopeMailSend,
		Description: "Send a message. Body text and/or html is required; attachments use data URLs.",
		Schema: schemaObject(map[string]any{
			"from":         map[string]any{"type": "object", "properties": map[string]any{"name": stringProp(""), "email": stringProp("")}},
			"to":           recipientProp(),
			"cc":           recipientProp(),
			"bcc":          recipientProp(),
			"subject":      stringProp("Subject."),
			"text":         stringProp("Plain-text body."),
			"html":         stringProp("HTML body."),
			"attrs":        attachmentProp(),
			"hold_seconds": intProp("Optional undo window, 0-60 seconds."),
		}, "to", "subject"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in mailops.SendRequest
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			return mailops.Send(p.Ctx, in)
		},
	})
	register(Operation{
		Name: "cancel_send", Scope: ScopeMailSend,
		Description: "Cancel a held message that has not started delivery yet.",
		Schema:      schemaObject(map[string]any{"id": intProp("Message id returned by send_email.")}, "id"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID int `json:"id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if err := mailops.CancelSend(p.Ctx, in.ID); err != nil {
				return nil, err
			}
			return map[string]any{"cancelled": in.ID}, nil
		},
	})
	register(Operation{
		Name: "create_folder", Scope: ScopeMailWrite,
		Description: "Create a custom mailbox folder, optionally under another folder.",
		Schema: schemaObject(map[string]any{
			"name":      stringProp("Folder name."),
			"parent_id": intProp("Parent folder id (0 for top level)."),
		}, "name"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				Name     string `json:"name"`
				ParentId int    `json:"parent_id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			created, err := group.CreateGroup(p.Ctx, in.Name, in.ParentId)
			if err != nil {
				return nil, err
			}
			return created, nil
		},
	})
	register(Operation{
		Name: "delete_folder", Scope: ScopeMailWrite,
		Description: "Delete a custom folder and its descendants; messages inside move back to the default view.",
		Schema:      schemaObject(map[string]any{"id": intProp("Folder id from list_folders.")}, "id"),
		Run: func(p *Principal, args json.RawMessage) (any, error) {
			var in struct {
				ID int `json:"id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return nil, err
			}
			if in.ID <= 0 {
				return nil, opError(http.StatusBadRequest, "invalid ID")
			}
			deleted, err := group.DelGroup(p.Ctx, in.ID)
			if err != nil {
				return nil, err
			}
			if !deleted {
				return nil, opError(http.StatusNotFound, "folder not found")
			}
			return map[string]any{"deleted": true}, nil
		},
	})
}

func searchTag(typeValue, status, groupID *int, starred, allFolders bool, from string, hasAttachment bool) dto.SearchTag {
	tag := dto.SearchTag{Type: -1, Status: -1, GroupId: -1, From: strings.TrimSpace(from), HasAttachment: hasAttachment}
	if typeValue != nil {
		tag.Type = int8(*typeValue)
	}
	if status != nil {
		tag.Status = int8(*status)
	}
	if groupID != nil {
		tag.GroupId = *groupID
	}
	if starred {
		tag.Starred = 1
	}
	tag.AllFolders = allFolders
	return tag
}

func recipientProp() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "Recipients as objects with name and email.",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":  stringProp("Display name."),
				"email": stringProp("Email address."),
			},
			"required": []string{"email"},
		},
	}
}

func attachmentProp() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "Attachments as objects with a filename in name and a data URL in data.",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": stringProp("File name, including extension."),
				"data": stringProp("Data URL such as data:application/pdf;base64,..."),
			},
			"required": []string{"name", "data"},
		},
	}
}

// MoveEmails resolves a folder name or id and moves the user's own copies.
func MoveEmails(ctx *context.Context, ids []int, groupID int, groupName string) error {
	if len(ids) == 0 {
		return opError(http.StatusBadRequest, "invalid ID")
	}
	if name := strings.ToLower(strings.TrimSpace(groupName)); name != "" {
		switch name {
		case "inbox":
			groupID = models.INBOX
		case "sent", "sent messages", "sent items":
			groupID = models.Sent
		case "drafts":
			groupID = models.Drafts
		case "deleted", "deleted messages", "trash":
			groupID = models.Deleted
		case "junk", "spam":
			groupID = models.Junk
		default:
			box, err := group.ResolveBox(ctx, groupName)
			if err != nil {
				return err
			}
			if box == nil || box.ID == 0 {
				return opError(http.StatusBadRequest, "folder not found")
			}
			groupID = box.ID
		}
	}
	if name, ok := models.GroupCodeToName[groupID]; ok {
		return group.Move2DefaultBox(ctx, ids, name)
	}
	if !group.MoveMailToGroup(ctx, ids, groupID) {
		return opError(http.StatusNotFound, "message or folder not found")
	}
	return nil
}

func detailError(err error) error {
	if err == nil {
		return nil
	}
	// detail wraps its ownership failure with the project's stack-trace error
	// type, so the message carries a location suffix.
	message := err.Error()
	if strings.HasPrefix(message, "Not authorized") || strings.HasPrefix(message, "not authorized") {
		return opError(http.StatusForbidden, "not your message")
	}
	return err
}
