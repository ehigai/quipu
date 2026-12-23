package main

import (
	"bytes"
	"context"
	"counter/cache"
	"counter/utils"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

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
	if got := listenAddr(); got != ":8080" {
		t.Fatalf("expected default :8080, got %q", got)
	}

	t.Setenv("PORT", "9090")
	if got := listenAddr(); got != ":9090" {
		t.Fatalf("expected :9090, got %q", got)
	}

	t.Setenv("PORT", ":9091")
	if got := listenAddr(); got != ":9091" {
		t.Fatalf("expected :9091, got %q", got)
	}
}
