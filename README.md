# HTML Extraction Library

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)](https://golang.org)
[![GoDoc](https://pkg.go.dev/badge/github.com/cybergodev/html.svg)](https://pkg.go.dev/github.com/cybergodev/html)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Security](https://img.shields.io/badge/security-policy-blue.svg)](docs/SECURITY.md)
[![Thread Safe](https://img.shields.io/badge/thread%20safe-yes-brightgreen.svg)](#-thread-safety)

**A Go library for extracting clean text, structured metadata, links, and media from HTML pages**, built on `golang.org/x/net/html`.

**[中文文档](README_zh-CN.md)** | **[www.cybergo.dev/html](https://www.cybergo.dev/html)**

---

## 🎯 Features

| Feature | Description |
|---------|-------------|
| 🚀 **One-Line Extraction** | Extract clean text from HTML in a single function call |
| 🔍 **Article Detection** | A scoring algorithm identifies the main content block |
| 📋 **Metadata Extraction** | author, published time, description, site name, canonical URL |
| 🎚️ **Extraction Confidence** | Per-document quality signal (article / listing / fallback / paywall detection) |
| 📖 **Reader Mode** | Full-page structured reading view — header / navigation / main / aside / footer kept as labeled sections with inline links, for feeding clean pages to LLMs |
| 🌐 **Auto Encoding Detection** | Handles UTF-8, Windows-1252, GBK, Shift_JIS, etc. |
| 🔄 **Batch Processing** | Parallel extraction with Worker Pool and Context support |
| 📦 **Multiple Output Formats** | Text, Markdown, JSON |
| 🛡️ **Security First** | HTML sanitization, XSS protection, audit logging |
| 🧵 **Thread-Safe** | Concurrent use without external synchronization |
| 🔗 **Built on x/net/html** | No custom parser; HTML5 error-recovery parsing |

---

## 🌐 Use Cases

- **News Aggregators**: Extract article content from news websites
- **LLM Pipelines**: Feed clean, structure-labeled pages (navigation, main content, footer separated) to language models
- **Web Crawlers**: Fetch structured data from HTML pages
- **Content Management**: Convert HTML to Markdown or other formats
- **Search Engines**: Index main content, excluding navigation and ads
- **Data Analysis**: Extract and analyze web content at scale
- **RSS Feed Generators**: Extract content for feed creation
- **Archive Tools**: Preserve web page content

---

## 📦 Installation

```bash
go get github.com/cybergodev/html
```

**Requirements**: Go 1.26+ · Runtime dependencies: `golang.org/x/net` (HTML parsing), `golang.org/x/text` (encoding conversion)

---

## ⚡ 30-Second Quick Start

```go
package main

import (
    "fmt"
    "log"
    "github.com/cybergodev/html"
)

func main() {
    // One-liner: extract clean text from HTML
    htmlBytes := []byte(`
        <html>
            <nav>Navigation Bar</nav>
            <article><h1>Hello World</h1><p>Content here...</p></article>
            <footer>Footer</footer>
        </html>
    `)

    text, err := html.ExtractText(htmlBytes)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(text)
    // Output: "# Hello World\n\nContent here..."
}
```

**What happens automatically:**
- ✅ Removes navigation, footers, ads, scripts
- ✅ Detects main content using scoring algorithms
- ✅ Handles character encoding (UTF-8, Windows-1252, GBK, etc.)
- ✅ Renders headings with Markdown-style prefixes (h1 → `#`, h2 → `##`)
- ✅ Cleans up whitespace

---

## 🚀 Usage Guide

### 1️⃣ Package-Level Functions (Simplest)

For one-off extractions, use package-level functions:

```go
package main

import (
    "fmt"
    "github.com/cybergodev/html"
)

func main() {
    htmlBytes := []byte(`<html><body><h1>Title</h1><p>Content here...</p></body></html>`)

    // Extract text only
    text, _ := html.ExtractText(htmlBytes)
    fmt.Println(text)

    // Extract all content with metadata
    result, _ := html.Extract(htmlBytes)
    fmt.Println(result.Title)     // "Title"
    fmt.Println(result.WordCount) // 3

    // Extract all resource links (includes <script>, <iframe>, <link> tags)
    links, _ := html.ExtractAllLinks(htmlBytes)
    fmt.Printf("Found %d links\n", len(links))

    // Format conversion
    markdown, _ := html.ExtractToMarkdown(htmlBytes)
    jsonData, _ := html.ExtractToJSON(htmlBytes)
    fmt.Printf("Markdown: %d chars, JSON: %d bytes\n", len(markdown), len(jsonData))
}
```

---

### 2️⃣ Processor Usage (Recommended for Multiple Extractions)

For repeated extractions, create a Processor — results are cached between calls (package-level functions run with caching disabled):

```go
package main

import (
    "fmt"
    "log"
    "github.com/cybergodev/html"
)

func main() {
    // Create Processor with default configuration
    processor, err := html.New()
    if err != nil {
        log.Fatal(err)
    }
    defer processor.Close()

    htmlBytes := []byte(`<html><body><h1>Title</h1><p>Content</p></body></html>`)

    // Extract with default configuration
    result, _ := processor.Extract(htmlBytes)
    fmt.Printf("Title: %s\n", result.Title)

    // Extract from file
    result, _ = processor.ExtractFromFile("page.html")

    // Batch processing
    htmlContents := [][]byte{htmlBytes, htmlBytes, htmlBytes}
    batchResult := processor.ExtractBatch(htmlContents)

    fmt.Printf("Processed %d documents\n", len(batchResult.Results))
}
```

---

### 3️⃣ Custom Configuration

```go
package main

import (
    "fmt"
    "github.com/cybergodev/html"
)

func main() {
    htmlBytes := []byte(`<html><body><h1>Title</h1><img src="img.jpg"><p>Content</p></body></html>`)

    // Start from DefaultConfig and customize
    config := html.DefaultConfig()
    config.PreserveVideos = false            // Skip videos
    config.PreserveAudios = false            // Skip audio
    config.InlineImageFormat = "placeholder" // Emit [IMAGE:n] markers in text ("none", "markdown", "html", "placeholder")
    config.InlineLinkFormat = "markdown"     // Render links as [text](URL) ("none", "markdown", "html")
    config.TableFormat = "markdown"          // Render tables as Markdown ("markdown", "html")

    processor, _ := html.New(config)
    defer processor.Close()

    result, _ := processor.Extract(htmlBytes)
    fmt.Printf("Found %d images\n", len(result.Images))
}
```

> The format values above are also exported as constants: `html.FormatNone`, `html.FormatMarkdown`, `html.FormatHTML`, and `html.FormatPlaceholder` (`InlineImageFormat` only).

---

### 4️⃣ Preset Configurations

```go
// Text only - no media preservation
processor, _ := html.New(html.TextOnlyConfig())

// Markdown output - images formatted as markdown
processor, _ := html.New(html.MarkdownConfig())

// Default - all features enabled
processor, _ := html.New(html.DefaultConfig())

// High security - stricter limits for untrusted input
processor, _ := html.New(html.HighSecurityConfig())
```

---

### 5️⃣ Advanced Configuration

```go
package main

import (
    "time"
    "github.com/cybergodev/html"
)

func main() {
    config := html.DefaultConfig()
    config.MaxInputSize = 10 * 1024 * 1024 // 10MB limit
    config.ProcessingTimeout = 30 * time.Second
    config.MaxCacheEntries = 500
    config.CacheTTL = 30 * time.Minute
    config.CacheCleanup = 5 * time.Minute // Background cleanup interval
    config.WorkerPoolSize = 8
    config.EnableSanitization = true // Remove <script>, <style> tags
    config.MaxDepth = 50             // Prevent deeply nested attacks
    processor, _ := html.New(config)
    defer processor.Close()
}
```

---

## 📖 Common Examples

### Extract Article Text (Clean)

```go
text, _ := html.ExtractText(htmlBytes)
// Returns clean text without navigation/ads
```

### Reader Mode (Clean Page for LLMs)

Reader mode keeps the whole page as labeled sections instead of selecting one
article — HTML/CSS/JS markup is removed, hyperlinks stay inline
(`[text](URL)` by default, or `<a href="...">text</a>` via `InlineLinkFormat`;
links are always preserved — `"none"` applies to the Extract family only), and
each region is tagged header / navigation / main / aside / footer. Ads, hidden
duplicates, and visibly repeated menus are dropped automatically:

```go
// One call, one prompt-ready Markdown document (with links):
markdown, _ := html.ReadPageToMarkdown(htmlBytes)

// Same document without links (structure kept, labels as plain words):
plainText, _ := html.ReadPageToMarkdownText(htmlBytes)

// Or structured — drop the chrome and feed only the main content:
page, _ := html.ReadPage(htmlBytes)
for _, sec := range page.Sections {
    if sec.Kind == html.SectionMain {
        prompt := sec.Text // main content only
        _ = prompt
    }
}
// page.Render() flattens with links; page.RenderText() without.

// HTML-anchor link style + absolute URLs:
cfg := html.DefaultConfig()
cfg.InlineLinkFormat = "html"
cfg.BaseURL = "https://example.com/docs/"
page, _ = html.ReadPage(htmlBytes, cfg)
```

### Extract from File

```go
// Extract text from file
text, _ := html.ExtractTextFromFile("page.html")

// Extract full result from file
result, _ := html.ExtractFromFile("page.html")

// Convert file to Markdown
markdown, _ := html.ExtractToMarkdownFromFile("page.html")

// Convert file to JSON
jsonData, _ := html.ExtractToJSONFromFile("page.html")
```

### Extract Content with Images

```go
result, _ := html.Extract(htmlBytes)
for _, img := range result.Images {
    fmt.Printf("Image: %s (alt: %s)\n", img.URL, img.Alt)
}
```

### Extract All Links

```go
processor, _ := html.New()
defer processor.Close()

links, _ := processor.ExtractAllLinks(htmlBytes)
for _, link := range links {
    fmt.Printf("%s: %s\n", link.Type, link.URL)
}

// Group by type
byType := html.GroupLinksByType(links)
fmt.Printf("CSS: %d, JS: %d, Images: %d\n",
    len(byType["css"]), len(byType["js"]), len(byType["image"]))
```

### Get Reading Time

```go
result, _ := html.Extract(htmlBytes)
minutes := result.ReadingTime.Minutes()
fmt.Printf("Reading time: %.1f minutes\n", minutes)
```

### Batch Processing with Context (Cancellable)

```go
package main

import (
    "context"
    "time"
    "github.com/cybergodev/html"
)

func main() {
    processor, _ := html.New()
    defer processor.Close()

    files := []string{"page1.html", "page2.html", "page3.html"}

    // Create context with timeout
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()

    // Cancellable processing
    result := processor.ExtractBatchFilesWithContext(ctx, files)

    fmt.Printf("Success: %d, Failed: %d, Cancelled: %d\n",
        result.Success, result.Failed, result.Cancelled)
}
```

### Caching & Statistics

```go
processor, _ := html.New()
defer processor.Close()

htmlBytes := []byte(`<html><body><p>Content</p></body></html>`)

// Caching is automatically enabled
processor.Extract(htmlBytes)
processor.Extract(htmlBytes) // Cache hit!

// View performance statistics
stats := processor.GetStatistics()
fmt.Printf("Cache hits: %d/%d\n", stats.CacheHits, stats.TotalProcessed)

// Clear cache (preserves statistics)
processor.ClearCache()

// Reset statistics (preserves cache entries)
processor.ResetStatistics()
```

> The cache and statistics exist only on a `Processor`. Package-level convenience
> functions (`html.Extract`, `html.ExtractToMarkdown`, …) run with caching
> disabled — create a `Processor` via `New` to use the cache.

---

## 🔧 API Quick Reference

### Package-Level Functions

```go
// Extract (from bytes)
html.Extract(htmlBytes []byte, cfg ...Config) (*Result, error)
html.ExtractText(htmlBytes []byte, cfg ...Config) (string, error)

// Extract (from file)
html.ExtractFromFile(filePath string, cfg ...Config) (*Result, error)
html.ExtractTextFromFile(filePath string, cfg ...Config) (string, error)

// Format conversion (from bytes)
html.ExtractToMarkdown(htmlBytes []byte, cfg ...Config) (string, error)
html.ExtractToJSON(htmlBytes []byte, cfg ...Config) ([]byte, error)

// Format conversion (from file)
html.ExtractToMarkdownFromFile(filePath string, cfg ...Config) (string, error)
html.ExtractToJSONFromFile(filePath string, cfg ...Config) ([]byte, error)

// Context-aware format conversion
html.ExtractToMarkdownWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ExtractToMarkdownFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)
html.ExtractToJSONWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) ([]byte, error)
html.ExtractToJSONFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) ([]byte, error)

// Links
html.ExtractAllLinks(htmlBytes []byte, cfg ...Config) ([]LinkResource, error)
html.ExtractAllLinksFromFile(filePath string, cfg ...Config) ([]LinkResource, error)
html.ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) ([]LinkResource, error)
html.ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) ([]LinkResource, error)
html.GroupLinksByType(links []LinkResource) map[string][]LinkResource

// Batch processing
html.ExtractBatch(htmlContents [][]byte, cfg ...Config) *BatchResult
html.ExtractBatchWithContext(ctx context.Context, htmlContents [][]byte, cfg ...Config) *BatchResult
html.ExtractBatchFiles(filePaths []string, cfg ...Config) *BatchResult
html.ExtractBatchFilesWithContext(ctx context.Context, filePaths []string, cfg ...Config) *BatchResult

// Context-aware extraction
html.ExtractWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (*Result, error)
html.ExtractFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (*Result, error)
html.ExtractTextWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ExtractTextFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)

// Reader mode (full-page structured reading view for LLMs)
html.ReadPage(htmlBytes []byte, cfg ...Config) (*ReadResult, error)
html.ReadPageFromFile(filePath string, cfg ...Config) (*ReadResult, error)
html.ReadPageWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (*ReadResult, error)
html.ReadPageFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (*ReadResult, error)
html.ReadPageToMarkdown(htmlBytes []byte, cfg ...Config) (string, error)            // with links
html.ReadPageToMarkdownText(htmlBytes []byte, cfg ...Config) (string, error)        // without links
html.ReadPageFromFileToMarkdown(filePath string, cfg ...Config) (string, error)     // with links
html.ReadPageFromFileToMarkdownText(filePath string, cfg ...Config) (string, error) // without links
html.ReadPageToMarkdownWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ReadPageToMarkdownTextWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ReadPageFromFileToMarkdownWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)
html.ReadPageFromFileToMarkdownTextWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)
```

### Processor Methods

```go
// Creation
processor, err := html.New()
processor, err := html.New(config)
processor, err := html.New(html.HighSecurityConfig())
processor, err := html.New(html.TextOnlyConfig())
processor, err := html.New(html.MarkdownConfig())
defer processor.Close()

// Extract (from bytes)
processor.Extract(htmlBytes []byte) (*Result, error)
processor.ExtractText(htmlBytes []byte) (string, error)
processor.ExtractWithContext(ctx context.Context, htmlBytes []byte) (*Result, error)
processor.ExtractTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)

// Extract (from file)
processor.ExtractFromFile(filePath string) (*Result, error)
processor.ExtractTextFromFile(filePath string) (string, error)
processor.ExtractFromFileWithContext(ctx context.Context, filePath string) (*Result, error)
processor.ExtractTextFromFileWithContext(ctx context.Context, filePath string) (string, error)

// Format conversion
processor.ExtractToMarkdown(htmlBytes []byte) (string, error)
processor.ExtractToJSON(htmlBytes []byte) ([]byte, error)
processor.ExtractToMarkdownFromFile(filePath string) (string, error)
processor.ExtractToJSONFromFile(filePath string) ([]byte, error)
processor.ExtractToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
processor.ExtractToMarkdownFromFileWithContext(ctx context.Context, filePath string) (string, error)
processor.ExtractToJSONWithContext(ctx context.Context, htmlBytes []byte) ([]byte, error)
processor.ExtractToJSONFromFileWithContext(ctx context.Context, filePath string) ([]byte, error)

// Links
processor.ExtractAllLinks(htmlBytes []byte) ([]LinkResource, error)
processor.ExtractAllLinksFromFile(filePath string) ([]LinkResource, error)
processor.ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte) ([]LinkResource, error)
processor.ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string) ([]LinkResource, error)

// Reader mode (full-page structured reading view for LLMs)
processor.ReadPage(htmlBytes []byte) (*ReadResult, error)
processor.ReadPageFromFile(filePath string) (*ReadResult, error)
processor.ReadPageWithContext(ctx context.Context, htmlBytes []byte) (*ReadResult, error)
processor.ReadPageFromFileWithContext(ctx context.Context, filePath string) (*ReadResult, error)
processor.ReadPageToMarkdown(htmlBytes []byte) (string, error)            // with links
processor.ReadPageToMarkdownText(htmlBytes []byte) (string, error)        // without links
processor.ReadPageFromFileToMarkdown(filePath string) (string, error)     // with links
processor.ReadPageFromFileToMarkdownText(filePath string) (string, error) // without links
processor.ReadPageToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
processor.ReadPageToMarkdownTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)
processor.ReadPageFromFileToMarkdownWithContext(ctx context.Context, filePath string) (string, error)
processor.ReadPageFromFileToMarkdownTextWithContext(ctx context.Context, filePath string) (string, error)

// Batch processing
processor.ExtractBatch(htmlContents [][]byte) *BatchResult
processor.ExtractBatchWithContext(ctx context.Context, htmlContents [][]byte) *BatchResult
processor.ExtractBatchFiles(filePaths []string) *BatchResult
processor.ExtractBatchFilesWithContext(ctx context.Context, filePaths []string) *BatchResult

// Monitoring
processor.GetStatistics() Statistics
processor.ClearCache()
processor.ResetStatistics()
processor.GetAuditLog() []AuditEntry
processor.ClearAuditLog()
```

### Configuration Presets

```go
html.DefaultConfig() Config             // Standard configuration
html.HighSecurityConfig() Config        // Security-optimized configuration
html.TextOnlyConfig() Config            // Text-only (no media)
html.MarkdownConfig() Config            // Markdown image format
html.DefaultAuditConfig() AuditConfig   // Standard audit configuration
html.HighSecurityAuditConfig() AuditConfig // Security-optimized audit configuration
```

---

## 📋 Result Structures

```go
type Result struct {
    Text             string        `json:"text"`
    Title            string        `json:"title"`
    Images           []ImageInfo   `json:"images,omitempty"`
    Links            []LinkInfo    `json:"links,omitempty"`
    Videos           []VideoInfo   `json:"videos,omitempty"`
    Audios           []AudioInfo   `json:"audios,omitempty"`
    ProcessingTime   time.Duration `json:"-"` // Serialized as "processing_time_ms" via MarshalJSON
    WordCount        int           `json:"word_count"`
    ReadingTime      time.Duration `json:"-"` // Serialized as "reading_time_ms" via MarshalJSON
    Author           string        `json:"author,omitempty"`         // JSON-LD author or <meta name="author">
    PublishedTime    time.Time     `json:"published_time,omitzero"`  // zero = unknown
    Description      string        `json:"description,omitempty"`
    SiteName         string        `json:"site_name,omitempty"`
    CanonicalURL     string        `json:"canonical_url,omitempty"`
    Confidence       float64       `json:"confidence"`               // quality signal in [0, 1]
    ExtractionMethod string        `json:"extraction_method,omitempty"` // "article" | "listing" | "body"
}
// Metadata fields require ExtractMetadata (default: true) — see examples/12_metadata_quality/.

type ImageInfo struct {
    URL          string `json:"url"`
    Alt          string `json:"alt"`
    Title        string `json:"title"`
    Width        string `json:"width"`
    Height       string `json:"height"`
    IsDecorative bool   `json:"is_decorative"`
    Position     int    `json:"position"`
}

type LinkInfo struct {
    URL        string `json:"url"`
    Text       string `json:"text"`
    Title      string `json:"title"`
    IsExternal bool   `json:"is_external"`
    IsNoFollow bool   `json:"is_nofollow"`
    Position   int    `json:"position"`
}

type VideoInfo struct {
    URL      string `json:"url"`
    Type     string `json:"type"`
    Poster   string `json:"poster"`
    Width    string `json:"width"`
    Height   string `json:"height"`
    Duration string `json:"duration"`
}

type AudioInfo struct {
    URL      string `json:"url"`
    Type     string `json:"type"`
    Duration string `json:"duration"`
}

type LinkResource struct {
    URL   string
    Title string
    Type  string // "link", "image", "video", "audio", "css", "js", "icon", "media"
}

type NodeAttr struct {
    Key   string
    Value string
}

type ReadResult struct {
    Title         string        `json:"title"`
    Author        string        `json:"author,omitempty"`
    PublishedTime time.Time     `json:"published_time,omitzero"`
    Description   string        `json:"description,omitempty"`
    SiteName      string        `json:"site_name,omitempty"`
    CanonicalURL  string        `json:"canonical_url,omitempty"`
    Sections      []PageSection `json:"sections"`
    ProcessingTime time.Duration `json:"-"`
}
// ReadResult.Render() flattens WITH links; RenderText() without.

type PageSection struct {
    Kind      SectionKind `json:"kind"`       // "header", "navigation", "main", "aside", "footer"
    Text      string      `json:"text"`       // with inline links per InlineLinkFormat
    PlainText string      `json:"plain_text,omitempty"` // link-free variant
    Links     []LinkInfo  `json:"links,omitempty"`
    Images    []ImageInfo `json:"images,omitempty"` // region images (when PreserveImages)
    WordCount int         `json:"word_count"` // words in PlainText
}

type BatchResult struct {
    Results    []*Result
    Errors     []error
    Success    int
    Failed     int
    Cancelled  int
}

type Statistics struct {
    TotalProcessed     int64
    CacheHits          int64
    CacheMisses        int64
    ErrorCount         int64
    AverageProcessTime time.Duration
}
```

---

## ⚙️ Configuration Reference

### Config Struct

```go
type Config struct {
    // === Resource Management ===
    MaxInputSize      int           // Maximum HTML input size (default: 50MB)
    MaxCacheEntries   int           // Maximum cache entries (default: 2000, 0=disabled)
    CacheTTL          time.Duration // Cache time-to-live (default: 1 hour)
    CacheCleanup      time.Duration // Background cleanup interval (default: 5 min)
    MaxCacheMemoryBytes int64       // Byte budget for total cached-result size (default: 128MB, 0=no budget)
    WorkerPoolSize    int           // Concurrent workers for batch (default: 4)
    ProcessingTimeout time.Duration // Max processing time (default: 30s, 0=no timeout)

    // === Security ===
    EnableSanitization bool        // HTML sanitization (default: true)
    MaxDepth           int         // Max HTML nesting depth (default: 500)
    AllowedBaseDir     string      // Restrict file reads to this directory (default: empty = unrestricted)
    Audit              AuditConfig // Security audit logging
    SecurePoolClear    bool        // Zero pooled scratch buffers between documents (default: false; High Security: true)
    EscapeMarkdownHTMLChars bool   // Escape raw < > and plain-output link brackets [ ] in Markdown output (default: false; High Security: true)

    // === Content Extraction ===
    ExtractArticle  bool // Enable article detection (default: true)
    ExtractMetadata bool // Collect author/published/description/site name/canonical URL metadata (default: true)
    PreserveImages  bool // Extract images (default: true)
    PreserveLinks   bool // Extract links (default: true)
    PreserveVideos  bool // Extract videos (default: true)
    PreserveAudios  bool // Extract audios (default: true)

    // === Output Formats ===
    InlineImageFormat string // "none", "markdown", "html", "placeholder"
    InlineLinkFormat  string // "none", "markdown", "html"
    TableFormat       string // "markdown", "html"
    Encoding          string // Input encoding (empty=auto-detect)

    // === Link Extraction ===
    ResolveRelativeURLs  bool   // Resolve relative URLs (default: true)
    BaseURL              string // Base URL for resolution
    IncludeImages        bool   // Include image URLs (default: true)
    IncludeVideos        bool   // Include video URLs (default: true)
    IncludeAudios        bool   // Include audio URLs (default: true)
    IncludeCSS           bool   // Include CSS URLs (default: true)
    IncludeJS            bool   // Include JS URLs (default: true)
    IncludeContentLinks  bool   // Include anchor links (default: true)
    IncludeExternalLinks bool   // Include external links (default: true)
    IncludeIcons         bool   // Include favicon URLs (default: true)

    // === Extension ===
    Scorer Scorer // Optional custom scorer for content extraction
}
```

### Validation Limits

`Config.Validate` (called by `New`) rejects out-of-range values:

| Field | Valid range |
|-------|-------------|
| `MaxInputSize` | 1 – 50 MB |
| `MaxCacheEntries` | 0 – 100,000 (0 = disabled) |
| `CacheTTL`, `CacheCleanup` | ≥ 0 |
| `MaxCacheMemoryBytes` | 0 – 1 GiB (0 = no byte budget) |
| `WorkerPoolSize` | 1 – 256 |
| `MaxDepth` | 1 – 500 |
| `ProcessingTimeout` | ≥ 0 (0 = no timeout) |
| `Audit.MaxEntries` | 0 – 100,000 (0 = default 10,000) |
| `Audit.MaxRawValueLength` | 0 – 8,192 (0 = default 200) |

### Default Configuration Values

| Setting | Default | High Security |
|---------|---------|---------------|
| MaxInputSize | 50 MB | 10 MB |
| MaxCacheEntries | 2000 | 500 |
| CacheTTL | 1 hour | 30 min |
| CacheCleanup | 5 min | 1 min |
| MaxCacheMemoryBytes | 128 MB | 16 MB |
| WorkerPoolSize | 4 | 2 |
| ProcessingTimeout | 30s | 10s |
| MaxDepth | 500 | 100 |
| Audit | Disabled | Enabled |
| SecurePoolClear | false | true |
| EscapeMarkdownHTMLChars | false | true |

> **Large-document workloads**: `ProcessingTimeout` is a wall-clock deadline, not CPU time. If you intentionally process very large documents (tens of thousands of nodes) under CPU pressure — batch pipelines, container CPU limits, race-instrumented test builds — legitimate work can outlast the 30s default and surface as `ErrProcessingTimeout`. Size the value to your largest expected document, or set `0` to disable the watchdog when input size is already bounded by `MaxInputSize`.

---

## 🔒 Security Features

### HTML Sanitization
- **Dangerous Tag Removal**: `<script>`, `<style>`, `<noscript>`, `<iframe>`, `<embed>`, `<object>`, `<input>`, `<button>`, `<svg>`, `<math>` (the `<form>` container is intentionally preserved — only its controls are stripped)
- **Event Handler Removal**: All `on*` attributes (onclick, onerror, onload, etc.)
- **Dangerous Protocol Blocking**: `javascript:`, `vbscript:`, `file:`, `data:` (data: URLs allowed only for whitelisted safe media types)
- **XSS Protection**: Comprehensive sanitization

### Input Validation
- **Size Limits**: Configurable `MaxInputSize` prevents memory exhaustion
- **Depth Limits**: `MaxDepth` prevents stack overflow from deeply nested HTML
- **Timeout Protection**: `ProcessingTimeout` prevents hanging
- **Path Traversal Protection**: `ExtractFromFile` validates file paths
- **Base Directory Lock**: `AllowedBaseDir` confines file reads to a trusted directory
- **Pool Scratch Clearing**: `SecurePoolClear` zeroes pooled document buffers before reuse (enabled by `HighSecurityConfig`)

### Data URL Security
- **Allowed**: `data:image/{gif,jpeg,jpg,png,webp,bmp,x-icon,vnd.microsoft.icon,avif,apng}`, `data:font/{woff,woff2,ttf,otf}`, `data:application/pdf` (and `application/font-woff`, `application/font-woff2` aliases)
- **Blocked**: `data:text/html`, `data:text/javascript`, `data:text/plain`

---

## 🔍 Audit Logging

Enable audit logging for security compliance:

```go
// Method 1: Use HighSecurityConfig (audit enabled by default)
processor, _ := html.New(html.HighSecurityConfig())

// Method 2: Custom configuration with audit enabled
// (DefaultAuditConfig already turns on every Log* category)
config := html.DefaultConfig()
config.Audit = html.DefaultAuditConfig()
config.Audit.Enabled = true
processor, _ := html.New(config)

// Get audit logs
entries := processor.GetAuditLog()
for _, entry := range entries {
    fmt.Printf("[%s] %s: %s\n", entry.Level, entry.EventType, entry.Message)
}
```

### Custom Audit Sinks

```go
// Write audit logs to file
file, _ := os.Create("audit.log")
fileSink := html.NewWriterAuditSink(file)

// Filter to critical events only
filteredSink := html.NewLevelFilteredSink(fileSink, html.AuditLevelCritical)

// Use in configuration
config := html.DefaultConfig()
config.Audit = html.AuditConfig{
    Enabled: true,
    Sink:    filteredSink,
}
processor, _ := html.New(config)
```

### Built-in Audit Sinks

| Sink | Description |
|------|-------------|
| `NewLoggerAuditSink()` | Writes to stderr with `[AUDIT]` prefix |
| `NewLoggerAuditSinkWithWriter(w)` | Writes to custom io.Writer |
| `NewWriterAuditSink(w)` | Writes to io.Writer as JSON lines |
| `NewChannelAuditSink(bufferSize)` | Sends to channel for external processing (`bufferSize` is clamped to `[0, 100000]`) |
| `NewMultiSink(sinks...)` | Combines multiple sinks |
| `NewFilteredSink(sink, filter)` | Filters entries before writing |
| `NewLevelFilteredSink(sink, level)` | Only writes entries at or above specified level |

---

## 📁 Example Code

For complete runnable examples, see the [examples/](examples) directory.
Each example is a standalone `main` package you can run directly:

```bash
go run ./examples/01_quick_start/
```

| Example | Description |
|---------|-------------|
| [01_quick_start](examples/01_quick_start) | Quick start guide |
| [02_content_extraction](examples/02_content_extraction) | Content extraction options and output formats |
| [03_links_media](examples/03_links_media) | Link and media extraction |
| [04_performance](examples/04_performance) | Performance optimization and batch processing |
| [05_http_integration](examples/05_http_integration) | HTTP integration patterns |
| [06_advanced_usage](examples/06_advanced_usage) | Custom scorers, audit logging, security |
| [07_error_handling](examples/07_error_handling) | Error handling patterns |
| [08_real_world](examples/08_real_world) | Real-world use cases |
| [09_context_cancellation](examples/09_context_cancellation) | Context cancellation and timeouts |
| [10_secure_file_processing](examples/10_secure_file_processing) | AllowedBaseDir sandbox and secure file reads |
| [11_encoding](examples/11_encoding) | Character encoding detection and override |
| [12_metadata_quality](examples/12_metadata_quality) | Structured metadata (JSON-LD/OpenGraph) and extraction confidence |
| [13_page_reader](examples/13_page_reader) | Reader mode: full-page structured reading view for LLMs |

---

## 🔄 Compatibility

This library uses `golang.org/x/net/html` internally but does **not** re-export its types or functions. It is not a drop-in replacement for `golang.org/x/net/html`. Instead, it provides a higher-level API focused on content extraction. See [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) for the complete API and behavior reference.

```go
import "github.com/cybergodev/html"

// Content extraction API
processor, _ := html.New(html.DefaultConfig())
defer processor.Close()

result, _ := processor.Extract(htmlBytes)
fmt.Println(result.Text)
```

---

## 🧵 Thread Safety

`Processor` is safe for concurrent use:

```go
processor, _ := html.New()
defer processor.Close()

htmlBytes := []byte(`<html><body><p>Content</p></body></html>`)

var wg sync.WaitGroup
for i := 0; i < 100; i++ {
    wg.Add(1)
    go func() {
        defer wg.Done()
        processor.Extract(htmlBytes)
    }()
}
wg.Wait()
```

The input is shared safely here because `Extract` never writes to it and all
strings in the returned `Result` are owned by the caller. One consequence worth
knowing if you pool your own buffers:

- A returned `Result` does not alias the input slice. You may reuse or mutate
  your `[]byte` as soon as `Extract` returns, including on the timeout path:
  when `ProcessingTimeout > 0` (the default), `Extract` returns at the deadline
  while the parser is still winding down. The library decodes a private copy of
  the document in that mode so the straggler can never read a buffer you have
  started reusing.
- A `Processor` itself may be shared across goroutines; a `Config` may not be
  mutated after `New` (copy it first if you need per-call settings, as the
  `ExtractToMarkdown*` family does).
- A custom `Scorer` or `AuditSink` is called from multiple goroutines and must
  synchronize its own state.

---

## 🔌 Interfaces

The library provides interfaces for dependency injection and testing:

```go
// Extractor combines all extraction functionality
type Extractor interface {
    // Content extraction (from bytes and files, with optional Context)
    Extract(htmlBytes []byte) (*Result, error)
    ExtractWithContext(ctx context.Context, htmlBytes []byte) (*Result, error)
    ExtractFromFile(filePath string) (*Result, error)
    ExtractFromFileWithContext(ctx context.Context, filePath string) (*Result, error)

    // Text extraction
    ExtractText(htmlBytes []byte) (string, error)
    ExtractTextFromFile(filePath string) (string, error)
    ExtractTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ExtractTextFromFileWithContext(ctx context.Context, filePath string) (string, error)

    // Formatted output
    ExtractToMarkdown(htmlBytes []byte) (string, error)
    ExtractToMarkdownFromFile(filePath string) (string, error)
    ExtractToJSON(htmlBytes []byte) ([]byte, error)
    ExtractToJSONFromFile(filePath string) ([]byte, error)
    ExtractToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ExtractToMarkdownFromFileWithContext(ctx context.Context, filePath string) (string, error)
    ExtractToJSONWithContext(ctx context.Context, htmlBytes []byte) ([]byte, error)
    ExtractToJSONFromFileWithContext(ctx context.Context, filePath string) ([]byte, error)

    // Batch processing
    ExtractBatch(htmlContents [][]byte) *BatchResult
    ExtractBatchWithContext(ctx context.Context, htmlContents [][]byte) *BatchResult
    ExtractBatchFiles(filePaths []string) *BatchResult
    ExtractBatchFilesWithContext(ctx context.Context, filePaths []string) *BatchResult

    // Link extraction
    ExtractAllLinks(htmlBytes []byte) ([]LinkResource, error)
    ExtractAllLinksFromFile(filePath string) ([]LinkResource, error)
    ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte) ([]LinkResource, error)
    ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string) ([]LinkResource, error)

    // Resource cleanup
    Close() error
}

// StatsProvider for monitoring and cache management
type StatsProvider interface {
    GetStatistics() Statistics
    ClearCache()
    ResetStatistics()
}

// ReadPager for the reader mode (ReadPage family), for DI and testing
type ReadPager interface {
    // Full-page reading view
    ReadPage(htmlBytes []byte) (*ReadResult, error)
    ReadPageWithContext(ctx context.Context, htmlBytes []byte) (*ReadResult, error)
    ReadPageFromFile(filePath string) (*ReadResult, error)
    ReadPageFromFileWithContext(ctx context.Context, filePath string) (*ReadResult, error)

    // Markdown renderings
    ReadPageToMarkdown(htmlBytes []byte) (string, error)
    ReadPageToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ReadPageToMarkdownText(htmlBytes []byte) (string, error)
    ReadPageToMarkdownTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ReadPageFromFileToMarkdown(filePath string) (string, error)
    ReadPageFromFileToMarkdownWithContext(ctx context.Context, filePath string) (string, error)
    ReadPageFromFileToMarkdownText(filePath string) (string, error)
    ReadPageFromFileToMarkdownTextWithContext(ctx context.Context, filePath string) (string, error)
}

// Scorer for custom content scoring algorithms
type Scorer interface {
    Score(node ContentNode) int
    ShouldRemove(node ContentNode) bool
}

// ContentNode abstracts an HTML node for custom Scorers
type ContentNode interface {
    Type() string
    Data() string
    AttrValue(key string) string
    Attrs() []NodeAttr
    FirstChild() ContentNode
    NextSibling() ContentNode
    Parent() ContentNode
}
```

`Processor` implements `Extractor`, `StatsProvider`, and `ReadPager` at compile time.

> **Note:** For custom `Scorer` implementations, `Score` drives article-node candidate
> selection; a scorer additionally implementing the optional `ArticleFinder` interface
> (`FindArticleNode(root ContentNode) ContentNode`) takes over selection in a single
> pass. `ShouldRemove` is part of the interface but is not invoked on custom scorers —
> node removal always follows the built-in scorer's rules.

---

## ❌ Error Handling

All errors can be checked with `errors.Is()`:

```go
result, err := html.Extract(htmlBytes)
if err != nil {
    switch {
    case errors.Is(err, html.ErrInputTooLarge):
        // Input exceeds MaxInputSize
    case errors.Is(err, html.ErrInvalidHTML):
        // Malformed HTML
    case errors.Is(err, html.ErrProcessingTimeout):
        // Processing exceeded timeout
    case errors.Is(err, html.ErrMaxDepthExceeded):
        // Nesting too deep
    case errors.Is(err, html.ErrFileNotFound):
        // File doesn't exist
    case errors.Is(err, html.ErrInvalidFilePath):
        // Invalid file path
    case errors.Is(err, html.ErrNotRegularFile):
        // Not a regular file (FIFO/device/socket rejected before open)
    case errors.Is(err, html.ErrProcessorClosed):
        // Processor was closed
    case errors.Is(err, html.ErrInvalidConfig):
        // Invalid configuration
    case errors.Is(err, html.ErrMultipleConfigs):
        // More than one Config provided
    case errors.Is(err, html.ErrInternalPanic):
        // Internal panic recovered
    case errors.Is(err, html.ErrBatchTooLarge):
        // Batch exceeds 10,000 items
    case errors.Is(err, html.ErrTooManyConcurrentOps):
        // Too many concurrently active timeout watchdogs (any timed extraction)
    }
}
```

For more context, match the typed errors with `errors.As()`:

- `*FileError` — failed file access; fields `Op`, `Path`, `FileErr`, plus `SafePath()` for a disclosure-safe path
- `*InputError` — rejected input; fields `Op`, `Size`, `MaxSize`
- `*ConfigError` — invalid configuration; fields `Field`, `Value`, `Message`

`*InputError` and `*ConfigError` always unwrap to their sentinel (`ErrInputTooLarge` / `ErrInvalidConfig`); `*FileError` unwraps to `ErrFileNotFound` / `ErrInvalidFilePath` for not-found and path-traversal rejections, to `ErrNotRegularFile` for non-regular files, and to the underlying `os` error otherwise — so the `errors.Is` checks above hold for the cases they describe.

---

## 📄 License

MIT License - See [LICENSE](LICENSE) file for details.

---

If this project helps you, please give it a Star! ⭐
