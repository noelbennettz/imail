package match

import (
	"fmt"
	"testing"

	"github.com/dlclark/regexp2"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/utils/context"
)

func TestRegexMatch_Match(t *testing.T) {
	re := regexp2.MustCompile("^(?!.*abc\\.com).*", 0)
	match, err := re.MatchString("aa@abc.com")
	fmt.Println(match, err)
}

// An invalid stored pattern must not panic the delivery path.
func TestInvalidRegexDoesNotPanic(t *testing.T) {
	m := NewRegexMatch("Subject", "([)")
	if m.Match(&context.Context{}, &parsemail.Email{Subject: "anything"}) {
		t.Fatal("an invalid regex matched")
	}
	if m.Match(&context.Context{}, nil) {
		t.Fatal("an invalid regex matched nil mail")
	}
}
