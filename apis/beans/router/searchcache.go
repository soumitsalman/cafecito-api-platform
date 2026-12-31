package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"strconv"
	"time"

	"github.com/gomodule/redigo/redis"
)

// Search writes one finished JSON document. CachePage appends concurrent
// misses to an existing value and could replay earlier failed 200s.
// Limit each in-memory store to 512 * 64 KiB of Search payloads. A bucket
// collision is only an eviction: the full raw-URI digest must match on read.
const (
	SEARCH_CACHE_SLOTS       = 512
	SEARCH_CACHE_ENTRY_BYTES = 64 << 10
	SEARCH_CACHE_IO          = 100 * time.Millisecond
)

type searchCacheKey [sha256.Size]byte

func (k searchCacheKey) slot() string {
	return "beans:search:v2:" + strconv.Itoa(int(binary.BigEndian.Uint16(k[:]))%SEARCH_CACHE_SLOTS)
}

func (config *Configuration) searchCacheRead(ctx context.Context, key searchCacheKey) []byte {
	cache := config.search_cache
	if cache == nil || cache.Store == nil {
		return nil
	}
	var value []byte
	var err error
	if cache.Path == "" {
		err = cache.Store.Get(key.slot(), &value)
	} else {
		value, err = redis.Bytes(searchRedis(ctx, cache.Path, "GET", key.slot()))
	}
	if err != nil || !bytes.HasPrefix(value, key[:]) {
		return nil
	}
	body := value[len(key):]
	if len(body) > SEARCH_CACHE_ENTRY_BYTES || !json.Valid(body) {
		return nil
	}
	return body
}

func (config *Configuration) searchCacheWrite(ctx context.Context, key searchCacheKey, body []byte) {
	cache := config.search_cache
	if cache == nil || cache.Store == nil || len(body) > SEARCH_CACHE_ENTRY_BYTES {
		return
	}
	value := append(key[:], body...)
	if cache.Path == "" {
		_ = cache.Store.Set(key.slot(), value, cache.TTL)
		return
	}
	_, _ = searchRedis(ctx, cache.Path, "SET", key.slot(), value, "PX", max(1, cache.TTL.Milliseconds()))
}

// The shared cache interface has no context. Give remote search operations
// a finite dial, handshake and I/O budget. Cache failure is a miss.
func searchRedis(ctx context.Context, path, command string, args ...any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, SEARCH_CACHE_IO)
	defer cancel()
	conn, err := redis.DialURLContext(ctx, path, redis.DialConnectTimeout(SEARCH_CACHE_IO),
		redis.DialTLSHandshakeTimeout(SEARCH_CACHE_IO), redis.DialReadTimeout(SEARCH_CACHE_IO),
		redis.DialWriteTimeout(SEARCH_CACHE_IO))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return redis.DoContext(conn, ctx, command, args...)
}
