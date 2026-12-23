package cache

import (
	"counter/utils"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestCacheOperations(t *testing.T) {
	testDomain := "test.example.com"
	testKey := fmt.Sprintf("views_%d", time.Now().UnixNano())
	redisKey := utils.CreateRedisKey(testDomain, testKey)

	t.Cleanup(func() {
		Rdb.Del(ctx, redisKey)
	})

	// 1. Verify Get on non-existent key returns ErrCounterNotFound
	_, err := Get(redisKey)
	if !errors.Is(err, ErrCounterNotFound) {
		t.Fatalf("expected ErrCounterNotFound, got: %v", err)
	}

	// 2. Verify Incr on non-existent key returns ErrCounterNotFound
	_, err = Incr(redisKey)
	if !errors.Is(err, ErrCounterNotFound) {
		t.Fatalf("expected ErrCounterNotFound, got: %v", err)
	}

	// 3. Create counter
	counter, err := CreateCounter(testDomain, testKey)
	if err != nil {
		t.Fatalf("failed to create counter: %v", err)
	}
	if counter.Domain != testDomain || counter.Key != testKey {
		t.Fatalf("unexpected counter metadata: %+v", counter)
	}
	if counter.Value != 0 {
		t.Fatalf("expected initial value 0, got %d", counter.Value)
	}
	if counter.AuthKey == "" {
		t.Fatalf("expected non-empty auth key on creation")
	}

	// 4. Duplicate CreateCounter should return ErrCounterExists
	_, err = CreateCounter(testDomain, testKey)
	if !errors.Is(err, ErrCounterExists) {
		t.Fatalf("expected ErrCounterExists on duplicate creation, got: %v", err)
	}

	// 5. Get should retrieve counter and not expose AuthKey
	fetched, err := Get(redisKey)
	if err != nil {
		t.Fatalf("failed to get counter: %v", err)
	}
	if fetched.Value != 0 {
		t.Fatalf("expected value 0, got %d", fetched.Value)
	}
	if fetched.AuthKey != "" {
		t.Fatalf("expected empty authKey in public Get, got %s", fetched.AuthKey)
	}

	// 6. Incr should atomically increment value to 1
	incremented, err := Incr(redisKey)
	if err != nil {
		t.Fatalf("failed to increment counter: %v", err)
	}
	if incremented.Value != 1 {
		t.Fatalf("expected value 1 after increment, got %d", incremented.Value)
	}
	if incremented.AuthKey != "" {
		t.Fatalf("expected empty authKey in public Incr, got %s", incremented.AuthKey)
	}

	// 7. IncrDomainAndKey should increment again to 2
	incrementedAgain, err := IncrDomainAndKey(testDomain, testKey)
	if err != nil {
		t.Fatalf("failed to increment domain and key: %v", err)
	}
	if incrementedAgain.Value != 2 {
		t.Fatalf("expected value 2, got %d", incrementedAgain.Value)
	}
}
