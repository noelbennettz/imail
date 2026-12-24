package parsemail

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	res := Check(nil, strings.NewReader(`Received: from jdl.ac.cn ([159.226.42.8])

xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
`))
	if res != false {
		t.Errorf("DKIM Error")
	}
}

// A signature that names a special test domain must still be a valid signature
// and must pass the same checks as every other domain.
func TestCheckRejectsInvalidSignatureWithTestDomain(t *testing.T) {
	msg := "From: Ada <ada@example.org>\r\n" +
		"Subject: test\r\n" +
		"DKIM-Signature: v=1; d=test.domain\r\n" +
		"\r\nbody\r\n"
	if Check(nil, strings.NewReader(msg)) {
		t.Fatal("an unverifiable test-domain signature was accepted")
	}
}
