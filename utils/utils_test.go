package utils

import (
	"net/http"
	"net/http/httptest"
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
