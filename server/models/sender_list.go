package models

import "time"

// Sender list kinds. A blocked sender always lands in Junk; an allowed sender
// skips the DMARC verdict, which is how a user rescues a mailing list that
// sends without a proper alignment.
const (
	SenderBlocked int8 = 0
	SenderAllowed int8 = 1
)

// SenderList is a per-mailbox allow or block entry, learned from the "Report
// spam" and "Not spam" buttons.
type SenderList struct {
	ID      int       `xorm:"id pk unsigned int autoincr notnull" json:"id"`
	UserID  int       `xorm:"user_id int notnull index('idx_sender_user') comment('owner user id')" json:"user_id"`
	Address string    `xorm:"address varchar(255) notnull index('idx_sender_user') comment('lower-cased sender address')" json:"address"`
	Kind    int8      `xorm:"kind tinyint(4) notnull default(0) comment('0 blocked, 1 allowed')" json:"kind"`
	Created time.Time `xorm:"create datetime created" json:"create"`
}

func (s SenderList) TableName() string {
	return "sender_list"
}
