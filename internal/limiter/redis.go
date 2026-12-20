package limiter

import (
	"context"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type Limiter struct {
	Client *redis.Client
}

func New(redisAddress string) *Limiter {
	client := redis.NewClient(&redis.Options{
		Addr: redisAddress,
	})

	return &Limiter{
		Client: client,
	}
}

var tokenBucketScript = redis.NewScript(`
	local key = KEYS[1]
	local capacity = tonumber(ARGV[1])
	local refill_rate = tonumber(ARGV[2])
	local cost = tonumber(ARGV[3])
	local now = tonumber(ARGV[4])

	local state = redis.call("HMGET", key, "tokens", "timestamp")
	local tokens = tonumber(state[1])
	local last = tonumber(state[2])

	if tokens == nil then
		tokens = capacity
		last = now
	end

	local elapsed = math.max(0, now - last)
	tokens = math.min(
		capacity,
		tokens + elapsed * refill_rate
	)

	if tokens < cost then
		redis.call("HMSET", key, "tokens", tokens, "timestamp", now)
		redis.call("EXPIRE", key, 3600)
		return 0
	end

	tokens = tokens - cost
	redis.call("HMSET", key, "tokens", tokens, "timestamp", now)
	redis.call("EXPIRE", key, 3600)
	return 1
`)

func (l *Limiter) Allow(ctx context.Context, tenant string, tokens int64, capacity int64) (bool, error) {
	now := time.Now().Unix()
	refillRate := float64(capacity) / 60.0

	result, err := tokenBucketScript.Run(ctx,
		l.Client,
		[]string{"tenant:" + tenant},
		capacity,
		strconv.FormatFloat(refillRate, 'f', 6, 64),
		tokens,
		now,
	).Int()
	if err != nil {
		return false, err
	}

	return result == 1, nil
}
