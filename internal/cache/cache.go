// Package cache keeps the already uploaded files in Redis (port of
// utils/redis.py): key = the file name, value = its Google Drive id, expiring
// after REDIS_TTL seconds. Same keys and values as the Python version, so an
// existing Redis volume keeps working after the upgrade.
package cache

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/redis/go-redis/v9"

	"storage-bridge/internal/logger"
	"storage-bridge/internal/utils"
)

// Cache wraps the Redis client.
type Cache struct {
	rdb *redis.Client
	ttl time.Duration
}

// FromEnv reads REDIS_HOST, REDIS_PORT and REDIS_TTL (db 0, like before).
func FromEnv() *Cache {
	addr := net.JoinHostPort(utils.GetEnv("REDIS_HOST", "localhost"), utils.GetEnv("REDIS_PORT", "6379"))
	return &Cache{
		// Protocol 2: the deployed server is a redis 6, no RESP3 handshake needed.
		rdb: redis.NewClient(&redis.Options{Addr: addr, DB: 0, Protocol: 2}),
		ttl: time.Duration(utils.GetEnvInt("REDIS_TTL", 2678400)) * time.Second,
	}
}

// New builds the cache on an existing client (tests).
func New(rdb *redis.Client, ttl time.Duration) *Cache { return &Cache{rdb: rdb, ttl: ttl} }

// Get returns the Drive id stored for key, "" when absent.
func (c *Cache) Get(ctx context.Context, key string) (string, error) {
	logger.Quiet(ctx, "DEBUG", "[redis][get] accessing key", "key", key)
	v, err := c.rdb.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return v, err
}

// Set stores the Drive id of key with the TTL.
func (c *Cache) Set(ctx context.Context, key, value string) error {
	logger.Quiet(ctx, "INFO", "[redis][set] storing key", "key", key, "value", value, "ttl", int(c.ttl.Seconds()))
	return c.rdb.Set(ctx, key, value, c.ttl).Err()
}

// Ping checks the connection.
func (c *Cache) Ping(ctx context.Context) error { return c.rdb.Ping(ctx).Err() }

// Close closes the client.
func (c *Cache) Close() error { return c.rdb.Close() }
