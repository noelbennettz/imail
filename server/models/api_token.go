package models

import "time"

// ApiToken is one account-scoped MCP/API credential. Only the SHA-256 of the
// secret is stored; the plaintext is returned once at creation.
type ApiToken struct {
	ID         int       `xorm:"id int unsigned not null pk autoincr"`
	UserID     int       `xorm:"user_id int notnull index('idx_api_token_user')"`
	Name       string    `xorm:"name varchar(64) notnull"`
	Hash       string    `xorm:"hash varchar(64) notnull unique('idx_api_token_hash')"`
	Scopes     string    `xorm:"scopes text notnull"`
	CreatedAt  time.Time `xorm:"create_time created"`
	LastUsedAt int64     `xorm:"last_used_at bigint notnull default(0)"`
	// ExpiresAt is Unix seconds; 0 means no expiry.
	ExpiresAt int64 `xorm:"expires_at bigint notnull default(0)"`
}

func (ApiToken) TableName() string { return "api_token" }
