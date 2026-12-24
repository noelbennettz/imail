package api

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/models"
	imailctx "github.com/noelbennettz/imail/utils/context"
	_ "modernc.org/sqlite"
	"xorm.io/xorm"
)

func benchFixture(b *testing.B, emails, folders int) *apiFixture {
	b.Helper()
	engine, err := xorm.NewEngine("sqlite", filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	engine.SetMaxOpenConns(1)
	if err := engine.Sync2(&models.User{}, &models.Email{}, &models.UserEmail{}, &models.Group{},
		&models.MailboxState{}, &models.SenderList{}, &models.EmailQueue{}); err != nil {
		b.Fatal(err)
	}
	oldDB := db.Instance
	oldConfig := config.Instance
	db.Instance = engine
	config.Instance = &config.Config{DbType: config.DBTypeSQLite, Domain: "example.com", Domains: []string{"example.com"}}
	b.Cleanup(func() {
		db.Instance = oldDB
		config.Instance = oldConfig
		_ = engine.Close()
	})
	owner := &models.User{Account: "neo", Name: "Neo", Domain: "example.com", Quota: 1024 * 1024 * 1024, ApiEnabled: 1}
	if _, err := engine.Insert(owner); err != nil {
		b.Fatal(err)
	}
	folderIDs := make([]int, 0, folders)
	for i := 0; i < folders; i++ {
		group := &models.Group{Name: fmt.Sprintf("Folder%d", i), UserId: owner.ID, FullPath: fmt.Sprintf("Folder%d", i)}
		if _, err := engine.Insert(group); err != nil {
			b.Fatal(err)
		}
		folderIDs = append(folderIDs, group.ID)
	}
	session := engine.NewSession()
	if err := session.Begin(); err != nil {
		b.Fatal(err)
	}
	subject := strings.Repeat("Quarterly report ", 4)
	for i := 0; i < emails; i++ {
		row := &models.Email{
			Type: 0, Subject: fmt.Sprintf("%s %d", subject, i), FromName: "Sender", FromAddress: "sender@example.org",
			To: "[]", Sender: "{}", Text: sql.NullString{String: strings.Repeat("body text ", 40), Valid: true},
			Status: 0, Size: 500, MsgID: fmt.Sprintf("m%d@example.org", i),
		}
		if _, err := session.Insert(row); err != nil {
			b.Fatal(err)
		}
		ue := &models.UserEmail{UserID: owner.ID, EmailID: row.Id, Status: 0, IsRead: int8(i % 3), Starred: int8(i % 17)}
		if i%5 == 0 {
			ue.Status = 5
		}
		if i%7 == 0 && folders > 0 {
			ue.GroupId = folderIDs[i%folders]
		}
		if _, err := session.Insert(ue); err != nil {
			b.Fatal(err)
		}
	}
	if err := session.Commit(); err != nil {
		b.Fatal(err)
	}
	_ = session.Close()

	ctx := &imailctx.Context{}
	ctx.Context = context.Background()
	ctx.UserID = owner.ID
	ctx.UserAccount = owner.Account
	ctx.UserName = owner.Name
	ctx.UserDomain = owner.Domain
	ctx.Lang = "en"
	return &apiFixture{owner: owner, ctx: ctx}
}

func BenchmarkListFolders(b *testing.B) {
	f := benchFixture(b, 5000, 30)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := ListFolders(f.ctx); len(got) < 9 {
			b.Fatalf("folders = %d", len(got))
		}
	}
}

func BenchmarkListEmailsInbox(b *testing.B) {
	f := benchFixture(b, 5000, 30)
	req := ListEmailsRequest{Tag: dto.SearchTag{Type: 0, Status: -1, GroupId: 0}, CurrentPage: 1, PageSize: 15}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ListEmails(f.ctx, req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkListEmailsSearch(b *testing.B) {
	f := benchFixture(b, 5000, 30)
	req := ListEmailsRequest{Keyword: "report 499", Tag: dto.SearchTag{Type: -1, Status: -1, GroupId: -1, AllFolders: true}, CurrentPage: 1, PageSize: 15}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ListEmails(f.ctx, req); err != nil {
			b.Fatal(err)
		}
	}
}
