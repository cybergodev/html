# HTML 提取库

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)](https://golang.org)
[![GoDoc](https://pkg.go.dev/badge/github.com/cybergodev/html.svg)](https://pkg.go.dev/github.com/cybergodev/html)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Security](https://img.shields.io/badge/security-policy-blue.svg)](docs/SECURITY.md)
[![Thread Safe](https://img.shields.io/badge/thread%20safe-yes-brightgreen.svg)](#-线程安全)

**一个从 HTML 页面提取纯净文本、结构化元数据、链接与媒体的 Go 库**，基于 `golang.org/x/net/html` 构建。

**[English Documentation](README.md)** | **[www.cybergo.dev/html](https://www.cybergo.dev/html)**

---

## 🎯 特性

| 特性 | 描述 |
|------|------|
| 🚀 **一行代码提取** | 单个函数调用即可从 HTML 提取纯净文本 |
| 🔍 **文章检测** | 通过评分算法识别主要内容区块 |
| 📋 **元数据提取** | 作者、发布时间、描述、站点名、规范链接 |
| 🎚️ **提取置信度** | 每次提取附带质量信号(文章 / 列表页 / 回退 / 付费墙检测) |
| 📖 **阅读模式** | 整页结构化阅读视图 —— 导航 / 主体 / 页脚等分区保留并标注,内联超链接,用于向 LLM 喂入纯净页面 |
| 🌐 **自动编码检测** | 支持 UTF-8、Windows-1252、GBK、Shift_JIS 等 |
| 🔄 **批量处理** | 支持 Worker Pool 和 Context 的并行提取 |
| 📦 **多种输出格式** | 文本、Markdown、JSON |
| 🛡️ **安全优先** | HTML 净化、XSS 防护、审计日志 |
| 🧵 **线程安全** | 无需外部同步即可并发使用 |
| 🔗 **基于 x/net/html** | 无自研解析器，采用 HTML5 容错解析 |

---

## 🌐 应用场景

- **新闻聚合器**：从新闻网站提取文章内容
- **LLM 管线**：向语言模型喂入纯净、按结构分区(导航/主体/页脚)的页面内容
- **网页爬虫**：从 HTML 页面获取结构化数据
- **内容管理**：将 HTML 转换为 Markdown 或其他格式
- **搜索引擎**：索引主要内容，排除导航和广告
- **数据分析**：大规模提取和分析网页内容
- **RSS 订阅生成器**：提取内容用于订阅源创建
- **归档工具**：保存网页内容

---

## 📦 安装

```bash
go get github.com/cybergodev/html
```

**版本**：Go 1.26+ · 运行依赖：`golang.org/x/net`（HTML 解析）、`golang.org/x/text`（编码转换）

---

## ⚡ 30 秒快速入门

```go
package main

import (
    "fmt"
    "log"
    "github.com/cybergodev/html"
)

func main() {
    // 一行代码：从 HTML 中提取纯净文本
    htmlBytes := []byte(`
        <html>
            <nav>导航栏</nav>
            <article><h1>你好世界</h1><p>这里是内容...</p></article>
            <footer>页脚</footer>
        </html>
    `)

    text, err := html.ExtractText(htmlBytes)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(text)
    // 输出: "# 你好世界\n\n这里是内容..."
}
```

**自动完成的工作：**
- ✅ 移除导航、页脚、广告、脚本
- ✅ 使用评分算法检测主要内容
- ✅ 处理字符编码（UTF-8、Windows-1252、GBK 等）
- ✅ 标题以 Markdown 风格前缀输出（h1 → `#`，h2 → `##`）
- ✅ 清理空白字符

---

## 🚀 使用指南

### 1️⃣ 包级函数（最简单）

对于单次提取，使用包级函数：

```go
package main

import (
    "fmt"
    "github.com/cybergodev/html"
)

func main() {
    htmlBytes := []byte(`<html><body><h1>标题</h1><p>内容在这里...</p></body></html>`)

    // 仅提取文本
    text, _ := html.ExtractText(htmlBytes)
    fmt.Println(text)

    // 提取所有内容（含元数据）
    result, _ := html.Extract(htmlBytes)
    fmt.Println(result.Title)     // "标题"
    fmt.Println(result.WordCount) // 8（CJK 文本逐字计数："标题"2 字 + "内容在这里"5 字 + "..."计 1 词）

    // 提取所有资源链接（包括 <script>、<iframe>、<link> 标签）
    links, _ := html.ExtractAllLinks(htmlBytes)
    fmt.Printf("找到 %d 个链接\n", len(links))

    // 格式转换
    markdown, _ := html.ExtractToMarkdown(htmlBytes)
    jsonData, _ := html.ExtractToJSON(htmlBytes)
    fmt.Printf("Markdown: %d 字符, JSON: %d 字节\n", len(markdown), len(jsonData))
}
```

---

### 2️⃣ Processor 使用（推荐用于多次提取）

需要反复提取时请创建 Processor —— 调用之间的结果会被缓存（包级函数在禁用缓存的状态下运行）：

```go
package main

import (
    "fmt"
    "log"
    "github.com/cybergodev/html"
)

func main() {
    // 使用默认配置创建 Processor
    processor, err := html.New()
    if err != nil {
        log.Fatal(err)
    }
    defer processor.Close()

    htmlBytes := []byte(`<html><body><h1>标题</h1><p>内容</p></body></html>`)

    // 使用默认配置提取
    result, _ := processor.Extract(htmlBytes)
    fmt.Printf("标题: %s\n", result.Title)

    // 从文件提取
    result, _ = processor.ExtractFromFile("page.html")

    // 批量处理
    htmlContents := [][]byte{htmlBytes, htmlBytes, htmlBytes}
    batchResult := processor.ExtractBatch(htmlContents)

    fmt.Printf("已处理 %d 个文档\n", len(batchResult.Results))
}
```

---

### 3️⃣ 自定义配置

```go
package main

import (
    "fmt"
    "github.com/cybergodev/html"
)

func main() {
    htmlBytes := []byte(`<html><body><h1>标题</h1><img src="img.jpg"><p>内容</p></body></html>`)

    // 从 DefaultConfig 开始并自定义
    config := html.DefaultConfig()
    config.PreserveVideos = false            // 跳过视频
    config.PreserveAudios = false            // 跳过音频
    config.InlineImageFormat = "placeholder" // 文本中以 [IMAGE:n] 占位（选项: "none", "markdown", "html", "placeholder"）
    config.InlineLinkFormat = "markdown"     // 链接渲染为 [文字](URL)（选项: "none", "markdown", "html"）
    config.TableFormat = "markdown"          // 表格渲染为 Markdown（选项: "markdown", "html"）

    processor, _ := html.New(config)
    defer processor.Close()

    result, _ := processor.Extract(htmlBytes)
    fmt.Printf("找到 %d 张图片\n", len(result.Images))
}
```

> 上面的格式取值同时以常量形式导出：`html.FormatNone`、`html.FormatMarkdown`、`html.FormatHTML`、`html.FormatPlaceholder`（仅用于 `InlineImageFormat`）。

---

### 4️⃣ 预设配置

```go
// 仅文本 - 不保留媒体
processor, _ := html.New(html.TextOnlyConfig())

// Markdown 输出 - 图片格式化为 markdown
processor, _ := html.New(html.MarkdownConfig())

// 默认 - 启用所有功能
processor, _ := html.New(html.DefaultConfig())

// 高安全 - 对不受信任的输入使用更严格的限制
processor, _ := html.New(html.HighSecurityConfig())
```

---

### 5️⃣ 高级配置

```go
package main

import (
    "time"
    "github.com/cybergodev/html"
)

func main() {
    config := html.DefaultConfig()
    config.MaxInputSize = 10 * 1024 * 1024 // 10MB 限制
    config.ProcessingTimeout = 30 * time.Second
    config.MaxCacheEntries = 500
    config.CacheTTL = 30 * time.Minute
    config.CacheCleanup = 5 * time.Minute // 后台清理间隔
    config.WorkerPoolSize = 8
    config.EnableSanitization = true // 移除 <script>, <style> 标签
    config.MaxDepth = 50             // 防止深度嵌套攻击
    processor, _ := html.New(config)
    defer processor.Close()
}
```

---

## 📖 常用示例

### 提取文章文本（纯净）

```go
text, _ := html.ExtractText(htmlBytes)
// 返回不含导航/广告的纯净文本
```

### 阅读模式（喂 LLM 的纯净页面）

阅读模式保留整页并按结构分区，而非只选出一篇文章 —— 移除 HTML/CSS/JS 标记，
超链接以内联形式保留（默认 `[文字](URL)`，或经 `InlineLinkFormat` 输出
`<a href="...">文字</a>`；链接始终保留 —— `"none"` 仅适用于 Extract 系列），
每个区域标注为 header / navigation / main / aside / footer。
广告、隐藏副本与可见的重复菜单会被自动去除：

```go
// 一次调用,得到可直接放入提示词的 Markdown 文档(带链接):
markdown, _ := html.ReadPageToMarkdown(htmlBytes)

// 同一文档的无链接版本(结构保留,链接文字作为普通词保留):
plainText, _ := html.ReadPageToMarkdownText(htmlBytes)

// 或结构化形式 —— 丢弃页面外壳,只喂主体内容:
page, _ := html.ReadPage(htmlBytes)
for _, sec := range page.Sections {
    if sec.Kind == html.SectionMain {
        prompt := sec.Text // 仅主体内容
        _ = prompt
    }
}
// page.Render() 拍平为带链接文档;page.RenderText() 不带链接。

// HTML 锚点链接风格 + 绝对 URL:
cfg := html.DefaultConfig()
cfg.InlineLinkFormat = "html"
cfg.BaseURL = "https://example.com/docs/"
page, _ = html.ReadPage(htmlBytes, cfg)
```

### 从文件提取

```go
// 从文件提取文本
text, _ := html.ExtractTextFromFile("page.html")

// 从文件提取完整结果
result, _ := html.ExtractFromFile("page.html")

// 将文件转换为 Markdown
markdown, _ := html.ExtractToMarkdownFromFile("page.html")

// 将文件转换为 JSON
jsonData, _ := html.ExtractToJSONFromFile("page.html")
```

### 提取内容与图片

```go
result, _ := html.Extract(htmlBytes)
for _, img := range result.Images {
    fmt.Printf("图片: %s (alt: %s)\n", img.URL, img.Alt)
}
```

### 提取所有链接

```go
processor, _ := html.New()
defer processor.Close()

links, _ := processor.ExtractAllLinks(htmlBytes)
for _, link := range links {
    fmt.Printf("%s: %s\n", link.Type, link.URL)
}

// 按类型分组
byType := html.GroupLinksByType(links)
fmt.Printf("CSS: %d, JS: %d, 图片: %d\n",
    len(byType["css"]), len(byType["js"]), len(byType["image"]))
```

### 获取阅读时间

```go
result, _ := html.Extract(htmlBytes)
minutes := result.ReadingTime.Minutes()
fmt.Printf("阅读时间: %.1f 分钟\n", minutes)
```

### 带 Context 的批处理（支持取消）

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

    // 创建带超时的 context
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()

    // 支持取消的处理
    result := processor.ExtractBatchFilesWithContext(ctx, files)

    fmt.Printf("成功: %d, 失败: %d, 取消: %d\n",
        result.Success, result.Failed, result.Cancelled)
}
```

### 缓存与统计

```go
processor, _ := html.New()
defer processor.Close()

htmlBytes := []byte(`<html><body><p>内容</p></body></html>`)

// 自动启用缓存
processor.Extract(htmlBytes)
processor.Extract(htmlBytes) // 缓存命中！

// 查看性能统计
stats := processor.GetStatistics()
fmt.Printf("缓存命中: %d/%d\n", stats.CacheHits, stats.TotalProcessed)

// 清除缓存（保留统计数据）
processor.ClearCache()

// 重置统计（保留缓存条目）
processor.ResetStatistics()
```

> 缓存与统计仅存在于 `Processor` 上。包级便捷函数（`html.Extract`、
> `html.ExtractToMarkdown` 等）在禁用缓存的状态下运行 ——
> 需要缓存请通过 `New` 创建 `Processor`。

---

## 🔧 API 快速参考

### 包级函数

```go
// 提取（从字节）
html.Extract(htmlBytes []byte, cfg ...Config) (*Result, error)
html.ExtractText(htmlBytes []byte, cfg ...Config) (string, error)

// 提取（从文件）
html.ExtractFromFile(filePath string, cfg ...Config) (*Result, error)
html.ExtractTextFromFile(filePath string, cfg ...Config) (string, error)

// 格式转换（从字节）
html.ExtractToMarkdown(htmlBytes []byte, cfg ...Config) (string, error)
html.ExtractToJSON(htmlBytes []byte, cfg ...Config) ([]byte, error)

// 格式转换（从文件）
html.ExtractToMarkdownFromFile(filePath string, cfg ...Config) (string, error)
html.ExtractToJSONFromFile(filePath string, cfg ...Config) ([]byte, error)

// Context 感知格式转换
html.ExtractToMarkdownWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ExtractToMarkdownFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)
html.ExtractToJSONWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) ([]byte, error)
html.ExtractToJSONFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) ([]byte, error)

// 链接
html.ExtractAllLinks(htmlBytes []byte, cfg ...Config) ([]LinkResource, error)
html.ExtractAllLinksFromFile(filePath string, cfg ...Config) ([]LinkResource, error)
html.ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) ([]LinkResource, error)
html.ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) ([]LinkResource, error)
html.GroupLinksByType(links []LinkResource) map[string][]LinkResource

// 批处理
html.ExtractBatch(htmlContents [][]byte, cfg ...Config) *BatchResult
html.ExtractBatchWithContext(ctx context.Context, htmlContents [][]byte, cfg ...Config) *BatchResult
html.ExtractBatchFiles(filePaths []string, cfg ...Config) *BatchResult
html.ExtractBatchFilesWithContext(ctx context.Context, filePaths []string, cfg ...Config) *BatchResult

// Context 感知提取
html.ExtractWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (*Result, error)
html.ExtractFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (*Result, error)
html.ExtractTextWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ExtractTextFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)

// 阅读模式（喂 LLM 的整页结构化阅读视图）
html.ReadPage(htmlBytes []byte, cfg ...Config) (*ReadResult, error)
html.ReadPageFromFile(filePath string, cfg ...Config) (*ReadResult, error)
html.ReadPageWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (*ReadResult, error)
html.ReadPageFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) (*ReadResult, error)
html.ReadPageToMarkdown(htmlBytes []byte, cfg ...Config) (string, error)            // 带链接
html.ReadPageToMarkdownText(htmlBytes []byte, cfg ...Config) (string, error)        // 不带链接
html.ReadPageFromFileToMarkdown(filePath string, cfg ...Config) (string, error)     // 带链接
html.ReadPageFromFileToMarkdownText(filePath string, cfg ...Config) (string, error) // 不带链接
html.ReadPageToMarkdownWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ReadPageToMarkdownTextWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) (string, error)
html.ReadPageFromFileToMarkdownWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)
html.ReadPageFromFileToMarkdownTextWithContext(ctx context.Context, filePath string, cfg ...Config) (string, error)
```

### Processor 方法

```go
// 创建
processor, err := html.New()
processor, err := html.New(config)
processor, err := html.New(html.HighSecurityConfig())
processor, err := html.New(html.TextOnlyConfig())
processor, err := html.New(html.MarkdownConfig())
defer processor.Close()

// 提取（从字节）
processor.Extract(htmlBytes []byte) (*Result, error)
processor.ExtractText(htmlBytes []byte) (string, error)
processor.ExtractWithContext(ctx context.Context, htmlBytes []byte) (*Result, error)
processor.ExtractTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)

// 提取（从文件）
processor.ExtractFromFile(filePath string) (*Result, error)
processor.ExtractTextFromFile(filePath string) (string, error)
processor.ExtractFromFileWithContext(ctx context.Context, filePath string) (*Result, error)
processor.ExtractTextFromFileWithContext(ctx context.Context, filePath string) (string, error)

// 格式转换
processor.ExtractToMarkdown(htmlBytes []byte) (string, error)
processor.ExtractToJSON(htmlBytes []byte) ([]byte, error)
processor.ExtractToMarkdownFromFile(filePath string) (string, error)
processor.ExtractToJSONFromFile(filePath string) ([]byte, error)
processor.ExtractToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
processor.ExtractToMarkdownFromFileWithContext(ctx context.Context, filePath string) (string, error)
processor.ExtractToJSONWithContext(ctx context.Context, htmlBytes []byte) ([]byte, error)
processor.ExtractToJSONFromFileWithContext(ctx context.Context, filePath string) ([]byte, error)

// 链接
processor.ExtractAllLinks(htmlBytes []byte) ([]LinkResource, error)
processor.ExtractAllLinksFromFile(filePath string) ([]LinkResource, error)
processor.ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte) ([]LinkResource, error)
processor.ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string) ([]LinkResource, error)

// 阅读模式（喂 LLM 的整页结构化阅读视图）
processor.ReadPage(htmlBytes []byte) (*ReadResult, error)
processor.ReadPageFromFile(filePath string) (*ReadResult, error)
processor.ReadPageWithContext(ctx context.Context, htmlBytes []byte) (*ReadResult, error)
processor.ReadPageFromFileWithContext(ctx context.Context, filePath string) (*ReadResult, error)
processor.ReadPageToMarkdown(htmlBytes []byte) (string, error)            // 带链接
processor.ReadPageToMarkdownText(htmlBytes []byte) (string, error)        // 不带链接
processor.ReadPageFromFileToMarkdown(filePath string) (string, error)     // 带链接
processor.ReadPageFromFileToMarkdownText(filePath string) (string, error) // 不带链接
processor.ReadPageToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
processor.ReadPageToMarkdownTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)
processor.ReadPageFromFileToMarkdownWithContext(ctx context.Context, filePath string) (string, error)
processor.ReadPageFromFileToMarkdownTextWithContext(ctx context.Context, filePath string) (string, error)

// 批处理
processor.ExtractBatch(htmlContents [][]byte) *BatchResult
processor.ExtractBatchWithContext(ctx context.Context, htmlContents [][]byte) *BatchResult
processor.ExtractBatchFiles(filePaths []string) *BatchResult
processor.ExtractBatchFilesWithContext(ctx context.Context, filePaths []string) *BatchResult

// 监控
processor.GetStatistics() Statistics
processor.ClearCache()
processor.ResetStatistics()
processor.GetAuditLog() []AuditEntry
processor.ClearAuditLog()
```

### 配置预设

```go
html.DefaultConfig() Config                  // 标准配置
html.HighSecurityConfig() Config             // 安全优化配置
html.TextOnlyConfig() Config                 // 仅文本（无媒体）
html.MarkdownConfig() Config                 // Markdown 图片格式
html.DefaultAuditConfig() AuditConfig        // 标准审计配置
html.HighSecurityAuditConfig() AuditConfig   // 安全优化审计配置
```

---

## 📋 结果结构

```go
type Result struct {
    Text             string        `json:"text"`
    Title            string        `json:"title"`
    Images           []ImageInfo   `json:"images,omitempty"`
    Links            []LinkInfo    `json:"links,omitempty"`
    Videos           []VideoInfo   `json:"videos,omitempty"`
    Audios           []AudioInfo   `json:"audios,omitempty"`
    ProcessingTime   time.Duration `json:"-"` // 通过 MarshalJSON 序列化为 "processing_time_ms"
    WordCount        int           `json:"word_count"`
    ReadingTime      time.Duration `json:"-"` // 通过 MarshalJSON 序列化为 "reading_time_ms"
    Author           string        `json:"author,omitempty"`        // JSON-LD author 或 <meta name="author">
    PublishedTime    time.Time     `json:"published_time,omitzero"` // 零值 = 未知
    Description      string        `json:"description,omitempty"`
    SiteName         string        `json:"site_name,omitempty"`
    CanonicalURL     string        `json:"canonical_url,omitempty"`
    Confidence       float64       `json:"confidence"`                  // 质量信号,范围 [0, 1]
    ExtractionMethod string        `json:"extraction_method,omitempty"` // "article" | "listing" | "body"
}
// 元数据字段依赖 ExtractMetadata(默认开启)——参见 examples/12_metadata_quality/。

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
    Title          string        `json:"title"`
    Author         string        `json:"author,omitempty"`
    PublishedTime  time.Time     `json:"published_time,omitzero"`
    Description    string        `json:"description,omitempty"`
    SiteName       string        `json:"site_name,omitempty"`
    CanonicalURL   string        `json:"canonical_url,omitempty"`
    Sections       []PageSection `json:"sections"`
    ProcessingTime time.Duration `json:"-"`
}
// ReadResult.Render() 拍平为带链接文档;RenderText() 不带链接。

type PageSection struct {
    Kind      SectionKind `json:"kind"`  // "header", "navigation", "main", "aside", "footer"
    Text      string      `json:"text"`  // 带内联链接(按 InlineLinkFormat 风格)
    PlainText string      `json:"plain_text,omitempty"` // 无链接版本
    Links     []LinkInfo  `json:"links,omitempty"`
    Images    []ImageInfo `json:"images,omitempty"` // 区域内图片(受 PreserveImages 控制)
    WordCount int         `json:"word_count"` // 按 PlainText 计词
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

## ⚙️ 配置参考

### Config 结构体

```go
type Config struct {
    // === 资源管理 ===
    MaxInputSize      int           // 最大 HTML 输入大小（默认：50MB）
    MaxCacheEntries   int           // 最大缓存条目数（默认：2000，0=禁用）
    CacheTTL          time.Duration // 缓存生存时间（默认：1 小时）
    CacheCleanup      time.Duration // 后台清理间隔（默认：5 分钟）
    MaxCacheMemoryBytes int64       // 缓存结果总大小的字节预算（默认：128MB，0=不限制）
    WorkerPoolSize    int           // 批处理并发数（默认：4）
    ProcessingTimeout time.Duration // 最大处理时间（默认：30s，0=无超时）

    // === 安全 ===
    EnableSanitization bool        // HTML 净化（默认：true）
    MaxDepth           int         // 最大 HTML 嵌套深度（默认：500）
    AllowedBaseDir     string      // 限制文件读取到此目录（默认：空 = 不限制）
    Audit              AuditConfig // 安全审计日志
    SecurePoolClear    bool        // 文档之间清零池化临时缓冲区（默认：false；高安全配置：true）
    EscapeMarkdownHTMLChars bool   // Markdown 输出转义裸 < > 及纯文本输出的链接括号 [ ]（默认：false；高安全配置：true）

    // === 内容提取 ===
    ExtractArticle  bool // 启用文章检测（默认：true）
    ExtractMetadata bool // 收集作者/发布时间/描述/站点名/规范链接元数据（默认：true）
    PreserveImages  bool // 提取图片（默认：true）
    PreserveLinks   bool // 提取链接（默认：true）
    PreserveVideos  bool // 提取视频（默认：true）
    PreserveAudios  bool // 提取音频（默认：true）

    // === 输出格式 ===
    InlineImageFormat string // "none", "markdown", "html", "placeholder"
    InlineLinkFormat  string // "none", "markdown", "html"
    TableFormat       string // "markdown", "html"
    Encoding          string // 输入编码（空=自动检测）

    // === 链接提取 ===
    ResolveRelativeURLs  bool   // 解析相对 URL（默认：true）
    BaseURL              string // 解析基准 URL
    IncludeImages        bool   // 包含图片 URL（默认：true）
    IncludeVideos        bool   // 包含视频 URL（默认：true）
    IncludeAudios        bool   // 包含音频 URL（默认：true）
    IncludeCSS           bool   // 包含 CSS URL（默认：true）
    IncludeJS            bool   // 包含 JS URL（默认：true）
    IncludeContentLinks  bool   // 包含锚点链接（默认：true）
    IncludeExternalLinks bool   // 包含外部链接（默认：true）
    IncludeIcons         bool   // 包含图标 URL（默认：true）

    // === 扩展 ===
    Scorer Scorer // 可选的自定义内容评分器
}
```

### 校验限制

`Config.Validate`（由 `New` 调用）会拒绝超出范围的取值：

| 字段 | 有效范围 |
|------|----------|
| `MaxInputSize` | 1 – 50 MB |
| `MaxCacheEntries` | 0 – 100,000（0 = 禁用） |
| `CacheTTL`、`CacheCleanup` | ≥ 0 |
| `MaxCacheMemoryBytes` | 0 – 1 GiB（0 = 无字节预算） |
| `WorkerPoolSize` | 1 – 256 |
| `MaxDepth` | 1 – 500 |
| `ProcessingTimeout` | ≥ 0（0 = 无超时） |
| `Audit.MaxEntries` | 0 – 100,000（0 = 默认 10,000） |
| `Audit.MaxRawValueLength` | 0 – 8,192（0 = 默认 200） |

### 默认配置值对比

| 设置 | 默认值 | 高安全配置 |
|------|--------|-----------|
| MaxInputSize | 50 MB | 10 MB |
| MaxCacheEntries | 2000 | 500 |
| CacheTTL | 1 小时 | 30 分钟 |
| CacheCleanup | 5 分钟 | 1 分钟 |
| MaxCacheMemoryBytes | 128 MB | 16 MB |
| WorkerPoolSize | 4 | 2 |
| ProcessingTimeout | 30s | 10s |
| MaxDepth | 500 | 100 |
| Audit | 禁用 | 启用 |
| SecurePoolClear | false | true |
| EscapeMarkdownHTMLChars | false | true |

> **超大文档工作负载**:`ProcessingTimeout` 是墙钟截止时间,不是 CPU 时间。若你有意处理超大文档(数万节点以上)且处于 CPU 争抢环境——批量流水线、容器 CPU 限额、开启 race 插桩的测试构建——合法工作可能超出 30s 默认值,表现为 `ErrProcessingTimeout`。请按预期最大文档规模设定该值;若输入规模已由 `MaxInputSize` 约束,也可设为 `0` 关闭看门狗。

---

## 🔒 安全特性

### HTML 净化
- **危险标签移除**：`<script>`、`<style>`、`<noscript>`、`<iframe>`、`<embed>`、`<object>`、`<input>`、`<button>`、`<svg>`、`<math>`（`<form>` 容器会特意保留 —— 仅移除其中的表单控件）
- **事件处理器移除**：所有 `on*` 属性（onclick、onerror、onload 等）
- **危险协议阻止**：`javascript:`、`vbscript:`、`file:`、`data:`（data: 仅允许白名单中的安全媒体类型）
- **XSS 防护**：全面的净化以防止跨站脚本攻击

### 输入验证
- **大小限制**：可配置的 `MaxInputSize` 防止内存耗尽
- **深度限制**：`MaxDepth` 防止深度嵌套 HTML 导致栈溢出
- **超时保护**：`ProcessingTimeout` 防止格式错误输入导致挂起
- **路径遍历防护**：`ExtractFromFile` 验证文件路径
- **基目录锁定**：`AllowedBaseDir` 将文件读取限制在受信任的目录内
- **池化临时缓冲清理**：`SecurePoolClear` 在缓冲区复用前将其清零（由 `HighSecurityConfig` 启用）

### Data URL 安全
- **允许**：`data:image/{gif,jpeg,jpg,png,webp,bmp,x-icon,vnd.microsoft.icon,avif,apng}`、`data:font/{woff,woff2,ttf,otf}`、`data:application/pdf`（及 `application/font-woff`、`application/font-woff2` 别名）
- **阻止**：`data:text/html`、`data:text/javascript`、`data:text/plain`

---

## 🔍 审计日志

启用审计日志以满足安全合规要求：

```go
// 方法 1：使用 HighSecurityConfig（默认启用审计）
processor, _ := html.New(html.HighSecurityConfig())

// 方法 2：自定义配置并启用审计
//（DefaultAuditConfig 已默认开启全部 Log* 类别）
config := html.DefaultConfig()
config.Audit = html.DefaultAuditConfig()
config.Audit.Enabled = true
processor, _ := html.New(config)

// 获取审计日志
entries := processor.GetAuditLog()
for _, entry := range entries {
    fmt.Printf("[%s] %s: %s\n", entry.Level, entry.EventType, entry.Message)
}
```

### 自定义审计输出目标

```go
// 将审计日志写入文件
file, _ := os.Create("audit.log")
fileSink := html.NewWriterAuditSink(file)

// 仅过滤关键事件
filteredSink := html.NewLevelFilteredSink(fileSink, html.AuditLevelCritical)

// 在配置中使用自定义输出目标
config := html.DefaultConfig()
config.Audit = html.AuditConfig{
    Enabled: true,
    Sink:    filteredSink,
}
processor, _ := html.New(config)
```

### 内置审计输出目标

| 输出目标 | 描述 |
|---------|------|
| `NewLoggerAuditSink()` | 写入 stderr，带 `[AUDIT]` 前缀 |
| `NewLoggerAuditSinkWithWriter(w)` | 写入自定义 io.Writer |
| `NewWriterAuditSink(w)` | 以 JSON 行格式写入 io.Writer |
| `NewChannelAuditSink(bufferSize)` | 发送到通道供外部处理（`bufferSize` 会被限制在 `[0, 100000]`） |
| `NewMultiSink(sinks...)` | 组合多个输出目标 |
| `NewFilteredSink(sink, filter)` | 写入前过滤条目 |
| `NewLevelFilteredSink(sink, level)` | 仅输出指定级别及以上的条目 |

---

## 📁 示例代码

完整的可运行示例请参见 [examples/](examples) 目录。
每个示例都是独立的 `main` 包，可直接运行：

```bash
go run ./examples/01_quick_start/
```

| 示例 | 描述 |
|------|------|
| [01_quick_start](examples/01_quick_start) | 快速入门指南 |
| [02_content_extraction](examples/02_content_extraction) | 内容提取选项与输出格式 |
| [03_links_media](examples/03_links_media) | 链接与媒体提取 |
| [04_performance](examples/04_performance) | 性能优化与批处理 |
| [05_http_integration](examples/05_http_integration) | HTTP 集成模式 |
| [06_advanced_usage](examples/06_advanced_usage) | 自定义评分器、审计日志、安全配置 |
| [07_error_handling](examples/07_error_handling) | 错误处理模式 |
| [08_real_world](examples/08_real_world) | 实际应用案例 |
| [09_context_cancellation](examples/09_context_cancellation) | 上下文取消与超时 |
| [10_secure_file_processing](examples/10_secure_file_processing) | AllowedBaseDir 沙箱与安全文件读取 |
| [11_encoding](examples/11_encoding) | 字符编码检测与覆盖 |
| [12_metadata_quality](examples/12_metadata_quality) | 结构化元数据(JSON-LD/OpenGraph)与提取置信度 |
| [13_page_reader](examples/13_page_reader) | 阅读模式:喂 LLM 的整页结构化阅读视图 |

---

## 🔄 兼容性

本库内部使用 `golang.org/x/net/html` 进行 HTML 解析，但**不**重新导出其类型或函数。它不是 `golang.org/x/net/html` 的直接替代品，而是提供更高级的内容提取 API。完整的 API 与行为参考见 [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)。

```go
import "github.com/cybergodev/html"

// 内容提取 API
processor, _ := html.New(html.DefaultConfig())
defer processor.Close()

result, _ := processor.Extract(htmlBytes)
fmt.Println(result.Text)
```

---

## 🧵 线程安全

`Processor` 可安全并发使用：

```go
processor, _ := html.New()
defer processor.Close()

htmlBytes := []byte(`<html><body><p>内容</p></body></html>`)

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

输入可以安全共享：`Extract` 不写入输入切片，返回的 `Result` 也不与其别名 ——
`Extract` 返回后即可立即复用或改写你的 `[]byte`，超时路径同样成立（默认
`ProcessingTimeout > 0` 时，库会在该模式下解码出文档的私有副本，迟到的解析器
读不到已被复用的缓冲区）。两点注意：`Config` 传入 `New` 之后不可再修改（需要
按调用定制时先复制）；自定义 `Scorer` 或 `AuditSink` 会被多个 goroutine 调用，
需自行同步其内部状态。

---

## 🔌 接口

本库提供接口，便于依赖注入和测试：

```go
// Extractor 组合了所有提取功能
type Extractor interface {
    // 内容提取（从字节和文件，支持可选 Context）
    Extract(htmlBytes []byte) (*Result, error)
    ExtractWithContext(ctx context.Context, htmlBytes []byte) (*Result, error)
    ExtractFromFile(filePath string) (*Result, error)
    ExtractFromFileWithContext(ctx context.Context, filePath string) (*Result, error)

    // 文本提取
    ExtractText(htmlBytes []byte) (string, error)
    ExtractTextFromFile(filePath string) (string, error)
    ExtractTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ExtractTextFromFileWithContext(ctx context.Context, filePath string) (string, error)

    // 输出格式
    ExtractToMarkdown(htmlBytes []byte) (string, error)
    ExtractToMarkdownFromFile(filePath string) (string, error)
    ExtractToJSON(htmlBytes []byte) ([]byte, error)
    ExtractToJSONFromFile(filePath string) ([]byte, error)
    ExtractToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ExtractToMarkdownFromFileWithContext(ctx context.Context, filePath string) (string, error)
    ExtractToJSONWithContext(ctx context.Context, htmlBytes []byte) ([]byte, error)
    ExtractToJSONFromFileWithContext(ctx context.Context, filePath string) ([]byte, error)

    // 批处理
    ExtractBatch(htmlContents [][]byte) *BatchResult
    ExtractBatchWithContext(ctx context.Context, htmlContents [][]byte) *BatchResult
    ExtractBatchFiles(filePaths []string) *BatchResult
    ExtractBatchFilesWithContext(ctx context.Context, filePaths []string) *BatchResult

    // 链接提取
    ExtractAllLinks(htmlBytes []byte) ([]LinkResource, error)
    ExtractAllLinksFromFile(filePath string) ([]LinkResource, error)
    ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte) ([]LinkResource, error)
    ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string) ([]LinkResource, error)

    // 资源清理
    Close() error
}

// StatsProvider 用于监控和缓存管理
type StatsProvider interface {
    GetStatistics() Statistics
    ClearCache()
    ResetStatistics()
}

// ReadPager 覆盖阅读模式(ReadPage 家族),用于依赖注入与测试
type ReadPager interface {
    // 全页阅读视图
    ReadPage(htmlBytes []byte) (*ReadResult, error)
    ReadPageWithContext(ctx context.Context, htmlBytes []byte) (*ReadResult, error)
    ReadPageFromFile(filePath string) (*ReadResult, error)
    ReadPageFromFileWithContext(ctx context.Context, filePath string) (*ReadResult, error)

    // Markdown 渲染
    ReadPageToMarkdown(htmlBytes []byte) (string, error)
    ReadPageToMarkdownWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ReadPageToMarkdownText(htmlBytes []byte) (string, error)
    ReadPageToMarkdownTextWithContext(ctx context.Context, htmlBytes []byte) (string, error)
    ReadPageFromFileToMarkdown(filePath string) (string, error)
    ReadPageFromFileToMarkdownWithContext(ctx context.Context, filePath string) (string, error)
    ReadPageFromFileToMarkdownText(filePath string) (string, error)
    ReadPageFromFileToMarkdownTextWithContext(ctx context.Context, filePath string) (string, error)
}

// Scorer 用于自定义内容评分算法
type Scorer interface {
    Score(node ContentNode) int
    ShouldRemove(node ContentNode) bool
}

// ContentNode 抽象 HTML 节点，用于自定义 Scorer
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

`Processor` 在编译时实现了 `Extractor`、`StatsProvider` 和 `ReadPager` 接口。

> **注意**：对于自定义 `Scorer` 实现，`Score` 用于文章节点候选评分；若额外实现可选的
> `ArticleFinder` 接口（`FindArticleNode(root ContentNode) ContentNode`），则以单次遍历
> 完全接管文章节点选取。`ShouldRemove` 是接口的一部分，但提取管线不会对自定义评分器
> 调用它 —— 节点移除始终遵循内置评分器的规则。

---

## ❌ 错误处理

所有错误均可通过 `errors.Is()` 检查：

```go
result, err := html.Extract(htmlBytes)
if err != nil {
    switch {
    case errors.Is(err, html.ErrInputTooLarge):
        // 输入超过 MaxInputSize
    case errors.Is(err, html.ErrInvalidHTML):
        // HTML 格式错误
    case errors.Is(err, html.ErrProcessingTimeout):
        // 处理超时
    case errors.Is(err, html.ErrMaxDepthExceeded):
        // 嵌套深度超限
    case errors.Is(err, html.ErrFileNotFound):
        // 文件不存在
    case errors.Is(err, html.ErrInvalidFilePath):
        // 无效文件路径
    case errors.Is(err, html.ErrNotRegularFile):
        // 非普通文件（FIFO/设备/套接字，open 前拒绝）
    case errors.Is(err, html.ErrProcessorClosed):
        // Processor 已关闭
    case errors.Is(err, html.ErrInvalidConfig):
        // 无效配置
    case errors.Is(err, html.ErrMultipleConfigs):
        // 提供了多个 Config
    case errors.Is(err, html.ErrInternalPanic):
        // 内部 panic 已恢复
    case errors.Is(err, html.ErrBatchTooLarge):
        // 批处理超过 10,000 项
    case errors.Is(err, html.ErrTooManyConcurrentOps):
        // 并发活跃的超时看门狗过多（任何启用超时的提取路径）
    }
}
```

如需更多上下文，可用 `errors.As()` 匹配结构化错误类型：

- `*FileError` —— 文件访问失败；字段 `Op`、`Path`、`FileErr`，并提供返回脱敏路径的 `SafePath()`
- `*InputError` —— 输入被拒绝；字段 `Op`、`Size`、`MaxSize`
- `*ConfigError` —— 配置无效；字段 `Field`、`Value`、`Message`

`*InputError` 与 `*ConfigError` 总是解包到对应哨兵（`ErrInputTooLarge` / `ErrInvalidConfig`）；`*FileError` 在文件不存在与路径遍历拒绝时解包到 `ErrFileNotFound` / `ErrInvalidFilePath`，非普通文件（FIFO/设备/套接字）解包到 `ErrNotRegularFile`，其余文件系统错误解包到底层 `os` 错误 —— 上面的 `errors.Is` 检查在其所述场景下始终有效。

---

## 📄 许可证

MIT 许可证 - 详见 [LICENSE](LICENSE) 文件。

---

如果这个项目对你有帮助，请给一个 Star! ⭐
