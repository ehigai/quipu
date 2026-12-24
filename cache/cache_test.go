package cache

import (
	"errors"
	"fmt"
	"os"
	"quipu/utils"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("REDIS_URL") == "" && os.Getenv("REDIS_ADDR") == "" {
		_ = os.Setenv("REDIS_ADDR", "localhost:6379")
		_ = os.Setenv("REDIS_PASSWORD", "")
		_ = os.Setenv("REDIS_DB", "0")
	}
	if err := Init(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize Redis for tests: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = Rdb.Close()
	os.Exit(code)
}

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

func TestConcurrentCreateCounter(t *testing.T) {
	testDomain := "concurrent-create.example.com"
	testKey := fmt.Sprintf("views_%d", time.Now().UnixNano())
	redisKey := utils.CreateRedisKey(testDomain, testKey)

	t.Cleanup(func() {
		Rdb.Del(ctx, redisKey)
	})

	const workers = 20
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded []Counter
		conflicts int
		otherErrs []error
	)

	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c, err := CreateCounter(testDomain, testKey)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded = append(succeeded, c)
			case errors.Is(err, ErrCounterExists):
				conflicts++
			default:
				otherErrs = append(otherErrs, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if len(otherErrs) > 0 {
		t.Fatalf("unexpected errors during concurrent create: %v", otherErrs)
	}
	if len(succeeded) != 1 {
		t.Fatalf("expected exactly 1 successful create, got %d", len(succeeded))
	}
	if conflicts != workers-1 {
		t.Fatalf("expected %d conflicts, got %d", workers-1, conflicts)
	}

	storedPlain, err := Rdb.HExists(ctx, redisKey, "authKey").Result()
	if err != nil {
		t.Fatalf("failed to check plaintext authKey field: %v", err)
	}
	if storedPlain {
		t.Fatalf("expected plaintext authKey field not to be stored in Redis")
	}

	storedAuthKeyHash, err := Rdb.HGet(ctx, redisKey, "authKeyHash").Result()
	if err != nil {
		t.Fatalf("failed to read stored authKeyHash: %v", err)
	}
	expectedHash := utils.HashAuthKey(succeeded[0].AuthKey)
	if storedAuthKeyHash != expectedHash {
		t.Fatalf("stored authKeyHash %q does not match winner hash %q", storedAuthKeyHash, expectedHash)
	}
}

func TestConcurrentIncr(t *testing.T) {
	testDomain := "concurrent-incr.example.com"
	testKey := fmt.Sprintf("views_%d", time.Now().UnixNano())
	redisKey := utils.CreateRedisKey(testDomain, testKey)

	t.Cleanup(func() {
		Rdb.Del(ctx, redisKey)
	})

	if _, err := CreateCounter(testDomain, testKey); err != nil {
		t.Fatalf("failed to create counter: %v", err)
	}

	const workers = 50
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		seen      = make(map[int]bool, workers)
		otherErrs []error
	)

	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c, err := Incr(redisKey)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				otherErrs = append(otherErrs, err)
				return
			}
			if c.Domain != testDomain || c.Key != testKey || c.AuthKey != "" {
				otherErrs = append(otherErrs, fmt.Errorf("unexpected counter fields: %+v", c))
				return
			}
			if seen[c.Value] {
				otherErrs = append(otherErrs, fmt.Errorf("duplicate increment value: %d", c.Value))
				return
			}
			seen[c.Value] = true
		}()
	}
	close(start)
	wg.Wait()

	if len(otherErrs) > 0 {
		t.Fatalf("unexpected errors during concurrent incr: %v", otherErrs)
	}
	if len(seen) != workers {
		t.Fatalf("expected %d distinct values, got %d", workers, len(seen))
	}

	final, err := Get(redisKey)
	if err != nil {
		t.Fatalf("failed to get final counter value: %v", err)
	}
	if final.Value != workers {
		t.Fatalf("expected final value %d, got %d", workers, final.Value)
	}
}

func TestIncrMissingDoesNotCreateKey(t *testing.T) {
	redisKey := utils.CreateRedisKey("missing.example.com", fmt.Sprintf("views_%d", time.Now().UnixNano()))

	if _, err := Incr(redisKey); !errors.Is(err, ErrCounterNotFound) {
		t.Fatalf("expected ErrCounterNotFound, got %v", err)
	}

	exists, err := Rdb.Exists(ctx, redisKey).Result()
	if err != nil {
		t.Fatalf("failed to check key existence: %v", err)
	}
	if exists != 0 {
		t.Fatalf("expected missing key to stay absent, exists=%d", exists)
	}
}

func TestResetAndDelete(t *testing.T) {
	testDomain := "manage.example.com"
	testKey := fmt.Sprintf("views_%d", time.Now().UnixNano())
	redisKey := utils.CreateRedisKey(testDomain, testKey)

	t.Cleanup(func() {
		Rdb.Del(ctx, redisKey)
	})

	// Missing counter returns ErrCounterNotFound
	if _, err := Reset(redisKey, "some-key"); !errors.Is(err, ErrCounterNotFound) {
		t.Fatalf("expected ErrCounterNotFound on reset, got %v", err)
	}
	if err := Delete(redisKey, "some-key"); !errors.Is(err, ErrCounterNotFound) {
		t.Fatalf("expected ErrCounterNotFound on delete, got %v", err)
	}

	created, err := CreateCounter(testDomain, testKey)
	if err != nil {
		t.Fatalf("failed to create counter: %v", err)
	}
	if _, err := Incr(redisKey); err != nil {
		t.Fatalf("failed to increment counter: %v", err)
	}

	// Empty or wrong auth key fails with ErrUnauthorized
	if _, err := Reset(redisKey, ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on empty reset key, got %v", err)
	}
	if _, err := Reset(redisKey, "wrong-key"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on wrong reset key, got %v", err)
	}
	if err := Delete(redisKey, ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on empty delete key, got %v", err)
	}
	if err := Delete(redisKey, "wrong-key"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on wrong delete key, got %v", err)
	}

	// Passing the stored SHA-256 hash itself must also be rejected
	storedHash := utils.HashAuthKey(created.AuthKey)
	if _, err := Reset(redisKey, storedHash); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized when passing stored hash to reset, got %v", err)
	}
	if err := Delete(redisKey, storedHash); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized when passing stored hash to delete, got %v", err)
	}

	// Valid auth key resets value to 0 and keeps metadata intact
	reset, err := Reset(redisKey, created.AuthKey)
	if err != nil {
		t.Fatalf("failed to reset counter: %v", err)
	}
	if reset.Domain != testDomain || reset.Key != testKey || reset.Value != 0 || reset.AuthKey != "" {
		t.Fatalf("unexpected reset counter: %+v", reset)
	}

	// Auth key is preserved after reset, so subsequent delete succeeds
	if err := Delete(redisKey, created.AuthKey); err != nil {
		t.Fatalf("failed to delete counter: %v", err)
	}
	if _, err := Get(redisKey); !errors.Is(err, ErrCounterNotFound) {
		t.Fatalf("expected ErrCounterNotFound after delete, got %v", err)
	}
}

func TestRedisAddrEnv(t *testing.T) {
	t.Setenv("REDIS_ADDR", "")
	if _, err := redisAddr(); err == nil {
		t.Fatal("expected error when REDIS_ADDR is empty")
	}

	t.Setenv("REDIS_ADDR", "redis:6380")
	got, err := redisAddr()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "redis:6380" {
		t.Fatalf("expected REDIS_ADDR redis:6380, got %q", got)
	}
}

func TestRedisConnectionOptionsEnv(t *testing.T) {
	t.Run("missing fields fail", func(t *testing.T) {
		t.Setenv("REDIS_URL", "")
		if err := os.Unsetenv("REDIS_ADDR"); err != nil {
			t.Fatal(err)
		}
		if err := os.Unsetenv("REDIS_PASSWORD"); err != nil {
			t.Fatal(err)
		}
		if err := os.Unsetenv("REDIS_DB"); err != nil {
			t.Fatal(err)
		}

		if _, err := redisConnectionOptions(); err == nil {
			t.Fatal("expected error when required Redis env vars are missing")
		}
	})

	t.Run("invalid REDIS_URL fails", func(t *testing.T) {
		t.Setenv("REDIS_URL", "not-a-valid-url")
		if _, err := redisConnectionOptions(); err == nil {
			t.Fatal("expected error for invalid REDIS_URL")
		}
	})

	t.Run("invalid REDIS_DB fails", func(t *testing.T) {
		t.Setenv("REDIS_URL", "")
		t.Setenv("REDIS_ADDR", "redis.internal:6380")
		t.Setenv("REDIS_PASSWORD", "")
		t.Setenv("REDIS_DB", "abc")
		if _, err := redisConnectionOptions(); err == nil {
			t.Fatal("expected error for invalid REDIS_DB")
		}
	})

	t.Run("explicit fields", func(t *testing.T) {
		t.Setenv("REDIS_URL", "")
		t.Setenv("REDIS_ADDR", "redis.internal:6380")
		t.Setenv("REDIS_PASSWORD", "secret")
		t.Setenv("REDIS_DB", "2")

		opts, err := redisConnectionOptions()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if opts.Addr != "redis.internal:6380" || opts.Password != "secret" || opts.DB != 2 {
			t.Fatalf("unexpected options: addr=%q password=%q db=%d", opts.Addr, opts.Password, opts.DB)
		}
	})

	t.Run("empty REDIS_PASSWORD allowed when explicitly set", func(t *testing.T) {
		t.Setenv("REDIS_URL", "")
		t.Setenv("REDIS_ADDR", "localhost:6379")
		t.Setenv("REDIS_PASSWORD", "")
		t.Setenv("REDIS_DB", "0")

		opts, err := redisConnectionOptions()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if opts.Password != "" {
			t.Fatalf("expected empty password, got %q", opts.Password)
		}
	})

	t.Run("REDIS_URL overrides fields", func(t *testing.T) {
		t.Setenv("REDIS_URL", "redis://:pass@cache.example.com:6381/3")
		opts, err := redisConnectionOptions()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if opts.Addr != "cache.example.com:6381" || opts.Password != "pass" || opts.DB != 3 {
			t.Fatalf("unexpected URL options: addr=%q password=%q db=%d", opts.Addr, opts.Password, opts.DB)
		}
	})
}

func TestCreateCounterValidation(t *testing.T) {
	if _, err := CreateCounter("bad:domain", "views"); !errors.Is(err, utils.ErrInvalidDomain) {
		t.Fatalf("expected ErrInvalidDomain, got %v", err)
	}
	if _, err := CreateCounter("example.com", "bad:key"); !errors.Is(err, utils.ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
}

func TestPing(t *testing.T) {
	if err := Ping(ctx); err != nil {
		t.Fatalf("expected Redis ping to succeed, got %v", err)
	}
}
