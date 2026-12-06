package dto

import "encoding/json"

type SearchTag struct {
	Type    int8 `json:"type"`     // -1 = any
	Status  int8 `json:"status"`   // -1 = any
	GroupId int  `json:"group_id"` // -1 = any
	// Starred = 1 restricts the result to starred mail and spans every folder,
	// which is what the "Starred" sidebar entry means.
	Starred int8 `json:"starred,omitempty"`
	// AllFolders spans every folder for a global search. It only applies when
	// the folder and status filters are unset, so a search started inside Trash
	// or Junk keeps its meaning.
	AllFolders bool `json:"all_folders,omitempty"`
	// From narrows a search to a sender (address or display name, substring).
	From string `json:"from,omitempty"`
	// HasAttachment keeps only messages that carry an attachment.
	HasAttachment bool `json:"has_attachment,omitempty"`
}

func (t SearchTag) ToString() string {
	data, _ := json.Marshal(t)
	return string(data)
}
