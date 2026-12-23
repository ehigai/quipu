package utils

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGenerateAuthKey(t *testing.T) {
	key1 := GenerateAuthKey()
	key2 := GenerateAuthKey()

	if len(key1) != 32 {
		t.Fatalf("expected 32-character hex auth key, got %d chars: %s", len(key1), key1)
	}
	if key1 == key2 {
		t.Fatalf("expected distinct random auth keys, got duplicates: %s", key1)
	}
}

func TestHashAuthKey(t *testing.T) {
	raw := GenerateAuthKey()
	h1 := HashAuthKey(raw)
	h2 := HashAuthKey(raw)

	if len(h1) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex digest, got %d chars: %s", len(h1), h1)
	}
	if h1 == raw {
		t.Fatalf("expected hash to differ from plaintext auth key")
	}
	if h1 != h2 {
		t.Fatalf("expected deterministic hash, got %s vs %s", h1, h2)
	}
	if h1 == HashAuthKey(GenerateAuthKey()) {
		t.Fatalf("expected distinct hashes for distinct auth keys")
	}
}

func TestCreateRedisKey(t *testing.T) {
	key := CreateRedisKey("example.com", "page_views")
	expected := "counter:example.com:page_views"
	if key != expected {
		t.Fatalf("expected %q, got %q", expected, key)
	}
}

func TestGetDomainAndKey(t *testing.T) {
	t.Run("from query parameters", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/count?domain=mysite.com&key=hits", nil)
		domain, key := GetDomainAndKey(req)
		if domain != "mysite.com" || key != "hits" {
			t.Fatalf("expected domain=mysite.com key=hits, got domain=%s key=%s", domain, key)
		}
	})

	t.Run("default domain fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/count?key=hits", nil)
		domain, key := GetDomainAndKey(req)
		if domain != "default" || key != "hits" {
			t.Fatalf("expected domain=default key=hits, got domain=%s key=%s", domain, key)
		}
	})
}

func TestValidateDomainAndKey(t *testing.T) {
	if err := ValidateDomainAndKey("my-blog.example.com", "page_views-1.0"); err != nil {
		t.Fatalf("expected valid domain and key, got %v", err)
	}

	if err := ValidateDomainAndKey("bad:domain", "views"); !errors.Is(err, ErrInvalidDomain) {
		t.Fatalf("expected ErrInvalidDomain for colon in domain, got %v", err)
	}
	if err := ValidateDomainAndKey("example.com", "bad:key"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey for colon in key, got %v", err)
	}
	if err := ValidateDomainAndKey("example.com", ""); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey for empty key, got %v", err)
	}
	if err := ValidateDomainAndKey("example.com", "has space"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey for whitespace in key, got %v", err)
	}
	if err := ValidateDomainAndKey("example.com", strings.Repeat("a", MaxIdentifierLen+1)); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey for overlong key, got %v", err)
	}
	if err := ValidateDomainAndKey(strings.Repeat("d", MaxIdentifierLen+1), "views"); !errors.Is(err, ErrInvalidDomain) {
		t.Fatalf("expected ErrInvalidDomain for overlong domain, got %v", err)
	}
}
