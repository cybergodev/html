// Package main demonstrates advanced usage: custom scorers, article finders, and audit logging.
package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"strings"

	"github.com/cybergodev/html"
)

// This example demonstrates advanced features: custom scorers, single-pass article finding,
// audit logging, and security configuration.
func main() {
	fmt.Println("=== Advanced Features ===")
	fmt.Println()

	// ============================================================
	// 1. Custom Scorer Implementation
	// ============================================================
	fmt.Println("1. Custom Scorer")
	fmt.Println("-----------------")

	scorer := &ArticleScorer{minParagraphLength: 50}
	scorerCfg := html.DefaultConfig()
	scorerCfg.Scorer = scorer
	scorerProcessor, err := html.New(scorerCfg)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = scorerProcessor.Close() }()

	sampleHTML := "<html><body><nav>Navigation links</nav><article><h1>Article Title</h1><p>This is a substantial paragraph with meaningful content that meets the minimum length requirement.</p></article><aside>Sidebar content</aside></body></html>"

	result, err := scorerProcessor.Extract([]byte(sampleHTML))
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Extracted title: %s\n", result.Title)
	fmt.Printf("Content length: %d chars\n\n", len(result.Text))

	// ============================================================
	// 2. Single-Pass Article Finding (ArticleFinder)
	// ============================================================
	fmt.Println("2. Single-Pass Article Finding (ArticleFinder)")
	fmt.Println("----------------------------------------------")

	// A Scorer may additionally implement html.ArticleFinder to take over article-node selection with its own search, bypassing the per-node Score enumeration entirely — the fix for the O(elements × Score-cost) blowup a subtree-walking Score would cause on large pages. Returning nil falls back to extracting the whole <body>.
	finderCfg := html.DefaultConfig()
	finderCfg.Scorer = roleMainScorer{}
	finderProcessor, err := html.New(finderCfg)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = finderProcessor.Close() }()

	finderHTML := `<html><body>
		<div id="promo"><p>Promo block the finder never selects.</p></div>
		<div role="main"><h2>Main Region</h2><p>The finder picked this node in a single pass.</p></div>
	</body></html>`

	finderResult, err := finderProcessor.Extract([]byte(finderHTML))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Picked text: %s\n\n", finderResult.Text)

	// ============================================================
	// 3. Audit System (Security Logging)
	// ============================================================
	fmt.Println("3. Audit System (Security Logging)")
	fmt.Println("-----------------------------------")

	// Configure processor with audit (entries stored internally).
	// Sink is set to io.Discard so audit stays enabled (GetAuditLog() works) without the default LoggerAuditSink dumping JSON to stderr.
	auditCfg := html.DefaultConfig()
	// HighSecurityAuditConfig enables audit (and every Log* category) already.
	auditCfg.Audit = html.HighSecurityAuditConfig()
	auditCfg.Audit.Sink = html.NewWriterAuditSink(io.Discard)
	auditProcessor, err := html.New(auditCfg)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = auditProcessor.Close() }()

	// Process potentially dangerous HTML
	dangerousHTML := `
		<html>
			<body>
				<script>alert('xss')</script>
				<a href="javascript:void(0)">Click</a>
				<img src="x.png" onerror="alert(1)">
			</body>
		</html>
	`

	_, _ = auditProcessor.Extract([]byte(dangerousHTML))

	// Read audit entries (GetAuditLog reads from internal storage, no wait needed)
	auditLog := auditProcessor.GetAuditLog()
	fmt.Printf("Audit entries recorded: %d\n", len(auditLog))

	for _, entry := range auditLog {
		fmt.Printf("  [%s] %s: %s\n", entry.Level, entry.EventType, entry.Message)
	}

	// ============================================================
	// 4. Audit Sinks (Output Destinations)
	// ============================================================
	fmt.Println("\n4. Audit Sinks (Custom Output)")
	fmt.Println("------------------------------")

	// Demo: WriterAuditSink writing to a buffer
	var auditBuf bytes.Buffer
	sinkCfg := html.DefaultConfig()
	sinkCfg.Audit = html.DefaultAuditConfig()
	sinkCfg.Audit.Enabled = true
	sinkCfg.Audit.LogBlockedTags = true
	sinkCfg.Audit.LogBlockedAttrs = true
	sinkCfg.Audit.Sink = html.NewWriterAuditSink(&auditBuf)

	sinkProcessor, err := html.New(sinkCfg)
	if err != nil {
		log.Fatal(err)
	}

	_, _ = sinkProcessor.Extract([]byte(dangerousHTML))
	// Sink writes are synchronous: once Extract returns, auditBuf already holds the entries.
	// Close only releases the processor and its sink.
	_ = sinkProcessor.Close()
	fmt.Printf("WriterAuditSink captured %d bytes of JSON audit logs\n", auditBuf.Len())

	// ChannelAuditSink routes entries to a Go channel for async consumption,
	// for example forwarding to an external logging service. Audit writes are synchronous,
	// so once Extract returns the entries are already queued — drain the channel to inspect them, then close the sink.
	channelSink := html.NewChannelAuditSink(64)
	chCfg := html.DefaultConfig()
	chCfg.Audit = html.DefaultAuditConfig()
	chCfg.Audit.Enabled = true
	chCfg.Audit.Sink = channelSink
	chProcessor, err := html.New(chCfg)
	if err != nil {
		log.Fatal(err)
	}
	_, _ = chProcessor.Extract([]byte(dangerousHTML))
	_ = chProcessor.Close()

	var critical, warning, info int
drain:
	for {
		select {
		case e, ok := <-channelSink.Channel():
			if !ok {
				break drain
			}
			switch e.Level {
			case html.AuditLevelCritical:
				critical++
			case html.AuditLevelWarning:
				warning++
			case html.AuditLevelInfo:
				info++
			}
		default:
			break drain
		}
	}
	_ = channelSink.Close()
	fmt.Printf("ChannelAuditSink drained: %d critical, %d warning, %d info\n", critical, warning, info)

	// MultiSink fans each entry out to several sinks,
	// and LevelFilteredSink forwards only entries at or above a severity level. Combined here:
	// one sink receives the full stream,
	// the other only criticals — the "verbose audit file + quiet alert channel" production pattern.
	var allBuf, criticalBuf bytes.Buffer
	multiSink := html.NewMultiSink(
		html.NewWriterAuditSink(&allBuf),
		html.NewLevelFilteredSink(html.NewWriterAuditSink(&criticalBuf), html.AuditLevelCritical),
	)
	multiCfg := html.DefaultConfig()
	multiCfg.Audit = html.HighSecurityAuditConfig() // enabled + every Log* category
	multiCfg.Audit.Sink = multiSink
	multiCfg.MaxInputSize = 1024 // so an oversize input yields a critical entry below
	multiProcessor, err := html.New(multiCfg)
	if err != nil {
		log.Fatal(err)
	}
	_, _ = multiProcessor.Extract([]byte(dangerousHTML))                // warnings (blocked tag/attr/URL)
	_, _ = multiProcessor.Extract([]byte(strings.Repeat("<div>", 500))) // critical (input violation)
	_ = multiProcessor.Close()                                          // closes the MultiSink (and its children)
	fmt.Printf("MultiSink: %d bytes to the full sink, %d bytes critical-only to the filtered one\n",
		allBuf.Len(), criticalBuf.Len())

	// FilteredSink applies a caller-defined predicate — here keeping only blocked-tag events regardless of severity (a severity cut is LevelFilteredSink's job, shown above).
	var tagBuf bytes.Buffer
	filterCfg := html.DefaultConfig()
	filterCfg.Audit = html.HighSecurityAuditConfig() // enabled + every Log* category
	filterCfg.Audit.Sink = html.NewFilteredSink(html.NewWriterAuditSink(&tagBuf),
		func(e html.AuditEntry) bool { return e.EventType == html.AuditEventBlockedTag })
	filterProcessor, err := html.New(filterCfg)
	if err != nil {
		log.Fatal(err)
	}
	_, _ = filterProcessor.Extract([]byte(dangerousHTML))
	_ = filterProcessor.Close()
	fmt.Printf("FilteredSink (blocked_tag events only): %d bytes\n", tagBuf.Len())

	fmt.Println("\nAlso available (set via AuditConfig.Sink):")
	fmt.Println("  - LoggerAuditSink / NewLoggerAuditSinkWithWriter(w) - the default sink; logs via the standard logger or a writer you choose")
	fmt.Println("Or use GetAuditLog()/ClearAuditLog() to read and reset the internal storage.")

	// ============================================================
	// 5. Security Configuration
	// ============================================================
	fmt.Println("\n5. Security Configuration")
	fmt.Println("-------------------------")

	// High security config
	secureConfig := html.HighSecurityConfig()
	// HighSecurityConfig enables audit by default;
	// point its sink at a buffer (instead of the default stderr logger) so this section stays quiet — audit output is already demonstrated in sections 3 and 4 above.
	var secureAuditBuf bytes.Buffer
	secureConfig.Audit.Sink = html.NewWriterAuditSink(&secureAuditBuf)
	fmt.Println("High Security Config:")
	fmt.Printf("  MaxInputSize: %d MB\n", secureConfig.MaxInputSize/(1024*1024))
	fmt.Printf("  EnableSanitization: %v\n", secureConfig.EnableSanitization)
	fmt.Printf("  MaxDepth: %d\n", secureConfig.MaxDepth)
	fmt.Printf("  ProcessingTimeout: %v\n", secureConfig.ProcessingTimeout)
	fmt.Printf("  SecurePoolClear: %v\n", secureConfig.SecurePoolClear)
	fmt.Printf("  EscapeMarkdownHTMLChars: %v (escapes literal <HTML> in page text so downstream Markdown renderers cannot emit it)\n", secureConfig.EscapeMarkdownHTMLChars)
	fmt.Printf("  Audit.Enabled: %v\n", secureConfig.Audit.Enabled)

	secureProcessor, err := html.New(secureConfig)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = secureProcessor.Close() }()

	// This will have stricter limits
	_, _ = secureProcessor.Extract([]byte(dangerousHTML))
	fmt.Printf("  Audit events captured (audit enabled by default): %d\n", len(secureProcessor.GetAuditLog()))

	// ============================================================
	// 6. File Processing Patterns
	// ============================================================
	fmt.Println("\n6. File Processing Patterns")
	fmt.Println("----------------------------")

	fmt.Println("Single file:")
	fmt.Println("  result, err := processor.ExtractFromFile(\"article.html\")")

	fmt.Println("\nBatch files:")
	fmt.Println("  result := processor.ExtractBatchFiles([]string{\"a.html\", \"b.html\"})")

	fmt.Println("\nWith context and timeout:")
	fmt.Println("  ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)")
	fmt.Println("  defer cancel()")
	fmt.Println("  result := processor.ExtractBatchFilesWithContext(ctx, paths)")

	// ============================================================
	// 7. Extractor Interface (Decoupling & Testability)
	// ============================================================
	fmt.Println("\n7. Extractor Interface")
	fmt.Println("---------------------")

	// html.Extractor bundles every extraction method; *Processor implements it.
	// Having your helpers accept the interface (rather than *Processor) decouples them from the implementation and lets unit tests pass a stub.
	titles := collectTitles(scorerProcessor, []string{
		"<html><head><title>First</title></head><body><p>one</p></body></html>",
		"<html><head><title>Second</title></head><body><p>two</p></body></html>",
	})
	fmt.Printf("Real processor: %v\n", titles)

	// A stub stands in during tests — no HTML parsing involved.
	// Embedding the interface satisfies every method; calling one the stub does not override panics,
	// keeping the double honest about what is exercised.
	stub := &stubExtractor{title: "Stubbed"}
	titles = collectTitles(stub, []string{"<ignored>", "<ignored>"})
	fmt.Printf("Stub extractor: %v\n", titles)
	fmt.Println("Related: html.StatsProvider (GetStatistics, ClearCache, ResetStatistics)")

	// ============================================================
	// 8. Types for Custom Scorers
	// ============================================================
	fmt.Println("\n8. Types for Custom Scorers")
	fmt.Println("---------------------------")
	fmt.Println("The package provides types for implementing custom Scorers:")
	fmt.Println("  • html.ContentNode - Interface for node access (Type, Data, AttrValue, etc.)")
	fmt.Println("  • html.NodeAttr    - Attribute key-value pair")
	fmt.Println()
	fmt.Println("No need to import golang.org/x/net/html directly.")

	// ============================================================ Summary ============================================================
	fmt.Println("\n=== Advanced Features Summary ===")
	fmt.Println("1. Custom Scorers: Implement html.Scorer interface for domain-specific extraction")
	fmt.Println("2. ArticleFinder: Optional single-pass article-node selection on a Scorer")
	fmt.Println("3. Audit System: Monitor security events and blocked content")
	fmt.Println("4. Audit Sinks: Multiple output destinations for audit logs")
	fmt.Println("5. Security Configs: Use HighSecurityConfig() for sensitive data processing")
	fmt.Println("6. File Operations: Single file, batch, and context-aware processing")
	fmt.Println("7. Extractor Interface: Depend on html.Extractor, test with stubs")
	fmt.Println("8. Types for Scorers: ContentNode and NodeAttr for custom implementations")
}

// roleMainScorer implements html.Scorer and, additionally, html.ArticleFinder:
// article selection becomes a single pass looking for role="main",
// and the Score/ShouldRemove methods below are never consulted.
// Returning nil from FindArticleNode would fall back to extracting the whole <body>.
type roleMainScorer struct{}

// Score satisfies html.Scorer; unused when FindArticleNode is implemented.
func (roleMainScorer) Score(html.ContentNode) int { return 0 }

// ShouldRemove satisfies html.Scorer; unused when FindArticleNode is implemented.
func (roleMainScorer) ShouldRemove(html.ContentNode) bool { return false }

// FindArticleNode returns the first element carrying role="main".
func (roleMainScorer) FindArticleNode(root html.ContentNode) html.ContentNode {
	var found html.ContentNode
	var walk func(html.ContentNode)
	walk = func(n html.ContentNode) {
		if n == nil || found != nil {
			return
		}
		if n.Type() == "element" && n.AttrValue("role") == "main" {
			found = n
			return
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			walk(c)
		}
	}
	walk(root)
	return found
}

// ArticleScorer is a custom scorer that prioritizes article content.
type ArticleScorer struct {
	minParagraphLength int
}

// Score calculates a relevance score for a content node.
func (s *ArticleScorer) Score(node html.ContentNode) int {
	if node.Type() != "element" {
		return 0
	}

	score := 0

	switch node.Data() {
	case "article":
		score += 100
	case "main":
		score += 90
	case "section":
		score += 50
	case "div":
		score += 10
	case "p":
		textLen := len(getTextContent(node))
		if textLen >= s.minParagraphLength {
			score += 30
		}
	}

	// Check class attributes
	classVal := strings.ToLower(node.AttrValue("class"))
	if classVal != "" {
		if strings.Contains(classVal, "content") ||
			strings.Contains(classVal, "article") ||
			strings.Contains(classVal, "post") {
			score += 20
		}
		if strings.Contains(classVal, "sidebar") ||
			strings.Contains(classVal, "nav") ||
			strings.Contains(classVal, "footer") ||
			strings.Contains(classVal, "ad") {
			score -= 50
		}
	}

	return score
}

// ShouldRemove determines if a node should be removed.
//
// Note: ShouldRemove is part of the html.Scorer interface and must be implemented,
// but the extraction pipeline does NOT invoke it on custom scorers — node removal always follows the built-in scorer's rules. It is shown here only to satisfy the interface; its return value has no effect.
func (s *ArticleScorer) ShouldRemove(node html.ContentNode) bool {
	if node.Type() != "element" {
		return false
	}

	switch node.Data() {
	case "nav", "aside", "footer", "header":
		return true
	}

	classVal := strings.ToLower(node.AttrValue("class"))
	if classVal != "" {
		if strings.Contains(classVal, "ad-") ||
			strings.Contains(classVal, "sponsor") ||
			strings.Contains(classVal, "promo") ||
			strings.Contains(classVal, "sidebar") {
			return true
		}
	}

	return false
}

// getTextContent extracts text content from a node.
func getTextContent(n html.ContentNode) string {
	if n.Type() == "text" {
		return n.Data()
	}
	var sb strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		sb.WriteString(getTextContent(c))
	}
	return sb.String()
}

// collectTitles returns the title of each document, extracted via any html.Extractor.
// Depending on the interface keeps the helper testable with a stub instead of a real *Processor.
func collectTitles(x html.Extractor, docs []string) []string {
	titles := make([]string, 0, len(docs))
	for _, doc := range docs {
		r, err := x.Extract([]byte(doc))
		if err != nil {
			titles = append(titles, "error: "+err.Error())
			continue
		}
		titles = append(titles, r.Title)
	}
	return titles
}

// stubExtractor is a minimal html.Extractor test double.
// Embedding the interface satisfies all its methods;
// the ones this stub does not override panic if called,
// so the double cannot silently pretend to work.
type stubExtractor struct {
	html.Extractor
	title string
}

// Extract returns a canned Result, ignoring the input entirely.
func (s *stubExtractor) Extract([]byte) (*html.Result, error) {
	return &html.Result{Title: s.title}, nil
}
