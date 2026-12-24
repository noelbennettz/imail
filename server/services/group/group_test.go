package group

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

func TestGetGroupStatus(t *testing.T) {
	oldConfig := config.Instance
	config.Instance = &config.Config{
		DbType: config.DBTypeSQLite,
		DbDSN:  filepath.Join(t.TempDir(), "test.db"),
	}
	t.Cleanup(func() { config.Instance = oldConfig })

	if err := db.Init("test"); err != nil {
		t.Fatalf("init database: %v", err)
	}
	db.Instance.ShowSQL(false)
	ctx := &context.Context{
		UserID:      1,
		UserName:    "admin",
		UserAccount: "admin",
	}
	ret, _ := GetGroupStatus(ctx, "INBOX", []string{"MESSAGES", "UIDNEXT", "UIDVALIDITY", "UNSEEN"})
	fmt.Println(ret)
}

func TestUnreadForTag(t *testing.T) {
	oldConfig := config.Instance
	config.Instance = &config.Config{
		DbType: config.DBTypeSQLite,
		DbDSN:  filepath.Join(t.TempDir(), "test.db"),
	}
	t.Cleanup(func() { config.Instance = oldConfig })

	if err := db.Init("test"); err != nil {
		t.Fatalf("init database: %v", err)
	}
	db.Instance.ShowSQL(false)

	rows := []models.UserEmail{
		{UserID: 1, EmailID: 1, IsRead: 0, GroupId: 0, Status: 0},  // inbox, unread
		{UserID: 1, EmailID: 2, IsRead: 1, GroupId: 0, Status: 0},  // inbox, read
		{UserID: 1, EmailID: 3, IsRead: 0, GroupId: 0, Status: 5},  // junk, unread
		{UserID: 2, EmailID: 4, IsRead: 0, GroupId: 0, Status: 0},  // another user
		{UserID: 1, EmailID: 5, IsRead: 0, GroupId: 77, Status: 0}, // custom, unread
		{UserID: 2, EmailID: 6, IsRead: 0, GroupId: 77, Status: 0},
		{UserID: 1, EmailID: 7, IsRead: 0, GroupId: 88, Status: 1, Starred: 1}, // starred sent copy
		{UserID: 1, EmailID: 8, IsRead: 0, GroupId: 0, Status: 3, Starred: 1},  // starred but trashed
		{UserID: 2, EmailID: 9, IsRead: 0, GroupId: 0, Status: 0, Starred: 1},  // another user's star
	}
	for i := range rows {
		if _, err := db.Instance.Insert(&rows[i]); err != nil {
			t.Fatalf("insert user_email: %v", err)
		}
	}

	ctx := &context.Context{UserID: 1, UserName: "u", UserAccount: "u"}
	cases := []struct {
		name string
		tag  dto.SearchTag
		want int
	}{
		{"inbox", dto.SearchTag{Type: 0, Status: -1}, 1},
		{"junk", dto.SearchTag{Type: -1, Status: 5}, 1},
		{"custom", dto.SearchTag{GroupId: 77, Status: -1, Type: -1}, 1},
		{"sent has no badge", dto.SearchTag{Type: 1, Status: -1}, 0},
		{"drafts have no badge", dto.SearchTag{Type: 0, Status: 4}, 0},
		{"starred spans folders", dto.SearchTag{Type: -1, Status: -1, GroupId: -1, Starred: 1}, 1},
	}
	for _, tc := range cases {
		if got := UnreadForTag(ctx, tc.tag); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

// The sidebar now asks for all badges in one call, so the batch answer has to
// match the single-tag function for every kind of folder.
func TestUnreadForTagsBatchAndGroupTree(t *testing.T) {
	oldConfig := config.Instance
	config.Instance = &config.Config{
		DbType: config.DBTypeSQLite,
		DbDSN:  filepath.Join(t.TempDir(), "test.db"),
	}
	t.Cleanup(func() { config.Instance = oldConfig })
	if err := db.Init("test"); err != nil {
		t.Fatalf("init database: %v", err)
	}
	db.Instance.ShowSQL(false)

	root := &models.Group{Name: "Work", UserId: 1}
	if _, err := db.Instance.Insert(root); err != nil {
		t.Fatal(err)
	}
	child := &models.Group{Name: "Clients", ParentId: root.ID, UserId: 1}
	if _, err := db.Instance.Insert(child); err != nil {
		t.Fatal(err)
	}
	rows := []models.UserEmail{
		{UserID: 1, EmailID: 1, IsRead: 0, GroupId: 0, Status: 0},
		{UserID: 1, EmailID: 2, IsRead: 0, GroupId: 0, Status: 5},
		{UserID: 1, EmailID: 3, IsRead: 0, GroupId: root.ID, Status: 0},
		{UserID: 1, EmailID: 4, IsRead: 1, GroupId: root.ID, Status: 0},
		{UserID: 1, EmailID: 5, IsRead: 0, GroupId: child.ID, Status: 1, Starred: 1},
		{UserID: 2, EmailID: 6, IsRead: 0, GroupId: child.ID, Status: 0},
	}
	for i := range rows {
		if _, err := db.Instance.Insert(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	ctx := &context.Context{UserID: 1}
	tags := []dto.SearchTag{
		{Type: 0, Status: -1, GroupId: 0},
		{Type: -1, Status: -1, GroupId: -1, Starred: 1},
		{Type: -1, Status: 5},
		{GroupId: root.ID, Status: -1, Type: -1},
		{GroupId: child.ID, Status: -1, Type: -1},
		{Type: 1, Status: -1},
	}
	got := UnreadForTags(ctx, tags)
	for i, tag := range tags {
		if want := UnreadForTag(ctx, tag); got[i] != want {
			t.Fatalf("tag %d %+v: batch %d, single %d", i, tag, got[i], want)
		}
	}
	tree := GetGroupInfoList(ctx)
	if len(tree) != 1 || tree[0].Id != root.ID || len(tree[0].Children) != 1 || tree[0].Children[0].Id != child.ID {
		t.Fatalf("tree = %+v, want Work > Clients", tree)
	}
}
