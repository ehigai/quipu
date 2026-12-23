package utils

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"
)

func GenerateAuthKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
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
