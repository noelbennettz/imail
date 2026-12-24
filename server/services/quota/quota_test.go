package quota

import (
	"path/filepath"
	"testing"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
)

func TestUsedBytesForUsersMatchesSingleQuery(t *testing.T) {
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "quota.db"), &models.Email{}, &models.UserEmail{})
	old := db.Instance
	db.Instance = engine
	t.Cleanup(func() { db.Instance = old })

	emails := []models.Email{
		{Subject: "a", To: "[]", Size: 100},
		{Subject: "b", To: "[]", Size: 250},
		{Subject: "c", To: "[]", Size: 900},
	}
	for i := range emails {
		if _, err := engine.Insert(&emails[i]); err != nil {
			t.Fatal(err)
		}
	}
	relations := []models.UserEmail{
		{UserID: 1, EmailID: emails[0].Id},
		{UserID: 1, EmailID: emails[1].Id, Status: models.DeletedStatus}, // trashed, excluded
		{UserID: 2, EmailID: emails[2].Id},
	}
	for i := range relations {
		if _, err := engine.Insert(&relations[i]); err != nil {
			t.Fatal(err)
		}
	}

	got, err := UsedBytesForUsers([]int{1, 2, 3})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	for _, id := range []int{1, 2, 3} {
		single, err := UsedBytes(id)
		if err != nil {
			t.Fatalf("single %d: %v", id, err)
		}
		if got[id] != single {
			t.Fatalf("user %d: batch %d, single %d", id, got[id], single)
		}
	}
	if got[1] != 100 || got[2] != 900 || got[3] != 0 {
		t.Fatalf("usage = %v, want 1:100 2:900 3:0", got)
	}
	if empty, err := UsedBytesForUsers(nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty batch = %v, %v", empty, err)
	}
}
