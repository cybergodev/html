// Package internal implements the extraction engine behind the html package:
// encoding detection, DOM traversal and cleanup, content scoring, sanitization,
// table rendering, reader-mode segmentation, buffer pooling, and the extraction cache.
// Its API is unstable and for internal use only; import github.com/cybergodev/html instead.
package internal

import (
	"context"
	"math"
	"sync"
	"time"
)

const (
	// DefaultCacheCleanupInterval is the default interval between background sweeps of expired cache entries.
	DefaultCacheCleanupInterval = 5 * time.Minute

	// minCacheCleanupInterval floors a positive-but-absurd CacheCleanup value: a 1ns
	// interval would tick continuously, each pass taking the cache mutex and walking
	// every entry — a permanent goroutine/CPU burn on a long-lived processor.
	// 100ms is 10 sweeps/sec (each ~µs on the bounded cache) — far below any meaningful
	// sweep cadence and far above busy-loop territory.
	minCacheCleanupInterval = 100 * time.Millisecond
)

// Cache is a generic, thread-safe LRU cache with optional TTL support.
// The HTML Processor keys it by a 128-bit hash ([16]byte) to avoid allocating a key string on every extraction;
// tests and other callers may use plain string keys.
//
// TTL behavior:
//   - ttl > 0: Entries expire after the specified duration
//   - ttl = 0: Entries never expire based on time (only LRU eviction)
//   - ttl < 0: Treated as 0 (no time-based expiration)
//
// Byte-budget behavior (NewBoundedCache only):
//   - maxBytes > 0: each entry's approximate size (from the size function) is tracked, and LRU eviction keeps the total within the budget
//   - a single value larger than the whole budget is never cached (Set is a no-op for it)
//   - maxBytes <= 0 or a nil size function: no byte accounting (NewCache builds this form)
//
// All public methods are safe for concurrent use.
//
// The lock is a plain sync.Mutex rather than sync.RWMutex:
// Get() must promote the matched entry to the front of the LRU list (a write),
// so it takes the write lock anyway, and the only remaining reader was Len().
// An RWMutex here bought no read concurrency in exchange for its larger word and RLock path,
// so Mutex is the simpler, honest choice.
//
// SECURITY: Cache entries may contain sensitive data.
// Use Clear() to remove all entries when processing sensitive content,
// and consider setting a TTL to limit data retention.
type Cache[K comparable] struct {
	mu         sync.Mutex
	entries    map[K]*cacheEntry[K]
	maxEntries int
	ttl        time.Duration
	head, tail *cacheEntry[K] // Sentinel nodes for doubly-linked list

	// Byte budget (NewBoundedCache); maxBytes <= 0 or sizeFunc == nil disables accounting.
	maxBytes   int64
	totalBytes int64
	sizeFunc   func(value any) int

	// Cleanup management
	cleanupMu     sync.Mutex         // Protects cleanupCancel and cleanupOnce coordination
	cleanupCancel context.CancelFunc // Function to stop background cleanup
	cleanupOnce   sync.Once          // Ensures cleanup goroutine starts only once
}

type cacheEntry[K comparable] struct {
	prev, next *cacheEntry[K]
	expiresAt  int64
	value      any
	key        K
	// size is the value's approximate size in bytes as reported by the size function;
	// always 0 when the cache has no byte budget.
	size int
}

func (e *cacheEntry[K]) isExpired(now int64) bool {
	return e.expiresAt > 0 && now > e.expiresAt
}

// NewCache creates a new LRU cache with the specified maximum entries and TTL.
// If maxEntries is 0 or negative, the cache is disabled (Set becomes a no-op).
// If ttl is 0 or negative, entries never expire based on time.
//
// The key type K must be specified at construction, e.g.
// NewCache[string](...) or NewCache[[16]byte](...).
func NewCache[K comparable](maxEntries int, ttl time.Duration) *Cache[K] {
	if maxEntries < 0 {
		maxEntries = 0
	}
	if ttl < 0 {
		ttl = 0
	}
	// The entries map carries no size hint: NewCache's callers pass a capacity LIMIT,
	// not an expected population, and hinting with it made every Processor (default MaxCacheEntries:
	// 2000) preallocate ~100KB of buckets at New()
	// — paid in full by the common create-extract-Close processor and by pooled one-shot processors that never store an entry. The map grows amortized on demand instead; a cache actually filled to its limit pays a handful of rehashes over its lifetime, bounded by the entry cap.
	c := &Cache[K]{
		entries:    make(map[K]*cacheEntry[K]),
		maxEntries: maxEntries,
		ttl:        ttl,
	}
	// Initialize sentinel nodes
	c.head = &cacheEntry[K]{}
	c.tail = &cacheEntry[K]{}
	c.head.next = c.tail
	c.tail.prev = c.head
	return c
}

// NewBoundedCache creates a cache that, in addition to the entry-count and TTL limits of NewCache,
// enforces a total byte budget: the approximate size of each value (as reported by sizeFunc) is tracked,
// and least-recently-used entries are evicted until an insertion fits.
// A single value whose size exceeds the whole budget is never cached.
// A nil sizeFunc or maxBytes <= 0 behaves exactly like NewCache.
// Enforcement happens on insertion (and on expiry/eviction): an UPDATE that grows the
// total past the budget is accounted but not evicted until the next insertion, so the
// total may transiently exceed the budget by the growth of one entry.
func NewBoundedCache[K comparable](maxEntries int, ttl time.Duration, maxBytes int64, sizeFunc func(value any) int) *Cache[K] {
	c := NewCache[K](maxEntries, ttl)
	if maxBytes > 0 && sizeFunc != nil {
		c.maxBytes = maxBytes
		c.sizeFunc = sizeFunc
	}
	return c
}

// cacheKeyZero reports whether k is the zero value of its type.
// The zero value is treated as the "no key" sentinel by Get/Set (a real key must be non-zero),
// matching the legacy behavior where the empty string "" was rejected.
func cacheKeyZero[K comparable](k K) bool {
	var zero K
	return k == zero
}

func (c *Cache[K]) Get(key K) any {
	if cacheKeyZero(key) {
		return nil
	}
	now := time.Now().UnixNano()

	// Lock for the whole Get: a read-only check would race with a concurrent Set over the same entry's LRU position, so Get promotes the entry to the front under the write lock (see type doc for why Cache uses sync.Mutex).
	c.mu.Lock()
	defer c.mu.Unlock()

	entry := c.entries[key]
	if entry == nil {
		return nil
	}

	// Check expiration
	if entry.isExpired(now) {
		c.removeEntry(entry)
		return nil
	}

	// Update LRU position
	c.moveToFront(entry)

	return entry.value
}

func (c *Cache[K]) Set(key K, value any) {
	if value == nil || cacheKeyZero(key) || c.maxEntries == 0 {
		return
	}

	// Compute the value's approximate size before locking: a single value larger than the
	// whole budget can never fit, so skip caching it entirely — the Set-side counterpart of
	// the Processor's maxCacheableTextBytes gate. Size 0 (no budget / nil sizeFunc) disables all accounting.
	var size int
	if c.maxBytes > 0 && c.sizeFunc != nil {
		size = c.sizeFunc(value)
		// A misbehaving sizeFunc must not corrupt the ledger: clamping to 0 keeps
		// totalBytes monotone so the eviction loop keeps firing.
		size = max(size, 0)
		// Compare in int64: on 32-bit builds int(c.maxBytes) wraps for budgets above
		// 2^31-1 (legal per Config's 1GiB cap), making every Set a silent no-op and
		// disabling the byte-budget cache entirely.
		if int64(size) > c.maxBytes {
			return
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now().UnixNano()

	// Check if key already exists (update case)
	if entry, exists := c.entries[key]; exists {
		entry.value = value
		if c.maxBytes > 0 {
			c.totalBytes += int64(size) - int64(entry.size)
			entry.size = size
		}
		if c.ttl > 0 {
			entry.expiresAt = expiresAtFrom(now, c.ttl)
		}
		c.moveToFront(entry)
		return
	}

	// Need to add new entry - check capacity
	if len(c.entries) >= c.maxEntries {
		c.evictOne(now)
	}

	// Enforce the byte budget: evict LRU entries until the new value fits.
	// The new value is not in the map yet, so the loop cannot evict it;
	// it terminates because the gate above guarantees size <= maxBytes.
	for c.maxBytes > 0 && c.totalBytes+int64(size) > c.maxBytes && len(c.entries) > 0 {
		c.evictOne(now)
	}

	// Create new entry
	entry := &cacheEntry[K]{
		value:     value,
		key:       key,
		expiresAt: 0,
		size:      size,
	}
	if c.ttl > 0 {
		entry.expiresAt = expiresAtFrom(now, c.ttl)
	}

	// Add to front of list and map
	c.entries[key] = entry
	c.addToFront(entry)
	if c.maxBytes > 0 {
		c.totalBytes += int64(size)
	}
}

// moveToFront moves an entry to the front (most recently used position)
func (c *Cache[K]) moveToFront(entry *cacheEntry[K]) {
	if entry == nil || entry == c.head || entry == c.tail {
		return
	}
	// Remove from current position
	entry.prev.next = entry.next
	entry.next.prev = entry.prev
	// Add to front
	c.addToFront(entry)
}

// expiresAtFrom computes an entry's absolute expiry from now and ttl with an overflow
// guard: now + ttl.Nanoseconds() wraps negative for ttl beyond ~236 years, and isExpired
// treats a negative expiresAt as never-expiring — silently immortal entries that defeat
// both the lazy Get probe and the sweeper. Memory stays bounded by the entry/byte budgets,
// so this is a TTL-policy fix, not a leak fix.
func expiresAtFrom(now int64, ttl time.Duration) int64 {
	d := ttl.Nanoseconds()
	if d > math.MaxInt64-now {
		return math.MaxInt64
	}
	return now + d
}

// addToFront adds an entry right after head (most recently used position)
func (c *Cache[K]) addToFront(entry *cacheEntry[K]) {
	if entry == nil {
		return
	}
	entry.prev = c.head
	entry.next = c.head.next
	c.head.next.prev = entry
	c.head.next = entry
}

// removeNode removes an entry from the doubly-linked list
func (c *Cache[K]) removeNode(entry *cacheEntry[K]) {
	if entry == nil || entry == c.head || entry == c.tail {
		return
	}
	entry.prev.next = entry.next
	entry.next.prev = entry.prev
	entry.prev = nil
	entry.next = nil
}

// removeEntry unlinks and deletes an entry, decrementing the byte total by its recorded size.
// Callers must hold c.mu.
func (c *Cache[K]) removeEntry(entry *cacheEntry[K]) {
	c.removeNode(entry)
	delete(c.entries, entry.key)
	c.totalBytes -= int64(entry.size)
	entry.size = 0
}

// maxEvictProbe bounds how many entries evictOne inspects for expiry before falling back to plain LRU eviction. Probing a bounded sample of the map (iteration order is unspecified, so the sample is effectively random) keeps a capacity-exceeding Set cheap even when the cache is full of fresh entries — the steady state — where the previous unbounded scan visited every entry on every Set. Expired entries the probe misses are still removed by the background sweeper (when configured), by lazy expiry in Get, or by a later probe.
const maxEvictProbe = 32

func (c *Cache[K]) evictOne(nowNano int64) {
	// First, try to remove an expired entry from a bounded sample.
	// This only makes sense when entries can expire:
	// with ttl == 0 every entry is created with expiresAt == 0,
	// so isExpired always returns false and the scan would never match.
	// Skipping it entirely avoids serializing the probe against concurrent Gets.
	if c.ttl > 0 {
		probed := 0
		for _, entry := range c.entries {
			if probed >= maxEvictProbe {
				break
			}
			probed++
			if entry.isExpired(nowNano) {
				c.removeEntry(entry)
				return
			}
		}
	}

	// If no expired entries, evict the least recently used (tail.prev)
	// The tail.prev node is the LRU entry (right before tail sentinel)
	if c.tail.prev != c.head {
		c.removeEntry(c.tail.prev)
	}
}

func (c *Cache[K]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Clear all entries and break references to help GC
	for key, entry := range c.entries {
		if entry != nil {
			entry.prev = nil
			entry.next = nil
		}
		delete(c.entries, key)
	}
	// Reset linked list
	c.head.next = c.tail
	c.tail.prev = c.head
	c.totalBytes = 0
}

// StartCleanup starts a background goroutine that periodically cleans up expired entries.
// This is useful when TTL is enabled and the cache receives many one-time accesses,
// as expired entries would otherwise only be cleaned when accessed or during eviction.
//
// The cleanup goroutine runs at the specified interval until StopCleanup is called.
// If interval is 0, DefaultCacheCleanupInterval is used.
//
// This method is idempotent - calling it multiple times has no additional effect.
// Idempotency relies on a one-shot sync.Once: after StopCleanup has been called,
// that Once is spent, so a subsequent StartCleanup starts no goroutine and returns a no-op cancel func. A stopped Cache cannot restart its sweeper; create a new Cache instead.
//
// Concurrency: StartCleanup and StopCleanup are serialized per Cache instance (cleanupMu covers the Once.Do below), so they are safe to call concurrently with each other.
//
// IMPORTANT: The cleanup goroutine holds a reference to the Cache,
// so the Cache can never be garbage-collected (and no finalizer could ever run) while the goroutine is alive. Call StopCleanup() to release the goroutine deterministically; the owning Processor does this in Close(). A runtime.SetFinalizer-based safety net previously documented here could not fire under that reference and has been removed.
//
// Usage:
//
//	cache := NewCache[string](1000, time.Hour)
//	cache.StartCleanup(5 * time.Minute)
//	defer cache.StopCleanup()
func (c *Cache[K]) StartCleanup(interval time.Duration) context.CancelFunc {
	c.cleanupMu.Lock()
	defer c.cleanupMu.Unlock()
	return c.startCleanupLocked(interval)
}

// startCleanupLocked starts the cleanup goroutine; c.cleanupMu must be held.
// The interval is clamped here so every public entry point shares one policy:
// non-positive intervals map to the default, and a positive interval smaller than
// minCacheCleanupInterval is floored — Config.Validate rejects only negatives, so
// CacheCleanup = 1ns would otherwise tick continuously, each pass taking the cache
// mutex and walking every entry: a permanent goroutine/CPU burn on a long-lived processor.
//
// cleanupMu is held across the Once.Do as well,
// so a concurrent StopCleanup cannot interleave with the goroutine bookkeeping here.
// The Do closure runs with the lock already held and therefore must not re-acquire it.
func (c *Cache[K]) startCleanupLocked(interval time.Duration) context.CancelFunc {
	if interval <= 0 {
		interval = DefaultCacheCleanupInterval
	} else if interval < minCacheCleanupInterval {
		interval = minCacheCleanupInterval
	}

	c.cleanupOnce.Do(func() {
		ctx, cancelFunc := context.WithCancel(context.Background())
		c.cleanupCancel = cancelFunc

		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					// Recover per cleanup pass so a single failing pass cannot terminate the background cleaner (and crash the process).
					// cleanupExpired operates only on internal data,
					// so a panic here would be a library bug — but it still must not escape a goroutine spawned by the public API (SEC-003). The value is discarded because the cache has no error channel.
					func() {
						defer func() {
							_ = recover() // keep the cleaner alive on panic
						}()
						c.cleanupExpired()
					}()
				}
			}
		}()
	})

	// Always return the stored cancel func, even on repeated calls.
	// After a StopCleanup the sync.Once is spent and no new goroutine starts,
	// so the stored cancel is nil — return a no-op instead so a caller doing `defer cancel()` does not panic on a nil function.
	if c.cleanupCancel == nil {
		return func() {}
	}
	return c.cleanupCancel
}

// StopCleanup stops the background cleanup goroutine if it was started.
// It is safe to call this method multiple times.
func (c *Cache[K]) StopCleanup() {
	c.cleanupMu.Lock()
	defer c.cleanupMu.Unlock()
	c.stopCleanupLocked()
}

// stopCleanupLocked cancels a running cleanup goroutine; c.cleanupMu must be held.
// The cleanup goroutine itself never takes cleanupMu, so canceling under it cannot deadlock.
func (c *Cache[K]) stopCleanupLocked() {
	if cancel := c.cleanupCancel; cancel != nil {
		c.cleanupCancel = nil
		cancel()
	}
}

// cleanupExpired removes all expired entries from the cache.
// This is called periodically by the background cleanup goroutine.
func (c *Cache[K]) cleanupExpired() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now().UnixNano()
	for _, entry := range c.entries {
		if entry.isExpired(now) {
			c.removeEntry(entry)
		}
	}
}

// Len returns the current number of entries in the cache.
// This is useful for monitoring and debugging.
func (c *Cache[K]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Bytes returns the approximate total size of cached values as reported by the cache's size function,
// or 0 when the cache was built without one (NewCache).
// Useful for monitoring the byte budget from NewBoundedCache.
func (c *Cache[K]) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.totalBytes
}
