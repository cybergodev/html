package html

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cybergodev/html/internal"
	stdxhtml "golang.org/x/net/html"
)

// Scorer defines the interface for content scoring algorithms.
// Implementations can provide custom scoring logic for content extraction.
// If no custom scorer is provided, the built-in default scorer is used.
//
// Implementations MUST be safe for concurrent use: a single Processor invokes Score and ShouldRemove from multiple goroutines when it is shared across concurrent Extract calls.
// The built-in scorer is read-only and satisfies this;
// a custom Scorer that holds mutable state must synchronize it itself.
//
// # Complexity contract
//
// Score is invoked once per non-inline element (roughly once per block node),
// so its cost multiplies by the element count:
// a Score that re-walks its whole subtree makes extraction O(N²) on an N-node document — seconds of CPU on large pages.
// Prefer O(1) node-local inspection (tag name, attributes, immediate children);
// when subtree statistics are required, cache them by node across calls.
type Scorer interface {
	// Score calculates a relevance score for a content node.
	// Higher scores indicate more likely main content.
	Score(node ContentNode) int
	// ShouldRemove determines if a node should be removed from the content tree.
	//
	// LIMITATION: in the current implementation this method is consulted only when the built-in default scorer is in use.
	// When a custom Scorer is configured,
	// Score (and the optional ArticleFinder hook) drive article selection,
	// but the node-removal pass during content cleaning still applies the built-in scorer's removal rules — a custom ShouldRemove does not influence which nodes are stripped (see examples/06_advanced_usage).
	ShouldRemove(node ContentNode) bool
}

// ArticleFinder is an optional interface a Scorer can implement to take over article-node selection with its own search.
// Without it, every non-inline element of the document is enumerated and scored via Score — safe,
// but O(elements × Score-cost),
// which is quadratic for scorers that re-walk subtrees (see the complexity contract on Scorer).
// A single-pass implementation walks the tree once and returns its pick directly.
//
// FindArticleNode receives the document root and returns the article-root element,
// or nil when no element qualifies (the caller then falls back to <body>, matching the built-in scorer's semantics).
// The returned node must be one reached from root through the ContentNode traversal methods;
// the adapter values this library passes are copyable and comparable,
// so they can be cached and returned as-is.
// A node of any other implementation is ignored and the default enumeration runs instead.
type ArticleFinder interface {
	// FindArticleNode locates the article-root element;
	// the interface documentation above specifies the full contract.
	FindArticleNode(root ContentNode) ContentNode
}

// scorerAdapter adapts the public Scorer interface to the internal Scorer interface.
type scorerAdapter struct {
	external Scorer
}

func (a *scorerAdapter) Score(node *stdxhtml.Node) int {
	if a.external == nil || node == nil {
		return 0
	}
	return a.external.Score(contentNodeAdapter{node})
}

func (a *scorerAdapter) ShouldRemove(node *stdxhtml.Node) bool {
	if a.external == nil || node == nil {
		return false
	}
	return a.external.ShouldRemove(contentNodeAdapter{node})
}

// contentNodeAdapter adapts *stdxhtml.Node to the ContentNode interface.
type contentNodeAdapter struct {
	*stdxhtml.Node
}

func (n contentNodeAdapter) Type() string {
	if n.Node == nil {
		return ""
	}
	switch n.Node.Type {
	case stdxhtml.ErrorNode:
		return "error"
	case stdxhtml.TextNode:
		return "text"
	case stdxhtml.DocumentNode:
		return "document"
	case stdxhtml.ElementNode:
		return "element"
	case stdxhtml.CommentNode:
		return "comment"
	case stdxhtml.DoctypeNode:
		return "doctype"
	case stdxhtml.RawNode:
		return "raw"
	default:
		return "unknown"
	}
}

func (n contentNodeAdapter) Data() string {
	if n.Node == nil {
		return ""
	}
	return n.Node.Data
}

func (n contentNodeAdapter) AttrValue(key string) string {
	if n.Node == nil {
		return ""
	}
	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func (n contentNodeAdapter) Attrs() []NodeAttr {
	if n.Node == nil {
		return nil
	}
	attrs := make([]NodeAttr, len(n.Attr))
	for i, attr := range n.Attr {
		attrs[i] = NodeAttr{Key: attr.Key, Value: attr.Val}
	}
	return attrs
}

func (n contentNodeAdapter) FirstChild() ContentNode {
	if n.Node == nil || n.Node.FirstChild == nil {
		return nil
	}
	return contentNodeAdapter{n.Node.FirstChild}
}

func (n contentNodeAdapter) NextSibling() ContentNode {
	if n.Node == nil || n.Node.NextSibling == nil {
		return nil
	}
	return contentNodeAdapter{n.Node.NextSibling}
}

func (n contentNodeAdapter) Parent() ContentNode {
	if n.Node == nil || n.Node.Parent == nil {
		return nil
	}
	return contentNodeAdapter{n.Node.Parent}
}

// Processor is the main HTML processing engine.
// It provides methods for extracting content, links,
// and media from HTML documents with automatic encoding detection and caching support.
type Processor struct {
	config *Config // Immutable after New(); never mutated, so no lock needed
	cache  *internal.Cache[[16]byte]
	scorer internal.Scorer
	audit  *auditCollector
	closed atomic.Bool
	stats  *processorStats

	// Pre-computed format strings to avoid repeated strings.ToLower in hot path.
	// tableFormat is the lowercased/trimmed Config.TableFormat with no default
	// applied (the table processor owns the "" → markdown mapping); it gates the
	// EscapeMarkdownHTMLChars pass alongside the two inline formats.
	imageFormat string
	linkFormat  string
	tableFormat string
}

// processorStats holds thread-safe statistics counters.
// New creates one instance per Processor;
// a Processor's transient format processors (buildFormatProcessor) share the parent's pointer so their extractions are reflected in the parent's GetStatistics.
type processorStats struct {
	totalProcessed   atomic.Int64
	cacheHits        atomic.Int64
	cacheMisses      atomic.Int64
	errorCount       atomic.Int64
	totalProcessTime atomic.Int64
}

// New creates a new HTML processor with optional configuration.
// If no configuration is provided, DefaultConfig() is used.
//
//	cfg := html.DefaultConfig()
//	cfg.MaxInputSize = 10 * 1024 * 1024
//	cfg.Scorer = myScorer // optional: custom content scorer
//	processor, err := html.New(cfg)
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer processor.Close()
//
// Preset configurations (HighSecurityConfig, TextOnlyConfig, MarkdownConfig) can be passed directly.
//
// Returns:
//   - ErrMultipleConfigs if more than one Config is provided
//   - ErrInvalidConfig (wrapped in *ConfigError) if the configuration fails validation
func New(cfg ...Config) (*Processor, error) {
	c, _, err := resolveConfig(cfg...)
	if err != nil {
		return nil, err
	}

	if err := c.Validate(); err != nil {
		return nil, err
	}

	// Pool scratch hygiene is process-global (sync.Pool):
	// package-level calls lazily build pooled processors from poolCfg (SecurePoolClear=false),
	// so storing c.SecurePoolClear verbatim let any unrelated package-level call silently downgrade a security posture a previous New had raised. The wiring is therefore upgrade-only: once enabled, the flag stays on for the process lifetime (see Config.SecurePoolClear).
	if c.SecurePoolClear {
		internal.SetPoolSecureClear(true)
	}

	p := &Processor{
		config: &c,
		cache:  internal.NewBoundedCache[[16]byte](c.MaxCacheEntries, c.CacheTTL, c.MaxCacheMemoryBytes, cacheResultSize),
		audit:  newAuditCollector(c.Audit),
		stats:  &processorStats{},
	}

	// Pre-compute normalized format strings to avoid repeated strings.ToLower in hot path
	p.imageFormat = normalizeInlineFormat(c.InlineImageFormat)
	p.linkFormat = normalizeInlineFormat(c.InlineLinkFormat)
	p.tableFormat = strings.ToLower(strings.TrimSpace(c.TableFormat))

	// Set up scorer from config.
	// Note: the Scorer interface uses ContentNode abstraction;
	// the adapter converts to internal.Scorer.
	if c.Scorer != nil {
		p.scorer = &scorerAdapter{external: c.Scorer}
	} else {
		p.scorer = internal.SharedDefaultScorer()
	}

	// Start background cache cleanup if caching is enabled at all and TTL and cleanup interval are configured: with MaxCacheEntries=0 the cache is disabled and always empty, so a lifetime ticker sweeping it would be pure overhead (the package-level paths zero all three knobs; a caller zeroing only MaxCacheEntries gets the same treatment here).
	if c.MaxCacheEntries > 0 && c.CacheTTL > 0 && c.CacheCleanup > 0 {
		p.cache.StartCleanup(c.CacheCleanup)
	}

	return p, nil
}

// normalizeInlineFormat lowercases, trims, and defaults an inline format string.
// An empty value maps to FormatNone, matching the default used by DefaultConfig and New.
func normalizeInlineFormat(format string) string {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "" {
		f = FormatNone
	}
	return f
}

// GetStatistics returns current processing statistics.
func (p *Processor) GetStatistics() Statistics {
	if p == nil || p.stats == nil {
		return Statistics{}
	}
	totalProcessed := p.stats.totalProcessed.Load()
	totalTime := time.Duration(p.stats.totalProcessTime.Load())
	var avgTime time.Duration
	if totalProcessed > 0 {
		avgTime = totalTime / time.Duration(totalProcessed)
	}
	return Statistics{
		TotalProcessed:     totalProcessed,
		CacheHits:          p.stats.cacheHits.Load(),
		CacheMisses:        p.stats.cacheMisses.Load(),
		ErrorCount:         p.stats.errorCount.Load(),
		AverageProcessTime: avgTime,
	}
}

// GetAuditLog returns the audit log entries collected during processing.
// Returns an empty (non-nil) slice when audit logging is disabled or no entries have been recorded;
// use the entry count, not a nil check, to distinguish the two.
func (p *Processor) GetAuditLog() []AuditEntry {
	if p == nil || p.audit == nil {
		return nil
	}
	return p.audit.GetEntries()
}

// ClearAuditLog clears all collected audit log entries.
func (p *Processor) ClearAuditLog() {
	if p == nil || p.audit == nil {
		return
	}
	p.audit.Clear()
}

// ClearCache clears the cache contents but preserves cumulative statistics.
// Use ResetStatistics to reset statistics counters.
func (p *Processor) ClearCache() {
	// p.cache is nil only on a hand-built zero-value Processor (New always installs a cache, disabled or not);
	// there is nothing to clear then.
	if p == nil || p.cache == nil {
		return
	}
	p.cache.Clear()
}

// ResetStatistics resets all statistics counters to zero.
// This preserves cache entries while clearing the accumulated metrics.
func (p *Processor) ResetStatistics() {
	if p == nil || p.stats == nil {
		return
	}
	p.stats.cacheHits.Store(0)
	p.stats.cacheMisses.Store(0)
	p.stats.errorCount.Store(0)
	p.stats.totalProcessed.Store(0)
	p.stats.totalProcessTime.Store(0)
}

// Close releases resources used by the processor.
// After calling Close, the processor should not be used.
//
// When an audit sink is configured, its Close error is returned.
func (p *Processor) Close() error {
	if p == nil {
		return nil
	}
	if !p.closed.CompareAndSwap(false, true) {
		return nil
	}
	// Stop background cleanup goroutine if running. p.cache is nil only on a hand-built zero-value Processor (New always installs a cache, disabled or not),
	// so guard it like audit below rather than dereferencing.
	if p.cache != nil {
		p.cache.StopCleanup()
		p.cache.Clear()
	}
	if p.audit != nil {
		return p.audit.Close()
	}
	return nil
}

// validateInput performs common validation for HTML input.
// It checks for nil/closed processor and input size limits. op names the public operation in the resulting *InputError (e.g. "Extract", "ExtractAllLinks") so oversize-input errors identify their true source.
// Returns an error if validation fails, nil otherwise.
func (p *Processor) validateInput(htmlBytes []byte, op string) error {
	if p == nil || p.closed.Load() {
		return ErrProcessorClosed
	}
	if len(htmlBytes) > p.config.MaxInputSize {
		return p.inputTooLargeError(op, len(htmlBytes))
	}
	return nil
}

// inputTooLargeError builds the canonical *InputError for an oversize input,
// records the violation to the audit log (when enabled), and bumps the error counter.
// Centralizing this keeps the byte-input path (validateInput) and the file path (errFileTooLarge) producing the same ErrInputTooLarge error shape.
func (p *Processor) inputTooLargeError(op string, size int) error {
	if p.audit != nil {
		p.audit.RecordInputViolation(size, p.config.MaxInputSize, "input_too_large")
	}
	p.stats.errorCount.Add(1)
	return newInputError(op, size, p.config.MaxInputSize, nil)
}

// errFileTooLarge returns an *InputError when a regular file's size exceeds MaxInputSize,
// so the file is rejected before its contents are read into memory.
// Non-regular files are rejected by the ErrNotRegularFile type gate before open,
// so the !regular passthrough now serves only directories (plausible size, exempt from the gate) and files whose type changed between Stat and read. op names the public file API the caller serves,
// so the error identifies its true source.
// Returns nil when the file is within the limit.
func (p *Processor) errFileTooLarge(regular bool, size int64, op string) error {
	if !regular || size <= int64(p.config.MaxInputSize) {
		return nil
	}
	// InputError.Size is an int; on 32-bit builds a >2 GiB file wraps int(size) negative,
	// turning the rejection record (and the audit entry) into a bogus negative size.
	// The file is still rejected either way — clamp only the REPORTED size where the conversion is lossy.
	reported := size
	if int64(int(reported)) != reported {
		reported = math.MaxInt32
	}
	return p.inputTooLargeError(op, int(reported))
}

// detectEncoding detects the character encoding and converts HTML bytes to UTF-8.
// This is a helper method used by multiple extraction methods to avoid code duplication.
// It records encoding issues to the audit log if enabled.
//
// It asks for a copy whenever a processing timeout is configured.
// That is exactly when runWithTimeout runs the document work on another goroutine and returns to the caller as soon as the deadline fires,
// leaving that goroutine parsing until its next cooperative cancellation check.
// The fast (unsafe) converter returns a string that ALIASES htmlBytes for ASCII/valid-UTF-8 input,
// which is free and safe on the synchronous path,
// but a straggler holding that view would read memory the caller is entitled to reuse the moment Extract returns — an unsupervised data race the library cannot synchronize.
// Copying at decode time gives the goroutine its own bytes.
// With ProcessingTimeout == 0 runWithTimeout calls fn directly, nothing outlives the call,
// and the zero-copy view is kept.
func (p *Processor) detectEncoding(htmlBytes []byte) (string, error) {
	var utf8String string
	var convErr error
	if p.config.ProcessingTimeout > 0 {
		utf8String, _, convErr = internal.DetectAndConvertToUTF8StringSafe(htmlBytes, p.config.Encoding)
	} else {
		utf8String, _, convErr = internal.DetectAndConvertToUTF8String(htmlBytes, p.config.Encoding)
	}
	if convErr != nil {
		if p.audit != nil {
			p.audit.RecordEncodingIssue(p.config.Encoding, convErr.Error())
		}
		p.stats.errorCount.Add(1)
		return "", fmt.Errorf("encoding detection failed: %w", convErr)
	}
	return utf8String, nil
}

// validateAndReadFile validates the file path and reads the file contents.
// It performs security checks including path traversal detection and optional directory restriction. op names the public file API the caller serves;
// it flows into oversize *InputError.Op values so they identify their true source.
// Returns the file contents or an appropriate error.
func (p *Processor) validateAndReadFile(filePath, op string) ([]byte, error) {
	// Validate file path
	if filePath == "" {
		return nil, newFileError(op, filePath, ErrInvalidFilePath)
	}

	// Clean the file path to resolve any "." or ".." components
	cleanPath := filepath.Clean(filePath)

	// After cleaning,
	// reject paths that still contain a ".." path component. filepath.Clean resolves interior ".." components,
	// so a survivor marks a relative path escaping upward ("../file", "..\..\file", or "subdir/../../file" reduced to "../file") — this is the path traversal rejection.
	// Matching the whole component, not the ".." substring,
	// keeps legal filenames such as "notes..txt" out of the trap: double dots inside a filename component are legal on every supported platform.
	if hasParentComponent(cleanPath) {
		if p.audit != nil {
			p.audit.RecordPathTraversal(filePath)
		}
		// Wrapping ErrInvalidFilePath makes the rejection match errors.Is — FileError's own doc promises ErrFileNotFound/ErrInvalidFilePath checking,
		// and before this the traversal case matched neither,
		// leaving string-matching on Error() as the only detection.
		return nil, newFileError(op, filePath, fmt.Errorf("path traversal detected: %s: %w", cleanPath, ErrInvalidFilePath))
	}

	// Enforce AllowedBaseDir restriction when configured.
	// Containment is verified against the real on-disk path resolved through the OS file handle,
	// which catches symlinks (all platforms) and Windows junctions/reparse points (which need no privilege and are NOT resolved by filepath.EvalSymlinks).
	// See readContained for details.
	if p.config.AllowedBaseDir != "" {
		return p.readContained(cleanPath, op)
	}

	// Pre-check the file size against MaxInputSize so an oversized file is rejected before its contents are materialized in memory.
	// The byte-level check in validateInput still guards downstream processing;
	// this guard closes the read-time memory-exhaustion window for untrusted paths.
	// AllowedBaseDir confines WHICH file may be read, not how large it is.
	info, err := os.Stat(cleanPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, newFileError(op, cleanPath, ErrFileNotFound)
		}
		return nil, newFileError(op, cleanPath, err)
	}

	// Type-gate before open: a FIFO blocks in open(2) until a writer appears, and devices/sockets never yield usable HTML.
	// open(2) is not interruptible by ProcessingTimeout, so waiting there would hang the caller before any size cap can apply.
	// Directories are exempt: opening one never blocks, preserving the long-standing "is a directory" read failure callers match on.
	// Residual window: a path swapped to a FIFO between this Stat and the open below still
	// blocks in open(2) — no portable Go primitive aborts an in-progress open, so the window
	// is narrowed (not closed); readContained's same-handle re-check closes the read side.
	if mode := info.Mode(); !mode.IsRegular() && !mode.IsDir() {
		return nil, newFileError(op, cleanPath, ErrNotRegularFile)
	}

	if err := p.errFileTooLarge(info.Mode().IsRegular(), info.Size(), op); err != nil {
		return nil, err
	}

	// Open and read bounded rather than os.ReadFile: the Stat pre-check above only bounds regular files whose size did not change since the Stat,
	// so the actual read must enforce its own byte ceiling (see readBounded).
	f, err := os.Open(cleanPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, newFileError(op, cleanPath, ErrFileNotFound)
		}
		return nil, newFileError(op, cleanPath, err)
	}
	defer func() { _ = f.Close() }() // best-effort close of a read-only handle

	return p.readBounded(f, cleanPath, op)
}

// hasParentComponent reports whether a filepath.Clean'ed path contains ".." as a path component.
// Clean resolves interior ".." components against their left neighbors,
// so any surviving ".." can only be a leading component of a relative path — a reference escaping the working directory upward.
// The volume prefix is skipped so a Windows drive label ("C:") never matches.
func hasParentComponent(cleanPath string) bool {
	rest := cleanPath[len(filepath.VolumeName(cleanPath)):]
	return rest == ".." || strings.HasPrefix(rest, ".."+string(filepath.Separator))
}

// readBounded reads the remaining contents of r, hard-capped at MaxInputSize+1 bytes.
// Non-regular files are rejected before open (ErrNotRegularFile), but a regular file can still grow between its Stat and the read.
// Without this cap such a file streamed unbounded bytes into memory before validateInput ever saw the length.
// Reading one byte past the limit distinguishes "exactly at the limit" from "over the limit" so the standard ErrInputTooLarge error is produced here,
// identical to the byte-input path. op names the public file API the caller serves (see validateAndReadFile).
func (p *Processor) readBounded(r io.Reader, path, op string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(p.config.MaxInputSize)+1))
	if err != nil {
		return nil, newFileError(op, path, err)
	}
	if len(data) > p.config.MaxInputSize {
		return nil, p.inputTooLargeError(op, len(data))
	}
	return data, nil
}

// readContained enforces the AllowedBaseDir restriction for a file read.
//
// It opens the target, resolves its true on-disk path through the OS file handle (realPath),
// confirms that path is within the configured base,
// and only then reads from the already-open handle.
// Resolving through the handle (rather than the path) is what closes the containment gaps that a path-only check leaves open:
//
//   - Symlinks inside the allowed tree pointing outside it (all platforms).
//   - Windows directory junctions / reparse points, which need no privilege to create
//     and are NOT resolved by filepath.EvalSymlinks.
//
// Reading the same handle that was verified also removes the TOCTOU window between the check and the read.
// The resolved real path is used only for the containment decision and never reaches the returned error (which carries the caller-supplied path, sanitized by FileError),
// so no filesystem layout is disclosed on rejection.
func (p *Processor) readContained(cleanPath, op string) ([]byte, error) {
	absBase, err := filepath.Abs(p.config.AllowedBaseDir)
	if err != nil {
		return nil, newFileError(op, cleanPath, fmt.Errorf("invalid AllowedBaseDir: %w", err))
	}

	// Type-gate before open on the path; Stat errors are deliberately ignored so a missing or
	// unreadable target keeps failing in the open below and the base-resolution error precedence is unchanged.
	// Without this gate a FIFO inside the allowed tree would block in open(2) before any other check runs.
	if info, err := os.Stat(cleanPath); err == nil {
		if mode := info.Mode(); !mode.IsRegular() && !mode.IsDir() {
			return nil, newFileError(op, cleanPath, ErrNotRegularFile)
		}
	}

	f, err := os.Open(cleanPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, newFileError(op, cleanPath, ErrFileNotFound)
		}
		return nil, newFileError(op, cleanPath, err)
	}
	defer func() { _ = f.Close() }() // best-effort close of a read-only handle

	realTarget, err := realPath(f)
	if err != nil {
		return nil, newFileError(op, cleanPath, fmt.Errorf("failed to resolve path: %w", err))
	}

	realBase, err := resolveRealPath(absBase)
	if err != nil {
		return nil, newFileError(op, cleanPath, fmt.Errorf("invalid AllowedBaseDir: %w", err))
	}

	if !pathWithin(realBase, realTarget) {
		if p.audit != nil {
			p.audit.RecordPathTraversal(cleanPath)
		}
		return nil, newFileError(op, cleanPath, fmt.Errorf("path outside allowed directory"))
	}

	// Pre-check size against MaxInputSize on the same verified handle (no second path resolution, no TOCTOU window) so an oversized file inside the allowed tree is rejected before its contents are loaded into memory.
	// The same handle stat re-checks the file type, closing the window where a path swapped to a FIFO between the pre-open Stat and open.
	if info, err := f.Stat(); err == nil {
		if mode := info.Mode(); !mode.IsRegular() && !mode.IsDir() {
			return nil, newFileError(op, cleanPath, ErrNotRegularFile)
		}
		if err := p.errFileTooLarge(info.Mode().IsRegular(), info.Size(), op); err != nil {
			return nil, err
		}
	}

	// readBounded still enforces the byte ceiling on the actual read for files that grow after the Stat pre-check.
	return p.readBounded(f, cleanPath, op)
}

// resolveRealPath opens path, resolves its true on-disk location, and closes it.
// It is the path-based counterpart to realPath,
// used to put the base directory into the same canonical form as the target so the containment comparison is exact (including when the base itself crosses a symlink or junction).
func resolveRealPath(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // best-effort close of a read-only handle
	return realPath(f)
}

// pathWithin reports whether target is realBase or located beneath it.
// Both inputs must be cleaned, absolute paths in the same canonical form.
//
// On Windows the comparison is ASCII case-insensitive,
// matching the platform's case-insensitive filesystems (NTFS/FAT/ReFS): a base and target differing only in drive-letter or component casing denote the same location and must not fail containment.
// Both sides are normally canonicalized by realPath,
// but casing can still differ across junction boundaries.
// Other platforms compare byte-exactly, as before.
func pathWithin(realBase, target string) bool {
	base := filepath.Clean(realBase)
	if !strings.HasSuffix(base, string(filepath.Separator)) {
		base += string(filepath.Separator)
	}
	target = filepath.Clean(target) + string(filepath.Separator)
	if runtime.GOOS == "windows" {
		// internal.AsciiFoldHasPrefix is the shared ASCII-fold prefix comparison
		// (also used by the media scanner and the sanitizer's scheme policy);
		// the separator-aligned boundaries pathWithin feeds it need no extra setup.
		return internal.AsciiFoldHasPrefix(target, base)
	}
	return strings.HasPrefix(target, base)
}
