package detail

import (
	"strings"
	"testing"

	"github.com/noelbennettz/imail/models"
)

func TestEmlFilenameIsSafe(t *testing.T) {
	cases := map[string]string{
		"":                    "message-7.eml",
		"   ":                 "message-7.eml",
		`quote"and\slash`:     "quote-and-slash.eml",
		"../../etc/passwd":    "..-..-etc-passwd.eml",
		"line\nbreak\rreturn": "line-break-return.eml",
	}
	for subject, want := range cases {
		if got := emlFilename(subject, 7); got != want {
			t.Errorf("emlFilename(%q) = %q, want %q", subject, got, want)
		}
	}
}

func TestEmlFilenameSurvivesLongUnicodeSubject(t *testing.T) {
	subject := strings.Repeat("很長的主旨", 40)
	got := emlFilename(subject, 1)
	if !strings.HasSuffix(got, ".eml") {
		t.Fatalf("extension lost: %q", got)
	}
	// 80 runes plus the extension, and every rune intact.
	if len([]rune(got)) != 80+len(".eml") {
		t.Fatalf("unexpected length %d for %q", len([]rune(got)), got)
	}
	if strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("filename was cut inside a rune: %q", got)
	}
}

func TestRebuildMIMECarriesHeadersAndBody(t *testing.T) {
	email := &models.Email{
		Id:          3,
		Subject:     "Report",
		FromName:    "Ada",
		FromAddress: "ada@example.org",
		To:          `[{"Name":"Bob","EmailAddress":"bob@example.net"}]`,
		MsgID:       "<id@example.org>",
	}
	email.Text.String = "plain body"
	email.Text.Valid = true

	got := string(rebuildMIME(email))
	for _, want := range []string{
		"From: \"Ada\" <ada@example.org>",
		"To: \"Bob\" <bob@example.net>",
		"Subject: Report",
		"Message-ID: <id@example.org>",
		"Content-Type: text/plain; charset=utf-8",
		"plain body",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rebuilt message is missing %q:\n%s", want, got)
		}
	}
}

func TestRebuildMIMEUsesMultipartWhenBothBodiesExist(t *testing.T) {
	email := &models.Email{Subject: "Both", FromAddress: "ada@example.org"}
	email.Text.String, email.Text.Valid = "plain body", true
	email.Html.String, email.Html.Valid = "<p>html body</p>", true

	got := string(rebuildMIME(email))
	if !strings.Contains(got, "multipart/alternative") {
		t.Fatalf("expected multipart/alternative:\n%s", got)
	}
	if !strings.Contains(got, "plain body") || !strings.Contains(got, "<p>html body</p>") {
		t.Fatalf("a body part is missing:\n%s", got)
	}
}

func TestBuildAddressHeaderFallsBackToRawValue(t *testing.T) {
	if got := buildAddressHeader("plain@example.org"); got != "plain@example.org" {
		t.Fatalf("raw fallback = %q", got)
	}
	if got := buildAddressHeader(""); got != "" {
		t.Fatalf("empty input = %q", got)
	}
}
