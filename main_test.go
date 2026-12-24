package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"quipu/cache"
	"quipu/utils"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("REDIS_URL") == "" && os.Getenv("REDIS_ADDR") == "" {
		_ = os.Setenv("REDIS_ADDR", "localhost:6379")
		_ = os.Setenv("REDIS_PASSWORD", "")
		_ = os.Setenv("REDIS_DB", "0")
	}
	if err := cache.Init(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize Redis for tests: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = cache.Rdb.Close()
	os.Exit(code)
}

func TestHTTPHandlers(t *testing.T) {
	ts := httptest.NewServer(newMux())
	defer ts.Close()

	ctx := context.Background()
	testDomain := "apiroute.com"
	testKey := fmt.Sprintf("hits_%d", time.Now().UnixNano())
	rKey := utils.CreateRedisKey(testDomain, testKey)
	t.Cleanup(func() {
		cache.Rdb.Del(ctx, rKey)
	})

	// 1. Test root greeting
	resp, err := http.Get(ts.URL + "/")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for /, got %v, status: %d", err, resp.StatusCode)
	}

	// 2. Test GET on /create is rejected with 405 Method Not Allowed
	resp, err = http.Get(fmt.Sprintf("%s/create/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed for GET /create, got %v, status: %d", err, resp.StatusCode)
	}

	// 3. Test malformed JSON body returns 400 Bad Request
	resp, err = http.Post(ts.URL+"/create", "application/json", bytes.NewBufferString("{bad json"))
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for malformed JSON, got %v, status: %d", err, resp.StatusCode)
	}

	// 4. Test Get on non-existent counter -> 404
	resp, err = http.Get(fmt.Sprintf("%s/get/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %v, status: %d", err, resp.StatusCode)
	}

	// 5. Test Create with JSON body
	body, _ := json.Marshal(CreateRequest{
		Domain: testDomain,
		Key:    testKey,
	})
	resp, err = http.Post(ts.URL+"/create", "application/json", bytes.NewBuffer(body))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %v, status: %d", err, resp.StatusCode)
	}
	var created cache.Counter
	json.NewDecoder(resp.Body).Decode(&created)
	if created.Domain != testDomain || created.Key != testKey || created.Value != 0 || created.AuthKey == "" {
		t.Fatalf("unexpected created counter data: %+v", created)
	}

	// 6. Test Create duplicate -> 409 Conflict
	resp, err = http.Post(ts.URL+"/create", "application/json", bytes.NewBuffer(body))
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %v, status: %d", err, resp.StatusCode)
	}

	// 7. Test Get existing counter -> 200 OK
	resp, err = http.Get(fmt.Sprintf("%s/get/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %v, status: %d", err, resp.StatusCode)
	}
	var fetched cache.Counter
	json.NewDecoder(resp.Body).Decode(&fetched)
	if fetched.Value != 0 || fetched.AuthKey != "" {
		t.Fatalf("unexpected fetched counter data: %+v", fetched)
	}

	// 8. Test Increment -> 200 OK (value should be 1)
	resp, err = http.Get(fmt.Sprintf("%s/count/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on increment, got %v, status: %d", err, resp.StatusCode)
	}
	var incremented cache.Counter
	json.NewDecoder(resp.Body).Decode(&incremented)
	if incremented.Value != 1 {
		t.Fatalf("expected incremented value 1, got %d", incremented.Value)
	}

	// 9. Test Reset auth checks and success
	resetURL := fmt.Sprintf("%s/reset/%s/%s", ts.URL, testDomain, testKey)
	resp, err = http.Post(resetURL, "", nil)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized on reset without key, got %v, status: %d", err, resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPost, resetURL, nil)
	req.Header.Set("X-Auth-Key", "wrong-key")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on reset with wrong key, got %v, status: %d", err, resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, resetURL, nil)
	req.Header.Set("X-Auth-Key", created.AuthKey)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on reset with valid key, got %v, status: %d", err, resp.StatusCode)
	}
	var resetCounter cache.Counter
	json.NewDecoder(resp.Body).Decode(&resetCounter)
	if resetCounter.Value != 0 || resetCounter.AuthKey != "" {
		t.Fatalf("unexpected reset counter data: %+v", resetCounter)
	}

	// 10. Test Delete auth checks and success via Authorization Bearer
	deleteURL := fmt.Sprintf("%s/delete/%s/%s", ts.URL, testDomain, testKey)
	req, _ = http.NewRequest(http.MethodDelete, deleteURL, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized on delete without key, got %v, status: %d", err, resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodDelete, deleteURL, nil)
	req.Header.Set("Authorization", "Bearer wrong-key")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on delete with wrong key, got %v, status: %d", err, resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodDelete, deleteURL, nil)
	req.Header.Set("Authorization", "Bearer "+created.AuthKey)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on delete with valid Bearer token, got %v, status: %d", err, resp.StatusCode)
	}

	resp, err = http.Get(fmt.Sprintf("%s/get/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found after delete, got %v, status: %d", err, resp.StatusCode)
	}

	// 11. Test Increment with default domain
	defaultKey := fmt.Sprintf("default_hits_%d", time.Now().UnixNano())
	defaultRKey := utils.CreateRedisKey("default", defaultKey)
	t.Cleanup(func() {
		cache.Rdb.Del(ctx, defaultRKey)
	})

	// Create default domain counter via POST path
	resp, err = http.Post(fmt.Sprintf("%s/create/%s", ts.URL, defaultKey), "", nil)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created for default counter, got status: %d", resp.StatusCode)
	}

	// Increment default counter via /count/{key}
	resp, err = http.Get(fmt.Sprintf("%s/count/%s", ts.URL, defaultKey))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for /count/{key}, got status: %d", resp.StatusCode)
	}
	var defaultIncr cache.Counter
	json.NewDecoder(resp.Body).Decode(&defaultIncr)
	if defaultIncr.Domain != "default" || defaultIncr.Value != 1 {
		t.Fatalf("unexpected default increment result: %+v", defaultIncr)
	}
}

func TestListenAddrEnv(t *testing.T) {
	t.Setenv("PORT", "")
	if _, err := listenAddr(); err == nil {
		t.Fatal("expected error when PORT is empty")
	}

	t.Setenv("PORT", "9090")
	got, err := listenAddr()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != ":9090" {
		t.Fatalf("expected :9090, got %q", got)
	}

	t.Setenv("PORT", ":9091")
	got, err = listenAddr()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != ":9091" {
		t.Fatalf("expected :9091, got %q", got)
	}
}

func TestHealthz(t *testing.T) {
	ts := httptest.NewServer(newHandler([]string{"*"}))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for /healthz, got %v, status: %d", err, resp.StatusCode)
	}
}

func TestCreateRejectsInvalidIdentifiers(t *testing.T) {
	ts := httptest.NewServer(newHandler([]string{"*"}))
	defer ts.Close()

	body, _ := json.Marshal(CreateRequest{
		Domain: "bad:domain",
		Key:    "views",
	})
	resp, err := http.Post(ts.URL+"/create", "application/json", bytes.NewBuffer(body))
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid domain, got %v, status: %d", err, resp.StatusCode)
	}

	body, _ = json.Marshal(CreateRequest{
		Domain: "example.com",
		Key:    "bad:key",
	})
	resp, err = http.Post(ts.URL+"/create", "application/json", bytes.NewBuffer(body))
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid key, got %v, status: %d", err, resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/get/bad:domain/views")
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid get domain, got %v, status: %d", err, resp.StatusCode)
	}
}

func TestCreateJSONDefaultDomain(t *testing.T) {
	ts := httptest.NewServer(newHandler([]string{"*"}))
	defer ts.Close()

	key := fmt.Sprintf("json_default_%d", time.Now().UnixNano())
	rKey := utils.CreateRedisKey("default", key)
	t.Cleanup(func() {
		cache.Rdb.Del(context.Background(), rKey)
	})

	body, _ := json.Marshal(CreateRequest{Key: key})
	resp, err := http.Post(ts.URL+"/create", "application/json", bytes.NewBuffer(body))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %v, status: %d", err, resp.StatusCode)
	}
	var created cache.Counter
	json.NewDecoder(resp.Body).Decode(&created)
	if created.Domain != "default" || created.Key != key {
		t.Fatalf("unexpected counter: %+v", created)
	}
}

func TestCORS(t *testing.T) {
	t.Run("default allows all origins", func(t *testing.T) {
		handler := withCORS(newMux(), []string{"*"})
		req := httptest.NewRequest(http.MethodOptions, "/count/views", nil)
		req.Header.Set("Origin", "https://any-site.example")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected 204 No Content on preflight, got %d", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("expected Access-Control-Allow-Origin '*', got %q", got)
		}
	})

	t.Run("allowlist permits configured origin and blocks others", func(t *testing.T) {
		handler := withCORS(newMux(), []string{"https://allowed.example"})

		okReq := httptest.NewRequest(http.MethodOptions, "/get/views", nil)
		okReq.Header.Set("Origin", "https://allowed.example")
		okRec := httptest.NewRecorder()
		handler.ServeHTTP(okRec, okReq)
		if got := okRec.Header().Get("Access-Control-Allow-Origin"); got != "https://allowed.example" {
			t.Fatalf("expected echoed allowed origin, got %q", got)
		}
		if got := okRec.Header().Get("Vary"); got != "Origin" {
			t.Fatalf("expected Vary: Origin, got %q", got)
		}

		badReq := httptest.NewRequest(http.MethodOptions, "/get/views", nil)
		badReq.Header.Set("Origin", "https://blocked.example")
		badRec := httptest.NewRecorder()
		handler.ServeHTTP(badRec, badReq)
		if got := badRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no Access-Control-Allow-Origin for blocked origin, got %q", got)
		}
	})
}

func TestParseAllowedOriginsEnv(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	if _, err := parseAllowedOrigins(); err == nil {
		t.Fatal("expected error when CORS_ALLOWED_ORIGINS is empty")
	}

	t.Setenv("CORS_ALLOWED_ORIGINS", " , , ")
	if _, err := parseAllowedOrigins(); err == nil {
		t.Fatal("expected error when CORS_ALLOWED_ORIGINS has no non-empty origins")
	}

	t.Setenv("CORS_ALLOWED_ORIGINS", " https://a.example , https://b.example ")
	got, err := parseAllowedOrigins()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0] != "https://a.example" || got[1] != "https://b.example" {
		t.Fatalf("unexpected parsed origins: %v", got)
	}
}
