package dto

import "encoding/json"

type SearchTag struct {
	Type    int8 `json:"type"`     // -1 = any
	Status  int8 `json:"status"`   // -1 = any
	GroupId int  `json:"group_id"` // -1 = any
	// Starred = 1 restricts the result to starred mail and spans every folder,
	// which is what the "Starred" sidebar entry means.
	Starred int8 `json:"starred,omitempty"`
}

func (t SearchTag) ToString() string {
	data, _ := json.Marshal(t)
	return string(data)
}
