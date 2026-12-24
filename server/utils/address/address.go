package address

import (
	"net/mail"
	"strings"
)

// IsValidEmailAddress checks whether the address is a single, plain RFC 5322
// address with a dotted domain and no whitespace or header breaks.
func IsValidEmailAddress(str string) bool {
	if str == "" || str != strings.TrimSpace(str) || strings.ContainsAny(str, "\r\n\t ") {
		return false
	}
	addr, err := mail.ParseAddress(str)
	if err != nil || addr.Address != str {
		return false
	}
	at := strings.LastIndex(addr.Address, "@")
	if at <= 0 || at == len(addr.Address)-1 {
		return false
	}
	domain := addr.Address[at+1:]
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}
