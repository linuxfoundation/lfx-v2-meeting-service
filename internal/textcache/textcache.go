// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package textcache is the service's short-lived in-memory cache of text read
// from files on request: an attachment's extracted text, a transcript's
// compacted turns. It holds no file bytes and writes nothing to disk, KV or the
// index; each pod has its own.
//
// Entries live a fixed time from the load (no renewal on reads). The total size
// is bounded, the least recently used entry going first, and an entry larger
// than the per-entry cap is returned to its caller but not kept. Concurrent
// loads of one key run once. A failed load is not kept.
//
// The cache knows nothing of access: callers consult it only after the gateway
// has authorized the request and after they have read the item's metadata, and
// put the item's file identity in the key, so a deleted item never reaches the
// cache and a replaced one is a new key.
package textcache

import (
	"container/list"
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// LoadFunc loads a value on a miss and reports its size in bytes. It runs under
// a context detached from the request that triggered it (other requests may be
// waiting on the same load), so it must bound its own work.
type LoadFunc func(ctx context.Context) (value any, sizeBytes int64, err error)

// Cache is a bounded, expiring cache with single-flight loads. It is safe for
// concurrent use.
type Cache struct {
	maxBytes      int64
	maxEntryBytes int64
	ttl           time.Duration
	now           func() time.Time

	mu      sync.Mutex
	order   *list.List // front: most recently used
	entries map[string]*list.Element
	size    int64

	group singleflight.Group
}

type entry struct {
	key     string
	value   any
	size    int64
	expires time.Time
}

// New returns a Cache of at most maxBytes in total, keeping no entry over
// maxEntryBytes, whose entries live ttl. A maxBytes of 0 keeps nothing (every
// request loads).
func New(maxBytes, maxEntryBytes int64, ttl time.Duration) *Cache {
	return &Cache{
		maxBytes:      maxBytes,
		maxEntryBytes: maxEntryBytes,
		ttl:           ttl,
		now:           time.Now,
		order:         list.New(),
		entries:       map[string]*list.Element{},
	}
}

// GetOrLoad returns the value kept for key, or loads it with load. Requests
// that miss the same key while a load runs wait for that load. A request whose
// context ends while it waits returns the context's error; the load goes on for
// the others and is kept if it succeeds. A load's error is returned to every
// request waiting on it and nothing is kept.
func (c *Cache) GetOrLoad(ctx context.Context, key string, load LoadFunc) (any, error) {
	if v, ok := c.get(key); ok {
		return v, nil
	}
	ch := c.group.DoChan(key, func() (any, error) {
		// A load that finished between the miss and this call has kept its value.
		if v, ok := c.get(key); ok {
			return v, nil
		}
		v, size, err := load(context.WithoutCancel(ctx))
		if err != nil {
			return nil, err
		}
		c.put(key, v, size)
		return v, nil
	})
	select {
	case res := <-ch:
		return res.Val, res.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// get returns a live entry's value and marks it recently used; an expired entry
// is dropped.
// Contains reports whether key holds an entry that has not expired, without
// touching its place in the eviction order. A caller uses it to tell a request the
// cache will answer from one that will load.
func (c *Cache) Contains(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	return ok && c.now().Before(el.Value.(*entry).expires)
}

func (c *Cache) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	e := el.Value.(*entry)
	if !c.now().Before(e.expires) {
		c.remove(el)
		return nil, false
	}
	c.order.MoveToFront(el)
	return e.value, true
}

// put keeps a value unless it is over the per-entry cap, then evicts the least
// recently used entries until the total is within the bound.
func (c *Cache) put(key string, value any, size int64) {
	if size > c.maxEntryBytes || size > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		c.remove(el)
	}
	el := c.order.PushFront(&entry{key: key, value: value, size: size, expires: c.now().Add(c.ttl)})
	c.entries[key] = el
	c.size += size
	for c.size > c.maxBytes {
		c.remove(c.order.Back())
	}
}

func (c *Cache) remove(el *list.Element) {
	e := el.Value.(*entry)
	c.order.Remove(el)
	delete(c.entries, e.key)
	c.size -= e.size
}

// Len returns the number of entries kept, expired ones included until read.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// SizeBytes returns the total size of the entries kept.
func (c *Cache) SizeBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.size
}
