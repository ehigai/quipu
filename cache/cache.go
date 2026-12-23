package cache

import (
	"context"
	"counter/utils"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/redis/go-redis/v9"
)

var (
	Rdb *redis.Client
	ctx context.Context

	ErrCounterNotFound = errors.New("counter not found")
	ErrCounterExists   = errors.New("counter already exists")
	ErrUnauthorized    = errors.New("invalid auth key")

	createCounterScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 1 then
	return 0
end
redis.call("HSET", KEYS[1],
	"domain", ARGV[1],
	"key", ARGV[2],
	"value", ARGV[3],
	"authKeyHash", ARGV[4]
)
return 1
`)

	getCounterScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then
	return false
end
return redis.call("HMGET", KEYS[1], "domain", "key", "value")
`)

	incrCounterScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then
	return false
end
local val = redis.call("HINCRBY", KEYS[1], "value", 1)
local meta = redis.call("HMGET", KEYS[1], "domain", "key")
return { meta[1], meta[2], val }
`)

	resetCounterScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then
	return false
end
local stored = redis.call("HGET", KEYS[1], "authKeyHash")
if stored ~= ARGV[1] then
	return 0
end
redis.call("HSET", KEYS[1], "value", 0)
return redis.call("HMGET", KEYS[1], "domain", "key", "value")
`)

	deleteCounterScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 0 then
	return false
end
local stored = redis.call("HGET", KEYS[1], "authKeyHash")
if stored ~= ARGV[1] then
	return 0
end
redis.call("DEL", KEYS[1])
return 1
`)
)

type Counter struct {
	Domain  string `json:"domain" redis:"domain"`
	Key     string `json:"key" redis:"key"`
	Value   int    `json:"value" redis:"value"`
	AuthKey string `json:"authKey,omitempty" redis:"authKey"`
}

func redisAddr() string {
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		return addr
	}
	return "localhost:6379"
}

func redisConnectionOptions() *redis.Options {
	if rawURL := os.Getenv("REDIS_URL"); rawURL != "" {
		if opts, err := redis.ParseURL(rawURL); err == nil {
			opts.Protocol = 2
			return opts
		}
	}

	db := 0
	if rawDB := os.Getenv("REDIS_DB"); rawDB != "" {
		if parsed, err := strconv.Atoi(rawDB); err == nil && parsed >= 0 {
			db = parsed
		}
	}

	return &redis.Options{
		Addr:     redisAddr(),
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       db,
		Protocol: 2,
	}
}

// Ping checks connectivity to Redis.
func Ping(pingCtx context.Context) error {
	return Rdb.Ping(pingCtx).Err()
}

func init() {
	Rdb = redis.NewClient(redisConnectionOptions())
	ctx = context.Background()
}

func parseCounter(vals []interface{}) (Counter, error) {
	if len(vals) != 3 {
		return Counter{}, fmt.Errorf("unexpected counter field count: %d", len(vals))
	}

	domain, ok := vals[0].(string)
	if !ok {
		return Counter{}, errors.New("invalid counter domain field")
	}

	key, ok := vals[1].(string)
	if !ok {
		return Counter{}, errors.New("invalid counter key field")
	}

	var value int
	switch v := vals[2].(type) {
	case int64:
		value = int(v)
	case string:
		parsed, err := strconv.Atoi(v)
		if err != nil {
			return Counter{}, fmt.Errorf("invalid counter value field: %w", err)
		}
		value = parsed
	default:
		return Counter{}, errors.New("invalid counter value field")
	}

	return Counter{
		Domain: domain,
		Key:    key,
		Value:  value,
	}, nil
}

// CreateCounter atomically creates a new counter hash in Redis if it does not already exist.
func CreateCounter(domain, key string) (Counter, error) {
	if err := utils.ValidateDomainAndKey(domain, key); err != nil {
		return Counter{}, err
	}

	rk := utils.CreateRedisKey(domain, key)

	c := Counter{
		Domain:  domain,
		Key:     key,
		Value:   0,
		AuthKey: utils.GenerateAuthKey(),
	}

	authKeyHash := utils.HashAuthKey(c.AuthKey)
	created, err := createCounterScript.Run(ctx, Rdb, []string{rk}, c.Domain, c.Key, c.Value, authKeyHash).Int64()
	if err != nil {
		return Counter{}, err
	}
	if created == 0 {
		return Counter{}, ErrCounterExists
	}

	return c, nil
}

// Get atomically fetches the public fields of the counter with the specified Redis key.
func Get(rk string) (Counter, error) {
	vals, err := getCounterScript.Run(ctx, Rdb, []string{rk}).Slice()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return Counter{}, ErrCounterNotFound
		}
		return Counter{}, err
	}

	return parseCounter(vals)
}

// Incr atomically increments the counter's value field by 1 and returns its public fields.
func Incr(rk string) (Counter, error) {
	vals, err := incrCounterScript.Run(ctx, Rdb, []string{rk}).Slice()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return Counter{}, ErrCounterNotFound
		}
		return Counter{}, err
	}

	return parseCounter(vals)
}

// IncrDomainAndKey increments a counter specified by domain and key.
func IncrDomainAndKey(domain, key string) (Counter, error) {
	return Incr(utils.CreateRedisKey(domain, key))
}

// Reset atomically resets a counter's value to 0 if the provided auth key matches.
func Reset(rk, authKey string) (Counter, error) {
	if authKey == "" {
		return Counter{}, ErrUnauthorized
	}

	res, err := resetCounterScript.Run(ctx, Rdb, []string{rk}, utils.HashAuthKey(authKey)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return Counter{}, ErrCounterNotFound
		}
		return Counter{}, err
	}

	switch v := res.(type) {
	case int64:
		if v == 0 {
			return Counter{}, ErrUnauthorized
		}
		return Counter{}, fmt.Errorf("unexpected reset result: %d", v)
	case []interface{}:
		return parseCounter(v)
	default:
		return Counter{}, fmt.Errorf("unexpected reset result type: %T", res)
	}
}

// Delete atomically deletes a counter if the provided auth key matches.
func Delete(rk, authKey string) error {
	if authKey == "" {
		return ErrUnauthorized
	}

	deleted, err := deleteCounterScript.Run(ctx, Rdb, []string{rk}, utils.HashAuthKey(authKey)).Int64()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return ErrCounterNotFound
		}
		return err
	}
	if deleted == 0 {
		return ErrUnauthorized
	}

	return nil
}
