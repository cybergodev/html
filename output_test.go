package html_test

// output_test.go - Tests for output format functions
// This file tests ExtractToMarkdown, ExtractToJSON, and Result serialization.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cybergodev/html"
	"github.com/cybergodev/html/internal/testutil"
)

// TestExtractToMarkdown tests ExtractToMarkdown with various HTML inputs.
func TestExtractToMarkdown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		html       string
		contains   []string
		notContain []string
	}{
		{
			name:     "basic extraction",
			html:     `<html><body><h1>Title</h1><p>Content paragraph.</p></body></html>`,
			contains: []string{"Title", "Content"},
		},
		{
			name:     "markdown with images",
			html:     `<html><body><img src="test.jpg" alt="Test Image"><p>Text</p></body></html>`,
			contains: []string{"![Test Image](test.jpg)"},
		},
		{
			name:     "markdown with links",
			html:     `<html><body><a href="https://example.com">Link</a></body></html>`,
			contains: []string{"Link"},
		},
		{
			name:     "markdown with table",
			html:     `<html><body><table><tr><th>Name</th><th>Value</th></tr><tr><td>Test</td><td>100</td></tr></table></body></html>`,
			contains: []string{"|", "Name", "Value"},
		},
		{
			name:     "complex document",
			html:     `<!DOCTYPE html><html><head><title>Test Article</title></head><body><article><h1>Main Heading</h1><p>First paragraph with <strong>bold</strong> text.</p><h2>Subheading</h2><p>Second paragraph with <em>italic</em> text.</p><ul><li>Item 1</li><li>Item 2</li></ul></article></body></html>`,
			contains: []string{"Main Heading", "First paragraph", "Item 1"},
		},
		{
			name:       "empty HTML",
			html:       ``,
			notContain: []string{"should not appear"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			markdown, err := html.ExtractToMarkdown([]byte(tt.html))
			if err != nil {
				t.Fatalf("ExtractToMarkdown() failed: %v", err)
			}

			for _, substr := range tt.contains {
				if !strings.Contains(markdown, substr) {
					t.Errorf("Markdown should contain %q, got: %s", substr, markdown)
				}
			}

			for _, substr := range tt.notContain {
				if strings.Contains(markdown, substr) {
					t.Errorf("Markdown should not contain %q", substr)
				}
			}
		})
	}
}

// TestExtractToJSON tests ExtractToJSON with various HTML inputs.
func TestExtractToJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		html          string
		expectedTitle string
		expectedKeys  []string
	}{
		{
			name:          "basic JSON extraction",
			html:          `<html><head><title>Test Title</title></head><body><p>Test content.</p></body></html>`,
			expectedTitle: "Test Title",
			expectedKeys:  []string{"title", "text", "word_count"},
		},
		{
			name:         "empty HTML JSON",
			html:         ``,
			expectedKeys: []string{"title", "text"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonData, err := html.ExtractToJSON([]byte(tt.html))
			if err != nil {
				t.Fatalf("ExtractToJSON() failed: %v", err)
			}

			if len(jsonData) == 0 {
				t.Fatal("JSON data should not be empty")
			}

			var result map[string]interface{}
			if err := json.Unmarshal(jsonData, &result); err != nil {
				t.Fatalf("Invalid JSON: %v", err)
			}

			if tt.expectedTitle != "" {
				if title, ok := result["title"].(string); !ok || title != tt.expectedTitle {
					t.Errorf("title = %v, want %q", result["title"], tt.expectedTitle)
				}
			}

			for _, key := range tt.expectedKeys {
				if _, ok := result[key]; !ok {
					t.Errorf("JSON should have '%s' field", key)
				}
			}
		})
	}

	// End-to-end media arrays (absorbed from html_test.go's former
	// TestJSONOutput, whose per-type field structure is pinned by
	// TestMediaInfoJSONSerialization above; this keeps the markup→extract→JSON
	// integration oracle in one compact place).
	t.Run("media arrays carry extracted values", func(t *testing.T) {
		htmlContent := `<html><head><title>Media Page</title></head><body>
			<img src="image.jpg" alt="Test Image" width="100" height="50">
			<a href="http://example.com">Link</a>
			<video src="video.mp4" poster="poster.jpg"></video>
			<audio src="audio.mp3"></audio>
		</body></html>`

		jsonData, err := html.ExtractToJSON([]byte(htmlContent))
		if err != nil {
			t.Fatalf("ExtractToJSON() failed: %v", err)
		}

		var result map[string]interface{}
		if err := json.Unmarshal(jsonData, &result); err != nil {
			t.Fatalf("Invalid JSON: %v", err)
		}

		images, ok := result["images"].([]interface{})
		if !ok || len(images) != 1 {
			t.Fatalf("images = %v, want one entry", result["images"])
		}
		img := images[0].(map[string]interface{})
		if img["url"] != "image.jpg" || img["alt"] != "Test Image" || img["width"] != "100" || img["height"] != "50" {
			t.Errorf("image entry = %v, want url/alt/width/height preserved", img)
		}

		links, ok := result["links"].([]interface{})
		if !ok || len(links) != 1 {
			t.Fatalf("links = %v, want one entry", result["links"])
		}
		if links[0].(map[string]interface{})["url"] != "http://example.com" {
			t.Errorf("link url = %v, want http://example.com", links[0])
		}

		videos, ok := result["videos"].([]interface{})
		if !ok || len(videos) != 1 {
			t.Fatalf("videos = %v, want one entry", result["videos"])
		}
		if videos[0].(map[string]interface{})["poster"] != "poster.jpg" {
			t.Errorf("video poster = %v, want poster.jpg", videos[0])
		}

		audios, ok := result["audios"].([]interface{})
		if !ok || len(audios) != 1 {
			t.Fatalf("audios = %v, want one entry", result["audios"])
		}
		if audios[0].(map[string]interface{})["url"] != "audio.mp3" {
			t.Errorf("audio url = %v, want audio.mp3", audios[0])
		}
	})
}

// TestResultSerialization tests Result JSON marshaling/unmarshaling.
func TestResultSerialization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		result *html.Result
	}{
		{
			name: "result with all fields",
			result: &html.Result{
				Title:          "Test Title",
				Text:           "Test text content.",
				WordCount:      3,
				ReadingTime:    time.Millisecond * 500,
				ProcessingTime: time.Millisecond * 100,
				Images: []html.ImageInfo{
					{URL: "img.jpg", Alt: "Image", Width: "100", Height: "100"},
				},
				Links: []html.LinkInfo{
					{URL: "https://example.com", Text: "Link", IsExternal: true},
				},
				Videos: []html.VideoInfo{
					{URL: "video.mp4", Type: "video/mp4"},
				},
				Audios: []html.AudioInfo{
					{URL: "audio.mp3", Type: "audio/mp3"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonData, err := json.Marshal(tt.result)
			if err != nil {
				t.Fatalf("json.Marshal() failed: %v", err)
			}

			var unmarshaled html.Result
			if err := json.Unmarshal(jsonData, &unmarshaled); err != nil {
				t.Fatalf("json.Unmarshal() failed: %v", err)
			}

			if unmarshaled.Title != tt.result.Title {
				t.Errorf("Title = %q, want %q", unmarshaled.Title, tt.result.Title)
			}
			if unmarshaled.WordCount != tt.result.WordCount {
				t.Errorf("WordCount = %d, want %d", unmarshaled.WordCount, tt.result.WordCount)
			}
		})
	}
}

// TestMediaInfoJSONSerialization consolidates JSON serialization tests for all media info types.
func TestMediaInfoJSONSerialization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		data     interface{}
		expected map[string]interface{}
	}{
		{
			name: "image info full",
			data: html.ImageInfo{
				URL: "https://example.com/image.jpg", Alt: "Test image", Title: "Image title",
				Width: "800", Height: "600", IsDecorative: false, Position: 1,
			},
			expected: map[string]interface{}{"url": "https://example.com/image.jpg", "alt": "Test image", "title": "Image title"},
		},
		{
			name:     "image info minimal",
			data:     html.ImageInfo{URL: "https://example.com/minimal.jpg"},
			expected: map[string]interface{}{"url": "https://example.com/minimal.jpg"},
		},
		{
			name: "link info full",
			data: html.LinkInfo{
				URL: "https://example.com", Text: "Example", Title: "Example site",
				IsExternal: true, IsNoFollow: true,
			},
			expected: map[string]interface{}{"url": "https://example.com", "text": "Example", "is_external": true},
		},
		{
			name:     "link info minimal",
			data:     html.LinkInfo{URL: "https://example.com/minimal"},
			expected: map[string]interface{}{"url": "https://example.com/minimal"},
		},
		{
			name:     "video info full",
			data:     html.VideoInfo{URL: "https://example.com/video.mp4", Type: "video/mp4", Poster: "poster.jpg", Width: "640", Height: "480"},
			expected: map[string]interface{}{"url": "https://example.com/video.mp4", "type": "video/mp4"},
		},
		{
			name:     "video info minimal",
			data:     html.VideoInfo{URL: "https://example.com/minimal.mp4"},
			expected: map[string]interface{}{"url": "https://example.com/minimal.mp4"},
		},
		{
			name:     "audio info full",
			data:     html.AudioInfo{URL: "https://example.com/audio.mp3", Type: "audio/mp3"},
			expected: map[string]interface{}{"url": "https://example.com/audio.mp3", "type": "audio/mp3"},
		},
		{
			name:     "audio info minimal",
			data:     html.AudioInfo{URL: "https://example.com/minimal.mp3"},
			expected: map[string]interface{}{"url": "https://example.com/minimal.mp3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonData, err := json.Marshal(tt.data)
			if err != nil {
				t.Fatalf("json.Marshal() failed: %v", err)
			}

			var result map[string]interface{}
			if err := json.Unmarshal(jsonData, &result); err != nil {
				t.Fatalf("json.Unmarshal() failed: %v", err)
			}

			for key, expectedValue := range tt.expected {
				actualValue, ok := result[key]
				if !ok {
					t.Errorf("Missing expected field: %s", key)
					continue
				}
				if actualValue != expectedValue {
					t.Errorf("Field %s = %v, want %v", key, actualValue, expectedValue)
				}
			}
		})
	}
}

// TestOutputWrappers_ConfigErrors drives the two shared error branches that all
// package-level ExtractToMarkdown*/ExtractToJSON* convenience wrappers funnel
// through:
//
//  1. resolveConfig rejecting >=2 variadic configs (html.ErrMultipleConfigs) —
//     the "multiple configs" subtests. Covers resolveConfig's default branch and
//     each wrapper's `if err != nil` early return.
//  2. withProcessor failing when New(cfg) rejects an invalid single config —
//     the "invalid config" subtests (the New(cfg) error path). A negative
//     MaxInputSize is rejected by Config.Validate, so the processor is never
//     built.
//
// Both paths return before any I/O or context work, so the file path passed to
// the *FromFile variants need not exist.
func TestOutputWrappers_ConfigErrors(t *testing.T) {
	t.Parallel()

	valid := html.DefaultConfig()
	invalid := html.DefaultConfig()
	invalid.MaxInputSize = -1 // Config.Validate rejects this
	ctx := context.Background()
	htmlBytes := []byte("<p>x</p>")

	wrappers := []struct {
		name       string
		multi      func() error // passes two configs -> ErrMultipleConfigs
		oneInvalid func() error // passes one invalid config -> New() failure
	}{
		{"ExtractToMarkdown", func() error {
			_, err := html.ExtractToMarkdown(htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdown(htmlBytes, invalid)
			return err
		}},
		{"ExtractToMarkdownFromFile", func() error {
			_, err := html.ExtractToMarkdownFromFile("does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdownFromFile("does-not-exist.html", invalid)
			return err
		}},
		{"ExtractToJSON", func() error {
			_, err := html.ExtractToJSON(htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSON(htmlBytes, invalid)
			return err
		}},
		{"ExtractToJSONFromFile", func() error {
			_, err := html.ExtractToJSONFromFile("does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSONFromFile("does-not-exist.html", invalid)
			return err
		}},
		{"ExtractToMarkdownWithContext", func() error {
			_, err := html.ExtractToMarkdownWithContext(ctx, htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdownWithContext(ctx, htmlBytes, invalid)
			return err
		}},
		{"ExtractToMarkdownFromFileWithContext", func() error {
			_, err := html.ExtractToMarkdownFromFileWithContext(ctx, "does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdownFromFileWithContext(ctx, "does-not-exist.html", invalid)
			return err
		}},
		{"ExtractToJSONWithContext", func() error {
			_, err := html.ExtractToJSONWithContext(ctx, htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSONWithContext(ctx, htmlBytes, invalid)
			return err
		}},
		{"ExtractToJSONFromFileWithContext", func() error {
			_, err := html.ExtractToJSONFromFileWithContext(ctx, "does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSONFromFileWithContext(ctx, "does-not-exist.html", invalid)
			return err
		}},
	}

	for _, w := range wrappers {
		t.Run(w.name+"/multiple configs", func(t *testing.T) {
			t.Parallel()
			if err := w.multi(); err == nil {
				t.Errorf("%s with two configs: expected ErrMultipleConfigs, got nil", w.name)
			} else if !errors.Is(err, html.ErrMultipleConfigs) {
				t.Errorf("%s with two configs: expected ErrMultipleConfigs, got %v", w.name, err)
			}
		})
		t.Run(w.name+"/invalid config", func(t *testing.T) {
			t.Parallel()
			if err := w.oneInvalid(); err == nil {
				t.Errorf("%s with invalid config: expected validation error, got nil", w.name)
			}
		})
	}
}

// TestProcessorOutputMethod_ContextError covers the error-return branches of the
// *Processor output methods that wrap ExtractWithContext. An already-canceled
// context makes the underlying extraction return ctx.Err() before doing any
// work, exercising each method's `if err != nil { return ..., err }` path
// (output.go) that the happy-path tests never reach.
func TestProcessorOutputMethod_ContextError(t *testing.T) {
	t.Parallel()

	p := testutil.NewTestProcessor(t)

	htmlBytes := []byte("<html><body><p>content</p></body></html>")

	// Each method must propagate the context error and return a zero result.
	t.Run("ExtractToMarkdownWithContext", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		md, err := p.ExtractToMarkdownWithContext(ctx, htmlBytes)
		if err == nil {
			t.Fatal("expected context error, got nil")
		}
		if md != "" {
			t.Errorf("expected empty markdown on error, got %q", md)
		}
	})

	t.Run("ExtractToJSONWithContext", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		jsonData, err := p.ExtractToJSONWithContext(ctx, htmlBytes)
		if err == nil {
			t.Fatal("expected context error, got nil")
		}
		if jsonData != nil {
			t.Errorf("expected nil JSON on error, got %d bytes", len(jsonData))
		}
	})
}

// TestProcessorOutputWithContext_HappyPath covers the non-error branches of
// extractWithFormatsWithContext and extractFromFileWithFormatsWithContext
// (both at 66.7%) by calling the context-aware output methods on a valid
// processor with an active context.
func TestProcessorOutputWithContext_HappyPath(t *testing.T) {
	t.Parallel()

	p := testutil.NewTestProcessor(t)
	ctx := context.Background()
	htmlBytes := []byte("<html><body><h1>Title</h1><p>Content</p></body></html>")

	t.Run("ExtractToMarkdownWithContext happy path", func(t *testing.T) {
		t.Parallel()

		md, err := p.ExtractToMarkdownWithContext(ctx, htmlBytes)
		if err != nil {
			t.Fatalf("ExtractToMarkdownWithContext() failed: %v", err)
		}
		if md == "" {
			t.Error("expected non-empty markdown")
		}
	})

	t.Run("ExtractToJSONWithContext happy path", func(t *testing.T) {
		t.Parallel()

		data, err := p.ExtractToJSONWithContext(ctx, htmlBytes)
		if err != nil {
			t.Fatalf("ExtractToJSONWithContext() failed: %v", err)
		}
		if len(data) == 0 {
			t.Error("expected non-empty JSON")
		}
	})

	t.Run("ExtractToMarkdownFromFileWithContext happy path", func(t *testing.T) {
		t.Parallel()

		tmpFile := testutil.CreateTempHTML(t, "<html><body><h1>File</h1><p>Content</p></body></html>")
		md, err := p.ExtractToMarkdownFromFileWithContext(ctx, tmpFile)
		if err != nil {
			t.Fatalf("ExtractToMarkdownFromFileWithContext() failed: %v", err)
		}
		if md == "" {
			t.Error("expected non-empty markdown")
		}
	})

	t.Run("ExtractToJSONFromFileWithContext happy path", func(t *testing.T) {
		t.Parallel()

		tmpFile := testutil.CreateTempHTML(t, "<html><body><h1>File</h1><p>Content</p></body></html>")
		data, err := p.ExtractToJSONFromFileWithContext(ctx, tmpFile)
		if err != nil {
			t.Fatalf("ExtractToJSONFromFileWithContext() failed: %v", err)
		}
		if len(data) == 0 {
			t.Error("expected non-empty JSON")
		}
	})
}

// TestProcessorOutputMethodsAfterClose pins the closed-processor guard of the
// context-aware output methods and their FromFile variants (output.go
// extractWithFormatsWithContext / extractFromFileWithFormatsWithContext): every
// one must return ErrProcessorClosed, never panic or do I/O.
func TestProcessorOutputMethodsAfterClose(t *testing.T) {
	t.Parallel()

	p := testutil.NewTestProcessor(t)
	if err := p.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	htmlBytes := []byte("<html><body><p>content</p></body></html>")
	tmpFile := testutil.CreateTempHTML(t, "<html><body><p>file</p></body></html>")
	ctx := context.Background()

	tests := []struct {
		name string
		call func() error
	}{
		{"ExtractToMarkdownWithContext", func() error {
			md, err := p.ExtractToMarkdownWithContext(ctx, htmlBytes)
			if md != "" {
				t.Errorf("markdown = %q, want empty", md)
			}
			return err
		}},
		{"ExtractToJSONWithContext", func() error {
			data, err := p.ExtractToJSONWithContext(ctx, htmlBytes)
			if data != nil {
				t.Errorf("json = %d bytes, want nil", len(data))
			}
			return err
		}},
		{"ExtractToMarkdownFromFileWithContext", func() error {
			md, err := p.ExtractToMarkdownFromFileWithContext(ctx, tmpFile)
			if md != "" {
				t.Errorf("markdown = %q, want empty", md)
			}
			return err
		}},
		{"ExtractToJSONFromFileWithContext", func() error {
			data, err := p.ExtractToJSONFromFileWithContext(ctx, tmpFile)
			if data != nil {
				t.Errorf("json = %d bytes, want nil", len(data))
			}
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.call(); !errors.Is(err, html.ErrProcessorClosed) {
				t.Errorf("expected ErrProcessorClosed, got %v", err)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Package-level output wrappers with context (from the dissolved boundary_test.go)
// ---------------------------------------------------------------------------

// TestPackageLevelOutputWithContext covers the WithContext entry points of the
// output-format family.
func TestPackageLevelOutputWithContext(t *testing.T) {
	t.Parallel()

	t.Run("ExtractToMarkdownWithContext", func(t *testing.T) {
		md, err := html.ExtractToMarkdownWithContext(context.Background(), []byte(testutil.BoundaryTestHTML))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if md == "" {
			t.Error("expected non-empty markdown")
		}
	})

	t.Run("ExtractToMarkdownFromFileWithContext", func(t *testing.T) {
		tmpFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)

		md, err := html.ExtractToMarkdownFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if md == "" {
			t.Error("expected non-empty markdown")
		}
	})

	t.Run("ExtractToJSONWithContext", func(t *testing.T) {
		jsonData, err := html.ExtractToJSONWithContext(context.Background(), []byte(testutil.BoundaryTestHTML))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(jsonData) == 0 {
			t.Error("expected non-empty JSON")
		}
	})

	t.Run("ExtractToJSONFromFileWithContext", func(t *testing.T) {
		tmpFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)

		jsonData, err := html.ExtractToJSONFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(jsonData) == 0 {
			t.Error("expected non-empty JSON")
		}
	})
}

// ============================================================================
// Markdown-Output Audit Forwarding Regression (merged from regressions_test.go)
// ============================================================================

func TestExtractToMarkdownForwardsAudit(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.Audit.Enabled = true
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	_, err = p.ExtractToMarkdown([]byte(`<html><body><p>hi</p><script>evil()</script></body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	var sawBlockedTag bool
	for _, e := range p.GetAuditLog() {
		if e.EventType == html.AuditEventBlockedTag && e.Tag == "script" {
			sawBlockedTag = true
		}
	}
	if !sawBlockedTag {
		t.Error("ExtractToMarkdown sanitize events missing from GetAuditLog (audit blind spot)")
	}

	stats := p.GetStatistics()
	if stats.TotalProcessed == 0 {
		t.Error("ExtractToMarkdown run not reflected in GetStatistics")
	}

	// And the plain Extract path still audits, so coverage is now uniform.
	p.ClearAuditLog()
	if _, err := p.Extract([]byte(`<html><body><p>x</p><script>evil()</script></body></html>`)); err != nil {
		t.Fatal(err)
	}
	sawBlockedTag = false
	for _, e := range p.GetAuditLog() {
		if e.EventType == html.AuditEventBlockedTag && strings.EqualFold(e.Tag, "script") {
			sawBlockedTag = true
		}
	}
	if !sawBlockedTag {
		t.Error("Extract sanitize events missing from GetAuditLog")
	}
}

// ============================================================================
// Malformed Inline-Token Boundary (imageTokenEnd branches)
// ============================================================================

// TestExtractToMarkdownMalformedImageTokens pins imageTokenEnd's rejection of
// every malformed [IMAGE:…] shape: page text that merely looks like a token
// must pass through literally — never swallowed, never half-stripped — while
// the scanner still consumes well-formed tokens emitted by the extraction pass.
func TestExtractToMarkdownMalformedImageTokens(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.InlineImageFormat = "markdown"
	cfg.InlineLinkFormat = "markdown"
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// The real image yields a well-formed token that becomes markdown; the
	// four malformed shapes are literal body text that must survive verbatim.
	res, err := p.Extract([]byte(`<html><body>
<p>Real <img src="/pic.png" alt="Pic"> image.</p>
<p>Fake [IMAGE:x] and [IMAGE:12] and [IMAGE:] and [IMAGE:12abc] endings.</p>
</body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(res.Text, "![Pic](/pic.png)") {
		t.Errorf("well-formed image token not formatted: %q", res.Text)
	}
	for _, literal := range []string{"[IMAGE:x]", "[IMAGE:12]", "[IMAGE:]", "[IMAGE:12abc]"} {
		if !strings.Contains(res.Text, literal) {
			t.Errorf("malformed token %q was mangled or dropped: %q", literal, res.Text)
		}
	}
}

// TestExtractToMarkdownOrphanImageToken pins imageByPosition's fallback scan:
// a rejected image still consumes its [IMAGE:n] position, so a well-formed
// token whose entry is absent from Result.Images must collapse to nothing —
// never substitute a neighboring image.
func TestExtractToMarkdownOrphanImageToken(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.InlineImageFormat = "markdown"
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// The javascript: image consumes position 1 but is not collected, so the
	// [IMAGE:1] token it emitted is orphaned; the real image is position 2.
	res, err := p.Extract([]byte(`<html><body>
<p><img src="javascript:alert(1)" alt="Evil"> <img src="/real.png" alt="Real"></p>
</body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "Evil") {
		t.Errorf("orphan token substituted the rejected image: %q", res.Text)
	}
	if !strings.Contains(res.Text, "![Real](/real.png)") {
		t.Errorf("real image markdown missing: %q", res.Text)
	}
}

// ---------------------------------------------------------------------------
// Package-level WithContext wrappers (moved from layer_equivalence_test.go,
// whose subject is package-vs-processor equivalence)
// ---------------------------------------------------------------------------

// TestPackageLevelWithContextFunctions covers the package-level Extract family
// WithContext entry points' happy paths (the cancelled-context error contract
// for every entry point is table-driven in layer_equivalence_test.go's
// TestPublicAPIPreCancelledContext).
func TestPackageLevelWithContextFunctions(t *testing.T) {
	t.Parallel()

	t.Run("ExtractWithContext", func(t *testing.T) {
		result, err := html.ExtractWithContext(context.Background(), []byte(testutil.BoundaryTestHTML))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Title != "Boundary Test" {
			t.Errorf("Title = %q, want 'Boundary Test'", result.Title)
		}
	})

	t.Run("ExtractTextWithContext", func(t *testing.T) {
		text, err := html.ExtractTextWithContext(context.Background(), []byte(testutil.BoundaryTestHTML))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if text == "" {
			t.Error("expected non-empty text")
		}
	})

	t.Run("ExtractFromFileWithContext", func(t *testing.T) {
		tmpFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)

		result, err := html.ExtractFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Title != "Boundary Test" {
			t.Errorf("Title = %q, want 'Boundary Test'", result.Title)
		}
	})

	t.Run("ExtractTextFromFileWithContext", func(t *testing.T) {
		tmpFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)

		text, err := html.ExtractTextFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if text == "" {
			t.Error("expected non-empty text")
		}
	})
}

// TestExtractTextFromFileWithContextProcessor covers the Processor-method
// variant of ExtractTextFromFileWithContext on both its happy and error paths.
func TestExtractTextFromFileWithContextProcessor(t *testing.T) {
	t.Parallel()

	t.Run("valid file", func(t *testing.T) {
		t.Parallel()
		p, err := html.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		tmpFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)
		text, err := p.ExtractTextFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if text == "" {
			t.Error("expected non-empty text")
		}
	})

	t.Run("non-existent file", func(t *testing.T) {
		t.Parallel()
		p, err := html.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		_, err = p.ExtractTextFromFileWithContext(context.Background(), "nonexistent.html")
		if err == nil {
			t.Error("expected error for non-existent file")
		}
	})
}
