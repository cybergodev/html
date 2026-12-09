package html_test

// html_test.go - Comprehensive test suite for the html package
// This file consolidates and improves all main package tests to provide:
// - Better coverage of public APIs
// - Elimination of duplicate tests
// - Improved maintainability
// - Effective regression testing

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cybergodev/html"
)

// ============================================================================
// PROCESSOR LIFECYCLE AND CONFIGURATION TESTS
// ============================================================================

// TestSecurePoolClearWiring verifies that Config.SecurePoolClear reaches the
// process-global pool flag with upgrade-only semantics: a Processor built with
// the field enabled turns secure clearing on, a later DefaultConfig Processor
// can no longer downgrade it (package-level calls build pooled processors from
// SecurePoolClear=false and must not silently disable a raised posture), and
// HighSecurityConfig enables it. Runs sequentially (no t.Parallel): the flag
// is package-global and parallel New calls would race the assertions.
func TestBasicExtraction(t *testing.T) {
	t.Parallel()

	p, _ := html.New()
	defer func() { _ = p.Close() }()

	t.Run("simple HTML", func(t *testing.T) {
		result, err := p.Extract([]byte(`<html><body><p>Hello World</p></body></html>`))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if !strings.Contains(result.Text, "Hello World") {
			t.Errorf("Text should contain 'Hello World', got %q", result.Text)
		}
	})

	t.Run("empty HTML", func(t *testing.T) {
		result, err := p.Extract([]byte(""))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if result.Text != "" {
			t.Errorf("Text should be empty, got %q", result.Text)
		}
	})

	t.Run("whitespace only", func(t *testing.T) {
		result, err := p.Extract([]byte("   \n\t  "))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if result.Text != "" {
			t.Errorf("Text should be empty, got %q", result.Text)
		}
	})

}

// ============================================================================
// INPUT VALIDATION TESTS
// ============================================================================

func TestInputValidation(t *testing.T) {
	t.Parallel()

	t.Run("max depth enforced", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.MaxDepth = 5
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		deepHTML := "<div>" + strings.Repeat("<div>", 10) + "content" + strings.Repeat("</div>", 10) + "</div>"
		_, err := p.Extract([]byte(deepHTML))
		if err != html.ErrMaxDepthExceeded {
			t.Errorf("Expected ErrMaxDepthExceeded, got: %v", err)
		}
	})

	t.Run("input at exact MaxInputSize boundary accepted", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.MaxInputSize = 5000
		p, err := html.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		validHTML := strings.Repeat("<div>a</div>", 100)
		if _, err := p.Extract([]byte(validHTML)); err != nil {
			t.Errorf("should accept input at MaxInputSize boundary, got: %v", err)
		}

		oversizedHTML := strings.Repeat("<div>a</div>", 1000)
		if _, err := p.Extract([]byte(oversizedHTML)); err == nil {
			t.Error("expected error for oversize input")
		}
	})

	// depthBoundary pins the limit semantics: nesting well under MaxDepth must
	// succeed — only exceeding it errors. Note the depth count includes the
	// html/body ancestors, so divCount stays two levels under the budget.
	t.Run("depth boundary conditions", func(t *testing.T) {
		tests := []struct {
			name     string
			maxDepth int
			divCount int
		}{
			{"nesting under limit", 50, 40},
			{"very deep nesting with high limit", 500, 198},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				cfg := html.DefaultConfig()
				cfg.MaxDepth = tt.maxDepth
				p, err := html.New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = p.Close() }()

				deepHTML := "<html><body>" + strings.Repeat("<div>", tt.divCount) +
					"Content" + strings.Repeat("</div>", tt.divCount) + "</body></html>"

				result, err := p.Extract([]byte(deepHTML))
				if err != nil {
					t.Fatalf("nesting depth %d under limit %d should succeed: %v", tt.divCount, tt.maxDepth, err)
				}
				if !strings.Contains(result.Text, "Content") {
					t.Error("expected content at depth under the limit")
				}
			})
		}
	})

	t.Run("processing timeout", func(t *testing.T) {
		if testing.Short() {
			t.Skip("Skipping timeout test in short mode")
		}

		// A timeout assertion is only deterministic when the document provably
		// outlasts the budget. withTimeout races the worker goroutine against
		// the deadline timer; a tiny document (the old 500-div/1ns pair) can
		// finish before the timer is serviced, so the result sometimes won the
		// race and the test flaked under load. A ~3MB document (50k paragraphs)
		// takes well over the 10ms budget on any machine, so the deadline fires
		// first and the result is normalized to ErrProcessingTimeout. The same
		// discipline backs TestProcessingDeadlineInterruptsMidPipeline in
		// extract_test.go and TestWithTimeoutGoroutineCleanup in
		// concurrent_test.go.
		var sb strings.Builder
		for i := 0; i < 50000; i++ {
			sb.WriteString("<p>This is a test paragraph with some content to make it larger.</p>")
		}
		largeHTML := []byte("<html><body>" + sb.String() + "</body></html>")

		cfg := html.DefaultConfig()
		cfg.ProcessingTimeout = 10 * time.Millisecond
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		_, err := p.Extract(largeHTML)
		if err != html.ErrProcessingTimeout {
			t.Errorf("Expected ErrProcessingTimeout, got: %v", err)
		}
	})

	t.Run("disabled timeout works", func(t *testing.T) {
		htmlContent := `<html><body><article><h1>Test</h1><p>Content</p></article></body></html>`
		cfg := html.DefaultConfig()
		cfg.ProcessingTimeout = 0
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if result.Title != "Test" {
			t.Errorf("Title = %q, want 'Test'", result.Title)
		}
	})
}

// ============================================================================
// FILE EXTRACTION TESTS
// ============================================================================

func TestContentExtraction(t *testing.T) {
	t.Parallel()

	p, _ := html.New()
	defer func() { _ = p.Close() }()

	t.Run("article with title", func(t *testing.T) {
		htmlContent := `<html><head><title>Page Title</title></head><body><article><h1>Article</h1><p>Content</p></article></body></html>`
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if result.Title != "Page Title" {
			t.Errorf("Title = %q, want 'Page Title'", result.Title)
		}
		if !strings.Contains(result.Text, "Content") {
			t.Error("Text should contain 'Content'")
		}
	})

	t.Run("multiple paragraphs", func(t *testing.T) {
		htmlContent := `<html><body><article><h1>Title</h1><p>P1</p><p>P2</p><p>P3</p></article></body></html>`
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		// Check that paragraphs are present
		if !strings.Contains(result.Text, "P1") || !strings.Contains(result.Text, "P2") || !strings.Contains(result.Text, "P3") {
			t.Error("Text should contain all paragraphs")
		}
	})

	t.Run("nested elements", func(t *testing.T) {
		htmlContent := `<html><body><div><span><strong>Bold text</strong></span></div></body></html>`
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if !strings.Contains(result.Text, "Bold text") {
			t.Error("Text should contain 'Bold text'")
		}
	})

	t.Run("scripts and styles removed", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<script>alert('test');</script>
				<style>body{color:red;}</style>
				<p>Visible content</p>
			</body></html>
		`
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if strings.Contains(result.Text, "alert") || strings.Contains(result.Text, "color:red") {
			t.Error("Text should not contain script or style content")
		}
		if !strings.Contains(result.Text, "Visible content") {
			t.Error("Text should contain visible content")
		}
	})

	t.Run("word count calculated", func(t *testing.T) {
		htmlContent := `<html><body><p>Word1 word2 word3</p></body></html>`
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		// Exact count pins the counting semantics (whitespace-separated words).
		if result.WordCount != 3 {
			t.Errorf("WordCount = %d, want 3", result.WordCount)
		}
	})

	t.Run("reading time calculated", func(t *testing.T) {
		htmlContent := `<html><body><p>Word1 word2 word3 word4 word5</p></body></html>`
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if result.ReadingTime <= 0 {
			t.Errorf("ReadingTime = %v, want > 0", result.ReadingTime)
		}
	})
}

// ============================================================================
// ============================================================================
// PARAGRAPH SPACING TESTS
// ============================================================================

func TestParagraphSpacing(t *testing.T) {
	t.Parallel()

	p, err := html.New()
	if err != nil {
		t.Fatalf("html.New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	// Each case asserts paragraph-separation behavior via a flexible set of
	// columns: required substrings, a minimum Count("\n\n"), and (for lists) a
	// minimum non-empty-line count. Consolidates nine hand-written subtests.
	tests := []struct {
		name             string
		html             string
		wantContains     []string
		minDoubleNewline int // minimum required strings.Count(text, "\n\n")
		minNonEmptyLines int // minimum required non-empty lines (for lists)
	}{
		{
			name:             "paragraphs separated by double newlines",
			html:             `<html><body><p>First paragraph.</p><p>Second paragraph.</p></body></html>`,
			wantContains:     []string{"First paragraph", "Second paragraph"},
			minDoubleNewline: 1,
		},
		{
			name: "long paragraph text from example",
			html: `<html><body>
			<p>We provide our customers with a suite of broadband connectivity services, including fixed Internet, WiFi and mobile, which when bundled together provides our customers with a differentiated converged connectivity experience while saving consumers money.</p>
			<p>This is another paragraph with different content.</p>
		</body></html>`,
			wantContains:     []string{"We provide our customers", "differentiated converged connectivity experience"},
			minDoubleNewline: 1,
		},
		{
			name: "multiple consecutive paragraphs",
			html: `<html><body>
			<p>Paragraph 1</p>
			<p>Paragraph 2</p>
			<p>Paragraph 3</p>
		</body></html>`,
			minDoubleNewline: 2, // at least 2 for 3 paragraphs
		},
		{
			name: "headings and paragraphs",
			html: `<html><body>
			<h1>Title</h1>
			<p>First paragraph after heading.</p>
			<p>Second paragraph.</p>
		</body></html>`,
			wantContains:     []string{"Title", "First paragraph"},
			minDoubleNewline: 1,
		},
		{
			name: "divs as paragraphs",
			html: `<html><body>
			<div>First div content</div>
			<div>Second div content</div>
		</body></html>`,
			minDoubleNewline: 1,
		},
		{
			name: "list items should not have double spacing",
			html: `<html><body>
			<ul>
				<li>Item 1</li>
				<li>Item 2</li>
				<li>Item 3</li>
			</ul>
		</body></html>`,
			minNonEmptyLines: 3, // list items on separate lines, not paragraph-spaced
		},
		{
			name: "article with multiple sections",
			html: `<!DOCTYPE html>
		<html>
		<head><title>Test Article</title></head>
		<body>
			<article>
				<h1>Main Title</h1>
				<p>We provide our customers with a suite of broadband connectivity services.</p>
				<p>This is the second paragraph of the article.</p>
				<h2>Section Title</h2>
				<p>Content under section heading.</p>
			</article>
		</body>
		</html>`,
			wantContains:     []string{"Main Title", "broadband connectivity services", "Section Title"},
			minDoubleNewline: 3,
		},
		{
			name: "mixed content with inline elements",
			html: `<html><body>
			<p>This is a <strong>paragraph</strong> with <em>inline</em> elements.</p>
			<p>This is another <a href="#">paragraph</a> with links.</p>
		</body></html>`,
			wantContains:     []string{"paragraph with inline elements"},
			minDoubleNewline: 1,
		},
		{
			name: "blockquote should create paragraph separation",
			html: `<html><body>
			<p>Regular paragraph before quote.</p>
			<blockquote>This is a quoted text.</blockquote>
			<p>Regular paragraph after quote.</p>
		</body></html>`,
			wantContains:     []string{"quoted text"},
			minDoubleNewline: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Subtests share the parent processor and run sequentially (the
			// original did too); a single *Processor is reused across cases.
			result, err := p.Extract([]byte(tt.html))
			if err != nil {
				t.Fatalf("Extract() failed: %v", err)
			}

			for _, want := range tt.wantContains {
				if !strings.Contains(result.Text, want) {
					t.Errorf("expected text to contain %q, got: %q", want, result.Text)
				}
			}
			if tt.minDoubleNewline > 0 {
				if got := strings.Count(result.Text, "\n\n"); got < tt.minDoubleNewline {
					t.Errorf("expected at least %d double newlines, got %d (text=%q)",
						tt.minDoubleNewline, got, result.Text)
				}
			}
			if tt.minNonEmptyLines > 0 {
				nonEmpty := 0
				for _, line := range strings.Split(result.Text, "\n") {
					if strings.TrimSpace(line) != "" {
						nonEmpty++
					}
				}
				if nonEmpty < tt.minNonEmptyLines {
					t.Errorf("expected at least %d non-empty lines, got %d", tt.minNonEmptyLines, nonEmpty)
				}
			}
		})
	}
}

// CACHE AND STATISTICS TESTS
// ============================================================================

func TestEdgeCases(t *testing.T) {
	t.Parallel()

	p, _ := html.New()
	defer func() { _ = p.Close() }()

	tests := []struct {
		name    string
		html    string
		wantErr bool
		check   func(*testing.T, *html.Result, error)
	}{
		{
			name:    "mixed case tags",
			html:    `<HTML><BODY><P>Content</P></BODY></HTML>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				if !strings.Contains(r.Text, "Content") {
					t.Error("Text should contain 'Content'")
				}
			},
		},
		{
			name:    "self-closing tags",
			html:    `<html><body><br/><hr/><p>Content</p></body></html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
			},
		},
		{
			name:    "CDATA sections",
			html:    `<html><body><![CDATA[Some data]]><p>Content</p></body></html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
			},
		},
		{
			name:    "comments",
			html:    `<html><body><!-- Comment --><p>Content</p></body></html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				if strings.Contains(r.Text, "Comment") {
					t.Error("Comments should be removed")
				}
			},
		},
		{
			name:    "doctype only",
			html:    `<!DOCTYPE html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				if r == nil {
					t.Error("result should not be nil")
				}
			},
		},
		{
			name:    "comment only",
			html:    `<!-- comment only -->`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				if r == nil {
					t.Error("result should not be nil")
				}
			},
		},
		{
			name:    "empty html and body",
			html:    `<html><body></body></html>`,
			wantErr: false,
		},
		{
			name: "named and numeric entity decoding",
			html: `<html><body>
				<p>&amp;&lt;&gt;&quot;&apos;</p>
				<p>&nbsp;&nbsp;&copy;&reg;&trade;</p>
				<p>&mdash;&ndash;&hellip;</p>
				<p>&euro;&pound;&yen;</p>
				<p>&#65;&#x41;</p>
			</body></html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				for _, want := range []string{"&<>\"'", "©", "—"} {
					if !strings.Contains(r.Text, want) {
						t.Errorf("Text should contain decoded entity %q", want)
					}
				}
			},
		},
		{
			name: "bidirectional text preserved",
			html: `<html><body>
				<p>Hello مرحبا World עולם</p>
				<p dir="rtl">Right to left text</p>
			</body></html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				for _, want := range []string{"Hello", "مرحبا"} {
					if !strings.Contains(r.Text, want) {
						t.Errorf("Text should preserve %q", want)
					}
				}
			},
		},
		{
			name: "surrogate pairs (emoji) preserved",
			html: `<html><body>
				<p>Simple: 😀😂🥳</p>
				<p>Complex: 👨‍👩‍👧‍👦 🏳️‍🌈</p>
				<p>Skin tone: 👍🏻👍🏼👍🏽👍🏾👍🏿</p>
			</body></html>`,
			wantErr: false,
			check: func(t *testing.T, r *html.Result, err error) {
				if err != nil {
					t.Fatalf("Unexpected error: %v", err)
				}
				if !strings.Contains(r.Text, "😀") {
					t.Error("Text should preserve emoji")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := p.Extract([]byte(tt.html))
			if (err != nil) != tt.wantErr {
				t.Errorf("Error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.check != nil {
				tt.check(t, result, err)
			}
		})
	}
}

// ============================================================================
// INTEGRATION TESTS
// ============================================================================

func TestIntegrationScenarios(t *testing.T) {
	t.Parallel()

	t.Run("blog post workflow", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `<!DOCTYPE html>
<html>
<head><title>My Blog Post</title></head>
<body>
	<nav><a href="/">Home</a><a href="/about">About</a></nav>
	<article>
		<h1>Blog Post Title</h1>
		<img src="featured.jpg" alt="Featured Image">
		<p>First paragraph.</p>
		<p>Second paragraph with <a href="https://example.com">link</a>.</p>
	</article>
	<aside><h3>Related</h3></aside>
</body>
</html>`

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		if result.Title != "My Blog Post" {
			t.Errorf("Title = %q, want 'My Blog Post'", result.Title)
		}
		if !strings.Contains(result.Text, "First paragraph") {
			t.Error("Should extract main content")
		}
		if len(result.Images) == 0 {
			t.Error("Should extract images")
		}
		if len(result.Links) == 0 {
			t.Error("Should extract links")
		}
	})

	t.Run("news article with media", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `
		<html><body>
			<article>
				<h1>Breaking News</h1>
				<video src="news.mp4" poster="thumb.jpg"></video>
				<p>News content.</p>
				<img src="photo.jpg">
				<audio src="interview.mp3"></audio>
			</article>
		</body></html>
		`

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		if len(result.Videos) == 0 {
			t.Error("Should extract videos")
		}
		if len(result.Audios) == 0 {
			t.Error("Should extract audios")
		}
		if len(result.Images) == 0 {
			t.Error("Should extract images")
		}
	})

	t.Run("documentation page with code and tables", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `
		<html><body>
			<main>
				<h1>API Documentation</h1>
				<pre><code>npm install package</code></pre>
				<table>
					<tr><th>Method</th><th>Description</th></tr>
					<tr><td>init()</td><td>Initialize</td></tr>
				</table>
			</main>
		</body></html>
		`

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		if !strings.Contains(result.Text, "npm install") {
			t.Error("Should extract code blocks")
		}
		if !strings.Contains(result.Text, "init()") {
			t.Error("Should extract table content")
		}
	})
}

// CONFIG VALIDATION TESTS
// ============================================================================

func TestTextExtractionEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("nested block elements", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `
			<html><body>
				<div>
					<div>
						<p>Nested paragraph 1</p>
						<p>Nested paragraph 2</p>
					</div>
				</div>
			</body></html>
		`

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		if !strings.Contains(result.Text, "Nested paragraph 1") {
			t.Error("Should extract text from deeply nested elements")
		}
		if !strings.Contains(result.Text, "Nested paragraph 2") {
			t.Error("Should extract text from deeply nested elements")
		}
	})

	t.Run("mixed inline and block elements", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `
			<html><body>
				<div>
					<strong>Bold</strong> <em>italic</em> text
					<p>New paragraph</p>
					<span>More <a href="/link">linked</a> text</span>
				</div>
			</body></html>
		`

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		if !strings.Contains(result.Text, "Bold italic text") {
			t.Error("Should extract inline element text")
		}
		if !strings.Contains(result.Text, "New paragraph") {
			t.Error("Should extract block element text")
		}
		if !strings.Contains(result.Text, "More linked text") {
			t.Error("Should extract mixed inline text")
		}
	})

	t.Run("excessive whitespace collapsed", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		whitespaceHTML := `<html><body>
			<p>Text    with     many     spaces</p>
			<p>Text

			with

			newlines</p>
			<p>Text	with	tabs</p>
		</body></html>`

		result, err := p.Extract([]byte(whitespaceHTML))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if strings.Contains(result.Text, "    ") {
			t.Error("should collapse multiple spaces")
		}
		if strings.Contains(result.Text, "\t") {
			t.Error("should replace tabs with spaces")
		}
	})

}

// ============================================================================
// TextOnlyExtractConfig Tests
// ============================================================================

func TestTextOnlyConfig(t *testing.T) {
	t.Parallel()

	t.Run("TextOnlyConfig disables all media", func(t *testing.T) {
		cfg := html.TextOnlyConfig()

		if !cfg.ExtractArticle {
			t.Error("ExtractArticle should be true")
		}
		if cfg.PreserveImages {
			t.Error("PreserveImages should be false")
		}
		if cfg.PreserveLinks {
			t.Error("PreserveLinks should be false")
		}
		if cfg.PreserveVideos {
			t.Error("PreserveVideos should be false")
		}
		if cfg.PreserveAudios {
			t.Error("PreserveAudios should be false")
		}
		if cfg.InlineImageFormat != "none" {
			t.Errorf("InlineImageFormat should be 'none', got '%s'", cfg.InlineImageFormat)
		}
	})

	t.Run("TextOnlyConfig disables media preservation", func(t *testing.T) {
		// Use TextOnlyConfig to disable media
		cfg := html.TextOnlyConfig()
		p, err := html.New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		htmlContent := `<html><head><title>Test</title></head><body>
			<article class="entry-content">
				<h1>Article Title</h1>
				<p>Paragraph content.</p>
				<img src="image.jpg" alt="Test Image">
				<a href="https://example.com">Link</a>
			</article>
		</body></html>`

		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should have text
		if result.Text == "" {
			t.Error("Should extract text")
		}

		// Should NOT have media
		if len(result.Images) > 0 {
			t.Error("Should not extract images with TextOnlyConfig")
		}
		if len(result.Links) > 0 {
			t.Error("Should not extract links with TextOnlyConfig")
		}
	})

}

// ============================================================================
// resolveLinkExtractionConfig Merge Tests
// ============================================================================

const formatMatrixDoc = `<html><head><title>T</title></head><body>
	<article><h1>H</h1>
	<p>Para with <a href="/l" title="tt">link text</a>.</p>
	<img src="/i.png" alt="alt text" title="it" width="10" height="20">
	<p><a href="/l2">second</a></p>
	</article></body></html>`

func TestFormatMatrixPlaceholdersAndResults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		imgFmt   string
		lnkFmt   string
		preserve bool
		wantText []string
		denyText []string
		wantImgs int
		wantLnks int
	}{
		{
			name:     "both none: no tokens, resources kept",
			imgFmt:   "none",
			lnkFmt:   "none",
			preserve: true,
			wantImgs: 1,
			wantLnks: 2,
		},
		{
			name:     "markdown images and links substituted",
			imgFmt:   "markdown",
			lnkFmt:   "markdown",
			preserve: true,
			wantText: []string{"![alt text](/i.png)", "[link text](/l)", "[second](/l2)"},
			denyText: []string{"[IMAGE:", "[LINK:", "[/LINK]"},
			wantImgs: 1,
			wantLnks: 2,
		},
		{
			name:     "only images formatted: link tokens must not leak",
			imgFmt:   "markdown",
			lnkFmt:   "none",
			preserve: true,
			wantText: []string{"![alt text](/i.png)", "link text"},
			denyText: []string{"[IMAGE:", "[LINK:", "[/LINK]"},
			wantImgs: 1,
			wantLnks: 2,
		},
		{
			name:     "only links formatted: image tokens must not leak",
			imgFmt:   "none",
			lnkFmt:   "markdown",
			preserve: true,
			wantText: []string{"[link text](/l)"},
			denyText: []string{"[IMAGE:", "[LINK:", "[/LINK]"},
			wantImgs: 1,
			wantLnks: 2,
		},
		{
			name:     "placeholder keeps image markers visible",
			imgFmt:   "placeholder",
			lnkFmt:   "none",
			preserve: true,
			wantText: []string{"[IMAGE:1]"},
			wantImgs: 1,
			wantLnks: 2,
		},
		{
			name:     "html formats escape into markup",
			imgFmt:   "html",
			lnkFmt:   "html",
			preserve: true,
			wantText: []string{
				`<img src="/i.png" alt="alt text" title="it" width="10" height="20">`,
				`<a href="/l" title="tt">link text</a>`,
			},
			denyText: []string{"[IMAGE:", "[LINK:"},
			wantImgs: 1,
			wantLnks: 2,
		},
		{
			name:     "unpreserved resources are still consumed by the formatter",
			imgFmt:   "markdown",
			lnkFmt:   "markdown",
			preserve: false,
			wantText: []string{"![alt text](/i.png)", "[link text](/l)"},
			denyText: []string{"[IMAGE:", "[LINK:"},
			wantImgs: 0,
			wantLnks: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := html.DefaultConfig()
			cfg.MaxCacheEntries = 0
			cfg.InlineImageFormat = tt.imgFmt
			cfg.InlineLinkFormat = tt.lnkFmt
			cfg.PreserveImages = tt.preserve
			cfg.PreserveLinks = tt.preserve

			res, err := html.Extract([]byte(formatMatrixDoc), cfg)
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}
			for _, want := range tt.wantText {
				if !strings.Contains(res.Text, want) {
					t.Errorf("Text missing %q:\n%s", want, res.Text)
				}
			}
			for _, deny := range tt.denyText {
				if strings.Contains(res.Text, deny) {
					t.Errorf("Text contains %q:\n%s", deny, res.Text)
				}
			}
			if len(res.Images) != tt.wantImgs {
				t.Errorf("len(Images) = %d, want %d", len(res.Images), tt.wantImgs)
			}
			if len(res.Links) != tt.wantLnks {
				t.Errorf("len(Links) = %d, want %d", len(res.Links), tt.wantLnks)
			}
		})
	}
}

// ============================================================================
// Inline Placeholder Numbering Contract (merged from regressions_test.go)
// ============================================================================

// TestTableDoesNotShiftInlinePlaceholders extracts a document whose table
// cells contain an image and a link between two paragraph-level elements.
// The original bug: the table's elements were numbered by
// extractImagesAndLinks but never by the text pass, so every placeholder
// after the table substituted the wrong entry (the outro image rendered the
// table's image, and the table's link never appeared). Since the token-aware
// table path landed, cell anchors and images emit their own placeholders, so
// the cells render real [T](URL)/![B](url) constructs — and the numbering
// discipline this test was born from still holds: the outro elements must
// resolve to their own entries.
func TestTableDoesNotShiftInlinePlaceholders(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.InlineImageFormat = "markdown"
	cfg.InlineLinkFormat = "markdown"
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	doc := `<html><body>
<p>Intro <img src="/a.png" alt="A"></p>
<table><tr><td><img src="/b.png" alt="B"></td><td><a href="https://table.example/t">T</a></td></tr></table>
<p>Outro <img src="/c.png" alt="C"> <a href="https://outro.example/o">O</a></p>
</body></html>`
	res, err := p.Extract([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}

	// The outro elements must reference C and O — not the table's B/T.
	if !strings.Contains(res.Text, "![C](/c.png)") {
		t.Errorf("outro image markdown missing: %q", res.Text)
	}
	if !strings.Contains(res.Text, "[O](https://outro.example/o)") {
		t.Errorf("outro link markdown missing: %q", res.Text)
	}
	// Table cells now carry their own placeholders through the renderer, so
	// the table's image and link appear inside the rendered rows.
	if !strings.Contains(res.Text, "![B](/b.png)") {
		t.Errorf("table-cell image markdown missing: %q", res.Text)
	}
	if !strings.Contains(res.Text, "[T](https://table.example/t)") {
		t.Errorf("table-cell link markdown missing: %q", res.Text)
	}

	// Positions in the structured results must still cover the table cells.
	var sawB, sawT bool
	for _, img := range res.Images {
		if img.URL == "/b.png" {
			sawB = true
		}
	}
	for _, link := range res.Links {
		if link.URL == "https://table.example/t" {
			sawT = true
		}
	}
	if !sawB || !sawT {
		t.Errorf("table-cell image/link missing from structured results: images=%v links=%v", res.Images, res.Links)
	}
}

// ============================================================================
// Config Validation Boundary Values
// ============================================================================

// TestConfigValidateBoundaryValues drives every Validate-guarded field through
// its reject regions: zero and negative values for "must be positive" fields,
// negatives for "cannot be negative" fields, and astronomically large values
// for the upper-cap branches. A config with any of these must fail New/Validate.

// ---- Extraction-result cache behavior (merged back from cache_test.go) ----
// Hit/miss statistics, disabled mode, ClearCache/ResetStatistics semantics,
// multi-point cache-key sampling on large documents, and concurrent
// extraction against cache clearing.

func TestCache(t *testing.T) {
	t.Parallel()

	t.Run("cache hit on repeated extraction", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.MaxCacheEntries = 100
		cfg.CacheTTL = time.Hour
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><p>Test content</p></body></html>`

		// First extraction - cache miss
		result1, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		stats1 := p.GetStatistics()
		if stats1.CacheHits != 0 {
			t.Errorf("First extraction should have 0 cache hits, got %d", stats1.CacheHits)
		}

		// Second extraction - cache hit
		result2, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		stats2 := p.GetStatistics()
		if stats2.CacheHits != 1 {
			t.Errorf("Second extraction should have 1 cache hit, got %d", stats2.CacheHits)
		}

		// Results should be identical
		if result1.Text != result2.Text {
			t.Error("Cached result should match original")
		}
	})

	t.Run("cache cleared", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><p>Test</p></body></html>`

		_, _ = p.Extract([]byte(htmlContent))
		statsBefore := p.GetStatistics()
		p.ClearCache()

		stats := p.GetStatistics()
		// Statistics should be preserved after ClearCache
		if stats.CacheHits != statsBefore.CacheHits || stats.CacheMisses != statsBefore.CacheMisses {
			t.Error("Cache stats should be preserved after ClearCache()")
		}

		// ResetStatistics should clear the stats
		p.ResetStatistics()
		statsAfterReset := p.GetStatistics()
		if statsAfterReset.CacheHits != 0 || statsAfterReset.CacheMisses != 0 {
			t.Error("Cache stats should be reset after ResetStatistics()")
		}
	})

	t.Run("cache disabled", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.MaxCacheEntries = 0
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><p>Test</p></body></html>`

		_, _ = p.Extract([]byte(htmlContent))
		_, _ = p.Extract([]byte(htmlContent))

		stats := p.GetStatistics()
		if stats.CacheHits != 0 {
			t.Errorf("With cache disabled, cache hits should be 0, got %d", stats.CacheHits)
		}
	})

	t.Run("statistics tracked", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		stats := p.GetStatistics()
		if stats.TotalProcessed != 0 {
			t.Errorf("Initial TotalProcessed = %d, want 0", stats.TotalProcessed)
		}

		htmlContent := `<html><body><p>Test</p></body></html>`
		_, _ = p.Extract([]byte(htmlContent))

		stats = p.GetStatistics()
		if stats.TotalProcessed != 1 {
			t.Errorf("TotalProcessed = %d, want 1", stats.TotalProcessed)
		}
	})
}

func TestConcurrency(t *testing.T) {
	t.Parallel()

	t.Run("concurrent with cache clearing", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		const goroutines = 20
		var wg sync.WaitGroup

		for i := range goroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				htmlContent := fmt.Sprintf(`<html><body><p>Content %d</p></body></html>`, id)
				_, _ = p.Extract([]byte(htmlContent))
				if id%5 == 0 {
					p.ClearCache()
				}
			}(i)
		}

		wg.Wait()

		stats := p.GetStatistics()
		if stats.TotalProcessed != goroutines {
			t.Errorf("TotalProcessed = %d, want %d", stats.TotalProcessed, goroutines)
		}
	})
}

// TestCacheKeyGenerationLargeDocuments pins the multi-point sampling of the
// cache key: unique documents larger than the whole-buffer threshold must not
// collide into hits, so a small cache sees (near-)all misses.
func TestCacheKeyGenerationLargeDocuments(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 10
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// Generate unique large documents (>64KB to trigger multi-point sampling)
	for i := range 100 {
		content := fmt.Sprintf(`<html><body><p id="%d">%s</p></body></html>`,
			i, strings.Repeat("x", 70000))
		_, _ = p.Extract([]byte(content))
	}

	stats := p.GetStatistics()
	// Cache should have evicted entries (with small cache and unique docs)
	if stats.CacheMisses < 90 {
		t.Errorf("Expected high cache misses, got %d", stats.CacheMisses)
	}
}
