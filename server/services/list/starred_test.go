package list

import (
	"strings"
	"testing"

	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/utils/context"
)

// The Starred view must span every folder: restricting it to INBOX would hide
// starred mail that was filed away, which is exactly what starring is for.
func TestStarredQuerySpansFolders(t *testing.T) {
	ctx := &context.Context{UserID: 1}
	sql, _ := genSQL(ctx, false, dto.SearchTag{Type: -1, Status: -1, GroupId: -1, Starred: 1}, "", false, 0, 15)

	if !strings.Contains(sql, "ue.starred = 1") {
		t.Fatalf("starred query does not filter on the star column: %q", sql)
	}
	if strings.Contains(sql, "ue.group_id=? or ue.group_id=0") {
		t.Fatalf("starred query is restricted to the inbox: %q", sql)
	}
	// Trashed mail is the only state that is hidden; sent and received copies
	// both belong in the view.
	if !strings.Contains(sql, "ue.status <> ?") {
		t.Fatalf("starred query does not exclude deleted mail: %q", sql)
	}
}

// An ordinary folder query must keep the inbox restriction, otherwise the
// starred change leaked into every other view.
func TestInboxQueryKeepsInboxRestriction(t *testing.T) {
	ctx := &context.Context{UserID: 1}
	sql, _ := genSQL(ctx, false, dto.SearchTag{Type: 0, Status: -1, GroupId: 0}, "", false, 0, 15)

	if strings.Contains(sql, "ue.starred = 1") {
		t.Fatalf("inbox query filters on the star column: %q", sql)
	}
	if !strings.Contains(sql, "ue.group_id=? or ue.group_id=0") {
		t.Fatalf("inbox query lost its folder restriction: %q", sql)
	}
}

// The list row has to carry the star state, or the sidebar and the table would
// disagree about which messages are starred.
func TestListSelectsStarColumn(t *testing.T) {
	ctx := &context.Context{UserID: 1}
	sql, _ := genSQL(ctx, false, dto.SearchTag{Type: 0, Status: -1, GroupId: 0}, "", false, 0, 15)

	if !strings.Contains(sql, "ue.starred") {
		t.Fatalf("list query does not select the star column: %q", sql)
	}
}
