package match

import (
	"time"

	"github.com/dlclark/regexp2"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

type RegexMatch struct {
	Rule  string
	Field string
}

func NewRegexMatch(field, rule string) *RegexMatch {
	return &RegexMatch{
		Rule:  rule,
		Field: field,
	}
}

// regexMatchTimeout bounds one rule evaluation. A user-supplied pattern can be
// catastrophic to backtrack, and matches run while mail is being delivered.
const regexMatchTimeout = 100 * time.Millisecond

func (r *RegexMatch) Match(ctx *context.Context, email *parsemail.Email) bool {
	content := getFieldContent(r.Field, email)
	re, err := regexp2.Compile(r.Rule, 0)
	if err != nil {
		log.WithContext(ctx).Errorf("rule regex error %v", err)
		return false
	}
	re.MatchTimeout = regexMatchTimeout
	match, err := re.MatchString(content)
	if err != nil {
		log.WithContext(ctx).Errorf("rule regex error %v", err)
	}

	return match
}
