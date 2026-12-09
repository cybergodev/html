package internal

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/cybergodev/html/internal/table"
)

func TestWalkNodes(t *testing.T) {
	t.Parallel()

	doc, _ := html.Parse(strings.NewReader(`<html><body><p>Test</p></body></html>`))

	visited := map[string]bool{}
	WalkNodes(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode {
			visited[n.Data] = true
		}
		return true
	})

	for _, want := range []string{"html", "head", "body", "p"} {
		if !visited[want] {
			t.Errorf("WalkNodes() never visited <%s>; visited=%v", want, visited)
		}
	}
}

func TestWalkNodesEarlyStop(t *testing.T) {
	t.Parallel()

	doc, _ := html.Parse(strings.NewReader(`<html><body><p>Test</p></body></html>`))

	count := 0
	WalkNodes(doc, func(n *html.Node) bool {
		count++
		return count < 2 // Stop after 2 nodes
	})

	if count != 2 {
		t.Errorf("WalkNodes() visited %d nodes, want 2", count)
	}
}

func TestWalkNodesNil(t *testing.T) {
	t.Parallel()

	// Should not panic
	WalkNodes(nil, func(n *html.Node) bool {
		t.Error("Should not visit nodes when root is nil")
		return true
	})
}

func TestFindElementByTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		html    string
		tag     string
		wantNil bool
	}{
		{
			name:    "find title",
			html:    `<html><head><title>Test</title></head></html>`,
			tag:     "title",
			wantNil: false,
		},
		{
			name:    "find body",
			html:    `<html><body><p>Test</p></body></html>`,
			tag:     "body",
			wantNil: false,
		},
		{
			name:    "tag not found",
			html:    `<html><body><p>Test</p></body></html>`,
			tag:     "article",
			wantNil: true,
		},
		{
			name:    "nil document",
			html:    "",
			tag:     "p",
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var doc *html.Node
			if tt.html != "" {
				doc, _ = html.Parse(strings.NewReader(tt.html))
			}

			result := FindElementByTag(doc, tt.tag)

			if tt.wantNil && result != nil {
				t.Errorf("FindElementByTag() = %v, want nil", result)
			}
			if !tt.wantNil && result == nil {
				t.Errorf("FindElementByTag() = nil, want non-nil")
			}
			if result != nil && result.Data != tt.tag {
				t.Errorf("FindElementByTag() found %q, want %q", result.Data, tt.tag)
			}
		})
	}
}

func TestGetTextContent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		want string
	}{
		{
			name: "simple text",
			html: `<p>Hello World</p>`,
			want: "Hello World",
		},
		{
			name: "nested text",
			html: `<div><p>Hello <strong>World</strong></p></div>`,
			want: "Hello World",
		},
		{
			name: "empty",
			html: `<p></p>`,
			want: "",
		},
		{
			name: "whitespace only",
			html: `<p>   </p>`,
			want: "",
		},
		{
			name: "inline elements without space",
			html: `<span>F-<a href="#">2</a></span>`,
			want: "F-2",
		},
		{
			name: "inline elements with space in HTML",
			html: `<span>F- <a href="#">2</a></span>`,
			want: "F- 2",
		},
		{
			name: "nested span without space",
			html: `<div><span>Hello</span><span>World</span></div>`,
			want: "HelloWorld",
		},
		{
			name: "nested span with space in HTML",
			html: `<div><span>Hello</span> <span>World</span></div>`,
			want: "Hello World",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			result := GetTextContent(doc)

			if result != tt.want {
				t.Errorf("GetTextContent() = %q, want %q", result, tt.want)
			}
		})
	}
}

func TestGetTextContentNil(t *testing.T) {
	t.Parallel()

	result := GetTextContent(nil)
	if result != "" {
		t.Errorf("GetTextContent(nil) = %q, want empty string", result)
	}
}

func TestCleanText(t *testing.T) {
	t.Parallel()

	t.Run("without regex", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
			want  string
		}{
			{
				// Entities pass through: the HTML parser already decoded them
				// once, and re-decoding here would strip a second escape level.
				name:  "HTML entities passthrough",
				input: "&lt;html&gt; &amp;",
				want:  "&lt;html&gt; &amp;",
			},
			{
				name:  "empty",
				input: "",
				want:  "",
			},
			{
				name:  "simple text",
				input: "Hello World",
				want:  "Hello World",
			},
			{
				name:  "newlines preserved",
				input: "Line1\nLine2",
				want:  "Line1\nLine2",
			},
			{
				// Fast-path consistency (from p2_regression_test.go): trailing
				// blanks are trimmed on both the fast and the regex path, while
				// leading spaces are indent and preserved by both.
				name:  "trailing space trimmed",
				input: "hello ",
				want:  "hello",
			},
			{
				name:  "trailing tab trimmed",
				input: "hello\t",
				want:  "hello",
			},
			{
				name:  "leading spaces kept as indent",
				input: "  hello",
				want:  "  hello",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				result := CleanText(tt.input)
				if result != tt.want {
					t.Errorf("CleanText() = %q, want %q", result, tt.want)
				}
			})
		}
	})

	t.Run("with regex", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
			want  string
		}{
			{
				name:  "multiple spaces",
				input: "Hello    World",
				want:  "Hello World",
			},
			{
				name:  "tabs and spaces",
				input: "Hello\t\t\tWorld",
				want:  "Hello World",
			},
			{
				name:  "mixed whitespace",
				input: "Hello  \t  \n  World",
				want:  "Hello\n  World", // Updated: preserve leading indentation
			},
			{
				name:  "leading spaces",
				input: "    Hello",
				want:  "    Hello", // Updated: preserve leading indentation for document hierarchy
			},
			{
				name:  "trailing spaces",
				input: "Hello    ",
				want:  "Hello",
			},
			{
				name:  "multiple newlines collapsed to one blank line",
				input: "Line1\n\n\nLine2",
				want:  "Line1\n\nLine2", // Preserves paragraph spacing with one blank line
			},
			{
				name:  "only whitespace",
				input: "     ",
				want:  "",
			},
			{
				name:  "unicode characters",
				input: "Hello   世界   Test",
				want:  "Hello 世界 Test",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				result := CleanText(tt.input)
				if result != tt.want {
					t.Errorf("CleanText() = %q, want %q", result, tt.want)
				}
			})
		}
	})

	t.Run("edge cases", func(t *testing.T) {
		t.Run("very long text", func(t *testing.T) {
			longText := strings.Repeat("word ", 10000)
			result := CleanText(longText)
			if len(result) == 0 {
				t.Error("CleanText() should handle long text")
			}
		})

		t.Run("special characters", func(t *testing.T) {
			input := "Test   @#$%   Special"
			result := CleanText(input)
			if !strings.Contains(result, "@#$%") {
				t.Error("CleanText() should preserve special chars")
			}
		})
	})
}

func TestIsExternalURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url  string
		want bool
	}{
		{"http://example.com", true},
		{"https://example.com", true},
		{"//example.com", true},
		{"/page.html", false},
		{"page.html", false},
		{"#anchor", false},
		{"", false},
		// Scheme matching is case-insensitive (rows from the former
		// TestIsExternalURL_CaseInsensitiveScheme in url_test.go).
		{"HTTP://example.com", true},
		{"Http://example.com", true},
		{"HTTPS://example.com", true},
		{"hTtPs://example.com", true},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			result := IsExternalURL(tt.url)
			if result != tt.want {
				t.Errorf("IsExternalURL(%q) = %v, want %v", tt.url, result, tt.want)
			}
		})
	}
}

// Tests for non-breaking space handling in helper functions
// These tests verify that &nbsp;, &#160;, and &#xa0; are properly converted to regular spaces

func BenchmarkGetTextContent(b *testing.B) {
	doc, _ := html.Parse(strings.NewReader(`<html><body><p>Hello World</p><p>More text</p></body></html>`))

	b.ResetTimer()
	for b.Loop() {
		GetTextContent(doc)
	}
}

func BenchmarkCleanText(b *testing.B) {
	text := "Hello    World\n\nWith   multiple   spaces"

	for b.Loop() {
		CleanText(text)
	}
}

// Benchmarks for performance optimizations

func BenchmarkCleanTextEarlyExit(b *testing.B) {
	tests := []struct {
		name string
		text string
	}{
		{"CleanText", "This is clean text without special characters"},
		{"WithNewlines", "Line1\nLine2\nLine3"},
		{"WithMultipleSpaces", "Text  with   multiple    spaces"},
		{"WithNBSP", "Text\u00a0with\u00a0NBSP"},
		{"ComplexText", "Line1\n  Text  with   spaces\u00a0and NBSP"},
		{"LargeCleanText", strings.Repeat("Clean text ", 100)},
	}
	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				CleanText(tt.text)
			}
		})
	}
}

// ============================================================================
// IsValidURL Tests
// ============================================================================

func TestIsValidURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		url      string
		expected bool
	}{
		// Valid URLs
		{"simple path", "/path/to/resource", true},
		{"relative path", "image.jpg", true},
		{"http URL", "http://example.com", true},
		{"https URL", "https://example.com/path", true},
		{"URL with query", "/path?query=value", true},
		{"URL with fragment", "/path#section", true},
		{"data URL small", "data:image/png;base64,SGVsbG8=", true},
		{"protocol relative", "//example.com/path", true},
		{"URL with port", "http://example.com:8080/path", true},
		{"dot relative path", "./image.png", true},

		// Invalid URLs
		{"empty string", "", false},
		{"URL with newline", "http://example.com\nmalicious", false},
		{"URL with tab", "http://example.com\tmalicious", false},
		{"URL with control char", "http://example.com\x00malicious", false},
		{"URL with angle bracket", "http://example.com<script>", false},
		{"URL with quote", "http://example.com'onclick", false},
		{"URL with double quote", "http://example.com\"onclick", false},

		// Edge cases
		{"very long URL over limit", strings.Repeat("a", maxURLLength+1), false},
		{"URL at max length", strings.Repeat("a", maxURLLength), true},
		{"data URL too long", "data:text/plain;base64," + strings.Repeat("A", maxDataURILength+1), false},
		{"data URL with invalid char", "data:text/plain;base64,\x00invalid", false},
		// data: URLs are exempt from the flat maxURLLength gate and bounded by
		// maxDataURILength instead (C-2): a base64 image between the two
		// ceilings is valid — before the exemption every real inline image
		// died at the gate while the DOM sanitizer kept it.
		{"data URL above maxURLLength within maxDataURILength", "data:image/png;base64," + strings.Repeat("A", maxURLLength), true},
		// The ceiling itself is inclusive (the +1 row above pins the reject
		// side of the same boundary).
		{"data URL at exactly maxDataURILength", "data:image/png;base64," + strings.Repeat("A", maxDataURILength-22), true},

		// Path traversal
		{"path traversal /../", "/../etc/passwd", false},
		{"path traversal ././", "././etc/passwd", false},
		// The backslash spellings: the '/' branch rejected them while the '.'
		// branch accepted "..\..." (one traversal intent, two answers).
		{"path traversal ../ backslash", "..\\etc\\passwd", false},
		{"path traversal .\\..\\ backslash", ".\\..\\etc\\passwd", false},
		// Current-directory backslash form stays accepted, mirroring "./file".
		{"current dir .\\file", ".\\file.html", true},
		// The '/' branch's pre-existing rule also rejects "/./…" (url[2]=='/');
		// pinned here so widening either branch is a conscious change.
		{"current dir /./file", "/./file.html", false},
		{"protocol relative dangerous", "//javascript:alert(1)", false},
		{"protocol relative vbscript", "//vbscript:alert(1)", false},
		{"protocol relative file", "//file:///etc/passwd", false},
		// Whitespace-disguised protocol-relative schemes are owned by the
		// containsDangerousScheme gate, not the former "//" block (M-3).
		{"protocol relative javascript with space", "// javascript:alert(1)", false},

		// Dangerous schemes are now rejected (defense-in-depth: these reach
		// IsValidURL via the non-sanitizing ExtractAllLinks path and the
		// raw-HTML media scan, which bypass the DOM sanitizer).
		{"javascript URL", "javascript:alert(1)", false},
		{"vbscript URL", "vbscript:msgbox(1)", false},
		{"file URL", "file:///etc/passwd", false},
		// Disguised dangerous schemes — mirrors the sanitizer's bypass cases.
		{"javascript with leading C0", "\x01javascript:alert(1)", false},
		{"javascript with leading space", " javascript:alert(1)", false},
		{"javascript split by tab", "java\tscript:alert(1)", false},
		{"javascript uppercase", "JaVaScRiPt:alert(1)", false},
		{"javascript disguised by .mp4 suffix", "javascript:alert(1).mp4", false},
		// Schemes that merely contain the substring are NOT rejected.
		{"https path containing javascript", "https://example.com/javascript-tutorial", true},
		{"relative file named javascript", "javascript", true},

		{"anchor only (not accepted)", "#section", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsValidURL(tt.url)
			if result != tt.expected {
				t.Errorf("IsValidURL(%q) = %v, want %v", tt.url, result, tt.expected)
			}
		})
	}
}

func TestIsValidURLDataURIs(t *testing.T) {
	t.Parallel()

	t.Run("valid data URIs", func(t *testing.T) {
		validDataURIs := []string{
			"data:image/png,Hello",
			"data:image/png;base64,iVBORw0KGgo=",
		}

		for _, uri := range validDataURIs {
			if !IsValidURL(uri) {
				t.Errorf("IsValidURL(%q) should be true", uri)
			}
		}
	})

	t.Run("invalid data URIs", func(t *testing.T) {
		invalidDataURIs := []string{
			"data:text/html,<script>alert(1)</script>", // contains < and >
			"data:text/plain,\x01",                     // control character
			"data:text/html,<h1>Hello</h1>",            // contains < and >
			"data:image/svg+xml,<svg></svg>",           // contains < and >
			// Non-whitelisted media types are rejected even when the charset
			// scan alone would pass — IsValidURL enforces the sanitizer's
			// safeMediaTypes policy (svg/text execute when rendered).
			"data:image/svg+xml,%3Csvg%20onload%3Dalert(1)%3E", // percent-encoded SVG, no raw <>"'
			"data:text/html,%3Cscript%3Ealert(1)%3C/script%3E", // percent-encoded HTML
			"data:text/plain,Hello",                            // not in safeMediaTypes
			"data:text/css;base64,Ym9keXt9",                    // not in safeMediaTypes
			"data:,Hello",                                      // missing media type
			"data:;base64,SGVsbG8=",                            // missing media type
			"data:image/png;base64SGVsbG8=",                    // no comma — malformed
		}

		for _, uri := range invalidDataURIs {
			if IsValidURL(uri) {
				t.Errorf("IsValidURL(%q) should be false", uri)
			}
		}
	})
}

func BenchmarkIsValidURL(b *testing.B) {
	tests := []struct {
		name string
		url  string
	}{
		{"simple path", "/path/to/file.html"},
		{"https URL", "https://example.com/path/to/resource"},
		{"data URI", "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAAB"},
		{"long URL", "https://example.com/" + strings.Repeat("path/", 50)},
	}

	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				IsValidURL(tt.url)
			}
		})
	}
}

func TestGetIndentLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		padding int
		want    int
	}{
		{"zero", 0, 0},
		{"boundary 18 stays level 0", 18, 0},
		{"boundary 19 promotes to level 1", 19, 1},
		{"boundary 40 stays level 1", 40, 1},
		{"boundary 41 promotes to level 2", 41, 2},
		{"boundary 80 stays level 2", 80, 2},
		{"boundary 81 promotes to level 3", 81, 3},
		{"deep indent caps at level 3", 200, 3},
		{"negative clamps to level 0", -5, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := getIndentLevel(tt.padding); got != tt.want {
				t.Errorf("getIndentLevel(%d) = %d, want %d", tt.padding, got, tt.want)
			}
		})
	}
}

func TestGetListPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		padding int
		want    string
	}{
		{"root level no prefix", 0, ""},
		{"level 1 two-space indent", 19, "  - "},
		{"level 2 four-space indent", 41, "    - "},
		{"level 3 six-space indent", 81, "      - "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := getListPrefix(tt.padding); got != tt.want {
				t.Errorf("getListPrefix(%d) = %q, want %q", tt.padding, got, tt.want)
			}
		})
	}
}

// TestExtractPaddingLeft covers nil/non-element rejection, missing/empty style,
// no padding-left rule, and integer parsing with truncation.
func TestExtractPaddingLeft(t *testing.T) {
	t.Parallel()

	styled := func(style string) *html.Node {
		return &html.Node{
			Type: html.ElementNode,
			Data: "li",
			Attr: []html.Attribute{{Key: "style", Val: style}},
		}
	}

	tests := []struct {
		name string
		node *html.Node
		want int
	}{
		{"nil node", nil, 0},
		{"text node", &html.Node{Type: html.TextNode, Data: "x"}, 0},
		{"element no attrs", &html.Node{Type: html.ElementNode, Data: "p"}, 0},
		{"empty style", styled(""), 0},
		{"style without padding-left", styled("color: red"), 0},
		{"padding-left 40pt", styled("padding-left: 40pt"), 40},
		{"padding-left truncates decimal", styled("padding-left: 18.9pt"), 18},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := extractPaddingLeft(tt.node); got != tt.want {
				t.Errorf("extractPaddingLeft() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestNormalizeText covers the empty fast path, the no-modification fast path,
// the ampersand-only delegation path, and the combined NBSP/newline/entity path.
func TestNormalizeText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"no modification", "hello world", "hello world"},
		{"newline to space", "line1\nline2", "line1 line2"},
		{"carriage return dropped", "a\rb", "ab"},
		{"cr lf pair", "a\r\nb", "a b"},
		{"nbsp to space", "a\u00a0b", "a b"},
		{"ampersand passthrough", "a&amp;b", "a&amp;b"},
		{"combined entity and newline", "x&amp;\ny", "x&amp; y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := normalizeText(tt.in); got != tt.want {
				t.Errorf("normalizeText(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestIsValidURL_HTTPSchemeCaseInsensitive verifies IsValidURL accepts
// uppercase/mixed-case http(s) schemes (RFC 3986 §3.1).
func TestIsValidURL_HTTPSchemeCaseInsensitive(t *testing.T) {
	t.Parallel()
	valid := []string{
		"http://example.com",
		"HTTP://example.com",
		"Https://example.com/path",
		"HTTPS://example.com",
	}
	for _, u := range valid {
		if !IsValidURL(u) {
			t.Errorf("IsValidURL(%q) = false, want true (scheme is case-insensitive)", u)
		}
	}
}

// TestCleanTextClassificationRewrite pins the equivalence seams of the
// vectorized classification scan: each flag's trigger shapes and, critically,
// the NBSP→space rewrite creating a NEW adjacent-space pair that the per-line
// compression pass must still collapse (anyCompressible re-evaluation).
func TestCleanTextClassificationRewrite(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, in, want string }{
		{"nbsp alone", "a\u00a0b", "a b"},
		{"nbsp then space becomes a pair", "x\u00a0 y", "x y"},
		{"space then nbsp becomes a pair", "x\u00a0 y", "x y"},
		{"nbsp across lines", "l1\n\u00a0\nl2", "l1\n\nl2"},
		{"ampersand only", "Tom & Jerry", "Tom & Jerry"},
		{"entity with newlines", "a &amp;\nb", "a &amp;\nb"},
		{"checkbox glyphs", "a☒b☐c☑d", "a[X]b[ ]c[X]d"},
		{"trailing space on sole line", "word  ", "word"},
		{"double space no newline", "a  b", "a b"},
		{"tab no newline", "a\tb", "a b"},
		{"entity passthrough", "A&amp;B", "A&amp;B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := CleanText(tt.in); got != tt.want {
				t.Errorf("CleanText(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
func TestGetTextContentSkipsScriptStyle(t *testing.T) {
	t.Parallel()

	doc, err := html.Parse(strings.NewReader(
		`<html><body><a href="x"><script>evil()</script>click me<noscript>noscript text</noscript></a></body></html>`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	a := FindElementByTag(doc, "a")
	if a == nil {
		t.Fatal("<a> not found")
	}
	if got := GetTextContent(a); got != "click me" {
		t.Errorf("GetTextContent = %q, want %q", got, "click me")
	}

	// Mixed content: text around a style block still joins per the source's
	// own whitespace (a space is emitted only where the source had one).
	doc2, err := html.Parse(strings.NewReader(
		`<html><body><a href="x">alpha <style>.s{}</style> beta</a></body></html>`))
	if err != nil {
		t.Fatalf("Parse(2): %v", err)
	}
	a2 := FindElementByTag(doc2, "a")
	if got := GetTextContent(a2); got != "alpha beta" {
		t.Errorf("GetTextContent(2) = %q, want %q", got, "alpha beta")
	}
}

// TestIsBoundaryChar pins the boundary character set at its edges — the
// digits-included set (menu3 must still match the "menu" pattern).
func TestIsBoundaryChar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		c    byte
		want bool
	}{
		{"standard hyphen", '-', true},
		{"standard underscore", '_', true},
		{"standard space", ' ', true},
		{"standard tab", '\t', true},
		{"standard digit", '3', true},
		{"standard letter is not a boundary", 'a', false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isBoundaryChar(tt.c); got != tt.want {
				t.Errorf("isBoundaryChar(%q) = %v, want %v", tt.c, got, tt.want)
			}
		})
	}
}

// TestHeadingMarker pins the ATX marker table: h1–h6 map to their '#'-run
// prefixes and every other tag maps to "" (blockListPrefix falls through to
// the padding heuristic for those).
func TestHeadingMarker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tag  string
		want string
	}{
		{"h1", "# "},
		{"h2", "## "},
		{"h3", "### "},
		{"h4", "#### "},
		{"h5", "##### "},
		{"h6", "###### "},
		{"p", ""},
		{"div", ""},
		{"", ""},
		{"H1", ""}, // case-sensitive: only lowercase tags come from the parser
	}
	for _, tt := range tests {
		if got := headingMarker(tt.tag); got != tt.want {
			t.Errorf("headingMarker(%q) = %q, want %q", tt.tag, got, tt.want)
		}
	}
}

// TestBlockListPrefixDispatch pins blockListPrefix's dispatch order: <li> and
// <dd> markers, heading markers, and the padding-left fallback, plus the
// nil/non-element guards.
func TestBlockListPrefixDispatch(t *testing.T) {
	t.Parallel()

	if got := blockListPrefix(nil); got != "" {
		t.Errorf("blockListPrefix(nil) = %q, want %q", got, "")
	}
	text := &html.Node{Type: html.TextNode, Data: "li"}
	if got := blockListPrefix(text); got != "" {
		t.Errorf("blockListPrefix(text node) = %q, want %q", got, "")
	}

	doc, err := html.Parse(strings.NewReader(`<body>
<ol><li class="second">two</li><li class="first">one</li></ol>
<ul><li class="uitem">bullet</li></ul>
<dl><dd class="def">definition</dd></dl>
<h2 class="head">Head</h2>
<div class="padded" style="padding-left:24pt">indented</div>
<div class="plain">plain</div>
</body>`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	cases := []struct {
		class string
		want  string
	}{
		{"second", "1. "},  // document-first <li> of the <ol>
		{"first", "2. "},   // ordinal counts preceding <li> siblings
		{"uitem", "- "},    // <ul> marker
		{"def", ": "},      // <dd> definition marker
		{"head", "## "},    // heading marker
		{"padded", "  - "}, // padding-left 24pt → level-1 heuristic (getListPrefix)
		{"plain", ""},      // no prefix applies
	}
	for _, tt := range cases {
		var node *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if node != nil {
				return false
			}
			if n.Type == html.ElementNode {
				for _, attr := range n.Attr {
					if attr.Key == "class" && attr.Val == tt.class {
						node = n
						return false
					}
				}
			}
			return true
		})
		if node == nil {
			t.Fatalf("no element with class %q", tt.class)
		}
		if got := blockListPrefix(node); got != tt.want {
			t.Errorf("blockListPrefix(%s) = %q, want %q", tt.class, got, tt.want)
		}
	}
}

// TestDefinitionPrefixNesting pins the <dd> marker's two-spaces-per-<dl>
// indentation.
func TestDefinitionPrefixNesting(t *testing.T) {
	t.Parallel()

	doc, err := html.Parse(strings.NewReader(`<body><dl><dl><dd class="deep">inner</dd></dl><dd class="shallow">outer</dd></dl><p class="notdd">x</p></body>`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	find := func(class string) *html.Node {
		var node *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if node != nil {
				return false
			}
			if n.Type == html.ElementNode {
				for _, attr := range n.Attr {
					if attr.Key == "class" && attr.Val == class {
						node = n
						return false
					}
				}
			}
			return true
		})
		return node
	}
	if got := definitionPrefix(find("shallow")); got != ": " {
		t.Errorf("definitionPrefix(one dl) = %q, want %q", got, ": ")
	}
	if got := definitionPrefix(find("deep")); got != "  : " {
		t.Errorf("definitionPrefix(nested dl) = %q, want %q", got, "  : ")
	}
	if got := definitionPrefix(find("notdd")); got != "" {
		t.Errorf("definitionPrefix(non-dd) = %q, want %q", got, "")
	}
	if got := definitionPrefix(nil); got != "" {
		t.Errorf("definitionPrefix(nil) = %q, want %q", got, "")
	}
}

// TestImgHasValidSrc pins the placeholder-lockstep guard: only an <img> whose
// src passes IsValidURL counts, mirroring parseImageNode's acceptance.
func TestImgHasValidSrc(t *testing.T) {
	t.Parallel()

	if imgHasValidSrc(nil) {
		t.Error("imgHasValidSrc(nil) = true, want false")
	}

	doc, err := html.Parse(strings.NewReader(`<body><img class="none" alt="a"><img class="empty" src=""><img class="frag" src="#anchor"><img class="ok" src="/pic.png"></body>`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := map[string]bool{"none": false, "empty": false, "frag": false, "ok": true}
	for class, wantVal := range want {
		var node *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if node != nil {
				return false
			}
			if n.Type == html.ElementNode && n.Data == "img" {
				for _, attr := range n.Attr {
					if attr.Key == "class" && attr.Val == class {
						node = n
						return false
					}
				}
			}
			return true
		})
		if node == nil {
			t.Fatalf("no <img class=%q>", class)
		}
		if got := imgHasValidSrc(node); got != wantVal {
			t.Errorf("imgHasValidSrc(%s) = %v, want %v", class, got, wantVal)
		}
	}
}

// ---------------------------------------------------------------------------
// Unsafe conversion helpers (from boundary_gaps_test.go)
// ---------------------------------------------------------------------------

// TestUnsafeConversionsEmpty pins the zero-length fast paths of the unsafe
// conversion helpers.
func TestUnsafeConversionsEmpty(t *testing.T) {
	t.Parallel()

	if got := BytesToString(nil); got != "" {
		t.Errorf("BytesToString(nil) = %q, want empty", got)
	}
	if got := BytesToString([]byte{}); got != "" {
		t.Errorf("BytesToString(empty) = %q, want empty", got)
	}
	// Round-trip on non-empty input.
	s := "héllo 世界"
	if got := BytesToString([]byte(s)); got != s {
		t.Errorf("BytesToString round-trip = %q, want %q", got, s)
	}
}

// ---------------------------------------------------------------------------
// TextContentLength equivalence oracle
// ---------------------------------------------------------------------------

// textLengthCorpus holds documents chosen to hit every branch where
// TextContentLength could drift from len(GetTextContent): NBSP folding, CR
// dropping, inter-node space insertion, whitespace-only text nodes, raw-text
// subtree skips, CJK/emoji multi-byte text, and nested inline spacing.
var textLengthCorpus = []string{
	// Compact article with links (inter-node space inside split text runs).
	`<html><body><article><h1>Title</h1><p>Paragraph with <a href="/x">a link</a> and text.</p></article></body></html>`,

	// Pretty-printed markup: whitespace-only text nodes everywhere, each
	// carrying newlines, tabs, and CRs the normalizer must fold.
	"<html>\r\n  <body>\r\n    <div>\n\t  <p>one</p>\n\n\n      <p>two</p>\n    </div>\r\n  </body>\n</html>",

	// NBSP in every position: interior, leading, trailing, doubled.
	"<p> lead</p><p>trail </p><p>a b  c</p><p>  </p>",

	// CR-only normalization triggers and CR+LF mixes.
	"<div>a\rb\nc\r\nd</div><span> e\r </span>",

	// Raw-text subtrees are skipped entirely (script/style/noscript).
	`<div>visible<script>evil() {};</script><style>.x{color:red}</style><noscript>hidden</noscript>after</div>`,

	// Table cells (single text child fast path) and a structure-only table.
	`<table><tr><td>a</td><td> b&nbsp;c </td></tr><tr><th>H</th><td>x y</td></tr></table>`,

	// CJK and emoji: multi-byte text where byte lengths matter, no spaces.
	`<p>第1段包含链接以及正文文字内容，中文之间没有空格。</p><p>😀🎉🌍 emoji</p>`,

	// Nested inline elements with significant spaces around them.
	`<a>alpha <b>beta</b> gamma</a><span>x <em>y</em> <strong>z</strong></span>`,

	// Empty and whitespace-edge shapes.
	`<p></p><p> </p><p>&nbsp;</p><div><span></span></div>`,

	// Head/meta content that metricsSkipTags-style logic might see.
	`<html><head><title> T </title><meta charset="utf-8"></head><body><svg>ignore</svg>text</body></html>`,
}

// TestTextContentLengthMatchesGetTextContent pins the equivalence contract of
// TextContentLength: for every node of every corpus document, the computed
// length must equal the length of the string GetTextContent actually builds.
// GetTextContent is the behavior-defining implementation; this test fails
// whenever the two drift apart.
func TestTextContentLengthMatchesGetTextContent(t *testing.T) {
	checked := 0
	for _, doc := range textLengthCorpus {
		root, err := html.Parse(strings.NewReader(doc))
		if err != nil {
			t.Fatalf("parse corpus doc %q: %v", doc, err)
		}
		WalkNodes(root, func(n *html.Node) bool {
			want := len(GetTextContent(n))
			if got := TextContentLength(n); got != want {
				t.Errorf("TextContentLength(%s %q) = %d, want len(GetTextContent) = %d",
					nodeKind(n), n.Data, got, want)
			}
			checked++
			return true
		})
	}
	if checked == 0 {
		t.Fatal("corpus produced no nodes")
	}
}

// TestTextContentLengthEmptyInput covers the nil/empty degenerate inputs,
// which WalkNodes cannot reach from a parsed document.
func TestTextContentLengthEmptyInput(t *testing.T) {
	if got := TextContentLength(nil); got != 0 {
		t.Errorf("TextContentLength(nil) = %d, want 0", got)
	}
	empty := &html.Node{Type: html.ElementNode, Data: "p"}
	if got := TextContentLength(empty); got != 0 {
		t.Errorf("TextContentLength(empty p) = %d, want 0", got)
	}
}

// TestTextContentHelpersSkipRawTextRoots pins the AD-002 fast-path fix: a
// bare <script>/<style>/<noscript> root must return ""/0 on EVERY path. The
// single-text-child fast path previously skipped the raw-text check the
// general path applies, so the same input returned its body through the fast
// path and "" through the general path — the divergence the general-path skip
// exists to prevent after the "evil()click" link-title leak. This is a direct
// behavioral assertion, not an equivalence check: the equivalence oracle
// cannot catch this class, because both functions shared the same faulty fast
// path and agreed with each other while both diverged from the skip contract.
func TestTextContentHelpersSkipRawTextRoots(t *testing.T) {
	for _, tt := range []struct{ doc, tag string }{
		// No normalization needed: hits the single-text-child fast path.
		{`<script>alert(1)</script>`, "script"},
		{`<style>.x{color:red}</style>`, "style"},
		{`<noscript>fallback</noscript>`, "noscript"},
		// Interior space forces textNeedsNormalization: hits the general path.
		{`<script>alert(1) more</script>`, "script"},
	} {
		root, err := html.Parse(strings.NewReader(tt.doc))
		if err != nil {
			t.Fatalf("parse %q: %v", tt.doc, err)
		}
		raw := FindElementByTag(root, tt.tag)
		if raw == nil {
			t.Fatalf("%q: %s element not found", tt.doc, tt.tag)
		}
		if got := GetTextContent(raw); got != "" {
			t.Errorf("GetTextContent(%q root) = %q, want \"\"", tt.doc, got)
		}
		if got := TextContentLength(raw); got != 0 {
			t.Errorf("TextContentLength(%q root) = %d, want 0", tt.doc, got)
		}
	}
}

// nodeKind labels a node for failure messages.
func nodeKind(n *html.Node) string {
	switch n.Type {
	case html.ElementNode:
		return "element"
	case html.TextNode:
		return "text"
	case html.DocumentNode:
		return "document"
	case html.CommentNode:
		return "comment"
	case html.DoctypeNode:
		return "doctype"
	default:
		return "other"
	}
}

// ============================================================================
// Entity Handling (merged from entity_test.go)
// ============================================================================

// TestComprehensiveHTMLEntityConversion is a comprehensive test that verifies
// all HTML entities are converted to their actual characters correctly.
func TestComprehensiveHTMLEntityConversion(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name           string
		html           string
		mustContain    []string
		mustNotContain []string
		explanation    string
	}{
		// Non-breaking space variants are pinned exactly (all four forms) by
		// TestHTMLEntityByteRepresentation rows nbsp_to_space/nbsp_160_to_space/
		// nbsp_a0_to_space, so they are not repeated here as substring checks.

		// Basic XML entities
		{
			name:           "basic_xml_entities",
			html:           "&amp;&lt;&gt;&quot;&apos;",
			mustContain:    []string{"&", "<", ">", "\"", "'"},
			mustNotContain: []string{"&amp;", "&lt;", "&gt;", "&quot;", "&apos;"},
			explanation:    "Basic XML entities should convert to their characters",
		},

		// Typographic entities
		{
			name:           "typographic_dashes",
			html:           "&mdash;&ndash;",
			mustContain:    []string{"—", "–"},
			mustNotContain: []string{"&mdash;", "&ndash;"},
			explanation:    "Em dash and en dash should convert correctly",
		},
		{
			name:           "typographic_quotes",
			html:           "&lsquo;&rsquo;&ldquo;&rdquo;",
			mustContain:    []string{"\u2018", "\u2019", "\u201c", "\u201d"}, // Unicode smart quotes
			mustNotContain: []string{"&lsquo;", "&rsquo;", "&ldquo;", "&rdquo;"},
			explanation:    "Smart quotes should convert to their Unicode characters (U+2018, U+2019, U+201C, U+201D)",
		},
		{
			name:           "ellipsis",
			html:           "&hellip;",
			mustContain:    []string{"…"},
			mustNotContain: []string{"&hellip;"},
			explanation:    "Ellipsis should convert to …",
		},

		// Copyright and trademarks
		{
			name:           "copyright_trademarks",
			html:           "&copy;&reg;&trade;",
			mustContain:    []string{"©", "®", "™"},
			mustNotContain: []string{"&copy;", "&reg;", "&trade;"},
			explanation:    "Copyright and trademark symbols should convert",
		},

		// Currency symbols
		{
			name:           "currency_symbols",
			html:           "&euro;&pound;&yen;&cent;&curren;",
			mustContain:    []string{"€", "£", "¥", "¢", "¤"},
			mustNotContain: []string{"&euro;", "&pound;", "&yen;", "&cent;", "&curren;"},
			explanation:    "Currency symbols should convert",
		},

		// Mathematical symbols
		{
			name:           "math_symbols",
			html:           "&plusmn;&times;&divide;&deg;&frac12;&frac14;&frac34;",
			mustContain:    []string{"±", "×", "÷", "°", "½", "¼", "¾"},
			mustNotContain: []string{"&plusmn;", "&times;", "&divide;", "&deg;", "&frac12;", "&frac14;", "&frac34;"},
			explanation:    "Mathematical symbols should convert",
		},

		// Other common symbols
		{
			name:           "other_symbols",
			html:           "&sect;&para;&middot;&bull;&micro;&prime;&Prime;",
			mustContain:    []string{"§", "¶", "·", "•", "µ", "′", "″"},
			mustNotContain: []string{"&sect;", "&para;", "&middot;", "&bull;", "&micro;", "&prime;", "&Prime;"},
			explanation:    "Other common symbols should convert (prime/prime are mathematical symbols, not quotes)",
		},

		// Numeric entities - decimal
		{
			name:           "numeric_decimal_entities",
			html:           "&#169;&#8364;&#162;&#163;&#165;",
			mustContain:    []string{"©", "€", "¢", "£", "¥"},
			mustNotContain: []string{"&#169;", "&#8364;", "&#162;", "&#163;", "&#165;"},
			explanation:    "Decimal numeric entities should convert",
		},

		// Numeric entities - hexadecimal
		{
			name:           "numeric_hex_entities",
			html:           "&#xa9;&#x20ac;&#xa2;&#xa3;&#xa5;",
			mustContain:    []string{"©", "€", "¢", "£", "¥"},
			mustNotContain: []string{"&#xa9;", "&#x20ac;", "&#xa2;", "&#xa3;", "&#xa5;"},
			explanation:    "Hexadecimal numeric entities should convert",
		},

		// Mixed case hexadecimal
		{
			name:           "mixed_case_hex",
			html:           "&#xA9;&#x20AC;&#xA2;&#xA3;&#xA5;",
			mustContain:    []string{"©", "€", "¢", "£", "¥"},
			mustNotContain: []string{"&#xA9;"},
			explanation:    "Uppercase hexadecimal entities should work",
		},

		// Special characters that might cause issues
		{
			name:           "soft_hyphen",
			html:           "A&shy;B",
			mustContain:    []string{"A\u00adB"}, // Soft hyphen is preserved as U+00AD
			mustNotContain: []string{"&shy;"},
			explanation:    "Soft hyphen is converted to U+00AD (soft hyphen character)",
		},

		// Edge cases - multiple entities
		{
			name:           "multiple_entities_sequence",
			html:           "&nbsp;&amp;&nbsp;&lt;&nbsp;&gt;",
			mustContain:    []string{"& < >"}, // Leading nbsp is trimmed by TrimSpace
			mustNotContain: []string{"\u00a0", "&nbsp;", "&amp;", "&lt;", "&gt;"},
			explanation:    "Multiple entities convert, but GetTextContent trims leading/trailing whitespace",
		},

		// Superscripts and subscripts
		{
			name:           "superscripts_subscripts",
			html:           "&sup1;&sup2;&sup3;&frac12;",
			mustContain:    []string{"¹", "²", "³", "½"},
			mustNotContain: []string{"&sup1;", "&sup2;", "&sup3;", "&frac12;"},
			explanation:    "Superscript numbers should convert",
		},

		// Dagger symbols
		{
			name:           "dagger_symbols",
			html:           "&dagger;&Dagger;&permil;",
			mustContain:    []string{"†", "‡", "‰"},
			mustNotContain: []string{"&dagger;", "&Dagger;", "&permil;"},
			explanation:    "Dagger and permil symbols should convert",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Parse HTML
			doc, err := html.Parse(strings.NewReader(tc.html))
			if err != nil {
				t.Fatalf("Failed to parse HTML: %v", err)
			}

			// Extract text using GetTextContent
			result := GetTextContent(doc)

			// Check for required characters
			for _, mustHave := range tc.mustContain {
				if !strings.Contains(result, mustHave) {
					t.Errorf("Expected output to contain %q (% x), got %q (% x)\nExplanation: %s",
						mustHave, mustHave, result, result, tc.explanation)
				}
			}

			// Check for strings that must NOT appear
			for _, mustNotHave := range tc.mustNotContain {
				if strings.Contains(result, mustNotHave) {
					t.Errorf("Output should NOT contain %q, got %q\nExplanation: %s",
						mustNotHave, result, tc.explanation)
				}
			}

			// Special check: no non-breaking spaces should ever remain
			if strings.Contains(result, "\u00a0") {
				t.Errorf("Output contains non-breaking space (U+00A0 / % x): %q\nExplanation: %s",
					"\u00a0", result, tc.explanation)
			}

			// Verify byte representation for spaces
			if strings.Contains(tc.html, "&nbsp;") ||
				strings.Contains(tc.html, "&#160;") ||
				strings.Contains(tc.html, "&#xa0;") ||
				strings.Contains(tc.html, "&#xA0;") {
				// Should have regular space (0x20), not non-breaking space (0xc2 0xa0)
				if strings.Contains(result, "\u00a0") {
					t.Errorf("Non-breaking space detected in bytes: % x", result)
				}
				// Should have regular space
				if !strings.Contains(result, " ") {
					t.Errorf("Expected regular space (0x20) not found in: %q", result)
				}
			}
		})
	}
}

// TestHTMLEntityByteRepresentation verifies the byte-level representation
// of converted entities to ensure they're correct UTF-8.
func TestHTMLEntityByteRepresentation(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		entity   string
		expected string // The expected character
	}{
		{"nbsp_to_space", "A&nbsp;B", "A B"},
		{"nbsp_160_to_space", "A&#160;B", "A B"},
		{"nbsp_a0_to_space", "A&#xa0;B", "A B"},
		{"amp", "A&amp;B", "A&B"},
		{"lt", "A&lt;B", "A<B"},
		{"gt", "A&gt;B", "A>B"},
		{"quot", "&quot;test&quot;", "\"test\""},
		{"apos", "It&apos;s", "It's"},
		{"copy", "&copy;2025", "©2025"},
		{"euro", "&euro;100", "€100"},
		{"mdash", "Hello&mdash;World", "Hello—World"},
		{"hellip", "Wait&hellip;", "Wait…"},

		// Cases merged from the former TestGetTextContentHTMLEntities: these assert
		// exact equality (and therefore correct UTF-8 bytes) for multi-entity and
		// paragraph inputs that substring-based checks cannot pin down. GetTextContent
		// trims leading/trailing whitespace, so the expected values are trimmed.
		{"multiple_nbsp", "A&nbsp;&nbsp;B", "A  B"},
		{"mixed_entities", "&nbsp;&copy;&nbsp;&euro;&nbsp;", "© €"},
		{"numeric_nbsp", "A&#160;B&#xa0;C", "A B C"},
		{"complex_paragraph", "<p>&nbsp;&copy; 2025&nbsp;&mdash;&nbsp;All rights reserved&nbsp;</p>", "© 2025 — All rights reserved"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(tc.entity))
			if err != nil {
				t.Fatalf("Failed to parse HTML: %v", err)
			}

			result := GetTextContent(doc)

			// In Go, string equality is byte-for-byte equality, so this single
			// check pins both the decoded characters and their UTF-8 bytes.
			if result != tc.expected {
				t.Errorf("Entity %q converted to %q (% x), expected %q (% x)",
					tc.entity, result, result, tc.expected, tc.expected)
			}
		})
	}
}

// TestExtractTextWithStructureHTMLEntities tests the extractTextWithStructureOptimized
// function for HTML entity conversion.
func TestExtractTextWithStructureHTMLEntities(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		html        string
		contains    []string // Strings that should be in the result
		notContains []string // Strings that should NOT be in the result
	}{
		{
			name:        "paragraph_with_nbsp",
			html:        `<p>Hello&nbsp;World</p>`,
			contains:    []string{"Hello World"},
			notContains: []string{"\u00a0", "&nbsp;"},
		},
		{
			name:        "div_with_entities",
			html:        `<div>&copy; 2025 &mdash; Test</div>`,
			contains:    []string{"©", "2025", "—", "Test"},
			notContains: []string{"&copy;", "&mdash;"},
		},
		{
			name:        "multiple_paragraphs",
			html:        `<p>First&nbsp;para</p><p>Second&nbsp;para</p>`,
			contains:    []string{"First para", "Second para"},
			notContains: []string{"\u00a0"},
		},
		{
			name:        "table_with_nbsp",
			html:        `<table><tr><td>A&nbsp;B</td><td>&copy;</td></tr></table>`,
			contains:    []string{"A B", "©"},
			notContains: []string{"\u00a0"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(tt.html))
			if err != nil {
				t.Fatalf("Failed to parse HTML: %v", err)
			}

			tb := table.NewTrackedBuilder()
			ExtractTextWithStructureAndImages(context.Background(), doc, tb, nil, nil, "markdown")
			result := CleanText(tb.String())

			for _, mustContain := range tt.contains {
				if !strings.Contains(result, mustContain) {
					t.Errorf("Expected result to contain %q, got %q", mustContain, result)
				}
			}

			for _, mustNotContain := range tt.notContains {
				if strings.Contains(result, mustNotContain) {
					t.Errorf("Result should NOT contain %q, got %q", mustNotContain, result)
				}
			}

			// Always check for non-breaking spaces
			if strings.Contains(result, "\u00a0") {
				t.Errorf("Result contains non-breaking space (U+00A0): %q", result)
			}
		})
	}
}

// ExampleGetTextContent demonstrates the GetTextContent function with HTML entities.
func ExampleGetTextContent() {
	markup := `<p>&nbsp;&copy; 2025 &mdash; All rights reserved&nbsp;</p>`
	doc, _ := html.Parse(strings.NewReader(markup))
	result := GetTextContent(doc)
	fmt.Println(result)
	// Output:  © 2025 — All rights reserved
}

// ---- Direct guards: walker cancellation, empty text nodes, list edges ----

// TestHelpersDirectGuards drives the helper guards that the document-shaped
// public paths cannot reach: nil and mid-walk-cancelled contexts in
// WalkNodesCtx, empty text nodes in the content-length walks, the NBSP and
// '\r' branches of normalizedLength, and the malformed-list prefix edges.
func TestHelpersDirectGuards(t *testing.T) {
	t.Parallel()

	emptyTextNode := &html.Node{Type: html.TextNode, Data: ""}

	t.Run("WalkNodesCtx nil ctx defaults to background", func(t *testing.T) {
		t.Parallel()
		doc, _ := html.Parse(strings.NewReader(`<body><p>x</p></body>`))
		visited := 0
		if err := WalkNodesCtx(nil, doc, func(*html.Node) bool { //nolint:staticcheck // deliberately nil
			visited++
			return true
		}); err != nil {
			t.Errorf("WalkNodesCtx(nil ctx) error = %v, want nil", err)
		}
		if visited == 0 {
			t.Error("WalkNodesCtx(nil ctx) visited no nodes")
		}
	})

	t.Run("WalkNodesCtx reports mid-walk cancellation", func(t *testing.T) {
		t.Parallel()
		doc, _ := html.Parse(strings.NewReader(`<body><p>one</p><p>two</p><p>three</p></body>`))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		err := WalkNodesCtx(ctx, doc, func(n *html.Node) bool {
			if n.Type == html.ElementNode && n.Data == "p" {
				cancel() // second paragraph aborts the walk
			}
			return true
		})
		if err == nil {
			t.Error("mid-walk cancel returned nil error, want context cancellation")
		}
	})

	t.Run("empty text nodes are no-ops in length walks", func(t *testing.T) {
		t.Parallel()
		root := &html.Node{Type: html.ElementNode, Data: "p"}
		root.AppendChild(emptyTextNode)
		root.AppendChild(&html.Node{Type: html.TextNode, Data: "tail"})
		if got := textContentImpl(root, false); got != "tail" {
			t.Errorf("textContentImpl with empty text node = %q, want %q", got, "tail")
		}
		if got := TextContentLength(root); got != len("tail") {
			t.Errorf("TextContentLength with empty text node = %d, want %d", got, len("tail"))
		}
	})

	t.Run("normalizedLength newline and NBSP triggers", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name string
			in   string
			want int
		}{
			{"carriage return counts", "a\rb", 3},
			{"NBSP pair folds to one", "a\xc2\xa0b", 3},
			{"lone C2 lead byte passes through", "a\xc2!", 3},
		}
		for _, tt := range tests {
			if got := normalizedLength(tt.in); got != tt.want {
				t.Errorf("%s: normalizedLength(%q) = %d, want %d", tt.name, tt.in, got, tt.want)
			}
		}
	})

	t.Run("ExtractPaddingLeft rejects unparseable values", func(t *testing.T) {
		t.Parallel()
		doc, _ := html.Parse(strings.NewReader(`<div style="padding-left: garbage">x</div>`))
		var div *html.Node
		walkAll(doc, func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "div" && div == nil {
				div = n
			}
		})
		if got := extractPaddingLeft(div); got != 0 {
			t.Errorf("extractPaddingLeft(garbage) = %d, want 0", got)
		}
	})

	t.Run("getListPrefix three-deep nesting", func(t *testing.T) {
		t.Parallel()
		if got := getListPrefix(100); got != "      - " {
			t.Errorf("getListPrefix(100) = %q, want the 6-space level-3 marker", got)
		}
	})

	t.Run("listItemPrefix guards", func(t *testing.T) {
		t.Parallel()
		if got := listItemPrefix(nil); got != "" {
			t.Errorf("listItemPrefix(nil) = %q, want empty", got)
		}
		// An <li> with no list ancestor must produce no marker rather than
		// indexing out of range.
		doc, _ := html.Parse(strings.NewReader(`<li>orphan</li>`))
		var li *html.Node
		walkAll(doc, func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "li" && li == nil {
				li = n
			}
		})
		if got := listItemPrefix(li); got != "" {
			t.Errorf("listItemPrefix(orphan li) = %q, want empty", got)
		}
	})

	t.Run("definitionPrefix guards", func(t *testing.T) {
		t.Parallel()
		// A <dd> with no <dl> ancestor must produce no prefix rather than
		// underflowing the depth.
		doc, _ := html.Parse(strings.NewReader(`<dd>orphan</dd>`))
		var dd *html.Node
		walkAll(doc, func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "dd" && dd == nil {
				dd = n
			}
		})
		if got := definitionPrefix(dd); got != "" {
			t.Errorf("definitionPrefix(orphan dd) = %q, want empty", got)
		}
	})
}
