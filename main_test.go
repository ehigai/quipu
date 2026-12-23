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

func setupTestServer() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handler)
	mux.HandleFunc("/create", createHandler)
	mux.HandleFunc("/create/{domain}/{key}", createHandler)
	mux.HandleFunc("/create/{key}", createHandler)
	mux.HandleFunc("/count/{domain}/{key}", incrementHandler)
	mux.HandleFunc("/count/{key}", incrementHandler)
	mux.HandleFunc("/get/{domain}/{key}", getHandler)
	mux.HandleFunc("/get/{key}", getHandler)
	return mux
}

func TestHTTPHandlers(t *testing.T) {
	mux := setupTestServer()
	ts := httptest.NewServer(mux)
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

	// 2. Test Get on non-existent counter -> 404
	resp, err = http.Get(fmt.Sprintf("%s/get/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %v, status: %d", err, resp.StatusCode)
	}

	// 3. Test Create with JSON body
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

	// 4. Test Create duplicate -> 409 Conflict
	resp, err = http.Post(ts.URL+"/create", "application/json", bytes.NewBuffer(body))
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %v, status: %d", err, resp.StatusCode)
	}

	// 5. Test Get existing counter -> 200 OK
	resp, err = http.Get(fmt.Sprintf("%s/get/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %v, status: %d", err, resp.StatusCode)
	}
	var fetched cache.Counter
	json.NewDecoder(resp.Body).Decode(&fetched)
	if fetched.Value != 0 || fetched.AuthKey != "" {
		t.Fatalf("unexpected fetched counter data: %+v", fetched)
	}

	// 6. Test Increment -> 200 OK (value should be 1)
	resp, err = http.Get(fmt.Sprintf("%s/count/%s/%s", ts.URL, testDomain, testKey))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on increment, got %v, status: %d", err, resp.StatusCode)
	}
	var incremented cache.Counter
	json.NewDecoder(resp.Body).Decode(&incremented)
	if incremented.Value != 1 {
		t.Fatalf("expected incremented value 1, got %d", incremented.Value)
	}

	// 7. Test Increment with default domain
	defaultKey := fmt.Sprintf("default_hits_%d", time.Now().UnixNano())
	defaultRKey := utils.CreateRedisKey("default", defaultKey)
	t.Cleanup(func() {
		cache.Rdb.Del(ctx, defaultRKey)
	})

	// Create default domain counter via path
	resp, err = http.Get(fmt.Sprintf("%s/create/%s", ts.URL, defaultKey))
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
