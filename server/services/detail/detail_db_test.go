package detail

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

// The detail page needs the parsed columns but never raw_mime, which carries a
// second copy of every attachment body. Fetching it anyway would read megabytes
// only to drop them from the JSON; the source endpoint still reads it.
func TestDetailSkipsRawMimeButSourceKeepsIt(t *testing.T) {
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "detail.db"), &models.Email{}, &models.UserEmail{})
	old := db.Instance
	db.Instance = engine
	t.Cleanup(func() { db.Instance = old })

	raw := strings.Repeat("A", 200000)
	row := &models.Email{Subject: "Big one", FromName: "Ada", FromAddress: "ada@example.org", To: "[]", Text: sql.NullString{String: "body", Valid: true}, RawMIME: raw}
	if _, err := engine.Insert(row); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	if _, err := engine.Insert(&models.UserEmail{UserID: 1, EmailID: row.Id}); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}
	ctx := &context.Context{UserID: 1}
	detail, err := GetEmailDetail(ctx, row.Id, false)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.RawMIME != "" {
		t.Fatalf("detail loaded raw_mime (%d bytes) that the response discards", len(detail.RawMIME))
	}
	if detail.Subject != "Big one" || detail.Text.String != "body" {
		t.Fatalf("detail fields lost: %+v", detail)
	}
	source, err := GetEmailSource(ctx, row.Id)
	if err != nil || !strings.Contains(source, raw) {
		t.Fatalf("source lost raw_mime: err=%v len=%d", err, len(source))
	}
}
