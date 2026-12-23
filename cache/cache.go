package cache

import (
	"context"
	"counter/utils"
	"errors"

	"github.com/redis/go-redis/v9"
)

var (
	Rdb *redis.Client
	ctx context.Context

	ErrCounterNotFound = errors.New("counter not found")
	ErrCounterExists   = errors.New("counter already exists")
)

type Counter struct {
	Domain  string `json:"domain" redis:"domain"`
	Key     string `json:"key" redis:"key"`
	Value   int    `json:"value" redis:"value"`
	AuthKey string `json:"authKey,omitempty" redis:"authKey"`
}

func redisConnectionOptions() *redis.Options {
	return &redis.Options{
		Addr:     "localhost:6379",
		Password: "",
		DB:       0, // Use Default database
		Protocol: 2,
	}
}

func init() {
	Rdb = redis.NewClient(redisConnectionOptions())
	ctx = context.Background()
}

// CreateCounter creates a new counter hash in Redis if it does not already exist.
func CreateCounter(domain, key string) (Counter, error) {
	rk := utils.CreateRedisKey(domain, key)

	exists, err := Rdb.Exists(ctx, rk).Result()
	if err != nil {
		return Counter{}, err
	}
	if exists > 0 {
		return Counter{}, ErrCounterExists
	}

	c := Counter{
		Domain:  domain,
		Key:     key,
		Value:   0,
		AuthKey: utils.GenerateAuthKey(),
	}

	err = Rdb.HSet(ctx, rk, map[string]interface{}{
		"domain":  c.Domain,
		"key":     c.Key,
		"value":   c.Value,
		"authKey": c.AuthKey,
	}).Err()
	if err != nil {
		return Counter{}, err
	}

	return c, nil
}

// Get fetches the counter with the specified Redis key.
func Get(rk string) (Counter, error) {
	exists, err := Rdb.Exists(ctx, rk).Result()
	if err != nil {
		return Counter{}, err
	}
	if exists == 0 {
		return Counter{}, ErrCounterNotFound
	}

	var c Counter
	if err := Rdb.HGetAll(ctx, rk).Scan(&c); err != nil {
		return Counter{}, err
	}

	c.AuthKey = ""
	return c, nil
}

// Incr atomically increments the counter's value field by 1.
func Incr(rk string) (Counter, error) {
	exists, err := Rdb.Exists(ctx, rk).Result()
	if err != nil {
		return Counter{}, err
	}

	if exists == 0 {
		return Counter{}, ErrCounterNotFound
	}

	n, err := Rdb.HIncrBy(ctx, rk, "value", 1).Result()
	if err != nil {
		return Counter{}, err
	}

	var c Counter
	if err := Rdb.HGetAll(ctx, rk).Scan(&c); err != nil {
		return Counter{Value: int(n)}, nil
	}

	c.AuthKey = ""
	return c, nil
}

// IncrDomainAndKey increments a counter specified by domain and key.
func IncrDomainAndKey(domain, key string) (Counter, error) {
	return Incr(utils.CreateRedisKey(domain, key))
}
