package utils

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"
)

const MaxIdentifierLen = 128

var (
	identifierPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	ErrInvalidDomain  = errors.New("invalid domain: must be 1-128 chars of letters, digits, '.', '_', or '-'")
	ErrInvalidKey     = errors.New("invalid key: must be 1-128 chars of letters, digits, '.', '_', or '-'")
)

func ValidateIdentifier(s string) bool {
	return len(s) >= 1 && len(s) <= MaxIdentifierLen && identifierPattern.MatchString(s)
}

func ValidateDomainAndKey(domain, key string) error {
	if !ValidateIdentifier(key) {
		return ErrInvalidKey
	}
	if !ValidateIdentifier(domain) {
		return ErrInvalidDomain
	}
	return nil
}

func GenerateAuthKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func HashAuthKey(authKey string) string {
	sum := sha256.Sum256([]byte(authKey))
	return hex.EncodeToString(sum[:])
}

func GetDomainAndKey(r *http.Request) (string, string) {
	key := r.PathValue("key")
	domain := r.PathValue("domain")

	if key == "" {
		key = r.URL.Query().Get("key")
	}
	if domain == "" {
		domain = r.URL.Query().Get("domain")
	}

	// If there's no domain
	if domain == "" {
		domain = "default"
	}

	return domain, key
}

func CreateRedisKey(domain, key string) string {
	return fmt.Sprintf("counter:%s:%s", domain, key)
}
