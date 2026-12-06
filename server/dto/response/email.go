package response

import "github.com/noelbennettz/imail/models"

type EmailResponseData struct {
	models.Email `xorm:"extends"`
	IsRead       int8 `json:"is_read"`
	Starred      int8 `json:"starred"`
	SerialNumber int  `json:"serial_number"`
	UeId         int  `json:"ue_id"`
	// UeStatus is the mailbox relation status (junk, draft, trash), which is
	// per user; Email.Status is the delivery state shared by every recipient.
	UeStatus int8 `json:"ue_status"`
}

type UserEmailUIDData struct {
	models.UserEmail `xorm:"extends"`
	SerialNumber     int `json:"serial_number"`
}
