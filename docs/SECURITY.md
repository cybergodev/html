# Security Policy

## Overview

The `github.com/cybergodev/html` library is designed with security as a core principle. This document outlines the security measures, threat model, and best practices for using this library safely in production environments.

## Security Architecture

### Defense-in-Depth Strategy

The library implements multiple layers of security controls:

1. **Input Validation** - All inputs validated at API boundaries
2. **Resource Limits** - Configurable limits prevent resource exhaustion
3. **Safe Parsing** - Uses battle-tested `golang.org/x/net/html` parser
4. **Content Sanitization** - Removes dangerous content by default
5. **Thread Safety** - Concurrent access protected with proper synchronization
6. **Error Handling** - No panics, all errors returned explicitly

## Threat Model

### Protected Against

#### 1. Denial of Service (DoS)

**Input Size Attacks**
- **Threat**: Malicious actors submit extremely large HTML documents to exhaust memory
- **Mitigation**: `MaxInputSize` limit (default: 50MB)
- **Validation**: Input size checked before processing
- **Error**: Returns `ErrInputTooLarge` when exceeded

```go
cfg := html.DefaultConfig()
cfg.MaxInputSize = 10 * 1024 * 1024 // 10MB limit
processor, err := html.New(cfg)
```

**Deeply Nested HTML (Billion Laughs Attack)**
- **Threat**: Exponentially nested elements cause stack overflow or excessive processing
- **Mitigation**: `MaxDepth` limit (default: 500 levels)
- **Validation**: DOM depth validated using iterative traversal (avoids stack overflow in the validator itself)
- **Error**: Returns `ErrMaxDepthExceeded` when exceeded

```go
cfg := html.DefaultConfig()
cfg.MaxDepth = 50 // Limit nesting to 50 levels
```

**Processing Timeout**
- **Threat**: Complex HTML causes indefinite processing
- **Mitigation**: `ProcessingTimeout` (default: 30 seconds)
- **Validation**: Operations respect context deadlines
- **Error**: Returns `ErrProcessingTimeout` when exceeded
- **Goroutine Safety**: Maximum 1000 concurrent timeout goroutines to prevent resource exhaustion
- **Tuning**: the deadline is wall-clock, not CPU time. Workloads that intentionally process very large documents under CPU pressure (batch pipelines, container CPU limits) should raise the value or set `0` (input size remains bounded by `MaxInputSize`) — a 30s budget can kill legitimate work, not only hostile input.

**Cache Exhaustion**
- **Threat**: Unique inputs fill cache memory
- **Mitigation**: `MaxCacheEntries` (default: 2000) *and* the `MaxCacheMemoryBytes` byte budget (default: 128 MB) with LRU eviction; a single result larger than the budget is never cached
- **Validation**: Cache size enforced with automatic eviction
- **Cleanup**: Background cleanup of expired entries (configurable interval, default: 5 minutes)

**Tree Traversal**
- **Threat**: A document shaped to blow up a traversal's working set or CPU
- **Mitigation**: Traversals are uncapped but bounded by the input itself: `MaxInputSize` bounds the parse and therefore the node count, and `MaxDepth` bounds nesting depth before any recursive pass runs. The iterative traversal stack holds one pointer per pending node, so its worst case is a flat document (millions of siblings under one parent) — measured at 22MB of stack growth for a 7MB, 1M-node document, against 61MB for the parsed DOM. Lower `MaxInputSize` if that bound matters for your workload.
- **Note**: An earlier 50,000-visited-node cap stopped traversal *silently*. Because
  a legal 50MB document can contain far more nodes than that, it truncated legal
  input rather than hostile input, and it did so inconsistently: media, links,
  `<base>` detection, the title fallback, link text, table rows, and the
  `[IMAGE:n]`/`[LINK:n]` counters in large tables were dropped while the text pass
  over the same tree kept running — producing wrong results with no error.

#### 2. Code Injection

**Script Injection (XSS)**
- **Threat**: Malicious `<script>` tags execute in downstream applications
- **Mitigation**: `EnableSanitization` removes dangerous tags and attributes
- **Default**: Enabled by default
- **Scope**: Dangerous content stripped from the parsed DOM tree during a dedicated sanitization pass

**Removed Tags** (10 tags):
- `<script>`, `<style>`, `<noscript>` - Script and style containers
- `<iframe>`, `<embed>`, `<object>` - Embedded content (potential XSS vectors)
- `<input>`, `<button>` - Form controls (potential CSRF/UI redress)
- `<svg>` - Can contain JavaScript and event handlers
- `<math>` - Can be abused for XSS in some browsers

> **Note:** The `<form>` container is intentionally **not** removed. Server frameworks
> (ASP.NET WebForms, JSF, JSP) commonly wrap the entire page body in a single
> `<form>`, so removing it would discard all visible content. Text extraction never
> renders or submits forms, so only the form controls (`<input>`/`<button>`) are
> stripped while `<form>` content is preserved.
>
> **Note (reader mode):** the `ReadPage*` pipeline unwraps `<button>` instead of dropping
> it whole: the element is removed, but its child text is spliced into the parent so a
> menu's button-carried labels survive the navigation-preserving reading view. No
> interactive control surface survives in either mode.

```go
cfg := html.DefaultConfig()
cfg.EnableSanitization = true // Default: true
```

**Event Handler Injection**
- **Threat**: Inline event handlers execute JavaScript in downstream applications
- **Mitigation**: All event handler attributes removed during sanitization

**Removed Event Handler Attributes** (prefix-based catch-all):
- All attributes whose lowercased key starts with `on` are removed via a length-guarded two-byte prefix check (`key[0] == 'o' && key[1] == 'n'`)
- This covers every current and future event handler, including (non-exhaustive):
  `onclick`, `onerror`, `onload`, `onmouseover`, `onsubmit`, `onchange`, `oninput`,
  `onkeydown`, `onkeyup`, `onfocus`, `onblur`, `ondrag`, `ondrop`, `oncopy`, `onpaste`,
  `ontouchstart`, `onpointerdown`, `onanimationstart`, `ontransitionend`, etc.
- **Other dangerous attributes**: `formaction` (can override form action), `autofocus` (can be used for phishing)

**Dangerous URI Schemes**
- **Threat**: `javascript:`, `vbscript:`, `data:` URLs execute code
- **Mitigation**: URI validation removes dangerous schemes
- **Blocked Schemes**: `javascript:`, `vbscript:`, `file:`
- **Validated Schemes**: `data:` URLs validated for size (100,000 bytes max), safe content, and media type whitelist
- **Additional Protection**: NFC Unicode normalization and fullwidth character normalization to prevent bypass attacks
- **SVG Block**: `image/svg+xml` data URLs explicitly blocked — by the DOM sanitizer *and* by `IsValidURL`, which gates the non-sanitizing paths (`ExtractAllLinks`, the raw-HTML media scan); both enforce the same `safeMediaTypes` whitelist via the shared `dataURLMediaType` extraction

#### 3. Resource Exhaustion

**Memory Exhaustion**
- **Threat**: Large documents or cache consume all available memory
- **Mitigation**:
  - Input size limits (50MB default)
  - Cache bounded by entry count (`MaxCacheEntries`, default 2,000) *and* a byte budget (`MaxCacheMemoryBytes`, default 128 MB) with LRU eviction; results larger than the budget are never cached
  - Efficient string builders with pre-allocated capacity
  - Non-regular, non-directory files (FIFOs, devices, sockets) are rejected with `ErrNotRegularFile` before `open` — a FIFO cannot block the caller waiting for a writer; regular files stay hard-capped at `MaxInputSize+1` bytes (`readBounded`) against Stat→read growth the size pre-check cannot see
  - Audit log entries capped (`AuditConfig.MaxEntries`, default 10,000) with drop-oldest-half eviction; `AuditEntry.URL` truncated to 256 chars on every record
  - No unbounded allocations: every growth path (input, cache, tables, audit log) is capped by one of the limits above

**Regex DoS (ReDoS)**
- **Threat**: Malicious input causes catastrophic backtracking in regex
- **Mitigation**:
  - Production code contains no regex at all; the media-URL scan is a hand-rolled scanner
    (`internal/media.go`'s `ScanMediaURLs`) that touches only candidate bytes,
    so it cannot backtrack catastrophically
  - Media scanning is only applied to size-limited content (`maxHTMLForMediaScan = 1,000,000 bytes`, config.go)
  - Match limits enforced (`maxMediaMatches = 1000`); the raw tag-attribute scan caps per collected value
  - The scan additionally only runs when a media signature is actually present (`HasMediaReference` pre-gate)

```go
// Illustrative — the real path additionally gates on len > 0 and a
// HasMediaReference() pre-scan, so the media scan only runs when a media
// signature is actually present (see extractMedia in the root package's media.go).
if len(htmlContent) <= maxHTMLForMediaScan {
    internal.ScanMediaURLs(htmlContent, true, maxMediaMatches, func(url string) bool {
        // … classify and record url …
        return true
    })
}
```

**URL Length Attacks**
- **Threat**: Extremely long URLs in attributes cause memory issues
- **Mitigation**: URL length limited to 2000 characters (internal `maxURLLength`)
- **Validation**: URLs exceeding limit are silently ignored

**Data URL Attacks**
- **Threat**: Large data URLs exhaust memory
- **Mitigation**: Data URL length limited to 100,000 bytes (internal `maxDataURILength`)
- **Validation**: Data URLs exceeding limit are rejected
- **Media type whitelist**: Only safe types allowed (GIF, JPEG/JPG, PNG, WebP, BMP, ICO/x-icon/vnd.microsoft.icon, AVIF, APNG, WOFF/WOFF2, TTF, OTF, PDF); `application/font-woff` and `application/font-woff2` aliases also accepted
- **Base64 validation**: Character set validated for base64-encoded data URLs

#### 4. Cache Poisoning

**Hash Collision Attacks**
- **Threat**: Crafted inputs produce same cache key, causing incorrect results
- **Mitigation**: Non-cryptographic `hash/maphash` digest (AES-NI accelerated; seeded randomly per process for hash-flooding resistance) with 128-bit (16-byte) output for cache keys (effective collision resistance ~64 bits; the second 8 bytes are derived from the first 8 via a splitmix64 finalizer, providing output-space separation but not doubling collision entropy)
- **Key generation**: Config flags + format options + the complete input bytes. Every byte participates in the digest: an earlier version sampled five ~819-byte windows of documents over 64KB, which made the key blind to the unsampled middle — two same-length documents differing only there collided and the second extraction was served the first document's cached result. `hash/maphash` runs on AES-NI at roughly 11-13 GB/s (measured), so even a 10MB document is hashed in under a millisecond — small against the parse and traversal it gates.

**Cache Timing Attacks**
- **Threat**: Timing differences reveal cached vs. non-cached content
- **Mitigation**: Not applicable - library is not cryptographic
- **Note**: Cache hits are observable through statistics API (by design)

#### 5. Unsafe Package Usage

**Controlled Unsafe Operations**
The library uses `unsafe` in a limited number of locations for performance-critical operations:

1. **`internal/unsafe.go`** - Zero-allocation string/bytes conversions:
   - `BytesToString(b []byte) string` - Read-only conversion for encoding detection output (input bytes are never mutated)
   - Callers must respect the read-only contract (documented in the function comment)
   - Safe memory-isolated encoding conversion is available via `DetectAndConvertToUTF8StringSafe` in `internal/encoding.go`

2. **`internal/encoding.go`** - Encoding detection:
   - Uses `unsafe.Pointer` for performance-critical byte processing during character encoding detection

(`cachekey.go` previously used `unsafe` in a hand-rolled xxHash-style hash; it now hashes with `hash/maphash` and contains no `unsafe` operations.)

**Safety Properties**:
- All unsafe operations are read-only (no mutation of underlying data)
- String-to-bytes conversion: returned slices are never modified (backed by immutable Go strings)
- Full documentation in code comments at each usage site
- Safe memory-isolated alternatives available for encoding conversion

**Security Assessment**:
- All usage sites well-documented with safety comments
- Read-only operations (no mutation)
- Lifetime bounded to original string/slice scope
- No memory safety violations possible

#### Pooled Scratch Memory (Opt-In)

`Config.SecurePoolClear` (enabled by `HighSecurityConfig`) zeroes pooled internal scratch buffers — document text, entity-decode scratch, traversal node slices — before they are handed back for reuse, so one document's content is not readable in pooled memory while the next is processed.

Scope of the guarantee:
- Extracted results are ordinary Go strings; they are never zeroed and persist until garbage collection
- Buffers above the pool size caps (64 KiB byte buffers / 8192-element node slices) are dropped rather than cleared
- Pooled objects are additionally bounded by `sync.Pool` GC semantics (dropped within one to two GC cycles regardless of this setting)
- Small overhead (~5-10%) on pool operations when enabled

### Not Protected Against

#### 1. Malicious HTML Content

**Phishing Content**
- **Scope**: Library extracts content as-is
- **Responsibility**: Application must validate extracted URLs and text
- **Recommendation**: Implement URL allowlists/blocklists in application layer

**Misleading Links**
- **Scope**: Library preserves link text and URLs without validation
- **Responsibility**: Application must verify link destinations
- **Detection**: `LinkInfo.IsExternal` is true for absolute (http/https or protocol-relative) URLs — including same-domain ones — and false for relative URLs; compare hosts yourself for a strict external-link check

#### 2. Privacy Concerns

**Tracking Pixels**
- **Scope**: Image URLs extracted without filtering
- **Responsibility**: Application must filter tracking domains
- **Detection**: Check `ImageInfo.Width` and `ImageInfo.Height` for 1x1 images

**Third-Party Embeds**
- **Scope**: Video/audio embed URLs extracted without validation
- **Responsibility**: Application must validate embed sources
- **Detection**: Use `VideoInfo.Type == "embed"` to identify embeds

#### 3. Content Validation

**Inappropriate Content**
- **Scope**: Library does not filter offensive or inappropriate text
- **Responsibility**: Application must implement content moderation

**Copyright Violations**
- **Scope**: Library extracts all content without rights verification
- **Responsibility**: Application must respect copyright and licensing

## Security Best Practices

### 1. Configuration Hardening

**Production Configuration**
```go
cfg := html.DefaultConfig()
cfg.MaxInputSize = 5 * 1024 * 1024     // 5MB - adjust based on use case
cfg.ProcessingTimeout = 10 * time.Second // Fail fast
cfg.MaxCacheEntries = 500                // Limit memory usage
cfg.CacheTTL = 30 * time.Minute          // Expire stale entries
cfg.WorkerPoolSize = 4                   // Limit concurrency
cfg.EnableSanitization = true            // Always enable
cfg.MaxDepth = 50                        // Prevent deep nesting
processor, err := html.New(cfg)
```

**Untrusted Input Configuration**
```go
cfg := html.HighSecurityConfig() // Pre-configured for strict security
processor, err := html.New(cfg)
```

Or manually:

```go
cfg := html.DefaultConfig()
cfg.MaxInputSize = 1 * 1024 * 1024    // 1MB - strict limit
cfg.ProcessingTimeout = 5 * time.Second // Very short timeout
cfg.MaxCacheEntries = 100               // Small cache
cfg.CacheTTL = 5 * time.Minute          // Short TTL
cfg.EnableSanitization = true           // Critical
cfg.MaxDepth = 30                       // Conservative depth
processor, err := html.New(cfg)
```

### 2. Input Validation

**Always Validate Before Processing**
```go
func processUserHTML(userInput []byte) (*html.Result, error) {
    // 1. Validate input is not empty
    if len(userInput) == 0 {
        return nil, errors.New("empty input")
    }

    // 2. Check size before passing to processor
    if len(userInput) > 10*1024*1024 {
        return nil, errors.New("input too large")
    }

    // 3. Process with configured limits
    return processor.Extract(userInput)
}
```

### 3. Error Handling

**Never Ignore Errors**
```go
result, err := processor.Extract(htmlBytes)
if err != nil {
    log.Printf("HTML extraction failed: %v", err)

    if errors.Is(err, html.ErrInputTooLarge) {
        return nil, fmt.Errorf("document too large: %w", err)
    }
    if errors.Is(err, html.ErrMaxDepthExceeded) {
        return nil, fmt.Errorf("document too complex: %w", err)
    }
    if errors.Is(err, html.ErrProcessingTimeout) {
        return nil, fmt.Errorf("processing timeout: %w", err)
    }

    return nil, err
}
```

### 4. Resource Management

**Always Close Processor**
```go
processor, err := html.New()
if err != nil {
    log.Fatal(err)
}
defer processor.Close() // Critical: releases cache and background goroutines

result, err := processor.Extract(htmlBytes)
```

**Monitor Resource Usage**
```go
stats := processor.GetStatistics()
if stats.TotalProcessed > 0 {
    log.Printf("Cache hit rate: %.2f%%",
        float64(stats.CacheHits)/float64(stats.TotalProcessed)*100)
}
```

### 5. Output Sanitization

**Sanitize Extracted Content**
```go
result, err := processor.Extract(htmlBytes)
if err != nil {
    return err
}

// Sanitize URLs before use
for _, link := range result.Links {
    if !isAllowedDomain(link.URL) {
        log.Printf("Blocked suspicious URL: %s", link.URL)
        continue
    }
}

// Filter tracking pixels
for _, img := range result.Images {
    if img.Width == "1" && img.Height == "1" {
        log.Printf("Skipping tracking pixel: %s", img.URL)
        continue
    }
}
```

### 6. Concurrent Usage

**Thread-Safe by Design**
```go
processor, err := html.New()
if err != nil {
    log.Fatal(err)
}
defer processor.Close()

var wg sync.WaitGroup
for i := 0; i < 100; i++ {
    wg.Add(1)
    go func(content []byte) {
        defer wg.Done()
        result, err := processor.Extract(content)
        // ... handle result
    }(htmlDocs[i])
}
wg.Wait()
```

**Batch Processing**
```go
// Use built-in batch processing for efficiency
br := processor.ExtractBatch(htmlDocs)

// Check individual results
for i, result := range br.Results {
    if result == nil {
        log.Printf("Item %d failed: %v", i, br.Errors[i])
        continue
    }
}
```

**Buffer ownership**

A returned `Result` never aliases the caller's input `[]byte`; the caller may
reuse or overwrite its buffer the moment `Extract` returns. This holds on the
timeout path too: with `ProcessingTimeout > 0` (the default) the deadline
returns to the caller while the parser is still winding down on another
goroutine, so the decoded document is a private copy in that mode rather than a
zero-copy view of the input. Callers that pool their own input buffers therefore
need no coordination with the library.

Synchronization obligations that remain with the caller:

- Do not mutate a `Config` after passing it to `New`; copy it first if per-call
  settings are needed (the built-in `ExtractToMarkdown*` family already does).
- A custom `Scorer` or `AuditSink` is invoked from multiple goroutines when a
  processor is shared, and must synchronize its own state.

### 7. Audit Logging

**Enable Audit Logging for Security Monitoring**
```go
cfg := html.DefaultConfig()
cfg.Audit = html.AuditConfig{
    Enabled:            true,
    LogBlockedTags:     true,
    LogBlockedAttrs:    true,
    LogBlockedURLs:     true,
    LogInputViolations: true,
    LogDepthViolations: true,
    LogTimeouts:        true,
    LogEncodingIssues:  true,
    LogPathTraversal:   true,
    Sink:               html.NewChannelAuditSink(100),
}
processor, err := html.New(cfg)
```

## Dependency Security

### Minimal Attack Surface

**Dependencies**:
- `golang.org/x/net/html` - Official Go supplementary network libraries (HTML5 parser)
- `golang.org/x/text` - Official Go text processing libraries (encoding detection)

Both maintained by the Go team. These are the only two **direct** dependencies;
`x/net` and `x/text` transitively pull in a handful of additional `golang.org/x`
modules (`crypto`, `sys`, `sync`, `mod`, `tools`, `term`), all also maintained by
the Go team.

**Dependency Verification**
```bash
# Verify dependencies
go mod verify

# Check for known vulnerabilities
govulncheck ./...

# Update to latest secure version
go get -u golang.org/x/net/html
go get -u golang.org/x/text
go mod tidy
```

### Supply Chain Security

**Module Verification**
```bash
# Enable Go module checksum database
export GOSUMDB=sum.golang.org

# Verify module authenticity
go mod download
go mod verify
```

## Vulnerability Reporting

### Reporting a Vulnerability

If you discover a security vulnerability, please follow responsible disclosure:

1. **Do Not** open a public GitHub issue
2. **Preferred**: use [Private Vulnerability Reporting](https://github.com/cybergodev/html/security/advisories/new) — enable it in *Settings → Code security and analysis* if not yet active
3. **Include**:
   - Description of the vulnerability
   - Steps to reproduce
   - Potential impact
   - Suggested fix (if any)

### Response Timeline

- **24 hours**: Initial acknowledgment
- **7 days**: Preliminary assessment
- **30 days**: Fix development and testing
- **Coordinated disclosure**: After fix is released

### Security Updates

Security fixes are released as:
- **Patch versions** (1.0.x) for minor issues
- **Minor versions** (1.x.0) for moderate issues
- **Immediate patches** for critical vulnerabilities

## Security Testing

### Automated Testing

The library includes comprehensive security-focused tests with **~98% code coverage** on the extraction packages (main package 98.2%; `internal` 97.9%, `internal/table` 97.8%; the `internal/testutil` helper package is lower, ~79%; via `go test -cover ./...`):

```bash
# Run all tests including security tests
go test -v ./...

# Run with race detector
go test -race ./...

# Run concurrency tests
go test -v -run TestConcurrent

# Run with coverage
go test -cover ./...
```

### Security Test Coverage

- Input validation tests (size limits, depth limits, timeout)
- XSS prevention tests (sanitization effectiveness)
- Resource limit tests (cache, memory, allocations)
- Concurrent access tests (race conditions, thread safety)
- URL validation tests (dangerous schemes, length limits, Unicode bypass)
- Data URL validation tests (size limits, content validation, media type whitelist)
- Path traversal tests (file extraction security)
- Panic recovery tests (defense-in-depth)

### Panic Containment (SEC-003)

Public API must never panic, in two distinct senses — both are enforced by
tests in `panic_test.go` (the black-box suite that consolidated the former
`panic_protection_test.go` and `panic_audit_test.go`) and
`panic_api_regression_test.go`.

1. **Recovered panics.** Work performed on behalf of a caller runs under
   `recoverPanic` (the `Extract*`/`ExtractAllLinks*`/`ExtractTo*` families), or
   in a worker goroutine that recovers per item (`ExtractBatch*`), or inside a
   `defer`-recover around a user extension point (`AuditSink.Write`,
   `AuditSink.Close`, the cache sweeper). A panic there — an internal bug, a
   custom `Scorer`, or a misbehaving sink — surfaces as `ErrInternalPanic` or as
   a per-item batch error, never as a crash.
2. **Panics recover cannot reach.** An allocation the runtime refuses aborts the
   process (fatal OOM is not a panic), and a method called directly by the
   caller has no recover above it. Those are prevented by construction instead:
   - `NewChannelAuditSink` clamps `bufferSize` to `[0, 100000]`. A channel is
     charged its full capacity up front, so an unchecked size was a one-line
     `make(chan, 1<<40)` abort.
   - Zero-value sinks (`var s html.LoggerAuditSink`, `LoggerAuditSink.logger` is
     nil; `var s html.ChannelAuditSink`, no channel to `close`) are no-ops rather
     than nil dereferences.
   - The exported error types are nil-safe. A typed-nil pointer stored in an
     `error` variable is non-nil as an interface, so `Error`, `Unwrap`,
     `SafePath`, and `MarshalJSON` are reached with a nil receiver by ordinary
     code such as `log.Printf("%v", err)` and `errors.Is`.
   - `Result.MarshalJSON` returns `null` for a nil receiver, matching what
     `encoding/json` itself produces.

Sizes are the one class of caller input the library cannot fully defend: a
request that is within the documented maxima but still larger than available
memory (an enormous `MaxInputSize` on a small host) ends in a runtime abort, as
it would for any Go program that allocates on request.

### Fuzzing

**Recommended Fuzzing Targets**
```go
func FuzzExtract(f *testing.F) {
    processor, err := html.New()
    if err != nil {
        log.Fatal(err)
    }
    defer processor.Close()

    f.Fuzz(func(t *testing.T, data []byte) {
        processor.Extract(data)
        // Should never panic
    })
}
```

### Security Audit Checklist

- [x] Input validation on all public APIs
- [x] Resource limits enforced
- [x] No panics in production code (panic recovery in all public methods)
- [x] All errors properly handled
- [x] Thread-safe concurrent access
- [x] Controlled `unsafe` package usage (read-only operations with full documentation)
- [x] No arbitrary code execution
- [x] Regex patterns are safe (pre-compiled, size-limited, match-limited)
- [x] Cache keys use collision-resistant hashing
- [x] Dependencies are up to date

## Compliance

### OWASP Top 10 (2021)

| Risk | Status | Mitigation |
|------|--------|------------|
| A01: Broken Access Control | N/A | Library does not handle authentication |
| A02: Cryptographic Failures | N/A | No cryptographic operations |
| A03: Injection | Protected | Content sanitization, no code execution |
| A04: Insecure Design | Protected | Defense-in-depth architecture |
| A05: Security Misconfiguration | Protected | Secure defaults, validation |
| A06: Vulnerable Components | Protected | Minimal dependencies, regular updates |
| A07: Authentication Failures | N/A | Library does not handle authentication |
| A08: Software/Data Integrity | Protected | Module verification, checksums |
| A09: Logging Failures | Configurable | Audit logging available (opt-in) |
| A10: Server-Side Request Forgery | N/A | Library does not make network requests |

### CWE Coverage

- **CWE-20**: Input Validation - Comprehensive validation
- **CWE-79**: XSS - Content sanitization with tag/attribute removal
- **CWE-89**: SQL Injection - N/A (no database access)
- **CWE-119**: Buffer Overflow - Go memory safety
- **CWE-190**: Integer Overflow - Validated limits
- **CWE-400**: Resource Exhaustion - Resource limits (DoS protection)
- **CWE-770**: Allocation without Limits - Size limits enforced
- **CWE-835**: Infinite Loop - Depth limits, timeouts

## Security Changelog

> This section highlights security-relevant changes per release. For the complete
> change history (features, performance, bug fixes), see [CHANGES.md](../CHANGES.md).

### v1.5.3 (unreleased, 2026-12-23) — Full audit hardening (continued)

A second full-repo audit round (five parallel adversarial reviews + fuzzing + race
detection) closed the following; output- and extraction-behavior changes are
fail-closed or confined to hostile shapes:

Code injection / output integrity:

- Base candidates are now control-byte gated (`internal.HasControlByte`, the same byte
  class `IsValidURL` rejects on every collected URL — C0 controls and DEL): the
  `<base>`/`rel=canonical`/`og:url`/first-absolute-href ladder, the caller `Config.BaseURL`,
  and the metadata `CanonicalURL` gate previously accepted values with interior LF/CR/tab —
  `strings.TrimSpace` trims edges only and the scheme predicate strips those bytes solely
  for its own comparison. The base is the one URL component `IsValidURL` never sees, and
  `NormalizeBaseURL` does not cut at control bytes, so every URL resolved against such a
  base inherited the raw byte; in reader-mode Markdown a destination containing a raw LF
  terminates at it for every conforming renderer, breaking every link on the page. A
  rejected candidate now falls through the ladder like a rejected scheme
- `VideoInfo.Poster` now passes the same `IsValidURL` scheme gate as `src`: with
  sanitization disabled (a legal configuration), a hostile
  `poster="javascript:…"`/`data:text/html…` previously reached the public struct
  and JSON unvalidated. An invalid poster blanks the field; the video itself stays
- Render/RenderText titles are hardened: embedded newlines in a page-controlled
  `og:title`/JSON-LD headline are collapsed unconditionally (they forged
  additional `# ` headings above every real section — a prompt-injection surface
  for the documented LLM consumer), and under `EscapeMarkdownHTMLChars` the
  title gets the same literal-HTML/bracket escape the section text gets. The raw
  title remains on `ReadResult.Title`
- The opt-in `EscapeMarkdownHTMLChars` escape now also covers `[`/`]` on the
  construct-free plain surfaces (Extract's plain path, reader `PlainText`,
  `RenderText`): page text shaped like `[label](javascript:…)` composed a live,
  attacker-chosen-destination link in the explicitly link-free output. The linked
  forms are unchanged (they carry the library's own constructs and escape labels)
- With the default inline image format (`none`), a resolvable `[IMAGE:n]`
  placeholder inside a link label no longer leaks literally into the linked form
  while `PlainText` stripped it — the label drops the token and both forms keep
  the same words (`markdown`/`html`/`placeholder` image formats are unaffected)
- The hidden-element class-token scan no longer makes its trailing-boundary
  decision from raw bytes: a non-ASCII byte after a matched token restarts the
  exact Unicode-lowered scan (`class="hiddenİ"` — İ lowers to ASCII `i` — was
  wrongly removed as a longer-word false positive)
- Form feed (U+000C) joins the CSS whitespace set in the hidden-style matcher's
  property/value trim: FF is CSS `<whitespace-token>` whitespace, so a browser
  parses `style="\fdisplay:none"`, `display\f:none`, and `display:\fnone` as real
  hiding declarations, while the matcher's four-byte trim set left the FF in
  place and every one of those spellings leaked hidden content (the `!important`
  strip in the same function already treated `\f` as whitespace)
- The shared CSS declaration matcher skips matched-but-empty declarations
  (`behavior:;`, `behavior:!important` stripped to nothing) in favor of a later
  real declaration: the single-shot consumers previously failed open — the
  sanitizer treated a dangerous property as absent while a later
  `behavior:url(evil)` existed — and the table cell's last-recognized-wins
  `text-align` cascade broke on an empty first declaration

Resource exhaustion:

- Table rowspan fills are bounded: a fill repeats its origin cell's text in
  every spanned row, so a 58KB input with a 40KB origin cell rendered ~40MB of
  Markdown (≈689×, scaling to the rowspan cap). Fills larger than 200 bytes —
  and fills beyond a 64KB per-table cumulative budget — now render as the `^`
  continuation marker; realistic tables render byte-identically
- The table rowspan grid rebuild and width-estimate replay are skipped above
  `maxGridCells` rows (a narrow, million-row table of rowspan cells built an
  O(rows) grid), and the width replay stops once the width provably exceeds the
  rendered cap
- The depth-validation traversal stack is no longer pooled above 8192 entries:
  one flat hostile document previously left a ~100-200MB backing array in the
  sync.Pool, taxing every later extraction on that P with a full-capacity clear
- `FindListingContainer`'s metrics memo is walk-scoped and consulted inside the
  measurement fold itself: an earlier revision memoized by direct article child, but a
  node is the direct article child of exactly one container, so every entry was written
  once and never read — the nested-card-spine re-walk it claimed to remove survived in
  full (O(text·depth): a 400-deep `<article>` spine over 8MB of text measured ~3.9s,
  linear in BOTH text and depth, ~57 input bytes per level to reach the `MaxDepth`
  ceiling against the default watchdog). The fold now stores metrics for every
  `<article>` node it composes and returns on a hit without descending — metrics(n) is
  a pure function of the tree (the inside-link flag is fixed by the ancestor chain,
  skip rules are node-local), so the memo cannot change any verdict (pinned by
  `TestFindListingContainerMemoEquivalence` plus the timing-free
  `TestListingMemoCoversNestedSpine`); the hostile shape now costs one fold plus
  per-level lookups (measured ~30ms probe at the same scale), with entries bounded by
  the document's `<article>` count
- The cache byte-budget estimate uses per-type overheads (ImageInfo ≈ 96 B,
  LinkInfo ≈ 72 B, …) instead of a flat 64 B, so image/link-dense results no
  longer undershoot `MaxCacheMemoryBytes` by a real fraction of tight budgets
- The raw tag-attribute scan's match cap is enforced per collected value (a tag
  carrying both requested attributes appended one value past the per-tag check),
  and a non-positive cap collects nothing without scanning

Correctness / contract fidelity:

- The article-scoring fold now inherits the inside-link flag from
  removal-marked `<a>` elements (the `Score()` reference derives it from the
  ancestor chain), restoring the documented "identical to scoring each element
  with Score" equivalence for candidates under class-marked anchors
- `<meta http-equiv=Content-Type>` charset declarations now tolerate whitespace
  around `=` and a quoted label in the content form (`charset = gbk`,
  `charset='gbk'` — WHATWG prescan steps 8-10); both were silently ignored
  before, and the quoted form fed a non-servable label
- The raw tag-attribute scan, the text pass, and the link/image collector now
  agree when a custom scorer hands back a skip-element content root (the text
  pass exempted the traversal root inconsistently, producing populated links
  with silently empty Text)
- Custom `ScoringConfig` first-byte dispatch tables can no longer silently wrap
  at the 256th distinct initial (uint16 class ids), and `SubstringRemovePatterns`
  are lowercased at construction like the other pattern tables, so uppercase
  custom entries match in both scan paths
- `FileError` documentation now states the residual disclosure channel:
  `Error()`/`MarshalJSON` sanitize, but unwrapping the chain (`errors.Unwrap`,
  `%+v` error trees, `errors.As` to `*fs.PathError`) reaches the raw OS error
  message with the full path — deliberate, to keep `errors.Is(err,
  fs.ErrPermission)` working
- The processing-timeout straggler memory envelope (cap × (MaxInputSize + DOM))
  and the process-global nature of the concurrency admission cap are documented
  at `maxTimeoutGoroutines`

### v1.5.3 (unreleased, 2026-12-23) — Full audit hardening

DoS (quadratic passes made linear, all now bounded by one O(N) scan):

- Reader-mode `stripLinkTokens` gained the same `noEndTagFrom` floor `formatInlineLinks` has: page text dense with unmatched `[LINK:n]` markers no longer rescans the whole tail per marker (~31s of CPU per MB before)
- Reader-mode `mergeAdjacentSections` accumulates run text through a pre-sized builder instead of `+=` per merge (O(T·K) memcpy amplifier on many same-kind sections)
- `imageByPosition` gained an ascending-verified binary-search path (mirroring the links side): pages dense with out-of-range `[IMAGE:n]` tokens no longer pay a full image-list scan per token
- The `<ol>` list-marker ordinal is cached per walk (`listOrdinalCache`): a 1MB hostile `<ol>` no longer costs k²/2 sibling visits
- `collectContentMetrics` tracks link nesting during traversal instead of walking the parent chain per text node — O(N) at any depth (a 500-deep wrapper over millions of text leaves previously burned ~10⁹ pointer hops per call, uncancellable)
- Table rendering gained `maxTableColumns` (1000, the HTML colspan ceiling) and a tighter `maxGridCells` (2²⁰ → 2¹⁸): a 27KB hostile table previously produced 2.18MB of output and ~424MB of allocation churn. The caps bound each table (~10× less than before); total amplification stays linear in table count, so `MaxInputSize` remains the total bound

Code injection:

- `Result.CanonicalURL` is now scheme-gated: attacker-chosen `javascript:`/`data:` values in `og:url` content or a canonical href no longer reach the public output field (the metadata pass runs pre-sanitization, and `content` is not a URI attribute the sanitizer checks)
- Detected base candidates (`<base>`/canonical/og:url) must now be absolute HTTP(S)/protocol-relative URLs, are whitespace-trimmed, and pass the shared dangerous-scheme predicate — a relative, padded, or protocol-relative dangerous declaration (`//javascript:…`, including via the first-absolute-href fallback and the `<base>` tag's own href) no longer steers every resolved URL; the caller's `Config.BaseURL` is trimmed the same way
- With a DETECTED base, the external/internal classification follows the resolved (output) form: a relative href can no longer slip past `IncludeExternalLinks=false` as an absolute cross-origin URL
- Fullwidth `ＤＡＴＡ:` URIs now pass through the same normalization pipeline as `javascript:` — the data-URL size/media gates can no longer be bypassed by fullwidth spelling (fail-closed; browsers do not fold fullwidth in schemes either)
- `isValidDataURLWithAudit` now records an audit event on every rejection path (a leading C0 edge byte previously produced the sanitizer's one silent rejection)
- `sanitizeStyleValue` drops any style value containing a backslash (CSS escape sequences such as `\65xpression(…)` contain none of the literal blocklist substrings; no metadata reader needs backslashes)
- Markdown output gains opt-in `Config.EscapeMarkdownHTMLChars` (enabled by `HighSecurityConfig`): entity-decoded page text that reads as a literal HTML tag is backslash-escaped in composed Markdown (`\<`/`\>`), de-fanging downstream renderers with raw-HTML enabled while keeping the text byte-faithful; skipped when an inline format is HTML (those constructs are intentional)
- `escapeMarkdownText` (image alt) and `escapeMarkdownLinkLabel` (link labels) now both escape the backtick — a backtick in a label paired with the next backtick in the paragraph, swallowing everything between into one code span — and `escapeMarkdownURLDest` percent-encodes backslashes (a trailing `\` escaped the writer's own closing `)`)
- The meta-charset scan tokenizes `<meta>` attributes quote-aware: `charset=` inside another attribute's value (`content="charset=big5 test"`) or an attribute name (`data-charset="big5"`) is no longer honored — closing a charset-confusion primitive — and `charset` is accepted only standalone or inside `http-equiv=Content-Type`'s content, per the WHATWG prescan

Extraction integrity:

- The hidden-element policy normalizes style values the way browsers resolve them: `/*…*/` comments, single-character value escapes, and the grammar-legal `! important` whitespace no longer evade `display:none` detection
- Word-boundary scans treat LF/CR/FF as HTML5 class-token separators — a class attribute pretty-printed across lines is two tokens to every browser and now to the removal/scoring scans as well
- The article scorer counts only text-bearing `<p>` elements toward the paragraph bonus and caps the bonus at 100 paragraphs: millions of auto-closed `<p>` elements (≈4 input bytes each) can no longer drive the score past 10⁹ and hijack node selection
- The title fallback ladder prunes `template`/`svg`/`math` subtrees: an SVG icon tooltip or inert template fragment can no longer become `Result.Title`
- `LinkInfo.Text` uses the same visible-text policy as the rendered label (template/svg/math/head/title subtrees skipped in both)
- Encoding: undeclared double-byte CJK documents (GBK/Shift_JIS/EUC-KR/Big5) with dense high-byte content now arbitrate to a double-byte candidate instead of decoding as windows-1252/windows-1251 mojibake with a nil error (the legacy-default verdict no longer short-circuits on its always-printable score; dense high-byte input withdraws the Western-Latin printable bonus — low-density CJK content, where the Western decode looks like plausible sparse text, still resolves to the windows-1252 default, matching the browser default encoding); the candidate list covers KOI8-R, GB18030, Greek/Hebrew/Arabic/Thai/Turkish tables; WHATWG labels `cp936`/`ms936`/`windows-936`/`ms932`/`windows-31j`/`iso-8859-11` are served; an unservable declared name is ignored (the scan continues) instead of hard-failing conversion; an auto-detected utf-8 verdict (pure-ASCII sample) that fails full-document validation falls back to the legacy default instead of erroring — callers using that error to detect corruption should rely on `ForcedEncoding`/declared-charset strictness, which is unchanged

Resource hygiene:

- `SlicePool.Put` clears the used portion: stale URL/title strings no longer stay pinned in process-lifetime scratch pools
- Cache TTL expiry computation is overflow-guarded (a ~236-year `CacheTTL` no longer wraps to immortal entries); the byte-budget comparison is 64-bit (a >2GB `MaxCacheMemoryBytes` no longer disables the cache on 32-bit builds); `CacheCleanup` is floored at 100ms (a 1ns interval no longer busy-loops the sweeper); oversize file errors report a positive size on 32-bit builds
- The batch worker-pool size is clamped defensively: a hand-built `WorkerPoolSize: 0` config blocks forever in the acquire select instead of panicking into the recover backstop

Known limitations (documented, unchanged behavior):

- The `[LINK:n]`/`[IMAGE:n]` placeholder grammar is forgeable by page text: literal `[LINK:1]fake[/LINK]` in body text is substituted with link #1's real URL carrying the attacker's label. Closing this robustly requires recording emitted-token offsets through every emitter; until then, callers feeding Markdown output to renderers should treat extracted text as untrusted input (the `EscapeMarkdownHTMLChars` escape covers the raw-HTML half of the surface)
- The invisibility policy recognizes `display:none`/`visibility:hidden` plus attribute/class signals; `opacity:0`, `font-size:0`, and offscreen positioning are deliberately not hidden signals — fade-in-on-scroll pages carry `opacity:0` in their parse-time markup while rendering visible content, so excluding them would drop real articles
- Reader-mode `Render`/`RenderText` labels (`# Main Content`, `# Footer`) are structural, but page-controlled section text is rendered verbatim and can contain identically-shaped lines; consumers must not parse the flattened output structurally
- Reader-mode segmentation is bounded-linear but not ctx-braked (cancellation lands at phase boundaries, not per residual)
- Media extraction's raw-HTML scan is tag-shape-based and can report a "phantom" embed from tag-like text inside a quoted attribute value (bounded by the 1MB scan gate; DOM-sourced media is unaffected)
- Link deduplication is keyed by URL: the same URL classified under two resource types collapses to one `LinkResource` (the walk's last classification wins)
- `srcset`/`ping` scheme checks apply to the value's start only; mid-value candidates are never re-emitted as URLs by any extraction path

### v1.5.0 (2026-10-26)

- Audit hardening: `MultiSink` isolates a panicking child sink (sinks listed after it still receive every entry), capped in-memory retention releases evicted entries instead of pinning them in the backing array, and `WriterAuditSink` emits each JSON line plus its newline as one write
- Path-traversal `FileError` now wraps `ErrInvalidFilePath`, so `errors.Is` matches the documented sentinel on traversal rejections

### v1.4.9 (2026-10-22)

- **Concurrency (P-002)**: media URLs extracted from raw pre-parse markup (`<iframe>`/`<embed>`/`<object>` attributes, and URL-shaped strings found by the media scan) were retained as substrings of the decoded document. On the zero-copy decode path that document is a view of the caller's input `[]byte`, so a returned — and cached — `Result` mutated when the caller recycled its buffer, and a cache-hit reader raced that write. The raw-HTML funnels (`appendUniqueVideoURLs` and the `ScanMediaURLs` callbacks) now clone the URL before retaining it; `addVideo`/`addAudio` need no clone of their own — DOM-sourced values are owned by the parser's tokenizer copies.
- **Concurrency (P-002)**: with `ProcessingTimeout > 0` the parser can outlive `Extract` by one cooperative-cancellation window after a deadline fires. The decoded document is now a private copy in that mode instead of a zero-copy view of the caller's input, so a straggling parser can no longer read a buffer the caller has started reusing. With `ProcessingTimeout == 0` the work runs inline and the zero-copy path is unchanged.
- Both fixes are covered by `regressions_internal_test.go` (`TestMediaURLsNotAliasedWithInputBuffer`, `TestCachedMediaURLsNotAliasedWithInputBuffer`, `TestDetectEncodingCopiesWhenTimeoutConfigured`, `TestDetectEncodingKeepsZeroCopyWhenSynchronous`), which fail if the copy is removed.
- Cache keys hash the whole input: same-length documents differing only mid-document no longer collide and serve the wrong cached `Result` (the v1.3.2 5-point sampling was blind to the unsampled middle)
- Leading control bytes can no longer bypass the protocol-relative scheme policy (`//javascript:` / `//data:` / `//file:` blocked again)
- Table colspan expansion is bounded table-wide, closing a ~780 MB hostile-table allocation
- Extraction no longer silently truncates past 50,000 nodes — media, links, `<base>`, title, tables, and text content are now complete

### v1.4.8 (2026-10-10)

- `IsValidURL` now enforces the sanitizer's data-URL media-type whitelist — percent-encoded script-executing URLs (`data:image/svg+xml,…onload…`, `data:text/html,…`) no longer reach `ExtractAllLinks` results or the raw-HTML media scan (intentional tightening: non-whitelisted types such as `text/plain` and `text/css` are rejected as well)
- In-memory audit retention is capped (`AuditConfig.MaxEntries`, default 10,000, hard max 100,000) — entries previously grew without bound on a long-lived processor
- Audit entries are centrally truncated (`AuditEntry.URL` plus boundary-aware `RawValue` capping) — one oversized attribute can no longer flood the audit log, and a truncated value never ends mid-rune or mid-entity
- File reads are hard-capped at `MaxInputSize+1` bytes — FIFOs, character devices (`/dev/zero`), or files growing between `Stat` and read can no longer stream unbounded bytes into memory
- The string-based sanitize walk (since removed together with its test-only callers) became iterative with an explicit stack, eliminating the unbounded-recursion / stack-overflow hazard on pathologically deep input
- `normalizeCharset` no longer caches names longer than 40 bytes from untrusted `<meta charset>` input — closes a slow unbounded-memory-growth vector under hostile traffic
- Windows: `AllowedBaseDir` containment compares paths ASCII case-insensitively, matching case-insensitive filesystems (NTFS/FAT/ReFS)
- `golang.org/x/text` upgraded v0.40.0 → v0.41.0, clearing GO-2026-6629/CVE-2026-56851
- govulncheck reports zero findings and is now a blocking CI job; this document gained a real vulnerability-reporting channel (GitHub Private Vulnerability Reporting)
- Fixed a quadratic inline-link-formatting CPU sink: a crafted 1MB document dense with unmatched `[LINK:n]` placeholders dropped from ~31s CPU to milliseconds, with byte-identical output
- `InputError.Unwrap` returns both the wrapped cause and `ErrInputTooLarge`, so `errors.Is(err, ErrInputTooLarge)` holds for every `*InputError`

### v1.4.7 (2026-08-11)

- Cache keys now use `hash/maphash` (AES-NI, per-process random seed) instead of a hand-rolled xxHash — offline collision precomputation is no longer possible
- Cache keys are generated from raw input bytes before encoding detection, and the `Encoding` setting is mixed into the key, preventing collisions across forced-encoding configurations

### v1.4.6 (2026-07-22)

- `IsValidURL` blocks `javascript:`/`vbscript:`/`file:` schemes (including disguised forms: leading control/space, embedded tab, uppercase, `.mp4`-suffix) on sanitizer-bypass paths (`ExtractAllLinks`, raw-HTML media scan)
- `ExtractFromFile` pre-reads `Stat` and rejects oversized files, preventing memory exhaustion from untrusted paths
- `isSafeURIWithAudit` strips leading/trailing C0 controls and internal tab/LF/CR before scheme detection, closing an XSS-class bypass (`\x01javascript:`, `java&#9;script:`)
- `AuditSink.Close` panics are now recovered, matching the `Record`/`Write` protection
- ~~HTML entity decoding is bounded to `maxEntityScanLen`, closing an O(N²) CPU-exhaustion DoS reachable from any text node via runs of bare `&`~~ — the separate entity-decoding pass had no production caller and was removed (v1.4.9); the HTML tokenizer in `golang.org/x/net/html` performs the only entity decoding, and raw text is never re-scanned for `&` sequences
- `DetectCharsetSmart` now honors `ForcedEncoding`/`Config.Encoding` even with smart detection enabled

### v1.4.5 (2026-07-08)

- `AllowedBaseDir` containment now resolves symlinks and Windows junctions via a handle-based, TOCTOU-free check, closing a bypass where an in-tree reparse point pointing outside the allowed dir was followed by `os.ReadFile`
- Package-level entry points (`Extract*`, `ExtractAllLinks`, `ExtractBatch*`) now recover a pool-`New` panic and return `ErrInternalPanic` instead of letting it escape to callers
- Data URLs with an empty media type (`data:;base64,...`) are now rejected — previously arbitrary base64 payload bypassed the safe-MIME whitelist
- Table `colspan`/`rowspan` clamped to 1000 (HTML spec ceiling) to close a memory-exhaustion vector; oversized non-data URIs are now sanitized/rejected before emission
- Table colspan expansion additionally bounded in aggregate: at most 10,000 placeholder cells per table (`maxExpandedCells`) and a rendering grid of at most 2^20 cells (`maxGridCells`), closing the amplification where a ~1.5MB document of `<td colspan="1000">` cells expanded into tens of millions of `CellData` (per-cell clamping and any node-count bound cannot see synthetic cells). Fixed in v1.4.9: the budget was per row rather than per table, so a 2,000-row hostile table still expanded to two million cells.
- Pooled `[]byte`/node-slice buffers above 64 KiB / 8192 entries are no longer retained in `sync.Pool`, eliminating the retention footgun where one multi-MB buffer was reused for every later small request

### v1.4.4 (2026-06-26)
- `ExtractAllLinks` and link extraction now honor `ProcessingTimeout` via cooperative cancellation; a fired deadline surfaces as `ErrProcessingTimeout` instead of running to completion — DoS hardening for the link path
- Zero-byte cache-key sentinel replaced with an explicit `hasCacheKey` flag — a legitimately all-zero hash was previously treated as "no key" (cache-integrity fix)
- `<form>` content is now preserved (controls `<input>`/`<button>` still dropped) — fixes empty extraction on ASP.NET/JSF/JSP pages whose body is wrapped in `<form>`
- `RestartCleanup` resets `cleanupOnce` under `cleanupMu` and documents the caller-serialization requirement, closing a latent race on the reset path

### v1.4.3 (2026-06-24)
- Background goroutines (audit sink write, cache TTL cleanup) now recover panics, so a panicking user-supplied `AuditSink` or an internal cleanup fault can no longer crash the process
- Audit sink writes are now synchronous on the recording goroutine, removing the unbounded-goroutine amplification an adversarial document could cause (DoS hardening)

### v1.4.2 (2026-06-17)
- Cache miss no longer returns a result aliased with the cached entry — fixes a concurrent-mutation data race that could silently corrupt the cached value
- Depth validation now runs **before** sanitization, bounding every recursive pass to `MaxDepth` (DoS hardening against pathologically deep documents)
- Pooled (package-level) calls no longer stop and respawn the cache cleanup goroutine on every invocation, eliminating goroutine churn

### v1.4.1 (2026-05-07)
- `AllowedBaseDir` config field restricts file operations to paths under a specified directory
- `truncateAuditURL` caps data URLs at 256 chars in audit logs, preventing disk exhaustion
- `FileError.MarshalJSON` uses `SafePath()` to prevent raw filesystem path disclosure in JSON responses
- Fixed `ChannelAuditSink` Write/Close race condition; cache hit returns a deep copy (`cloneResult`) to prevent data races

### v1.4.0 (2026-04-29)
- CSS sanitization stripping `expression()`, `behavior:`, `-moz-binding:`, `javascript:`, `vbscript:`
- `escapeMarkdownText()` prevents Markdown injection via unescaped `]`, `[`, `\`
- `sanitizeRawValue()` HTML-escapes audit `RawValue` fields to prevent XSS in downstream log renderers
- Closed `isDangerousScheme` fullwidth-Unicode bypass via `normalizeFullwidthToASCII`
- `maxBatchSize` (10,000) early rejection prevents OOM on extreme input

### v1.3.2 (2026-03-23)
- Defense-in-depth for fast-path vulnerabilities (S-06 to S-16)
- Enhanced numeric entity validation prevents DoS via long strings
- Cache key sampling for large documents (5-point sampling) — replaced in v1.4.9: sampling made the key blind to unsampled bytes, so the whole input is hashed now
- ~~`maxWalkDepth` (50,000 nodes) prevents memory exhaustion attacks~~ — removed in v1.4.9: the cap truncated legal input silently and desynchronized passes over the same tree. Traversal is now bounded by `MaxInputSize` (node count) and `MaxDepth` (nesting).

### v1.3.0 (2026-03-03)
- Library confirmed fully thread-safe (100+ race detection iterations)
- Cache key hash length increased 8 → 16 bytes (better collision resistance)
- Goroutine leak in `withTimeout()` bounded by maximum concurrent-operation limit

### v1.2.0 (2026-02-07)
- Path traversal protection in `ExtractFromFile()` with stricter checks
- CSS injection protection in style attributes
- Enhanced URI protocol validation for dangerous schemes
- ReDoS protection and null byte injection prevention in URLs/paths

### v1.1.1 (2026-02-02)
- URI validation reordered to block dangerous protocols first (`javascript:`, `vbscript:`, `file:`)
- Closed leading/trailing whitespace bypass
- Corrected data URL character validation (base64-encoded content)

### v1.1.0 (2026-02-01)
- Enhanced data URL validation; data URI size limit (100KB max)
- Early input size validation (DoS prevention)
- Improved DoS prevention and safe HTML entity handling
- Table extraction with colspan and alignment support (opt-in via `TableFormat`)

### v1.0.6 (2026-01-19)
- HTML sanitization removes iframe/embed/object; media extracted before sanitization
- `NormalizeBaseURL` skips non-HTTP protocols (`data:`, `javascript:`, `mailto:`)

### v1.0.5 (2026-01-14)
- Enhanced data URL validation (safe ASCII only, blocks injection characters)
- Early input size validation (moved to function entry for DoS prevention)

### v1.0.4 (2026-01-12)
- **CRITICAL**: Fixed thread-safety issues (concurrent map access); eliminated data races
- Fixed XSS vulnerability in HTML output with proper escaping
- Reduced `MaxInputSize` from 1GB to 50MB for DoS protection

### Initial Release (v1.0.0)
- Input validation on all public APIs
- Resource limits with configurable defaults
- Content sanitization enabled by default
- Thread-safe concurrent access
- Comprehensive security testing

## Additional Resources

- [Go Security Best Practices](https://golang.org/doc/security)
- [OWASP HTML Sanitization](https://cheatsheetseries.owasp.org/cheatsheets/Cross_Site_Scripting_Prevention_Cheat_Sheet.html)
- [CWE Top 25](https://cwe.mitre.org/top25/)
- [Go Race Detector](https://golang.org/doc/articles/race_detector.html)

## License

This security policy is part of the `github.com/cybergodev/html` project and is licensed under the same terms as the project.
