// Package quota enforces per-user mailbox capacity.
package quota

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/models"
)

// ErrExceeded is returned when storing a message would exceed a mailbox quota.
var ErrExceeded = errors.New("mailbox quota exceeded")

// UsedBytes returns the storage currently owned by a user. Messages in the
// trash (status 3) are excluded so emptying the trash frees capacity.
func UsedBytes(userID int) (int64, error) {
	rows, err := db.Instance.QueryString(
		`SELECT COALESCE(SUM(e.size), 0) AS used
		 FROM email e INNER JOIN user_email ue ON ue.email_id = e.id
		 WHERE ue.user_id = ? AND ue.status <> ?`, userID, models.DeletedStatus)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	used, err := strconv.ParseInt(rows[0]["used"], 10, 64)
	if err != nil {
		return 0, err
	}
	return used, nil
}

// UsedBytesForUsers returns the storage of a page of accounts in one grouped
// query. The user list calls this instead of UsedBytes per row, which issued a
// separate SUM per mailbox on every page.
func UsedBytesForUsers(userIDs []int) (map[int]int64, error) {
	used := make(map[int]int64, len(userIDs))
	if len(userIDs) == 0 {
		return used, nil
	}
	type row struct {
		UserID int   `xorm:"user_id"`
		Used   int64 `xorm:"used"`
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(userIDs)), ",")
	args := make([]any, 0, len(userIDs)+1)
	args = append(args, models.DeletedStatus)
	for _, id := range userIDs {
		args = append(args, id)
	}
	rows := []row{}
	sql := `SELECT ue.user_id AS user_id, COALESCE(SUM(e.size), 0) AS used
		FROM user_email ue INNER JOIN email e ON e.id = ue.email_id
		WHERE ue.status <> ? AND ue.user_id IN (` + placeholders + `)
		GROUP BY ue.user_id`
	if err := db.Instance.SQL(sql, args...).Find(&rows); err != nil {
		return used, err
	}
	for _, item := range rows {
		used[item.UserID] = item.Used
	}
	return used, nil
}

// Check verifies every recipient can accept size additional bytes.
// A quota of 0 means unlimited. The returned error wraps ErrExceeded so
// callers can map it to an SMTP 552 response.
func Check(users []*models.User, size int) error {
	if size < 0 {
		size = 0
	}
	for _, user := range users {
		if user == nil || user.Quota <= 0 {
			continue
		}
		used, err := UsedBytes(user.ID)
		if err != nil {
			return err
		}
		if used+int64(size) > user.Quota {
			return fmt.Errorf("%w: %s (%d/%d bytes)", ErrExceeded, user.Account, used, user.Quota)
		}
	}
	return nil
}
