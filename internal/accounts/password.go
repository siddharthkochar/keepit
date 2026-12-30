package accounts

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// Argon2id with 19 MiB and two passes (the OWASP minimum), which a Pi manages in
// well under a second. At most two run at once so that memory stays low.
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonLength  = 32
)

var hashing = make(chan struct{}, 2)

func argonKey(password string, salt []byte, time, memory uint32, threads uint8) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, time, memory, threads, argonLength)
}

func hashPassword(password string) (string, error) {
	if len(password) < 8 || len(password) > 200 {
		return "", ErrBadPassword
	}
	return hashSecret(password), nil
}

func hashSecret(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argonKey(password, salt, argonTime, argonMemory, argonThreads)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || len(password) > 200 {
		return false
	}
	var memory, passes uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil {
		return false
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[4])
	want, keyErr := base64.RawStdEncoding.DecodeString(parts[5])
	if saltErr != nil || keyErr != nil {
		return false
	}
	return subtle.ConstantTimeCompare(argonKey(password, salt, passes, memory, threads), want) == 1
}

var unknownUserHash = sync.OnceValue(func() string {
	hash, _ := hashPassword("no such user")
	return hash
})
