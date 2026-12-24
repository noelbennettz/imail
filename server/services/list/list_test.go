package list

import (
	"strings"
	"testing"

	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/utils/context"
)

// The list starts from user_email and orders by the relation's email_id, which
// shares the join key with email.id. That is what lets idx_eid satisfy the
// newest-first page without sorting the whole mailbox.
func TestListQueryDrivesFromRelationsAndOrdersByEmailID(t *testing.T) {
	ctx := &context.Context{UserID: 1}
	sql, _ := genSQL(ctx, false, dto.SearchTag{Type: 0, Status: -1, GroupId: 0}, "", false, 0, 15)
	lower := strings.ToLower(sql)
	if !strings.Contains(lower, "from user_email ue inner join email e") {
		t.Fatalf("list query does not start from user_email: %q", sql)
	}
	if !strings.Contains(lower, "order by ue.email_id desc") {
		t.Fatalf("list query lost its index-friendly order: %q", sql)
	}
	countSQL, _ := genSQL(ctx, true, dto.SearchTag{Type: 0, Status: -1, GroupId: 0}, "", false, 0, 15)
	if !strings.Contains(strings.ToLower(countSQL), "from user_email ue inner join email e") {
		t.Fatalf("count query does not start from user_email: %q", countSQL)
	}
}
