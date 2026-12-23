// pool.go provides pooled resources for memory allocation optimization.

package internal

import (
	"sync"
	"sync/atomic"

	"golang.org/x/net/html"

	"github.com/cybergodev/html/internal/table"
)

// Pool configuration constants
const (

	// maxPooledByteCap is the largest []byte capacity that is returned to a pool.
	// Buffers that grew beyond this (e.g.
	// a multi-MB extraction result) are dropped on Put so the pool does not retain them indefinitely — the classic sync.Pool retention footgun, where one oversized buffer is handed back out for every subsequent small request and stays live per-P forever.
	// 64 KiB covers the hot paths (GetTextContent,
	// charset transform chunks) while shedding the pathological large-document buffers.
	maxPooledByteCap = 64 * 1024

	// maxPooledNodeSliceCap bounds retained []*html.Node slices (≈64 KiB of pointers at 8 bytes each).
	// Tree traversal stacks are normally tiny;
	// a slice this large indicates a pathologically wide document whose stack should not be retained.
	maxPooledNodeSliceCap = 8192
)

// poolDebug enables debug logging for pool corruption detection.
// This is intentionally not exported - it's for internal debugging only.
// It cannot be assigned directly (atomic.Bool):
// enable it through SetPoolDebug(true, logger), as the tests do.
var poolDebug atomic.Bool

// poolSecureClear enables secure clearing of pooled objects before reuse.
// When enabled, buffers are zeroed before being returned to the pool,
// preventing potential data leakage from previous uses.
// This has a performance cost and is intended for security-sensitive environments;
// library consumers enable it through Config.SecurePoolClear.
var poolSecureClear atomic.Bool

// poolLogger is an optional logger for pool corruption warnings.
var poolLogger struct {
	mu     sync.Mutex
	logger func(format string, args ...any)
}

// SetPoolDebug enables or disables pool debug logging.
// When enabled, pool corruption events are logged to the provided logger.
// This function is intended for development and debugging purposes only.
//
// Note: This is an internal API and may change without notice.
func SetPoolDebug(enabled bool, logger func(format string, args ...any)) {
	poolLogger.mu.Lock()
	poolLogger.logger = logger
	poolLogger.mu.Unlock()
	poolDebug.Store(enabled)
}

// SetPoolSecureClear enables or disables secure clearing of pooled objects.
// When enabled, buffers are zeroed before being returned to the pool,
// preventing potential data leakage from previous uses.
//
// Library consumers enable this through Config.SecurePoolClear (applied by New);
// the flag is process-global. Extracted results are ordinary Go strings and are not zeroed,
// and buffers above the pool size caps are dropped unzeroed rather than cleared.
//
// SECURITY: For environments where data isolation between operations is required.
//
// Performance: This option adds ~5-10% overhead to pool operations.
// Note: This is an internal API and may change without notice.
func SetPoolSecureClear(enabled bool) {
	poolSecureClear.Store(enabled)
}

// PoolSecureClearEnabled reports whether pool secure clearing is enabled.
// Test seam for the Config.SecurePoolClear wiring; pool internals read the flag directly.
func PoolSecureClearEnabled() bool {
	return poolSecureClear.Load()
}

// logPoolCorruption logs a pool corruption warning if debugging is enabled.
func logPoolCorruption(poolName, expectedType string, got any) {
	if !poolDebug.Load() {
		return
	}
	poolLogger.mu.Lock()
	defer poolLogger.mu.Unlock()
	if poolLogger.logger != nil {
		poolLogger.logger("POOL CORRUPTION: %s expected type %s but got %T", poolName, expectedType, got)
	}
}

// byteBufPool pools reusable []byte scratch buffers.
//
// Unlike a pooled *strings.Builder, which loses its backing array on every Reset()
// (strings.Builder.Reset sets buf = nil),
// a pooled []byte retains its capacity across uses because it is reset with [:0].
// On hot paths that build a string per call (e.g. GetTextContent,
// invoked once per <a> and per table cell),
// this avoids re-growing a buffer from zero on every call.
// The profiler showed GetTextContent's sb.Grow as the single largest allocator (~23% of bytes) for precisely this reason; pooling a retaining []byte removes it.
//
// Usage:
//
//	bp := internal.GetByteBuf()
//	defer internal.PutByteBuf(bp)
//	*bp = append(*bp, "..."...)
//	return string(*bp) // copies; safe because the buffer is reused after return
var byteBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 256)
		return &b
	},
}

// GetByteBuf returns a zero-length []byte backed by a capacity-retaining pooled buffer.
// Append to *bp and convert the result with string(*bp) before returning the buffer with PutByteBuf. The returned slice must not be retained past PutByteBuf (the backing array is reused).
func GetByteBuf() *[]byte {
	v := byteBufPool.Get()
	bp, ok := v.(*[]byte)
	if !ok {
		// Same corruption posture as every pool Get: never panic,
		// log under debug, hand out a fresh object.
		logPoolCorruption("byteBufPool", "*[]byte", v)
		b := make([]byte, 0, 256)
		return &b
	}
	*bp = (*bp)[:0]
	return bp
}

// PutByteBuf returns a buffer obtained from GetByteBuf to the pool,
// retaining its capacity for reuse. Safe to call with nil.
//
// SECURITY: When poolSecureClear is enabled,
// the whole backing array is zeroed before the buffer is returned.
// These buffers carry extracted document text (GetTextContent, the entity passes,
// CleanText scratch space), so the opt-in anti-leakage guarantee must cover them,
// not just the bytes.Buffer pool.
func PutByteBuf(bp *[]byte) {
	if bp == nil {
		return
	}
	// Drop oversized buffers so the pool does not retain a multi-MB backing array indefinitely (see maxPooledByteCap rationale).
	if cap(*bp) > maxPooledByteCap {
		return
	}
	if poolSecureClear.Load() {
		clear((*bp)[:cap(*bp)])
	} else {
		*bp = (*bp)[:0]
	}
	byteBufPool.Put(bp)
}

// trackedBuilderPool pools *table.TrackedBuilder instances for the text-extraction hot path.
// A TrackedBuilder is []byte-backed,
// so its Reset (buf[:0]) retains the backing capacity across uses — unlike a pooled *strings.Builder, whose Reset nils the buffer. extractTextContent builds a document-length string per Extract() call, so reusing a buffer that is already large enough after warmup removes the per-call growth allocations and the GC churn they cause.
var trackedBuilderPool = sync.Pool{
	New: func() any { return table.NewTrackedBuilder() },
}

// GetTrackedBuilder returns a reset TrackedBuilder from the pool. Return it with PutTrackedBuilder.
// The returned buffer retains capacity across uses.
func GetTrackedBuilder() *table.TrackedBuilder {
	v := trackedBuilderPool.Get()
	tb, ok := v.(*table.TrackedBuilder)
	if !ok {
		// Same corruption posture as every pool Get: never panic,
		// log under debug, hand out a fresh object.
		logPoolCorruption("trackedBuilderPool", "*table.TrackedBuilder", v)
		return table.NewTrackedBuilder()
	}
	tb.Reset()
	return tb
}

// PutTrackedBuilder returns a TrackedBuilder to the pool.
// Oversized buffers are dropped (see maxPooledByteCap) so a single huge document cannot make the pool retain a multi-MB backing array indefinitely.
//
// SECURITY: When poolSecureClear is enabled,
// the backing array is zeroed via SecureClear — these builders hold the entire extracted document,
// the most sensitive data the pool retains.
func PutTrackedBuilder(tb *table.TrackedBuilder) {
	if tb == nil {
		return
	}
	if tb.Cap() > maxPooledByteCap {
		return
	}
	if poolSecureClear.Load() {
		tb.SecureClear()
	} else {
		tb.Reset()
	}
	trackedBuilderPool.Put(tb)
}

// maxPooledResultScratchElems bounds the element count of a SlicePool scratch slice that is returned to its pool.
// Result slices (images, links) are copied out to exact size before escaping, so the scratch only feeds appends;
// a slice grown beyond this bound indicates a pathologically link-dense document;
// its backing array should not be retained per-P.
// At ≤512 elements the retained arrays stay in the same size class neighborhood as maxPooledByteCap's intent.
const maxPooledResultScratchElems = 512

// SlicePool reuses grow-only scratch slices of T across calls.
// Callers append into the borrowed slice and then copy the finished run out to an exactly sized result, so the backing array's growth is amortized to zero across calls instead of leaving doubled-and-discarded intermediate arrays for the GC on every call (the classic append-growth churn).
//
// Usage:
//
//	sp := internal.NewSlicePool[ImageInfo](16)
//	scratch := sp.Get()
//	defer sp.Put(scratch)
//	*scratch = append(*scratch, ...)
//	result := make([]ImageInfo, len(*scratch))
//	copy(result, *scratch)
//
// The borrowed slice must not be retained past Put (the backing array is reused). SECURITY:
// unlike the byte-buffer pools, these scratch slices hold structured result values —
// string-carrying structs (URLs, titles, alt text). Put clears the USED portion so a
// discarded result's strings do not stay pinned in the process-lifetime backing array;
// capacity beyond len is not cleared (never written by the current use).
type SlicePool[T any] struct {
	pool sync.Pool
	// initialCap backs the corruption fallback in Get with the same capacity New would have allocated.
	initialCap int
}

// NewSlicePool creates a SlicePool whose first borrowed slice starts with the given initial capacity.
func NewSlicePool[T any](initialCap int) *SlicePool[T] {
	return &SlicePool[T]{
		pool: sync.Pool{
			New: func() any {
				s := make([]T, 0, initialCap)
				return &s
			},
		},
		initialCap: initialCap,
	}
}

// Get returns a zero-length slice backed by a capacity-retaining pooled array.
func (sp *SlicePool[T]) Get() *[]T {
	v := sp.pool.Get()
	s, ok := v.(*[]T)
	if !ok {
		// Same corruption posture as every pool Get: never panic,
		// log under debug, hand out a fresh object.
		logPoolCorruption("SlicePool", "*[]T", v)
		newS := make([]T, 0, sp.initialCap)
		return &newS
	}
	*s = (*s)[:0]
	return s
}

// Put returns a scratch slice to the pool, retaining its capacity.
// Oversized slices are dropped (see maxPooledResultScratchElems). Safe to call with nil.
//
// SECURITY: the used portion is cleared before the Put. The slice's elements are structs
// carrying strings (ImageInfo.URL/Alt/Title, LinkInfo.*) — stale values pinned in the
// backing array keep every URL/title from the document that used this scratch alive for
// as long as the slice sits in the pool, and the package-global scratch pools live for
// the process lifetime. The prior comment ("the values are copies the caller already
// holds") did not cover a caller DISCARDING the result. Capacity beyond len is not
// cleared: a pure-append use never writes past its final len, so slots beyond len hold
// nothing from THIS use, and earlier uses' slots were cleared by their own Put — a use
// that SHRANK below a previously written len without a clear is the only stale-pointer
// window, and no current caller shrinks (extract_links.go appends only); the GC still
// reclaims the pool on its regular cycle.
func (sp *SlicePool[T]) Put(s *[]T) {
	if s == nil {
		return
	}
	if cap(*s) > maxPooledResultScratchElems {
		return
	}
	clear(*s)
	*s = (*s)[:0]
	sp.pool.Put(s)
}

// nodeSlicePool is a sync.Pool for HTML node slices used in tree traversal.
// This reduces allocations in WalkNodes and similar traversal functions.
// Unexported like its sibling pools: nothing outside the package may reach it.
var nodeSlicePool = sync.Pool{
	New: func() any {
		s := make([]*html.Node, 0, 64)
		return &s
	},
}

// GetNodeSlice gets a node slice from the pool.
// The returned slice has zero length but retained capacity.
// The Get-side reset enforces that contract defensively (matching SlicePool.Get),
// so a future borrower that skips PutNodeSlice cannot hand a stale,
// non-empty slice to the next caller.
// Call PutNodeSlice when done to return it to the pool.
func GetNodeSlice() *[]*html.Node {
	v := nodeSlicePool.Get()
	s, ok := v.(*[]*html.Node)
	if !ok {
		logPoolCorruption("nodeSlicePool", "*[]*html.Node", v)
		newS := make([]*html.Node, 0, 64)
		return &newS
	}
	*s = (*s)[:0]
	return s
}

// PutNodeSlice returns a node slice to the pool.
// The slice is reset to zero length before being returned.
// It is safe to call PutNodeSlice with a nil pointer (no-op).
//
// SECURITY: The entire backing array is always zeroed, not just len:
// stale *html.Node pointers left in the capacity-retained region keep the GC from reclaiming entire parsed DOM documents for as long as the slice sits in the pool, so this is memory hygiene by default, not an opt-in. This subsumes the secure-clear guarantee for node slices; byte buffers keep the SecurePoolClear gate because their payloads are user data, not pointers the GC would pin.
func PutNodeSlice(s *[]*html.Node) {
	if s == nil {
		return
	}
	// Drop oversized slices so the pool does not retain a pathologically wide traversal stack indefinitely (see maxPooledNodeSliceCap rationale).
	if cap(*s) > maxPooledNodeSliceCap {
		return
	}
	clear((*s)[:cap(*s)])
	*s = (*s)[:0]
	nodeSlicePool.Put(s)
}
