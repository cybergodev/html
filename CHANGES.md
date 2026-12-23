# Changelog

All notable changes to the cybergodev/html library will be documented in this file.

---

## v1.5.3 - Audit hardening, code quality optimization (2026-12-23)

### Fixed
- Reader mode keeps bare text: text runs directly under `<body>` (e.g. `<body>Hello</body>`) are segmented into sections instead of silently dropped
- Reader-mode titles collapse embedded newlines unconditionally — a page-controlled `og:title`/JSON-LD headline can no longer forge extra `#` headings; the raw title stays in `Title`
- `*FileError` from file-entry APIs names the caller's operation (`ExtractFromFile`, `ReadPageFromFile`, …) instead of a hardcoded `"ReadFile"`
- A well-formed `[LINK:n]` whose ordinal overflows stays literal text — linked and plain output forms of one document now agree
- A declared `utf-16le`/`utf-16be` charset with no BOM and no NUL-interleave signature decodes as UTF-8 per the WHATWG prescan (was mojibake with a nil error)
- Undeclared GBK/Shift_JIS/EUC-KR/Big5 documents arbitrate to a double-byte candidate instead of windows-1252 mojibake; WHATWG alias labels (`cp936`, `ms932`, `windows-874`, `ibm866`, …) are served
- `<meta charset>` scanning is quote-aware and WHATWG-tolerant: `charset=` inside another attribute's value is no longer honored, and `charset = gbk` / `charset='gbk'` content forms resolve
- An auto-detected UTF-8 verdict that fails full-document validation falls back to the legacy default instead of erroring (declared/forced strictness unchanged)
- Markdown link labels escape backticks (code-span injection) and destinations percent-encode backslashes; `[`/`]` are escaped on plain surfaces so page text like `[label](javascript:…)` cannot compose a live link
- `EscapeMarkdownHTMLChars` now covers the plain paths (`Result.Text`, `PlainText`, `RenderText`); `TableFormat=html` and HTML inline formats stay raw by design
- Link labels drop `[IMAGE:n]` tokens when images are not substituted — linked and plain forms keep the same words
- Base detection rejects relative, padded, and dangerous-scheme candidates (protocol-relative `//javascript:`, control-byte-bearing) fail-closed; caller `Config.BaseURL` is trimmed and gated the same way
- With a detected base, external/internal classification follows the resolved form — a relative href can no longer pass `IncludeExternalLinks=false` as cross-origin
- `Result.CanonicalURL` rejects non-HTTP(S) and dangerous schemes; `VideoInfo.Poster` passes the same scheme gate as `src`
- Title fallback prunes `template`/`svg`/`math` subtrees; `LinkInfo.Text` uses the same visible-text policy as the rendered label
- Ordered-list numbering matches browsers: nested lists own their counters and wrapper-contained `<li>` items keep their position
- `WordCount`/`ReadingTime` count supplementary-plane CJK (U+20000+) per ideograph, matching the documented contract
- Hidden-style matching normalizes like browsers: CSS comments, value escapes, `! important` spacing, and form-feed spellings no longer evade `display:none`, and a non-ASCII boundary byte no longer over-removes visible content
- Table cells skip empty CSS declarations — `text-align:;text-align:center` renders centered, and a stripped `behavior:` no longer masks a later `behavior:url(…)`
- A custom `ArticleFinder` returning a foreign node falls through to default enumeration; scoring restores link accounting under skip-marked anchors
- Cache byte-budget estimates use per-type overheads so image/link-dense results no longer undershoot tight `MaxCacheMemoryBytes` budgets

### Security
- Quadratic CPU amplifiers bounded by one linear pass: reader-mode `[LINK:n]` stripping (~31s/MB → ms), `[IMAGE:n]` binary lookup, `<ol>` ordinal cache (100k-item list 103.8s → 183ms), listing-container metrics memo, merged-section text building
- Article-scoring paragraph bonus capped at 100 — millions of auto-closed `<p>` elements can no longer drive the score past 10⁹ and hijack node selection
- Table output amplification bounded: `maxTableColumns` (1000), tighter `maxGridCells` (2¹⁸), rowspan fills > 200 B or 64 KB per table render as `^` continuation markers
- Media extraction is capped at 1000 entries per kind across all three scan sources (later finds dropped); the raw attribute scan stops collecting at the cap
- The depth-validation traversal stack is no longer pooled above 8192 entries — one flat document can no longer pin ~100–200 MB in the `sync.Pool`
- `sanitizeStyleValue` drops style values containing backslashes (CSS-escape evasion); fullwidth `ＤＡＴＡ:` URIs pass the same normalization fail-closed
- Pool scratch buffers clear their used portion (stale strings not pinned); cache guards: 64-bit byte budget, TTL overflow clamp, 100ms cleanup floor; `WorkerPoolSize` clamped ≥ 1 (a 0-size config previously deadlocked); oversize file errors report positive sizes on 32-bit builds

### Added
- `ReadPager` interface (12 methods) — the reader-mode counterpart of `Extractor` for DI/mocking, with a compile-time assertion
- `Config.EscapeMarkdownHTMLChars` (default false, enabled by `HighSecurityConfig`) — backslash-escapes raw `<`/`>` (and `[`/`]` on plain output) in composed Markdown
- `EncodingMatch.Declared` — reports whether the charset verdict came from an explicit declaration
- Examples: UTF-16LE demo in `11_encoding`, `MaxCacheMemoryBytes` tuning demo in `04_performance`; banners normalized and outputs made deterministic
- `docs/SECURITY.md`: full audit outcome with a documented Known Limitations list

### Performance
- Scorer class/id scans single-pass ASCII-folded: `calculatePatternScore` −25%, `matchesHiddenClassToken` −43% in-process; ClassHeavy benchmark −3…−17% end-to-end
- Charset detection runs one basic pass for both verdict and declared provenance (was two full passes per conversion)
- Reader-mode `stripImageTokens` reuses a pooled buffer per token-bearing line

### Changed
- Internal consolidation, no behavior change: one shared `[LINK:n]` token scanner keeps linked/plain forms in lockstep; shared ASCII-fold prefix helper
- Docs synced: READMEs (`ReadPager`), `docs/SECURITY.md` audit sections
- Test suite: white-box files renamed to `*_internal_test.go`, ~20 suites table-driven, 35+ duplicate/vacuous tests removed; internal coverage 95.1% → 98.0%

---

## v1.5.2 - Encoding Robustness, Bounded Cache & Full-Pipeline Cancellation (2026-12-10)

### Fixed
- Encoding: documents with scattered invalid UTF-8 bytes no longer flip wholesale to windows-1252 (mojibake) or fail extraction — invalid runs substitute U+FFFD instead
- Encoding: BOM-less UTF-16 documents decode as UTF-16LE/BE instead of passing NUL-interleaved bytes through as "utf-8"
- Encoding: `iso-8859-1`/`latin1` decode as windows-1252 per WHATWG (0x80–0x9F no longer yield invisible C1 controls)
- Encoding: `charset=` declarations are honored only inside `<meta>` tag spans, and an explicit legacy declaration now wins over UTF-8 tolerance end-to-end, matching browsers
- Cache hits return directly with the original `ProcessingTime` — the redundant deep copy is gone and TTL no longer slides on every hit
- Cooperative cancellation spans the whole processing phase (scorer fold, text/link/media walks, table rows, reader sections) — a fired timeout winds down at the next checkpoint instead of running every remaining stage to completion
- Synchronous cancellation no longer returns silent partial results — post-phase cancellation surfaces the context error
- Plain-path table cells and captions no longer leak `<template>`/`<svg>` text; svg/math no longer leak when `EnableSanitization=false`
- `ExtractArticle=false` narrows content to `<body>` per the documented contract — the page `<title>` no longer prepends to `Text`
- `rel="nofollow"` matches whole space-separated tokens ("notnofollow" is no longer flagged); `IsDecorative` is true for whitespace-only `alt`
- Canonical URL detection unified: case/whitespace-insensitive matching with one resolution ladder (`rel=canonical` > `og:url` > meta) shared by Extract and ExtractAllLinks
- Title separators pick the split with the shortest tail — `"Headline - Subtitle | Site"` keeps its headline instead of losing it to the `" - "` split
- Markdown link labels collapse alt-text whitespace — newlines/tabs from `alt` attributes no longer leak into labels
- Table cells resolve duplicate `text-align` declarations by CSS cascade (last wins) — `"left;center"` keeps center
- Godoc: `ReadPageToMarkdown` documentation restored; package-level caching wording and stale doc references corrected
- Examples 01/04/05/13: error-elision note covers both paths, cache-hit display handles sub-clock-resolution timings, the section table reports images, and inline-image format rules are stated accurately

### Added
- `Config.MaxCacheMemoryBytes` — byte budget for total cached results (default 128 MB, 0 disables; `HighSecurityConfig` sets 16 MB)
- `ErrNotRegularFile` sentinel — wrapped by `FileError`, `errors.Is`-matchable, returned for FIFOs/devices/sockets before open
- `Config.SecurePoolClear` — zeroes pooled scratch buffers before reuse (process-global, most recent `New` wins); previously an internal-only mechanism with no reachable activation path despite being announced in v1.3.2
- Regression suites for cancellation checkpoints, cache byte budget, encoding fallbacks and boundary coverage

### Security
- Non-regular files (FIFOs, devices, sockets) are rejected before open — a named pipe no longer blocks in `open(2)` until a writer appears (behavior change: `/dev/zero`-style devices now return `ErrNotRegularFile` instead of a bounded `ErrInputTooLarge` read)
- Cache entries are bounded by a byte budget, not just entry count — thousands of distinct large documents can no longer pin tens of GB
- Reader-mode landmark containment is memoized — deep wrapper chains no longer amplify to minutes of CPU on large reader-mode inputs (O(N), was O(N·depth))
- `AuditConfig.MaxRawValueLength` is capped at 8192 — one setting can no longer retain attacker-sized raw values per audit entry
- `IsValidURL` blocks `..\` traversal spellings; the media attribute scan rejects `/` inside unquoted values (decoy `src=` injection)
- Data URLs: `;base64` matched case-insensitively per RFC 2397; multi-parameter uppercase forms rejected
- Full-library security/concurrency/panic audits completed with no Critical or Major findings; govulncheck clean; fuzz targets now assert no internal panic escapes

### Changed
- `SecurePoolClear` wiring is upgrade-only — a later default `New` no longer silently downgrades a security posture raised by `New(HighSecurityConfig())`
- Godoc re-flowed across all public files (one sentence per line, wrapped only at clause boundaries) — comment-only, verified word-identical
- Test suite consolidated with coverage held or improved (root ~98%, internal ~95%, table ~96%)
- Internal consolidation with no behavior change: one pipeline orchestrator for Extract/links/read, a shared CSS declaration matcher, and unified embed-video predicates
- Docs synced: READMEs, `docs/COMPATIBILITY.md` and `docs/SECURITY.md` updated for the new config field, sentinel, cache budget and cancellation contract

### Performance
- Realistic benchmark suite geomean −13% (Extract −37%, large documents −23%, article extraction −22%); allocs/op unchanged
- `HasMediaReference` dot-jump scan ~2.6× faster on media-free documents; text-signal counting fused into one pass; link/image formatters bulk-copy token-free runs
- Cache-hit path drops redundant timing and clone work

---

## v1.5.1 - Correctness Fixes, Reader-Mode Navigation & Performance (2026-10-27)

### Fixed
- Reader mode keeps desktop-visible chrome: Tailwind responsive/variant classes (`hidden md:block`, `xl:hidden`, `hover:hidden`, `print:hidden`) no longer count as hidden, and `<button>` menu labels unwrap to text instead of dropping
- Reader mode: bare `hidden`/`hide` disclosure menus survive in chrome (collapsed token-classed main wrappers still drop), and `<li><p><a>` dropdown labels render on the list marker line
- Merged adjacent reader sections concatenate `Images` — the merged-away section's images were silently dropped while its links survived
- Inline `data:` URL images (safe media type, within `MaxDataURILength`) are no longer rejected by `IsValidURL`'s flat URL-length gate — they survive in `Result.Images`, `[IMAGE:n]` and `ExtractAllLinks`
- `overflow-hidden` card wrappers and `xl:hidden` columns no longer match the trailing `hidden` token and drop whole visible subtrees on the Extract path and reader main sections
- Ordered-list items continue their `N.` marker line across a wrapped `<li><p><a>` label instead of breaking it into a bare paragraph
- `<template>`-nested table rows no longer render on the plain path — `TableFormat` no longer silently changes table content
- Multi-line hiding styles (`color:red;\ndisplay:none`) and `behavior :` declaration spacing no longer evade hidden-element and dangerous-CSS checks
- `text-align:center !important` (and the spaceless form) keeps its column alignment
- `ToUTF8` strips the UTF-8 BOM on the unknown-encoding + valid-UTF-8 path, matching the utf-8 branch
- Oversize `*InputError.Op` reports the true entry point (`ReadPageFromFile`, `ExtractAllLinksFromFile`, …) instead of a hardcoded `ExtractFromFile`
- Custom-Scorer enumeration fallback picks its best candidate deterministically (first-wins in walk order) instead of randomized map-iteration ties

### Added
- Exported format-value constants `FormatNone`, `FormatMarkdown`, `FormatHTML`, `FormatPlaceholder` — byte-for-byte the existing values; presets and validation now reference them
- `AuditConfig.Validate()`; `Config.Validate` delegates its audit-field checks with identical error fields and wrapping
- CI: gosec security gate with triaged exclusions, and a `go test -race -count=2` stress job for order/timing-sensitive tests
- Regression suites for concurrency race windows, panic surfaces, package-vs-Processor equivalence, and boundary coverage

### Changed
- `extract.go` split by pipeline stage (`extract_format/title/article/links/stats.go`) — pure code motion, no API or behavior change
- `ProcessingTimeout` documented as wall-clock time, with guidance for batch pipelines and CPU-throttled containers
- Godoc aligned with v1.5.0 behavior (metadata-first title ladder; `Close` has no package-level counterpart); examples switched to `Format*` constants with corrected flag semantics
- Test suite consolidated 69 → 51 files with per-function coverage verified non-regressing
- Internal-package surface trimmed (no public API change): exported-in-internal `IsHiddenElement`, `NodeSlicePool`, `RestartCleanup` and dead charset regex fallbacks removed

### Performance
- `[LINK:n]` position lookup is an allocation-free binary search over ascending positions — link-heavy formatting −16–20% sec/op, ~−10% B/op
- `formatInlineImages` replaces the per-call replacer with a pooled scanner (−16% allocs/op); body text length is computed lazily; table cell text builds in pooled byte buffers
- `ShouldRemove` folds class/id scanning into a single pass ordered removal-pattern-first — −5–6% on class-heavy documents; sanitize attribute policy maps became switches
- `collapseInlineSpace` identity fast path cuts ~5% allocs/op on link-dense formatting

---

## v1.5.0 - Reader Mode, Structured Metadata & Extraction Quality (2026-10-26)

### Added
- Reader Mode for LLM pipelines: `ReadPage*` family (Processor methods and package-level functions, incl. `*WithContext`, `*FromFile`, and link-free `*Text` variants) segments a page into `ReadResult` sections (header/navigation/main/aside/footer) with kind-aware cleaning; links are always preserved (`InlineLinkFormat` "none" is treated as "markdown")
- `ReadResult.Render()`/`RenderText()` flatten sections with/without inline links; `ReadPageToMarkdown*` returns the one-document Markdown reading view; `PageSection` carries `Kind`, `Text`, `PlainText`, `Links`, `Images`, `WordCount`
- Reader-mode dedup: repeated chrome sections (identical menus in header/footer) are dropped, main content is never deduplicated, icon-only navs survive with their links
- Structured metadata: `Result.Author`, `PublishedTime`, `Description`, `SiteName`, `CanonicalURL` resolved from JSON-LD/OpenGraph/`<meta>`/canonical with source priority; opt out via `Config.ExtractMetadata` (default on)
- Quality signals: `Result.Confidence` (0.2–1.0 tiered) and `ExtractionMethod` ("article"/"listing"/"body")
- `ArticleFinder` optional interface: custom Scorers take over article selection in one pass, avoiding the O(N²) `Score` enumeration (nil verdict falls back to `<body>`)
- Card-listing detection: a dominant container of ≥3 sibling `<article>` cards becomes the content node (`ExtractionMethod` "listing")
- `role="presentation"`/`role="none"` tables flatten as layout shells; h1–h6 emit Markdown ATX heading markers
- Declared-charset support for koi8-r, windows-1253/1254/1255/1256/1258, gb18030 (previously "unsupported encoding" or mojibake)

### Changed
- Title priority is now JSON-LD headline > `og:title` > `<title>` > article h1 fallbacks; metadata titles keep legitimate " - " subtitles (site-name suffix stripped only on exact match with the declared site name)
- `<header>`/`<footer>`/`<aside>` inside primary-content containers are preserved (bylines, author blocks); the ambiguous "widget" class token no longer removes CMS content wrappers
- CJK reading time uses 350 chars/min (200 wpm for space-separated scripts); emitted heading markers no longer inflate `WordCount`
- `<pre>`/`<code>` preserve internal newlines, so code blocks and ASCII diagrams survive as multiple lines
- Scoring model: block-based density, link-text-length nav penalty, CJK sentence bonus, data-grid/label-soup penalties, and score-guarded widening of the winning candidate to its content wrapper

### Fixed
- Links and images inside table cells and captions keep their URLs in output (previously flattened to bare labels)
- Linked images render as the nested idiom `[text ![alt](img)](url)` instead of escaped literal text; decorative images drop out of link labels with alt-text fallback
- `og:title` no longer loses to a WebSite JSON-LD node's site name
- Documents whose anchors all carry invalid hrefs no longer leak literal `[LINK:n]` tokens; zero-width placeholders no longer leave doubled spaces
- A non-HTTP `<base>` (about:blank, data:) no longer disables URL resolution; protocol-relative bases with a port or userinfo are accepted; query-only references resolve per RFC 3986 §5.3
- `<video src="">`/`<audio src="">` fall back to their `<source>` children instead of dropping the element and its poster/dimensions
- A newline after `charset=` no longer yields an empty detected charset
- Path-traversal `FileError` now wraps `ErrInvalidFilePath`, so `errors.Is` matches as documented
- A second `<caption>` no longer desyncs `[LINK:n]`/`[IMAGE:n]` numbering for the rest of the section; a raw `|` in a link/image URL no longer splits the rendered table cell
- Audit hardening: `MultiSink` isolates a panicking child sink, capped in-memory retention releases evicted entries, `WriterAuditSink` emits JSON line + newline as one write
- Reader mode: icon-only menus are no longer false-deduplicated; `[IMAGE:n]` tokens no longer leak into `PlainText`/`RenderText`

### Performance
- `New()` no longer preallocates ~107 KB of cache buckets: 107.8 KiB → 1.1 KiB (−98.9%) and 36.0 µs → 1.6 µs (−95.5%); cache-hit path −35.5%
- Subtree-length dominance tests are allocation-free (~4.5% of allocation bytes removed on realistic documents)
- Pretty-printed documents skip whitespace-only text-node allocation (−182 allocs/op); the media scan no longer copies its 6 KiB index per candidate byte (~60–120 MB less copying per MB of HTML)

---

## v1.4.9 - Correctness, Concurrency & Resource-Limit Fixes (2026-10-22)

### Fixed
- Cache keys hash the whole input; same-length documents differing only mid-way no longer collide and serve the wrong cached `Result`
- NBSP folding no longer mis-rewrites ordinary text such as `#00a0ff`; article-scoring metrics agree with content metrics
- Leading control bytes can no longer bypass the protocol-relative scheme policy (`//javascript:` / `//data:` / `//file:` blocked again)
- Extraction no longer silently truncates past 50,000 nodes — media, links, `<base>`, title, tables and text content are now complete
- Table colspan expansion is bounded table-wide, closing a ~780 MB hostile-table allocation
- Markdown table cells containing `|` or `\` now align with their column header
- Media `Type` is filled from the URL when markup declares none (e.g. `<video src="movie.mp4">`)
- `Result` never aliases the caller's input buffer (cloned media URLs; timeout path copies the decoded document), fixing concurrent cache-hit races
- The batch error-handling example now uses an oversize input so its failure path actually runs

### Changed
- Single-kind media configuration no longer scans the disabled kind; disabled kinds stay omitted from JSON
- Removed ~550 lines of test-only production surface (entity re-decode, exported test helpers, string-sanitize round trip)
- `docs/SECURITY.md` and README aligned with the buffer-ownership contract and current coverage

### Added
- Regression coverage for cache-key coverage, traversal past the walk cap, media URL aliasing, timeout copy semantics, and article selection

---

## v1.4.8 - Security Audit Fixes, Performance & Production Readiness (2026-10-10)

### Security
- `IsValidURL` now enforces the sanitizer's data-URL media-type whitelist — percent-encoded script-executing URLs (`data:image/svg+xml,…onload…`, `data:text/html,…`) no longer reach `ExtractAllLinks` results or the raw-HTML media scan
- In-memory audit retention is capped (`AuditConfig.MaxEntries`, default 10,000, hard max 100,000) — entries previously grew without bound on a long-lived processor
- Audit entries are centrally truncated (`AuditEntry.URL` plus boundary-aware `RawValue` capping) — one oversized attribute can no longer flood the audit log, and a truncated value never ends mid-rune or mid-entity
- File reads are hard-capped at `MaxInputSize+1` bytes — FIFOs, character devices (`/dev/zero`), or files growing between `Stat` and read can no longer stream unbounded bytes into memory
- The string-based `SanitizeHTML` sanitize walk is now iterative (explicit stack), eliminating the unbounded-recursion / stack-overflow hazard on pathologically deep input
- `normalizeCharset` no longer caches names longer than 40 bytes from untrusted `<meta charset>` input — closes a slow unbounded-memory-growth vector under hostile traffic
- Windows: `AllowedBaseDir` containment compares paths ASCII case-insensitively, matching case-insensitive filesystems (NTFS/FAT/ReFS)
- `golang.org/x/text` upgraded v0.40.0 → v0.41.0, clearing GO-2026-6629/CVE-2026-56851 while keeping the declared Go 1.25 minimum
- govulncheck reports zero findings and is now a blocking CI job; `docs/SECURITY.md` gained a real vulnerability-reporting channel (GitHub Private Vulnerability Reporting)

### Fixed
- Quadratic inline-link formatting: a crafted 1MB document dense with unmatched `[LINK:n]` placeholders dropped from ~31s CPU to milliseconds (8k-token case 128ms → 1.6ms); output is byte-identical
- Markdown link/image destinations percent-encode parentheses, so a `)` inside a URL no longer terminates the destination early and spills into rendered text
- CJK input now counts each ideograph/kana/Hangul syllable as one word — `WordCount` previously reported 1 for an entire CJK paragraph
- `ExtractAllLinks*` on a closed processor with empty input returns `ErrProcessorClosed` (matching `Extract`) instead of a successful empty result
- Depth-violation audit entries record the actual offending depth, the links path records them too, and its oversize errors report Op `"ExtractAllLinks"` instead of the hardcoded `"Extract"`
- `InputError.Unwrap` returns both the wrapped cause and `ErrInputTooLarge`, so `errors.Is(err, ErrInputTooLarge)` holds for every `*InputError`

### Performance
- Element classification (`IsInlineElement`/`IsBlockElement`/`IsNonContentElement`) converted from map lookups to string switches — 2.3× per lookup; ~8% of `Extract` CPU was map access
- Combined pass: `BenchmarkRealisticNoCache` −6.2%…−20.8% sec/op (p ≤ 0.002) and −3.4% allocs/op; small-document benchmarks unchanged
- `ReplaceHTMLEntities` gains an allocation-free guard skipping the entity pre-pass when no `&` begins a decodable reference — lone-ampersand text no longer pays a full document copy
- Table extraction builds rows in a single per-table cell arena, replacing per-row `make`+copy and the colspan-expansion allocation
- Pure-ASCII input skips the whole-document NFC scan; TTL cache eviction probes at most 32 entries for an expired candidate before plain LRU fallback (was a full map scan per capacity-exceeding `Set`)
- Format processors share package-level no-op cache/audit/adapter instances, and audit entries allocate lazily on first `Record`

### Added
- `AuditConfig.MaxEntries` field and `DefaultMaxAuditEntries` constant (10,000)
- CI: `.github/workflows/ci.yaml` (goimports, vet, race tests, coverage, golangci-lint, blocking govulncheck; ubuntu + windows matrix with a min-Go guard) and tag-driven `.github/workflows/release.yaml`; README CI badge
- `example_test.go` godoc examples committed to the repo — the v1.4.7 entry described them, but the file was missing from that release's tree

### Changed
- Data URLs with non-whitelisted media types (`text/plain`, `text/css`, `image/svg+xml`, `text/html`, …) are now rejected by `IsValidURL`, aligning the links path with what the sanitizer already blocked (intentional tightening; `ExtractAllLinks` results and media scans no longer include them)
- ~280 errcheck violations fixed across tests, examples and internal code — `golangci-lint` now passes with zero issues
- Test suite deduplicated and consolidated by topic: cross-package coverage 92.5% → 93.7% (root 90.1% → 92.1%) with −614 net test lines; vacuous tests replaced with real assertions
- `ExtractAllLinks`/`ExtractAllLinksWithContext` share one `extractAllLinksCore`; new `withConfig`/`withConfigBatch` helpers replace the preamble duplicated across all 24 package-level convenience wrappers
- Cache cleanup finalizer removed — `StopCleanup` is the documented deterministic contract (honored by `Processor.Close`)
- Examples: `05_http_integration` shares one HTTP client with a 10s timeout (previously `http.Get` with none), `06_advanced_usage` demonstrates the `Extractor` interface, `10_secure_file_processing` exercises the `*FromFile` entry points under its sandbox
- Modernized idioms: range-over-int loops, `slices.Contains`, `strings.CutSuffix`, `fmt.Appendf`/`fmt.Fprintf`

### Removed
- Unused `initialTextSize` constant and the unreachable `runtime.SetFinalizer` safety net in the cache cleanup

---

## v1.4.7 - Extraction Fixes, Performance & Code Quality (2026-08-11)

### Fixed
- Content extraction on compound CSS layout class names (e.g. `grid-content-sidebar`) no longer yields empty output — content-area signal exemption prevents article-body wrappers from being stripped as "sidebar"
- Mega-menu navigation containers can no longer outscore the real article body and produce empty output — `ShouldRemove` guard in `scoreWithMetrics` rejects removable nodes as candidates
- Removable subtrees (nav/menu/sidebar) no longer inflate ancestor metrics — `ShouldRemove` added to `isSkip` in `foldAndScore` and `collectContentMetrics`
- `hasWordBoundary` now scans all occurrences instead of stopping at the first — "menu" in "submenu level-3-menu" is now correctly matched
- Digit-suffixed CSS class names (`menu3`, `nav2`, `sidebar2`) now match their base removal patterns
- `containsASCIIFold` now folds both arguments to lowercase — previously an uppercase needle silently failed to match (latent bug)

### Performance
- Cache-hit path ~33% faster (290→196 ns/op): `hash/maphash` (AES-NI) replaces hand-rolled xxHash; cache key generated before encoding detection, skipping O(n) ASCII scan on cache hits
- Article scoring map allocation eliminated: `candidateCollector` tracks best node inline during the bottom-up fold (~2.2% of total alloc bytes removed)
- Text helpers (`CleanText`, `normalizeText`, entity decoders) retain buffer capacity via pooled `[]byte` instead of `*strings.Builder` whose `Reset` nilled the backing array
- `isHiddenByStyle` rewritten for zero allocation — no `strings.Split` per styled element
- Single-pass `extractAllMedia` replaces two separate DOM walks when both videos and audio are preserved (default config)
- `TableProcessor` cached as package-level singleton — was allocated per `<table>` element
- `detectMediaTypeByExtension`: O(1) `LastIndexByte` + map lookup replaces O(n) suffix iteration
- Test coverage: root 84.7%→90.1%, internal 91.2%→91.8%, table 87.4%→92.6%

### Changed
- `generateCacheKey` accepts `[]byte` (raw input) and mixes `Encoding` config into the hash to prevent collisions across forced-encoding settings
- Removed unused `configMu` mutex from `processor.go` — `p.config` is immutable after `New()`
- Extracted `runWithTimeout[T]` generic helper from duplicated timeout patterns in `extractCoreWithContext` and `extractLinksRespectingDeadline`
- `getDefaultScorer` switched to `sync.OnceValue` (Go 1.21+ idiom)
- Unified `getColSpan`/`getRowSpan` into shared `getCellSpan(n, attrKey)` helper; `getCellWidth` collapsed to single-pass attribute scan
- Extracted `schemeEnd(url)` helper centralizing scheme-separator logic across four URL functions
- Removed redundant `strings.Contains(url, "/")` guards before `lastPathSegment` calls
- GoDoc: error-condition references added to 44 extraction / Markdown / JSON / link methods; `GroupLinksByType` doc describes map keys and "unknown" fallback
- `presentChars` array widened from [32] to [36] to cover all lowercase letters + digits
- `WriterAuditSink.Write` now logs `json.Marshal` errors instead of silently dropping them

### Added
- `example_test.go`: five testable `Example*` functions (`ExampleExtract`, `ExampleNew`, `ExampleExtractText`, `ExampleExtractAllLinks`, `ExampleGroupLinksByType`) visible in godoc / pkg.go.dev
- Per-field godoc comments on all 14 `AuditEntry` fields
- New test files: `audit_sink_test.go`, `media_coverage_test.go`; new tests in `output_test.go`, `boundary_test.go`, `internal/pool_test.go`, `internal/table/renderer_test.go`
- `ExtractArticle` mode demo in `examples/01_quick_start/`

---

## v1.4.6 - Security Hardening, Extraction & Table Fixes, Performance (2026-07-22)

### Security
- `IsValidURL` now blocks `javascript:`/`vbscript:`/`file:` schemes (incl. disguised forms: leading control/space, embedded tab, uppercase, `.mp4`-suffix) on sanitizer-bypass paths (`ExtractAllLinks`, raw-HTML media scan), closing a script-URL injection vector
- `ExtractFromFile` now rejects oversized files via a pre-read `Stat`, preventing memory exhaustion when callers pass untrusted file paths
- `isSafeURIWithAudit` strips leading/trailing C0 controls and internal tab/LF/CR before scheme detection, closing an XSS-class bypass (`\x01javascript:`, `java&#9;script:`)
- `AuditSink.Close` panics are now recovered (matching the `Record`/`Write` protection), so a user sink can no longer crash the process via the canonical `defer processor.Close()`
- HTML entity decoding is bounded to `maxEntityScanLen`, closing an O(N²) CPU-exhaustion DoS reachable from any text node via runs of bare `&`
- `DetectCharsetSmart` now honors `ForcedEncoding`/`Config.Encoding` even with smart detection enabled — an explicit override was previously silently ignored

### Fixed
- Article extraction on link-wrapped card/landing pages no longer collapses to a tiny hero block: non-content subtrees (script/nav/footer/svg) are excluded from scoring and the link-density penalty is gated on absolute text length
- `findBodyElement` descends the subtree, so `SanitizeHTMLWithAudit` no longer falls back to fragment mode and leak `<html><head>` when head carries surviving content
- Table rendering: `rowspan` placement now derives the true grid width (dropped trailing Markdown cells fixed); `tableFormat` is lowercased once so `HTML` no longer takes the Markdown data path
- `<canvas>` removed from inline elements (it was classified as both inline and block); `getCellWidth` requires `width:` at a CSS boundary (`border-width:`/`max-width:`/`min-width:` no longer misclassified)
- Hidden-style detection is tokenized per-declaration, fixing the `--my-display:none` custom-property false positive and the `di\splay:none` CSS-escape false negative
- `IsExternalURL`/`NormalizeBaseURL`/`IsValidURL` compare the http/https scheme case-insensitively (`HTTP://` no longer seen as relative/internal)
- `CleanText` normalizes NBSP (U+00A0) to a space, now consistent with `normalizeText`/`GetTextContent`
- `DetectCharsetSmart` bounds its scoring pass to `MaxSampleSize` and clamps the confidence boost to 0–100 (a 100-match previously surfaced as 105)

### Changed
- HTML entity decoding is table-driven (ten common entities in one package-level table, replacing three hand-copied switches)
- `tryAllEncodings` subsamples input to `MaxSampleSize` (the field was set but never read, so each of ~13 candidates full-scored the whole document)
- `TrackedBuilder` is now a capacity-retaining `[]byte` buffer (was a `*strings.Builder` whose `Reset` nilled its backing array)
- Examples use unique per-file `exampleNN` build tags so each builds and runs independently; new inline-link, table-format, and internal-links-only demos wired up
- `withProcessorBatch` routes both processor-creation failure paths through `uniformErrorBatch`, removing ~20 lines of duplication

### Performance
- Article scoring cut from O(N²) to O(N) via a single bottom-up tree fold — ~10% faster extraction, alloc-neutral (external custom scorers unaffected via fallback)
- Extraction bytes/op cut ~13% via slice/table/text-buffer pooling (links initial cap 128, per-row table scratch reuse, pooled `TrackedBuilder`, lazy media allocation)

### Added
- Examples `09_context_cancellation.go`, `10_secure_file_processing.go`, `11_encoding.go`
- Regression/coverage tests: dangerous-scheme bypass, oversize-before-read, table multi-row aliasing, scoring equivalence, and `escapeMarkdownText`/`writeInt`/`detectMediaTypeByExtension` coverage

### Removed
- Dead code: `RemoveTagContent` and its helpers (~140 LOC), `GetTextLength`/`GetLinkDensity`, `compactCSS`, `asciiFoldIndex`, plus struct-zero-value tests that asserted nothing

---

## v1.4.5 - Security Hardening, Table & URL Fixes, Allocation Cuts (2026-07-08)

### Security
- `AllowedBaseDir` containment now resolves symlinks and Windows junctions via a handle-based, TOCTOU-free check, closing a bypass where an in-tree reparse point pointing outside the allowed dir was followed by `os.ReadFile`
- Package-level entry points (`Extract*`, `ExtractAllLinks`, `ExtractBatch*`) now recover a pool-`New` panic and return `ErrInternalPanic` instead of letting it escape to callers
- Data URLs with an empty media type (`data:;base64,...`) are now rejected — previously arbitrary base64 payload bypassed the safe-MIME whitelist
- Table `colspan`/`rowspan` clamped to 1000 (HTML spec ceiling) to close a memory-exhaustion vector; CSS `width` values and oversized non-data URIs are now sanitized/rejected before emission
- Pooled `[]byte`/node-slice buffers above 64 KiB / 8192 entries are no longer retained in `sync.Pool`, eliminating the retention footgun where one multi-MB buffer was reused for every later small request

### Fixed
- Table extraction: nested layout tables (e.g. Finviz) no longer flatten inner data tables into one line, and headerless tables no longer mispromote the first `<tr>` to a header
- Markdown tables: `rowspan > 1` cells now repeat across spanned rows, cell text is HTML/pipe-escaped, and padding is sized by rune count (fixing CJK over-padding)
- `ResolveURL` now resolves fragment-only (`#frag`) and query-only (`?q`) references per RFC 3986 §5.3 — a file-style base (`…/page.html` + `#top`) no longer drops its last segment
- Image positions are now contiguous and match `[IMAGE:n]` placeholders — `<img>` with an invalid/missing `src` no longer leaves leaked unmatched tokens
- Hidden elements styled with whitespace around the colon (`display:  none`, `display :none`) are now removed instead of leaking into content
- `EncodingDetector.ToUTF8` now errors on an unknown charset + non-UTF-8 input instead of silently passing undecodable bytes through (behavior change)

### Changed
- `Cache.mu` is now `sync.Mutex` (RWMutex bought no read concurrency — `Get` write-locks every read for LRU promotion); closed pooled processors are no longer resurrected

### Performance
- `GetTextContent` zero-allocation fast path for the common single-text-node case (`<a>link</a>`, `<td>cell</td>`) — ~111 allocs/op off the realistic benchmark
- Single-pass image+link collection, inline-element skip in article scoring, direct-index media scan, table allocation cuts, and a `ttl == 0` eviction fast path
- `BenchmarkRealisticNoCache` (uncached): −5.3% time (402→381 µs), −4.3% allocs/op (2576→2465); output byte-identical

---

## v1.4.4 - Content Extraction Fixes, Sitemap Stripping & Allocation Cuts (2026-06-26)

### Added
- `ScoringConfig.SubstringRemovePatterns` — high-confidence navigation markers (default: `"sitemap"`) matched as plain substrings, catching real-world ids like `divSiteMap`/`sitemap2` that defeat word-boundary matching
- `sitemap`, `site-map`, `site_map` added to default `RemovePatterns` for standard delimited class/id values

### Fixed
- Pages whose body is wrapped in `<form>` (ASP.NET WebForms, JSF, JSP) no longer extract as empty — `<form>` content is now preserved while `<input>` controls are still dropped
- `ExtractAllLinks` and link extraction now honor `ProcessingTimeout` via cooperative context cancellation; a fired deadline surfaces as `ErrProcessingTimeout` instead of running to completion in the background
- Pooled-processor (package-level) fallbacks that hand-built an incomplete `Processor` (nil stats/scorer/audit) replaced with `New(poolCfg)`, preventing a nil-deref on the next `Extract`
- `RestartCleanup` now resets `cleanupOnce` under `cleanupMu` and documents the caller-serialization requirement (closes a latent race on the reset path)
- Zero-byte cache-key sentinel replaced with an explicit `hasCacheKey` flag — a legitimately all-zero hash was previously treated as "no key"

### Changed
- Pooled-processor path now uses a dedicated `poolCfg` with caching fully disabled (cleared on every pool return), so it no longer hashes keys or mutates an always-empty map
- Custom `Scorer` implementations documented as required to be safe for concurrent use; `extractAllLinksFromContent` now takes a `context.Context`
- The four `ExtractBatch*` methods share a `prepareBatch` helper for the previously-duplicated guard preamble

### Performance
- `generateCacheKey` returns `[16]byte` instead of a `string`, removing a 16-byte heap string allocated on every `Extract`; the LRU cache is generalized to `Cache[K comparable]` to key on the stack value
- `extractTitle` folds three tree walks (`<title>`/`<h1>`/`<h2>`) into a single `WalkNodes` with early exit
- Every cache-keyed path drops exactly 1 alloc and 16 B/op (e.g. `BenchmarkExtract` 5→4 allocs, −6.3% time); cache-disabled paths unchanged

---

## v1.4.3 - Markdown Rendering, Robustness & Performance (2026-06-24)

### Added
- Definition lists (`<dl>`/`<dt>`/`<dd>`) now render with PHP Markdown Extra `: ` definition markers, indented two spaces per nesting level
- `byteBufPool` — a capacity-retaining `[]byte` pool (`GetByteBuf`/`PutByteBuf`) backing the rewritten `GetTextContent`

### Fixed
- `<li>` items now emit proper Markdown list markers (`- ` for `<ul>`, `N. ` for `<ol>`) from DOM structure instead of CSS `padding-left`, so HTML lists (e.g. WordPress `wp-block-list`) render as lists rather than collapsed paragraphs
- Semantic primary-content containers (`<article>`, `<main>`, `role="main"`/`role="article"`) are no longer stripped by the "sidebar" class heuristic, fixing empty extraction on layouts like `<article class="post-with-sidebar">`
- `ResolveURL` now correctly resolves relative references against a file-style base URL (e.g. `…/page.html` + `about.html`); bases ending in `/` are unchanged and all existing cases stay byte-identical
- Background goroutines (audit sink write, cache TTL cleanup) now recover panics, so a panicking user-supplied `AuditSink` or an internal cleanup fault can no longer crash the process
- Removed file-header comments that polluted the package godoc overview; `go doc .` is now clean
- `examples/`: the cache-benefit benchmark now reports an honest ~40x+ per-op speedup; the sequential-vs-batch comparison is fair; JSON pretty-printing uses `json.Indent` to preserve ordering and precision. (Correction: the demos were not moved to separate packages — all eight remain `package main` in one directory, so `go build -tags examples ./examples/...` still fails with `main redeclared`; known issue, see F-3.)

### Changed
- Audit sink writes are now synchronous on the recording goroutine, removing the unbounded-goroutine amplification an adversarial document could cause (`Wait()` retained as a nil-safe no-op)
- Deduplicated the iframe/embed/object video validate-and-dedup loop into a single `appendUniqueVideoURLs` helper, and the five inline `lastPathSegment` copies into one helper (behavior unchanged)

### Performance
- `GetTextContent` rewritten to build into a capacity-retaining pooled `[]byte`, removing its `sb.Grow` allocation (~23% of bytes — the single largest allocator, hit once per `<a>` and per table cell)
- `ReplaceHTMLEntities` guards the slow path with a presence check (`strings.IndexByte(';')`), eliminating ~112 MB of pure-waste string copies for entity-free text
- `validateDepthTraversal` converted from recursive to an iterative pooled stack (no per-call allocation)
- `extractVideos`/`extractAudios` share a pre-computed `canContainMedia` gate, halving the full-document byte-by-byte media scan
- `RecordTimeout` no longer allocates a per-call `map[string]any` metadata map

### Documentation
- Expanded godoc: error conditions for every extraction entry point; per-field docs for `Result`, `ImageInfo`, `LinkInfo`, `VideoInfo`, `AudioInfo`, `LinkResource`, `Statistics`; per-symbol `Default*` constant docs; full `Extractor` interface method docs; and completed `ContentNode.Type()` return values

### Removed
- `internal/constants.go`: `builderInitialSize` (only used by the old builder path)

### Notes
- No breaking public API changes. Test suite hardened with boundary tests for previously-uncovered functions and table-driven consolidation. (Correction: the `examples/` audit did not in fact verify the demos build together — all eight are `package main` in one directory, so `go build -tags examples ./examples/...` fails with `main redeclared`, and the public package has no testable `Example*` functions; both are known issues, see F-3/F-4.) `go test -race` was not run — ThreadSanitizer cannot reserve shadow memory on this Windows host (environment limitation, not a code race).

---

## v1.4.2 - Performance, Race Fix & Robustness (2026-06-17)

### Fixed
- `ExtractAllLinks` now returns links in deterministic URL-sorted order instead of randomized map-iteration order, making results and downstream caches reproducible
- ISO-8859-2/3/4/5/6/7/8/9/10/13/14/16 decode correctly again — charset normalization no longer strips the `iso-`/`iso_` prefix that left them silently decoded as raw bytes (mojibake)
- Cache miss no longer returns a result aliased with the cached entry, fixing a concurrent-mutation data race that could silently corrupt the cached value
- `formatInlineLinks` no longer drops trailing text after an unclosed `[LINK:n]` placeholder
- Pooled (package-level) calls no longer stop and respawn the cache cleanup goroutine on every invocation, eliminating goroutine churn
- `SetPoolSecureClear` builder clear was a no-op; secure-clear mode now drops the builder so its sensitive buffer is never reused
- Depth validation now runs before sanitization, bounding every recursive pass to `MaxDepth` (DoS hardening against pathologically deep documents)

### Changed
- `ResolveRelativeURLs` is now honored consistently across all link/resource extractors (img/video/audio/source/script/embed/`<link>`), matching the existing `a[href]` behavior — previously those tags resolved whenever `baseURL != ""`, ignoring the flag
- Examples unified on consistent error handling; `06_advanced_usage.go` no longer leaks audit JSON to stderr

### Performance
- Extraction allocations cut 16–20% via scan-first fast path in `escapeMarkdownText`, zero-buffer traversal in `WalkNodesWithTruncation`, and in-place attribute compaction in `sanitizeNodeWithAudit`
- Speculative media-URL regex scan gated behind an allocation-free pre-filter, cutting `BenchmarkRealisticNoCache` latency ~48% on media-free documents with identical output
- Audit level→rank map hoisted to package level so it is no longer allocated on every `Write`

---

## v1.4.1 - Security Hardening, Performance & Race Fix (2026-05-07)

### Security
- `AllowedBaseDir` config field restricts file operations to paths under a specified directory
- `truncateAuditURL` helper caps data URLs at 256 chars in audit logs, preventing disk exhaustion
- `FileError.MarshalJSON` uses `SafePath()` to prevent raw filesystem path disclosure in JSON responses

### Performance
- Single-pass HTML parse with in-place DOM sanitization (~41% faster on large documents)
- Direct string scanning replaces regex-based link placeholder matching in `formatInlineLinks`
- Inlined `compressAndTrimRight` into `CleanText`, eliminating nested builder pool overhead
- Pooled `NodeSlicePool` for traversal stack in `CleanContentNode`

### Fixed
- `ChannelAuditSink` Write/Close race condition — replaced done+Once with RWMutex+isClosed
- Cache hit returns deep copy via `cloneResult()` to prevent data races on concurrent access

### Added
- `SanitizeDOM` function for in-place DOM sanitization
- DOM-path tests for iframe/embed/object video extraction
- CSS injection prevention tests (`expression`/`behavior`/`-moz-binding`/`javascript`/`vbscript`)
- In-place DOM sanitization test suite (script removal, event handler stripping, URI/style sanitization)

### Changed
- Removed unused `sanitizeContent` method and `linkPlaceholderRegex` variable
- Clarified `configMu` mutex comment to reflect its narrow scope
- Documented `MarshalJSON` asymmetry — JSON format is for external consumption, not round-tripping

---

## v1.4.0 - Production Readiness & Performance (2026-04-29)

### Breaking
- `ExtractBatch`/`ExtractBatchFiles` return `*BatchResult` instead of `([]*Result, error)` — use `.Results`, `.Success`, `.Failed` fields
- 8 fine-grained interfaces consolidated into composite `Extractor` + `StatsProvider` with unified method sets
- `SetMaxSampleSize` returns void — method chaining removed per project conventions
- `compat.go` removed; all wrappers (`filepathClean`, `readFile`, `now`, `since`) replaced by stdlib calls

### Added
- `*WithContext` variants for text, Markdown, JSON, batch, and link extraction (16 new methods/functions)
- Package-level batch functions: `ExtractBatch`, `ExtractBatchWithContext`, `ExtractBatchFiles`, `ExtractBatchFilesWithContext`
- `cachekey.go` with xxHash-style cache key generation extracted from extract.go
- GitHub Actions CI workflow (vet, format check, race tests, golangci-lint)
- `SharedDefaultScorer()` singleton — eliminates ~54 allocations per `New()` call
- CSS sanitization (`sanitizeStyleValue`) stripping `expression()`, `behavior:`, `-moz-binding:`, `javascript:`, `vbscript:`
- `escapeMarkdownText()` preventing Markdown injection via unescaped `]`, `[`, `\` in alt/link text
- `sanitizeRawValue()` HTML-escaping audit `RawValue` fields to prevent XSS in downstream renderers
- `ChannelAuditSink.DroppedCount()` monitoring dropped audit entries when buffer is full
- `uniformErrorBatch` helper preserving `len(Errors) == len(Results)` invariant
- `Cache.RestartCleanup()` for correct pool processor reuse after `Close()`
- `maxBatchSize` constant (10,000) with early rejection preventing OOM on extreme input
- Comprehensive panic protection test suite (32 tests) and boundary tests for uncovered functions
- `generateCacheKey`/`hashMixInline` helpers with 128-bit xxHash-style output
- `withProcessor[T]` and `withProcessorBatch` generic helpers eliminating delegation boilerplate

### Fixed
- `ExtractWithContext` silently discarded caller context when `ProcessingTimeout > 0`
- `BatchResult.Errors` length mismatch on config resolution failure (broke index correspondence)
- Temporary processors shared parent's stats pointer, inflating `totalProcessed`/`cacheMisses`
- Unbounded goroutine spawning in batch (up to 10,000) — now bounded by `WorkerPoolSize`
- Race condition: temp processors sharing `audit` with parent caused `ChannelAuditSink` panic
- `FileError.Unwrap()` always returned `ErrInvalidFilePath` for non-NotFound errors
- Empty `mediaType` index-out-of-range panic in `extractMediaLink`
- Nil audit pointer dereference with fallback pooled processors
- Cache cleanup goroutine not restarted on processor reuse
- `CacheCleanup < 0` not validated in `Config.Validate()`
- Panic in `withTimeout` goroutine escaping caller's `recover()` — goroutine panics not caught by parent recover
- `WriterAuditSink.Write` silently discarded write errors
- Stale closed atomic flag on pooled processor reuse
- Data race on `cleanupCancel` field between `StopCleanup` and finalizer goroutine
- `ChannelAuditSink` panic on write to closed channel (added `done` check)
- `activeTimeoutGoroutines` TOCTOU race — replaced load-then-add with atomic CAS loop
- `PutBuilder` corrupting slice header during secure clear
- `ExtractAllLinksWithContext` timeout path not incrementing `errorCount`
- Format-specific results polluting parent cache through temp processors
- `isDangerousScheme` bypassed by fullwidth Unicode characters — added `normalizeFullwidthToASCII`
- Duplicate manual `stringsToLower` implementation in errors.go
- Audit `RawValue` XSS: HTML-escape `<`, `>`, `"`, `'`, `&` for downstream log renderers
- Inconsistent HTML size limit in media tag extraction (`maxHTMLForRegex*10` → `maxHTMLForRegex`)
- Unsafe `sync.Map` type assertion in `normalizeCharset()` — added ok check
- WaitGroup counter corruption on pooled processor reuse — added `audit.Wait()` before `ClearAuditLog`
- Package godoc example used non-existent `WithCache(1000, time.Hour)` API
- README false "drop-in replacement for golang.org/x/net/html" claims corrected
- `docs/COMPATIBILITY.md` rewritten — corrected all method signatures, type names, defaults, and code examples
- `docs/SECURITY.md` fixed algorithm description (SHA-256 → xxHash), constants, unsafe locations, and code samples
- Examples: build tag collisions resolved, redundant `\n` fixed, compilation errors corrected, API signatures updated

### Changed
- `Extract` delegates to `extractCoreWithContext(context.Background())`, eliminating ~80% code duplication
- Consolidated 4 `recover*` functions into single generic `recoverPanic[T any]`; old names preserved as thin wrappers
- Replaced ~70 individual on* handler entries with single `strings.HasPrefix("on")` prefix check
- Merged `DetectAndConvertToUTF8String` + `Safe` variant into shared `detectAndConvertToUTF8StringCore` (~80 lines removed)
- `resolveConfig` returns `(Config, bool, error)` — pool decision at call site, eliminating `reflect.DeepEqual` in hot path
- Merged `extractImages`/`extractImagesWithPosition` and `extractLinks`/`extractLinksWithPosition` into unified methods
- Pre-compute normalized `imageFormat`/`linkFormat` strings in `Processor`, eliminating per-call `ToLower`+`TrimSpace`
- Pool `EncodingDetector` instances via `sync.Pool` for reduced allocation in non-ASCII path
- Cache `strings.ToLower(n.Data)` result for tag name lookup in `sanitizeNodeWithAudit`
- Removed dead `processContent`, `useDefaultScorer` branch, `extractCore` passthrough, `collectResults` helper
- `processorStats` extracted to separate struct for accurate shared stats between main and temp processors
- Examples: unique per-file build tags, `interface{}` → `any`, fixed timing demos, proper error checking
- Test coverage improved from 78.9% to 79.7%; consolidated 31 test functions into 6 table-driven

### Performance
- `BenchmarkNew`: -18.8% latency, -4.6% memory, -69.2% allocs (78→24)
- `BenchmarkProcessorCreationWithClose`: -19.3% latency, -16.8% memory, -42.5% allocs (127→73)
- `countWords`: zero-allocation inline whitespace scanning replacing `strings.Fields`
- `processContent`: fast-path whitespace check avoids `TrimSpace` allocation on ASCII content
- `GetTextContent`: single-pass combining normalize + entity decode + newline + trim
- `CleanText`: early-exit detection for clean text skips `ReplaceHTMLEntities`/`unwantedCharReplacer`
- `compressAndTrimRight`: combines whitespace compression + trailing trim in one pass
- Tag removal: O(1) map lookup replacing linear slice scan in `sanitizeNode`
- Table rendering: pre-computed 32-entry padding table eliminates `strings.Repeat` per cell
- `formatInlineImages`: skips `strings.NewReplacer` allocation when no replacements needed
- Removed `reflect` import from processor_pool.go — no reflection in hot path

### Removed
- `compat.go` — all wrappers inlined to stdlib equivalents
- `BytesToStringSafe`/`StringToBytesSafe` dead code from `internal/unsafe.go`
- `isDefaultConfig`, `getProcessorWithConfig`, `putProcessorWithConfig` (reflection overhead)
- `collectResults` helper superseded by `*BatchResult` return
- `extractImages`/`extractLinks` (without position) superseded by position-tracking variants

---

## v1.3.2 - Security Hardening & Performance Enhancement (2026-03-23)

### Breaking Changes
- Removed 11 deprecated package-level `*With()` functions — use `New(Config)` + processor methods instead
- Removed `NewWithConfigs()` public function — use `New(Config)` internally

### Added
- `BytesToStringSafe()` / `StringToBytesSafe()` for safe memory conversions in untrusted contexts
- `SetPoolSecureClear()` for optional secure buffer clearing (prevents data leakage)
- `ExtractWith()` family: 10 new package-level functions with optional `Config` parameter
- `maxWalkDepth` constant (50,000 nodes) to prevent memory exhaustion attacks

### Changed
- Cache key generation uses 5-point sampling with xxHash-style hashing (~15% faster)
- `isPureASCII()` has defensive bounds checking for small slices
- `WalkNodes()` limited to 50,000 nodes maximum depth
- `replaceNumericEntity()` validates hex/decimal characters and limits to 10 chars
- `IsValidURL()` trims whitespace before protocol validation

### Fixed
- Race condition in `ExtractToMarkdown()` — now uses config copy instead of shared state
- Panic in processor pool replaced with graceful fallback
- Protocol-relative URL validation bypass via leading whitespace
- Context cancellation checked at all processing stages
- Cache cleared when returning processor to pool

### Performance
- Large document extraction: ~15-19% faster
- Hash function uses xxHash-inspired algorithm with 4 parallel accumulators
- Builder pool capacity increased from 256 to 1024 bytes
- Pattern scoring eliminates heap allocation with fixed-size stack array

### Security
- Defense-in-depth for fast path vulnerabilities (S-06 to S-16)
- Enhanced numeric entity validation prevents DoS via long strings
- Improved cache key collision resistance (5-point sampling)
- Security documentation added to Cache struct and config comparison

---

## v1.3.1 - Performance & API Enhancement (2026-03-04)

### Added
- Optional `Config` parameter for all package-level functions (backward compatible)

### Changed
- Examples restructured with new `04_performance.go` focused on batch processing and caching
- Inlined timeout handling and optimized scorer nil checks for cleaner code

### Fixed
- Missing documentation for `TextOnlyConfig()` function

### Performance
- `Extract`: ~51% faster (430 → 212 ns/op)
- `ExtractWithCache`: ~43% faster (189 → 107 ns/op)
- `ExtractLargeDocument`: ~62% faster (55000 → 21000 ns/op)
- `CleanText`: ~15% less memory, ~22% fewer allocations

---

## v1.3.0 - Performance & API Enhancement (2026-03-03)

### Added
- `LinkFormat` configuration for inline link formatting (markdown, html, none)
- `CacheCleanup` configuration with automatic background cleanup for TTL entries
- `StartCleanup()` and `StopCleanup()` methods for proactive cache management
- `SetPoolLogger()` function for pool corruption debug logging
- Optional variadic configuration parameters for `New()` constructor
- Smart config merging for `ExtractConfig` and `LinkExtractionConfig`
- Automatic cache goroutine cleanup via `runtime.SetFinalizer`
- `Len()` method to get current cache entry count
- `FromFile` variant methods to `Extractor` and `LinkExtractor` interfaces

### Changed
- `WalkNodes` converted from recursive to iterative (prevents stack overflow on deep DOM)
- `isPureASCII` optimized with 64-bit batch processing (16% CPU hotspot reduced)
- Cache key hash length increased from 8 to 16 bytes (better collision resistance)
- `Cache.Get()` uses read-write lock separation for better concurrent performance
- `ExtractToMarkdown()` now uses `DefaultConfig()` for API consistency
- `DefaultScorer` uses lazy initialization with `sync.Once`
- Examples restructured from 9 to 8 focused files

### Fixed
- Potential cache goroutine leak when Cache is garbage collected
- TOCTOU race condition in `Cache.Get()` method
- Potential nil pointer dereference in `NewDefaultScorerWithConfig()`
- Goroutine leak in `withTimeout()` with maximum limit protection
- Test error handling issues (unchecked errors, nil pointer access)

### Performance
- `Extract`: ~26% faster
- `ExtractWithCache`: ~34% faster
- `ExtractLargeDocument`: ~22% faster
- `CleanText`: ~68% faster (replaced regex with manual scanning)
- `ConcurrentExtract`: ~29% faster
- Memory allocations reduced by 50-65% in key benchmarks

### Security
- Library confirmed fully thread-safe (100+ race detection iterations)
- All shared state properly synchronized with appropriate primitives

### Breaking Changes
- Internal cache implementation restructured (`Cache.Get` lock semantics changed from RWMutex read-lock to Mutex full-lock for LRU promotion); public API surface unchanged but consumers relying on internal lock behavior (not a supported use case) may observe different contention profiles
- `CacheCleanup` field and background cleanup goroutine lifecycle are now always managed by the Processor; direct `StartCleanup`/`StopCleanup` calls on a pooled Cache have no effect (pooled processors use `CacheCleanup = 0`)

---

## v1.2.0 - Comprehensive Quality & Documentation Enhancement (2026-02-07)

### Breaking Changes
- **Removed**: Deprecated `NewWithDefaults()` method (use `New()` or `New(html.DefaultConfig())`)
- **Removed**: Non-existent `ExtractWithDefaults()` method from documentation
- **API Signatures**: Batch/link extraction functions now use variadic parameters (`configs ...ExtractConfig`)

### Added - Features
- **Namespace Tag Support** (P1): Comprehensive inline namespace tag detection for SEC/XBRL documents (`ix:nonnumeric`, `xbrl:value`, etc.) with proper whitespace preservation
- **HTML5 Block Elements**: Added support for `<article>`, `<section>`, `<nav>`, `<aside>`, `<header>`, `<footer>`, `<figure>`, `<figcaption>`, `<details>`, `<summary>`
- **Custom Tag Structure Awareness**: Intelligent extraction for custom/namespace tags based on actual content structure (not predefined lists)
- **Markdown Table Indentation**: Proper indentation preservation for nested tables in list items
- **New Examples** (10 total, reorganized):
  - `03_links_and_urls.go` - Comprehensive link/URL handling
  - `04_media_extraction.go` - Focused media files extraction
  - `05_config_performance.go` - Configuration & performance tuning guide
  - `06_http_integration.go` - HTTP integration patterns for web scraping
  - `09_error_handling.go` - Robust error handling patterns

### Improved - Performance (15-20% overall)
- **Encoding Detection**: Pre-compiled regex patterns, removed sync.Once lazy initialization
- **String Operations**: Reduced redundant ToLower conversions throughout codebase
- **Memory Allocation**: Optimized hot paths with pre-calculated capacities
- **Cache Performance**: Lazy eviction for expired entries, reduced system calls
- **Batch Processing**: 2-4x faster for multiple documents with worker pool pattern

### Improved - Security
- **Path Traversal Protection**: Enhanced validation in `ExtractFromFile()` with stricter checks
- **CSS Injection Protection**: Added CSS value validation in style attributes
- **Protocol Validation**: Enhanced URI protocol validation for dangerous schemes
- **ReDoS Protection**: Added protection against regex denial-of-service attacks
- **Null Byte Prevention**: Null byte injection prevention in URLs/paths

### Improved - Code Quality
- **Centralized Constants**: Created `internal/constants.go` for all internal package constants
- **URL Utilities**: Created `internal/url.go` with 6 centralized functions (`IsExternalURL`, `ExtractDomain`, `ResolveURL`, etc.)
- **Dead Code Removal**: Removed redundant functions, unused variables, duplicate code
- **Integer Overflow Fix**: Fixed potential overflow in `replaceNumericEntity`
- **Package Consistency**: Fixed `default_config_test.go` package inconsistency (black-box testing)

### Improved - Test Suite
- **New Tests** (+1,078 lines):
  - `concurrency_test.go` (430 lines): Thread safety, memory pressure, cache eviction
  - `security_test.go` (460 lines): XSS prevention, path traversal, DoS prevention
  - `testutil/testutil.go` (280 lines): Reusable test fixtures and helpers
- **Removed**: Debug-only tests without assertions (`extraction_debug_test.go`, `extraction_sec_test.go`)

### Changed - API
- **Processor Statistics**: Added `ResetStatistics()` method
- **Variadic Parameters**: All batch/link functions now accept variadic config parameters
- **Function Signatures**:
  ```go
  // Before
  processor.ExtractBatch(contents [][]byte, config ExtractConfig)

  // After (config is now variadic)
  processor.ExtractBatch(contents [][]byte)
  // or
  processor.ExtractBatch(contents [][]byte, configs ...ExtractConfig)
  ```

### Fixed - Bugs
- **Inline Element Spacing**: Fixed depth tracking for proper whitespace between inline elements
- **Namespace Tag Detection**: Fixed inline namespace tags incorrectly treated as block elements
- **Trailing Space Preservation**: Enhanced preservation with namespace tag awareness
- **Image Metadata**: Fixed `img.Src` to correct `img.URL` field reference in tests
- **Filter Function**: Removed unused return value from `filterExpandedColumns`

### Migration Guide

#### Removed `NewWithDefaults()`
```go
// Before (deprecated)
processor, _ := html.NewWithDefaults()

// After
processor, _ := html.New()
// or
processor, _ := html.New(html.DefaultConfig())
```

#### Removed `ExtractWithDefaults()`
```go
// Before (method doesn't exist)
result, _ := processor.ExtractWithDefaults(htmlBytes)

// After
result, _ := processor.Extract(htmlBytes)
// or
result, _ := processor.Extract(htmlBytes, html.DefaultExtractConfig())
```

#### Variadic Parameters
```go
// Before
processor.ExtractBatch(docs, config)

// After (config is now variadic, but backward compatible)
processor.ExtractBatch(docs, config)      // works
processor.ExtractBatch(docs)              // uses defaults
processor.ExtractBatch(docs, config1)     // single config
```

### Performance Benchmarks
- Text Extraction: ~500ns per HTML document
- Link Extraction: ~2μs per HTML document
- Full Extraction: ~5μs per HTML document
- Cache Hit: ~100ns
- **Encoding Detection**: 15-20% faster

---

## v1.1.1 - Critical Bug Fixes & Security Enhancements (2026-02-02)

### Fixed
- **Critical: Pattern Matching Word Boundary Detection**
  - Fixed false positive pattern matching causing incorrect element removal
  - Elements like `<section class="section-heading">` were incorrectly treated as ads (contained "ad")
  - Implemented proper word boundary detection with separators: `-`, `_`, space, tab
  - Text extraction from affected pages increased by 1,273x (87 → 111,010 characters)

- **Test Output Formatting**
  - Fixed `fmt.Printf` misuse that caused format errors with `%` characters
  - Prevented `%!f(MISSING)`, `%!a(MISSING)` errors in test output

- **Cache Double-Check Locking Race Condition**
  - Fixed potential race condition in cache Get method
  - Properly re-checks entry after acquiring write lock

- **HTML Entity Parsing Logic**
  - Simplified numeric entity validation (removed redundant parsing)
  - Eliminated unnecessary validation loops and goto statements

- **URI Security Validation**
  - Reordered checks to block dangerous protocols first (javascript:, vbscript:, file:)
  - Fixed potential bypass through leading/trailing whitespace
  - Corrected data URL character validation (was rejecting valid UTF-8)

### Changed
- **Code Quality**
  - Simplified re-exported types and constants (25 → 14 lines)
  - Removed unused re-exports: `Tokenizer`, `ParseOption`, `ParseWithOptions`, etc.
  - Cleaned up redundant comments throughout codebase
  - Maintained 100% backward compatibility

### Security
- Enhanced protocol validation order for safer URL handling
- Fixed data URL validation to properly handle base64-encoded content
- Corrected cache concurrency issues for thread-safe operation

### Migration Notes
- **Zero Breaking Changes** - All existing API calls work without modification
- **Tests**: All existing tests pass successfully

---

## v1.1.0 - Table Extraction Enhancement & Documentation Update (2026-02-01)

### Added
- **Table Extraction Features**:
  - Colspan expansion for Markdown tables with proper structure preservation
  - HTML format support with original colspan structure maintained
  - Visual alignment with automatic column width calculation
  - Column width preservation from both `style` and `width` attributes
  - Structure row detection (rows with width definitions only)
  - Multi-line text normalization in table cells
  - Support for all CSS text alignment values (left, center, right, justify)
  - Alignment detection from all rows (not just header)
- **Stdlib Compatibility** _(see correction note below)_:
  - Claimed 100% API coverage with golang.org/x/net/html
  - Claimed re-exported all ParseOption types and constants

  > **Correction (2026-08-11):** The "100% API coverage" and full re-export
  > claims were inaccurate. The library never achieved full API parity with
  > `golang.org/x/net/html`; the re-exports that did exist were described as
  > "unused" and removed in v1.1.1.

### Changed
- **Text Extraction**:
  - Paragraph spacing optimization (double newlines for Markdown)
  - Inline element text extraction with multi-line handling
  - Improved HTML entity decoding
- **Examples**:
  - Restructured from 12 to 8 progressive examples
  - Added quick start guide
  - Added real-world use cases
  - Improved error handling demonstrations
- **Code Quality**:
  - Eliminated over-engineering and redundant comments
  - Removed magic numbers, added named constants
  - Enhanced input validation and security
  - Improved variable naming throughout

### Fixed
- **Critical Bugs**:
  - TableFormat cache key generation bug
  - HTML format colspan preservation
  - Structure row detection issues
  - Mixed alignment column handling
  - Data URI size limit (100KB max)
- **Documentation**:
  - Processor Methods API reference
  - LinkExtractionConfig completeness
  - Result structure JSON field names

### Performance
- Optimized large document handling (3MB+)
- Reduced allocations in text extraction
- Improved cache key generation
- Enhanced memory pooling

### Test Coverage
- Added comprehensive table extraction tests
- Enhanced URL validation tests
- Improved edge case handling

### Security
- Enhanced data URL validation
- Early input size validation
- Improved DoS prevention
- Safe HTML entity handling

### Migration Notes
- **Zero Breaking Changes** - All existing API calls work without modification
- **New Features** - Table extraction enhancements are opt-in via `TableFormat` config
- **Tests** - All previously failing tests now pass

---

## v1.0.6 - Critical Fixes & Quality Improvements (2026-01-19)

### Fixed
- **Cache Eviction Logic**
  - Fixed cache overflow issue - cache now properly respects maxEntries limit in all scenarios
  - Previously could grow indefinitely when updating existing keys
- **Test Compilation**
  - Fixed undefined function call in `internal/extraction_test.go`
- **URL Handling**
  - Fixed `normalizeBaseURL` to correctly skip non-HTTP protocol URLs (data:, javascript:, mailto:)
- **Documentation Accuracy**
  - Corrected `ExtractFromFile` API signature (was missing `configs` parameter)
  - Added missing fields to type definitions (ImageInfo.Position, LinkInfo.Title)
  - Added complete type definitions for VideoInfo, AudioInfo, LinkResource
  - Updates in both README.md and README_zh-CN.md

### Added
- New `extractTagAttributes()` helper function for parsing tag attributes from raw HTML content
- Supports quoted and unquoted attribute values with case-insensitive matching

### Changed
- **Enhanced Video Extraction** - Three-stage process:
  1. Parse iframe/embed/object from raw HTML (before sanitization)
  2. Walk DOM tree for `<video>` tags and survivors
  3. Use regex for direct video URLs in HTML
- **Optimized Cache Key Generation** - Reduced allocations with direct byte slice construction

### Security
- HTML sanitization maintained - removes iframe, embed, object tags for security
- Videos extracted before sanitization to preserve media information

### Performance
- Optimized cache key generation (fewer allocations)
- Minimal performance impact from raw HTML parsing (only when needed)

### Migration Notes
- **Zero Breaking Changes** - All existing API calls work without modification
- **Tests**: All previously failing tests now pass (TestIframeExtraction, TestEmbedExtraction)

---

## v1.0.5 - Code Quality & Maintainability Enhancement (2026-01-14)

### Fixed
- **Critical Performance Issues**:
  - Removed unnecessary mutex locking on read-only maps (significant concurrency improvement)
  - Fixed InlineImageFormat and PreserveImages parameter coupling (now independent)
  - Simplified cache eviction logic for predictable behavior
- **Security**:
  - Enhanced data URL validation (safe ASCII only, blocks injection characters)
  - Early input size validation (moved to function entry for DoS prevention)

### Changed
- **Code Quality**:
  - Eliminated backward compatibility wrappers and duplicate functions
  - Consolidated CleanText functions (single unified API)
  - Removed duplicate regex definitions (single source of truth)
  - Removed over-engineering and redundant comments (~43 lines removed)
- **Modernization**:
  - Eliminated init() functions (declaration-time initialization)
  - Simplified cache key generation (start/end segments only)
  - Removed unnecessary memory copies in JSON generation
- **API Consistency**:
  - All extraction methods now accept optional config parameters
  - Extract(), ExtractFromFile(), ExtractBatch(), ExtractBatchFiles(), ExtractAllLinks()
  - Unified LinkExtractionConfig across package-level and Processor methods

### Performance
- **Concurrency**: Removed read locks on immutable maps (major speedup)
- **Memory**: Reduced allocations with simplified text cleaning
- **Cache**: Simplified key generation (maintains 99% distribution)
- **API**: Cleaner, more consistent function signatures

### Removed
- Redundant wrapper functions (ensureNewline, ensureSpacing, extractTable wrapper)
- Duplicate function definitions and regex patterns
- Over-commented code (kept only valuable documentation)
- Deprecated writeJSONString function

### Migration Notes
- **Zero Breaking Changes**: All existing API calls work without modification
- **Optional Configs**: New optional parameters use variadic syntax (backward compatible)
- **Behavior Change**: InlineImageFormat and PreserveImages now work independently

---

## v1.0.4 - Thread-Safety & Performance Optimization (2026-01-12)

### Fixed
- **CRITICAL: Thread-Safety Issues**:
  - Fixed concurrent map access causing runtime panics in production environments
  - Added `sync.RWMutex` protection for all global scoring and media pattern maps
  - Fixed cache race conditions with proper locking patterns in `Get()` and `evictOne()`
  - Eliminated all data races detected by race detector
- **Performance Optimizations**:
  - Zero-allocation text extraction using `trackedBuilder` pattern (eliminated millions of string allocations)
  - Optimized JSON generation with `sync.Pool` and efficient string building (~50-70% faster)
  - Implemented memory pooling for reduced GC pressure
  - Performance improvements: Extract() ~83% faster, ExtractToJSON() ~15% faster

### Added
- **Package-Level Convenience API** (17 new functions):
  - Format conversion: `ExtractToMarkdown()`, `ExtractToJSON()`
  - Quick extraction: `ExtractText()`, `ExtractTitle()`, `ExtractImages()`, `ExtractVideos()`, `ExtractAudios()`, `ExtractLinks()`
  - Content analysis: `GetWordCount()`, `GetReadingTime()`, `Summarize()`
  - Text processing: `ExtractAndClean()`, `ExtractWithTitle()`
  - Configuration presets: `ConfigForRSS()`, `ConfigForSearchIndex()`, `ConfigForSummary()`, `ConfigForMarkdown()`
- **Comprehensive Test Coverage**:
  - Increased test coverage from 64.5% to 77.8%
  - Added 200+ new test cases
  - All package-level functions fully tested
  - Concurrent stress tests: 295,852 operations with 0 errors

### Changed
- **Regex Operations**: Removed unnecessary mutex overhead
- **Cache Implementation**: Improved lock contention handling and eviction strategy
- **Code Quality**:
  - Improved variable naming throughout (descriptive names instead of single letters)
  - Enhanced code documentation with performance notes
  - Simplified complex code patterns for better maintainability

### Security
- **XSS Protection**: Fixed XSS vulnerability in HTML output with proper escaping
- **Input Validation**: Reduced MaxInputSize from 1GB to 50MB for better DoS protection
- **Thread-Safety**: All shared state properly synchronized for concurrent use

### Performance
- **Text Extraction**: 83% faster (2,800 → 460 ns/op)
- **JSON Generation**: 15% faster with 60% fewer allocations
- **Memory Usage**: 90% reduction in allocations (4,500 → 448 B/op)
- **Cache Operations**: 5-10% faster under high concurrency load
- **Scalability**: Production-ready for high-throughput concurrent processing

### Migration Notes
- **Zero Breaking Changes**: 100% API compatible
- **All Changes Internal**: Existing code continues to work without modification

---

## v1.0.3 - Performance & Quality Optimization (2026-01-09)

### Changed
- **Performance Improvements**:
  - Pattern matching: O(n) → O(1) lookup complexity using hash maps
  - Base URL detection: 75% reduction in DOM traversals
  - Cache eviction: O(2n) → O(n) single-pass algorithm
  - Media type detection: O(n) → O(1) with map-based lookup
- **Code Quality**:
  - Consolidated constants from 7 to 3 (57% reduction)
  - Reduced redundant comments (~30% reduction)
  - Enhanced function documentation
- **Test Suite**: Consolidated test files (38% reduction in root, 14% in internal)
- **Examples**: Reduced from 12 to 6 examples (50% reduction)

### Fixed
- **Data URI Support**: Fixed link extraction for data URIs with special characters
- **Scoring Logic**: Corrected weakNegativeScore from -300 to -100
- **Hidden Element Detection**: Enhanced display:none and visibility:hidden detection
- **Documentation**: Fixed all example file references

### Security
- Enhanced URL validation and DoS prevention (50MB max input)

---

## v1.0.2 - Link Extraction & API Enhancements (2025-12-28)

### Added
- **Comprehensive Link Extraction**: `ExtractAllLinks()` with automatic URL resolution
- **Link Grouping**: `GroupLinksByType()` convenience function
- **LinkResource Struct**: URL, title, and type classification
- **LinkExtractionConfig**: Granular control over extraction behavior

### Changed
- **Unified Link Classification**: All `<a>` tags now "link" type
- **Enhanced Media Detection**: Consolidated video/audio type detection

### Security
- **Pre-Sanitization Extraction**: Links extracted before sanitization
- **Enhanced Input Validation**: Improved URL validation with security checks

---

## v1.0.1 - Optimization and Enhancement (2025-12-01)

### Added
- `ProcessingTimeout` field with 30-second default for DoS protection
- `ErrProcessingTimeout` error type
- `DEPENDENCIES.md` documentation

### Changed
- Optimized cache key generation (4-point sampling for large content)
- Improved cache locking (~40% faster reads)
- Replaced `interface{}` with `any` (Go 1.18+)
- Optimized media type detection with map lookups (~75% faster)
- Replaced regex compilation with package-level variables

### Fixed
- Critical race condition in Cache.Get()
- Removed deprecated functions

### Optimized
- Reduced memory allocations 10-15%
- Cache operations 30-40% faster
- Overall performance improvement 10-15%

---

## v1.0.0 - Initial Release

> **Correction (2026-08-11):** The original entry claimed "100% compatible as
> drop-in replacement" and "Re-exported all standard types and functions." This
> was never accurate — the library has always been an independent content-
> extraction layer built *on top of* `golang.org/x/net/html`, not a drop-in
> replacement, and never re-exported its types. The claims were retracted in
> later releases (see v1.1.1 "Removed unused re-exports" and the README
> "Not a drop-in replacement" note).

### Added
- `Processor` type with thread-safe concurrent access
- Scoring-based article detection
- Smart text extraction with structure preservation
- Media extraction (images, videos, audio)
- Link extraction with metadata
- Inline image formatting (none, placeholder, markdown, html)
- `ExtractBatch()` for parallel processing
- Configurable worker pool (default: 4 workers)
- Atomic operations and RWMutex for thread-safety

---
