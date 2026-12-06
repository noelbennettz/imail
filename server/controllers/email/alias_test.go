package email

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/utils/context"
)

// An alias belongs to the mailbox it delivers to, so its owner may send from it
// — and nobody else may.
func TestSendAcceptsAliasAsSender(t *testing.T) {
	useWebmailTestDatabase(t)
	cfg := &config.Config{
		Domain:  "example.com",
		Domains: []string{"example.com", "second.example"},
		Aliases: map[string][]string{"info@example.com": {"sender"}, "sales@second.example": {"sender"}},
	}
	cfg.ApplyDefaults()
	old := config.Instance
	config.Instance = cfg
	t.Cleanup(func() { config.Instance = old })

	ctx := &context.Context{UserID: 1, UserAccount: "sender", UserName: "Sender", UserDomain: "example.com", Lang: "en"}
	cases := []struct {
		from string
		want int
	}{
		{"info@example.com", 0},     // own alias, same domain
		{"sales@second.example", 0}, // own alias, other domain
		{"info@other.example", 1},   // not a configured domain
		{"stranger@example.com", 1}, // not this mailbox
		{"root@second.example", 1},  // another mailbox's account
	}
	for _, c := range cases {
		body, err := json.Marshal(map[string]any{
			"from":    map[string]string{"name": "Sender", "email": c.from},
			"to":      []map[string]string{{"name": "", "email": "remote@other.example"}},
			"subject": "alias send",
			"text":    "body",
		})
		if err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/api/email/send", strings.NewReader(string(body)))
		Send(ctx, recorder, request)
		got := decodeWebmailResponse(t, recorder).ErrorNo
		if (got == 0) != (c.want == 0) {
			t.Errorf("from %s: errorNo %d, want %d", c.from, got, c.want)
		}
	}
}
