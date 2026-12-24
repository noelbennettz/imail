package password

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"strconv"
	"strings"
)

const (
	pbkdf2Prefix     = "pbkdf2-sha256"
	pbkdf2Iterations = 210000
	pbkdf2SaltLength = 16
	pbkdf2KeyLength  = 32
)

// Encode returns a salted PBKDF2-HMAC-SHA256 hash suitable for storage.
func Encode(password string) string {
	salt := make([]byte, pbkdf2SaltLength)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	derived := pbkdf2Key([]byte(password), salt, pbkdf2Iterations, pbkdf2KeyLength)
	return pbkdf2Prefix + "$" + strconv.Itoa(pbkdf2Iterations) + "$" +
		base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(derived)
}

// VerifyConcurrency bounds how many PBKDF2 verifications run at the same time.
// A distributed sign-in spray can keep trying for ever, but it can only delay a
// correct login: it cannot make the process hash an unbounded number of
// passwords at once, which is what keeps the CPU (and every listener) alive.
const VerifyConcurrency = 4

// verifySlots is the semaphore. It is held for the duration of the expensive
// PBKDF2 derivation and released before Verify returns.
var verifySlots = make(chan struct{}, VerifyConcurrency)

// derive is pbkdf2Key, except in tests that instrument the concurrency.
var derive = pbkdf2Key

// Verify checks a password against a stored PBKDF2 hash or a legacy MD5 hash.
// The second return value is true when the stored hash should be replaced with
// a PBKDF2 hash after a successful login.
//
// Verification waits for one of VerifyConcurrency slots. Waiting is the only
// effect of a flood: the result is never changed by it.
func Verify(password, stored string) (bool, bool) {
	verifySlots <- struct{}{}
	defer func() { <-verifySlots }()
	return verify(password, stored)
}

// dummyHash is a real PBKDF2 hash of a value no one knows. Verifying a
// missing account's attempt against it takes the same work as verifying an
// existing account, so response timing does not reveal which accounts exist.
var dummyHash = Encode("imail-timing-equalisation-not-a-password")

// VerifyDummy performs the same password work as Verify for an account that
// does not exist or is disabled, without ever accepting the attempt.
func VerifyDummy(password string) {
	Verify(password, dummyHash)
}

func verify(password, stored string) (bool, bool) {
	if len(password) > 1024 || len(stored) > 512 {
		return false, false
	}
	if strings.HasPrefix(stored, pbkdf2Prefix+"$") {
		parts := strings.Split(stored, "$")
		if len(parts) != 4 {
			return false, false
		}
		iterations, err := strconv.Atoi(parts[1])
		if err != nil || iterations <= 0 {
			return false, false
		}
		salt, err := base64.RawStdEncoding.DecodeString(parts[2])
		if err != nil || len(salt) == 0 {
			return false, false
		}
		want, err := base64.RawStdEncoding.DecodeString(parts[3])
		if err != nil || len(want) == 0 {
			return false, false
		}
		got := derive([]byte(password), salt, iterations, len(want))
		return subtle.ConstantTimeCompare(got, want) == 1, false
	}

	// Legacy databases used a fixed-salt double MD5. Verify it once so the
	// account can be upgraded on the next successful login.
	if len(stored) == 32 && subtle.ConstantTimeCompare([]byte(EncodeLegacy(password)), []byte(stored)) == 1 {
		return true, true
	}
	return false, false
}

// EncodeLegacy is kept only for verifying and migrating pre-PBKDF2 hashes.
func EncodeLegacy(password string) string {
	return Md5Encode(Md5Encode(password+"imail") + "imail2023")
}

func Md5Encode(str string) string {
	h := md5.New()
	h.Write([]byte(str))
	return hex.EncodeToString(h.Sum(nil))
}

func pbkdf2Key(password, salt []byte, iterations, keyLength int) []byte {
	hashLength := sha256.Size
	blockCount := (keyLength + hashLength - 1) / hashLength
	output := make([]byte, 0, blockCount*hashLength)

	for block := 1; block <= blockCount; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		var index [4]byte
		binary.BigEndian.PutUint32(index[:], uint32(block))
		mac.Write(index[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)

		for iteration := 1; iteration < iterations; iteration++ {
			mac.Reset()
			mac.Write(u)
			u = mac.Sum(nil)
			for i := range t {
				t[i] ^= u[i]
			}
		}
		output = append(output, t...)
	}
	return output[:keyLength]
}
