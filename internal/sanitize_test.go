package internal

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/net/html"
)

func TestSanitizeHTML(t *testing.T) {
	t.Parallel()

	// Empty input takes the documented early return (the former "empty
	// string" table row asserted the vacuous Contains(result, "")).
	if got := SanitizeHTML(""); got != "" {
		t.Errorf("SanitizeHTML(\"\") = %q, want empty", got)
	}

	tests := []struct {
		name  string
		input string
		want  []string
		avoid []string
	}{
		{
			name:  "remove script tags",
			input: `<div>Keep<script>alert('remove')</script>Keep</div>`,
			want:  []string{"Keep", "<div>"},
			avoid: []string{"script", "alert"},
		},
		{
			name:  "remove style tags",
			input: `<div>Keep<style>body{color:red}</style>Keep</div>`,
			want:  []string{"Keep", "<div>"},
			avoid: []string{"style", "color:red"},
		},
		{
			name:  "remove noscript tags",
			input: `<div>Keep<noscript>No JS</noscript>Keep</div>`,
			want:  []string{"Keep", "<div>"},
			avoid: []string{"noscript", "No JS"},
		},
		{
			name:  "remove all three",
			input: `<div>Keep<script>js</script><style>css</style><noscript>nojs</noscript>Keep</div>`,
			want:  []string{"Keep", "<div>"},
			avoid: []string{"script", "style", "noscript", "js", "css", "nojs"},
		},
		{
			name:  "no tags to remove",
			input: `<div><p>Normal content</p></div>`,
			want:  []string{"<div>", "<p>", "Normal content"},
		},
		{
			name:  "multiple script tags",
			input: `<div><script>1</script>Keep<script>2</script></div>`,
			want:  []string{"Keep", "<div>"},
			avoid: []string{"script", "1", "2"},
		},
		{
			name:  "nested tags",
			input: `<div><script><span>nested</span></script>Keep</div>`,
			want:  []string{"Keep", "<div>"},
			avoid: []string{"script", "nested"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SanitizeHTML(tt.input)

			for _, want := range tt.want {
				if !strings.Contains(result, want) {
					t.Errorf("SanitizeHTML() result should contain %q, got %q", want, result)
				}
			}

			for _, avoid := range tt.avoid {
				if strings.Contains(result, avoid) {
					t.Errorf("SanitizeHTML() result should not contain %q, got %q", avoid, result)
				}
			}
		})
	}
}

func TestSanitizeHTMLEmptyStylePreserved(t *testing.T) {
	t.Parallel()

	// style="" is vacuously safe — sanitizeStyleValue("") returns "" as its
	// "unchanged input" answer, which must not be read as "blocked": the
	// empty attribute stays instead of being removed as a blocked attribute.
	out := SanitizeHTML(`<div style="">keep</div>`)
	if !strings.Contains(out, `style=""`) {
		t.Errorf("empty style attribute removed from output: %q", out)
	}
	if !strings.Contains(out, "keep") {
		t.Errorf("element content lost: %q", out)
	}
}

func BenchmarkSanitizeHTML(b *testing.B) {
	htmlContent := `<html><body><div>Content<script>alert('test')</script><style>body{}</style><noscript>No JS</noscript>More</div></body></html>`

	b.ResetTimer()
	for b.Loop() {
		SanitizeHTML(htmlContent)
	}
}

// ============================================================================
// SECURITY TESTS
// ============================================================================

// TestSanitizeHTML_PreventsJavascriptProtocol is a plain string-list loop over
// the dangerous href/src spellings the sanitizer must strip, plus one positive
// row proving a safe https href survives. (The former table had identical
// if/else branch bodies gated on a shouldFail field that was dead weight.)
func TestSanitizeHTML_PreventsJavascriptProtocol(t *testing.T) {
	t.Parallel()

	dangerous := []struct{ name, input string }{
		{"javascript in href", `<a href="javascript:alert('xss')">click</a>`},
		{"javascript with mixed case in href", `<a href="JavasCript:alert('xss')">click</a>`},
		{"javascript with leading space in href", `<a href=" javascript:alert('xss')">click</a>`},
		{"javascript in src", `<img src="javascript:alert('xss')">`},
		{"vbscript in href", `<a href="vbscript:msgbox('xss')">click</a>`},
		{"file protocol in href", `<a href="file:///etc/passwd">click</a>`},
		{"data URL with javascript", `<a href="data:text/html,<script>alert('xss')</script>">click</a>`},
		{"onclick handler", `<a href="https://example.com" onclick="alert('xss')">click</a>`},
		{"onerror handler", `<img src="invalid.jpg" onerror="alert('xss')">`},
	}
	for _, tt := range dangerous {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			output := strings.ToLower(SanitizeHTML(tt.input))
			for _, forbidden := range []string{"javascript:", "vbscript:", "file:", "onclick", "onerror"} {
				if strings.Contains(output, forbidden) {
					t.Errorf("dangerous content %q should be removed, but found in: %s", forbidden, output)
				}
			}
		})
	}

	t.Run("safe https href survives", func(t *testing.T) {
		t.Parallel()
		if output := SanitizeHTML(`<a href="https://example.com">click</a>`); !strings.Contains(output, `href="https://example.com"`) {
			t.Errorf("safe href should survive sanitization, got: %s", output)
		}
	})

	t.Run("safe relative href survives", func(t *testing.T) {
		t.Parallel()
		if output := SanitizeHTML(`<a href="/path/to/page">click</a>`); !strings.Contains(output, `href="/path/to/page"`) {
			t.Errorf("safe href should survive sanitization, got: %s", output)
		}
	})
}

// TestSanitizeHTMLErrorPathOutput pins the REAL error-path contract of
// SanitizeHTML: the function cannot fail. html.Parse is lenient — it never
// returns a non-nil error and always synthesizes <html><head><body> — so the
// only empty-output paths are the empty-input early return (pinned in
// TestSanitizeHTML) and the practically unreachable parse-error/body-missing
// guards in SanitizeHTMLWithAudit. Malformed markup is therefore re-rendered
// as its sanitized tree — stray markup escaped, unclosed tags auto-closed,
// EOF-truncated end tags dropped and attribute quotes normalized — never
// returned verbatim. (The former TestSanitizeHTML_ReturnsEmptyOnError only
// asserted output != input.)
func TestSanitizeHTMLErrorPathOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			// "<" not followed by a tag-open is literal text; the parse/render
			// round-trip escapes it.
			name:  "stray angle brackets are escaped text",
			input: "<<<>>>",
			want:  "&lt;&lt;&lt;&gt;&gt;&gt;",
		},
		{
			// An unclosed <div> is auto-closed by the parser.
			name:  "unclosed div is auto-closed",
			input: "<div>",
			want:  "<div></div>",
		},
		{
			// An end tag truncated at EOF is dropped; attribute quotes are
			// normalized by the round-trip.
			name:  "EOF-truncated end tag dropped, quotes normalized",
			input: "<a href='test'>link</a",
			want:  `<a href="test">link</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := SanitizeHTML(tt.input); got != tt.want {
				t.Errorf("SanitizeHTML(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestSanitizeHTML_MalformedDataURLs keeps only representative end-to-end rows
// over SanitizeHTML: a whitelisted data URL survives INTO the output and the
// rejected shapes are removed FROM it. The gate-level decisions behind these
// rows are pinned exhaustively by TestIsValidDataURL*, TestIsValidDataURL_
// ControlChars and TestIsValidDataURL_Structure.
func TestSanitizeHTML_MalformedDataURLs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		retain  bool   // true: the data URL must survive into the sanitized output
		wantSub string // the distinguishing substring of the data URL itself
	}{
		{
			name:    "valid png data URL retained",
			input:   `<img src="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==">`,
			retain:  true,
			wantSub: "data:image/png;base64,iVBORw0KGgo",
		},
		{
			// Control bytes INSIDE the payload stay rejectable: the parser receives the
			// C0-edge-stripped form (browsers strip leading/trailing C0+space before URL
			// parsing, so edge controls are browser-equivalent no-ops).
			input:  "<img src=\"data:image/png;base,A\x01B\">",
			retain: false,
		},
		{
			name:   "unsafe script content removed",
			input:  `<img src="data:text/html,<script>alert(1)</script>">`,
			retain: false, // rejected due to the media-type whitelist
		},
		{
			name:   "unsafe plain text removed",
			input:  `<img src="data:text/plain,hello">`,
			retain: false, // rejected due to the media-type whitelist
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			output := SanitizeHTML(tt.input)
			if tt.retain {
				if !strings.Contains(output, tt.wantSub) {
					t.Errorf("valid data URL should be retained, got: %s", output)
				}
				return
			}
			if strings.Contains(output, "data:") {
				t.Errorf("malformed data URL should be removed, but found in: %s", output)
			}
		})
	}
}

// The four former audit stubs (captureAudit, urlCaptureAudit, recordingAudit,
// p2CountingRecorder) were consolidated into the single configurable
// auditCapture stub in testhelpers_test.go.

// TestIsValidDataURL_ControlChars exercises isValidDataURLWithAudit at the only
// layer where raw control bytes (including NUL) can be observed. Through
// SanitizeHTML the HTML tokenizer rewrites NUL (\x00) to U+FFFD first, so a
// data URL whose only "dangerous" byte is a NUL survives sanitization; that
// case cannot be asserted via the HTML path and belongs here instead.
func TestIsValidDataURL_ControlChars(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		url     string
		wantOK  bool
		wantHas bool // whether any block reason is recorded
	}{
		// Non-base64 payload: a single raw control byte (< 0x20) must reject.
		{name: "nul byte in payload", url: "data:image/png;base,abc\x00def", wantOK: false, wantHas: true},
		{name: "x01 in payload", url: "data:image/png;base,abc\x01def", wantOK: false, wantHas: true},
		{name: "del 0x7f in payload", url: "data:image/png;base,abc\x7fdef", wantOK: false, wantHas: true},
		{name: "vertical tab 0x0b in payload", url: "data:image/png;base,ab\x0bcd", wantOK: false, wantHas: true},
		// Per the validator, tab (0x09), LF (0x0a) and CR (0x0d) are allowed in
		// non-base64 payloads, so a payload carrying only those is accepted.
		{name: "tab allowed in payload", url: "data:image/png;base,ab\tcd", wantOK: true, wantHas: false},
		// Base64 payload: any byte outside [A-Za-z0-9+/=] plus CR/LF must reject.
		{name: "nul byte in base64", url: "data:image/png;base64,ABCD\x00EFG=", wantOK: false, wantHas: true},
		{name: "space in base64", url: "data:image/png;base64,ABCD EFG=", wantOK: false, wantHas: true},
		// The base64 flag is ASCII case-insensitive (RFC 2397 / WHATWG): the
		// uppercase flag must take the strict base64 payload rules (the space
		// below is legal only in the wider non-base64 charset) and must not
		// corrupt the media-type extraction in dataURLMediaType.
		{name: "uppercase flag strict payload", url: "data:image/png;BASE64,ABCD EFG=", wantOK: false, wantHas: true},
		// Valid reference cases.
		{name: "valid base64 png", url: "data:image/png;base64,iVBORw0KGgo=", wantOK: true, wantHas: false},
		{name: "valid uppercase flag png", url: "data:image/png;BASE64,iVBORw0KGgo=", wantOK: true, wantHas: false},
		{name: "valid font woff2", url: "data:font/woff2;base64,ABC123", wantOK: true, wantHas: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			audit := &auditCapture{}
			got := isValidDataURLWithAudit(tt.url, audit)
			if got != tt.wantOK {
				t.Errorf("isValidDataURLWithAudit(%q) = %v, want %v", tt.url, got, tt.wantOK)
			}
			blocked := len(audit.blockedReasons) > 0
			if blocked != tt.wantHas {
				t.Errorf("isValidDataURLWithAudit(%q) recorded block=%v, want %v (reasons=%v)",
					tt.url, blocked, tt.wantHas, audit.blockedReasons)
			}
		})
	}
}

// TestIsValidDataURL_Structure covers the structural rejects that precede the
// payload scan: missing comma, comma immediately after "data:", and oversized
// URLs. These branches of isValidDataURLWithAudit were previously unexercised.
func TestIsValidDataURL_Structure(t *testing.T) {
	t.Parallel()

	oversize := "data:image/png;base64," + strings.Repeat("A", maxDataURILength)
	tests := []struct {
		name   string
		url    string
		wantOK bool
	}{
		{name: "not a data url", url: "https://example.com/x.png", wantOK: false},
		{name: "no comma", url: "data:image/pngbase64AAAA", wantOK: false},
		{name: "comma right after scheme", url: "data:,hello", wantOK: false},
		{name: "empty media type base64", url: "data:;base64,AAAA", wantOK: false},
		{name: "empty media type plain", url: "data:,text", wantOK: false},
		{name: "unsafe media type", url: "data:text/html,<b>", wantOK: false},
		{name: "exceeds size limit", url: oversize, wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			audit := &auditCapture{}
			if got := isValidDataURLWithAudit(tt.url, audit); got != tt.wantOK {
				t.Errorf("isValidDataURLWithAudit(%q) = %v, want %v", tt.url, got, tt.wantOK)
			}
		})
	}
}

func TestSanitizeHTML_EventHandlers(t *testing.T) {
	eventHandlers := []string{
		"onclick", "onerror", "onload", "onmouseover", "onmouseout",
		"onfocus", "onblur", "onchange", "onsubmit", "onreset", "ondblclick",
	}

	for _, handler := range eventHandlers {
		t.Run(handler, func(t *testing.T) {
			input := `<a href="https://example.com" ` + handler + `="alert('xss')">click</a>`
			output := SanitizeHTML(input)
			if strings.Contains(strings.ToLower(output), strings.ToLower(handler)) {
				t.Errorf("%s handler should be removed, but found in: %s", handler, output)
			}
		})
	}
}

func TestSanitizeHTML_DangerousTags(t *testing.T) {
	dangerousTags := []string{
		"script", "style", "noscript", "iframe", "embed", "object", "input", "button",
		"svg", "math", // SVG and MathML can contain scripts
	}

	for _, tag := range dangerousTags {
		t.Run(tag, func(t *testing.T) {
			input := `<` + tag + `>content</` + tag + `>`
			output := SanitizeHTML(input)
			if strings.Contains(strings.ToLower(output), "<"+tag) {
				t.Errorf("%s tag should be removed, but found in: %s", tag, output)
			}
		})
	}
}

// TestSanitizeHTML_PreservesFormContent ensures <form> and its text content are
// retained during sanitization. Server-side frameworks (ASP.NET WebForms, JSF,
// JSP) wrap the entire page body in a single <form>, so stripping <form> would
// discard all visible content. Form controls (<input>/<button>) are still removed.
func TestSanitizeHTML_PreservesFormContent(t *testing.T) {
	input := `<form action="/submit" method="post"><p>Account summary</p><input type="text"></form>`
	output := SanitizeHTML(input)

	if !strings.Contains(output, "Account summary") {
		t.Errorf("text inside <form> should be preserved, got: %s", output)
	}
	if strings.Contains(strings.ToLower(output), "<input") {
		t.Errorf("<input> control should still be removed, got: %s", output)
	}
}

func TestSanitizeHTML_SVGAndMathMLXSSPrevention(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		forbiddenTag string // dangerous container tag that must be stripped
	}{
		// SVG vectors
		{
			name:         "svg with onload",
			input:        `<svg onload="alert('xss')"><circle cx="50" cy="50" r="50"/></svg>`,
			forbiddenTag: "<svg",
		},
		{
			name:         "svg with script",
			input:        `<svg><script>alert('xss')</script></svg>`,
			forbiddenTag: "<svg",
		},
		{
			name:         "svg with foreignObject",
			input:        `<svg><foreignObject><body onload="alert('xss')"></foreignObject></svg>`,
			forbiddenTag: "<svg",
		},
		{
			name:         "svg with animate",
			input:        `<svg><animate onbegin="alert('xss')"/></svg>`,
			forbiddenTag: "<svg",
		},
		{
			name:         "svg inline event",
			input:        `<svg><set onbegin="alert('xss')"/></svg>`,
			forbiddenTag: "<svg",
		},
		// MathML vectors
		{
			name:         "math with annotation-xml",
			input:        `<math><annotation-xml encoding="application/xhtml+xml"><script>alert('xss')</script></annotation-xml></math>`,
			forbiddenTag: "<math",
		},
		{
			name:         "math with href",
			input:        `<math href="javascript:alert('xss')"><mtext>click</mtext></math>`,
			forbiddenTag: "<math",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := SanitizeHTML(tt.input)
			lower := strings.ToLower(output)
			if strings.Contains(lower, tt.forbiddenTag) {
				t.Errorf("%s tag should be removed, but found in: %s", tt.forbiddenTag, output)
			}
			if strings.Contains(lower, "alert") {
				t.Errorf("Script content should be removed, but found in: %s", output)
			}
		})
	}
}

func TestSanitizeHTML_URIAttributes(t *testing.T) {
	uriAttributes := []string{
		"href", "src", "cite", "action", "data", "formaction", "poster", "background", "longdesc",
	}

	for _, attr := range uriAttributes {
		t.Run(attr, func(t *testing.T) {
			input := `<a ` + attr + `="javascript:alert('xss')">click</a>`
			output := SanitizeHTML(input)
			if strings.Contains(strings.ToLower(output), "javascript:") {
				t.Errorf("javascript: should be removed from %s attribute in: %s", attr, output)
			}
		})
	}
}

// TestSanitizeHTML_DangerousSchemeBypass verifies that bytes browsers strip
// before scheme resolution cannot disguise a dangerous scheme. WHATWG-compliant
// browsers remove leading/trailing C0 control bytes (U+0000-U+001F) and tab,
// LF, CR (anywhere) before resolving the scheme, so a value like
// "\x01javascript:alert(1)" executes in the browser even though the literal
// scheme is not a prefix of the raw attribute value.
func TestSanitizeHTML_DangerousSchemeBypass(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "leading C0 control before javascript scheme",
			input: "<a href=\"\x01javascript:alert(1)\">x</a>",
		},
		{
			name:  "leading C0 control (vertical tab) before javascript scheme",
			input: "<a href=\"\x0bjavascript:alert(1)\">x</a>",
		},
		{
			name:  "leading form feed before javascript scheme",
			input: "<a href=\"\x0cjavascript:alert(1)\">x</a>",
		},
		{
			name:  "leading space before javascript scheme",
			input: "<a href=\" javascript:alert(1)\">x</a>",
		},
		{
			name:  "tab splitting javascript scheme",
			input: "<a href=\"java\tscript:alert(1)\">x</a>",
		},
		{
			name:  "leading C0 control before data scheme",
			input: "<a href=\"\x01data:text/html,<script>alert(1)</script>\">x</a>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := SanitizeHTML(tt.input)
			lower := strings.ToLower(output)
			if strings.Contains(lower, "javascript:") {
				t.Errorf("javascript: scheme survived sanitization in: %s", output)
			}
			if strings.Contains(lower, "data:text/html") {
				t.Errorf("dangerous data: scheme survived sanitization in: %s", output)
			}
			if strings.Contains(lower, "alert(1)") {
				t.Errorf("payload survived sanitization in: %s", output)
			}
		})
	}
}

func TestSanitizeStyleValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "safe style preserved",
			input: "text-align: center",
			want:  "text-align: center",
		},
		{
			name:  "expression blocked",
			input: "width: expression(alert('xss'))",
			want:  "",
		},
		{
			name:  "behavior blocked",
			input: "color: red; behavior: url(evil.htc)",
			want:  "",
		},
		{
			name:  "moz-binding blocked",
			input: "width: 100px; -moz-binding: url(evil.xml#xss)",
			want:  "",
		},
		{
			// CSS permits whitespace between a property name and its colon;
			// the former plain substring match missed these spellings.
			name:  "behavior with whitespace before colon blocked",
			input: "color: red; behavior : url(evil.htc)",
			want:  "",
		},
		{
			name:  "moz-binding with whitespace before colon blocked",
			input: "width: 100px; -moz-binding\t: url(evil.xml#xss)",
			want:  "",
		},
		{
			// An empty-value dangerous declaration used to make the single-shot
			// matcher report the property absent (ok=false) and fail open, while a
			// later real declaration carried the payload.
			name:  "empty first behavior declaration does not mask later payload",
			input: "color: red; behavior:;behavior: url(evil.htc)",
			want:  "",
		},
		{
			name:  "important-only first moz-binding declaration does not mask later payload",
			input: "width: 100px; -moz-binding:!important;-moz-binding: url(evil.xml#xss)",
			want:  "",
		},
		{
			name:  "javascript in style blocked",
			input: "background: javascript:alert(1)",
			want:  "",
		},
		{
			name:  "vbscript in style blocked",
			input: "background: vbscript:msgbox(1)",
			want:  "",
		},
		{
			name:  "empty style preserved",
			input: "",
			want:  "",
		},
		{
			name:  "multiple safe properties",
			input: "color: red; font-size: 14px; margin: 10px",
			want:  "color: red; font-size: 14px; margin: 10px",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := sanitizeStyleValue(tt.input)
			if result != tt.want {
				t.Errorf("sanitizeStyleValue(%q) = %q, want %q", tt.input, result, tt.want)
			}
		})
	}
}

func TestSanitizeDOM(t *testing.T) {
	t.Parallel()

	t.Run("removes script from DOM tree", func(t *testing.T) {
		doc := mustParseHTML(t, `<div>Keep<script>alert('xss')</script>Keep</div>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})

		result := mustRenderBody(t, doc)
		if strings.Contains(result, "script") {
			t.Errorf("script tag should be removed, got: %s", result)
		}
		if !strings.Contains(result, "Keep") {
			t.Errorf("text should be preserved, got: %s", result)
		}
	})

	t.Run("removes event handlers from DOM", func(t *testing.T) {
		doc := mustParseHTML(t, `<a href="https://example.com" onclick="alert('xss')">click</a>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})

		result := mustRenderBody(t, doc)
		if strings.Contains(strings.ToLower(result), "onclick") {
			t.Errorf("onclick should be removed, got: %s", result)
		}
	})

	t.Run("removes dangerous URIs from DOM", func(t *testing.T) {
		doc := mustParseHTML(t, `<a href="javascript:alert('xss')">click</a>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})

		result := mustRenderBody(t, doc)
		if strings.Contains(strings.ToLower(result), "javascript:") {
			t.Errorf("javascript: URI should be removed, got: %s", result)
		}
	})

	t.Run("removes javascript URI split by whitespace entity", func(t *testing.T) {
		// &#9; is a tab. The HTML parser decodes it into the attribute value,
		// and browsers strip tab/LF/CR anywhere in a URL while parsing
		// (WHATWG URL Standard), so java&#9;script: executes as javascript:.
		// Sanitization must strip the internal byte before scheme detection so
		// the href is dropped rather than surviving into sanitized output.
		doc := mustParseHTML(t, `<a href="java&#9;script:alert('xss')">click</a>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})

		result := mustRenderBody(t, doc)
		if strings.Contains(strings.ToLower(result), "script:alert") {
			t.Errorf("whitespace-split javascript: URI should be removed, got: %s", result)
		}
	})

	t.Run("preserves safe content in DOM", func(t *testing.T) {
		doc := mustParseHTML(t, `<p>Hello <strong>world</strong></p>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})

		result := mustRenderBody(t, doc)
		if !strings.Contains(result, "Hello") || !strings.Contains(result, "world") {
			t.Errorf("safe content should be preserved, got: %s", result)
		}
	})

	t.Run("nil document is safe", func(t *testing.T) {
		SanitizeDOM(nil, NoOpAuditRecorder{})
	})
	t.Run("reader mode unwraps button but keeps its label", func(t *testing.T) {
		doc := mustParseHTML(t, `<nav><button type="button">Investing</button><a href="/x">X</a></nav>`)
		SanitizeDOMReader(doc, NoOpAuditRecorder{})
		result := mustRenderBody(t, doc)
		if strings.Contains(result, "<button") {
			t.Errorf("button element should still be removed, got: %s", result)
		}
		if !strings.Contains(result, "Investing") {
			t.Errorf("button label should be preserved in reader mode, got: %s", result)
		}
		if !strings.Contains(result, `<a href="/x">X</a>`) {
			t.Errorf("sibling link should be preserved, got: %s", result)
		}
	})
	t.Run("extract mode still drops button whole", func(t *testing.T) {
		doc := mustParseHTML(t, `<div><button>Subscribe</button>kept</div>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})
		result := mustRenderBody(t, doc)
		if strings.Contains(result, "Subscribe") {
			t.Errorf("button text should be dropped in extract mode, got: %s", result)
		}
		if !strings.Contains(result, "kept") {
			t.Errorf("sibling text should be preserved, got: %s", result)
		}
	})
	t.Run("reader mode unwraps nested button content", func(t *testing.T) {
		doc := mustParseHTML(t, `<div><button><span>Go <b>big</b></span></button></div>`)
		SanitizeDOMReader(doc, NoOpAuditRecorder{})
		result := mustRenderBody(t, doc)
		if strings.Contains(result, "<button") {
			t.Errorf("button element should be removed, got: %s", result)
		}
		if !strings.Contains(result, "Go") || !strings.Contains(result, "<b>big</b>") {
			t.Errorf("nested button content should survive the unwrap, got: %s", result)
		}
	})
	t.Run("sanitizes style attribute", func(t *testing.T) {
		doc := mustParseHTML(t, `<div style="color: red; expression(evil)">text</div>`)
		SanitizeDOM(doc, NoOpAuditRecorder{})

		result := mustRenderBody(t, doc)
		if strings.Contains(result, "expression") {
			t.Errorf("dangerous CSS should be removed, got: %s", result)
		}
	})
}

// mustParseHTML was moved to testhelpers_test.go as the package-wide shared
// parse helper (the former scoring_test.go parseMetricsDoc duplicates it too).

// mustRenderBody is a test helper that renders the body content of a DOM tree.
// It handles both full documents (<html><head></head><body>...) and fragment bodies.
func mustRenderBody(t *testing.T, doc *html.Node) string {
	t.Helper()
	body := findBodyElement(doc)
	if body == nil {
		return ""
	}
	var buf bytes.Buffer
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		_ = html.Render(&buf, child)
	}
	return buf.String()
}

func TestIsSafeURI(t *testing.T) {
	tests := []struct {
		name string
		uri  string
		safe bool
	}{
		{"empty", "", true},
		{"http", "https://example.com", true},
		{"relative", "/path/to/page", true},
		{"javascript", "javascript:alert(1)", false},
		{"javascript with spaces", " javascript:alert(1)", false},
		{"javascript uppercase", "JAVASCRIPT:alert(1)", false},
		// Internal tab/LF/CR are stripped by browsers per the WHATWG URL
		// Standard, so a scheme split by them executes as javascript:.
		{"javascript split by internal tab", "java\tscript:alert(1)", false},
		{"javascript split by internal newline", "java\nscript:alert(1)", false},
		{"javascript split by internal carriage return", "java\rscript:alert(1)", false},
		{"vbscript split by internal tab", "vbs\tcript:msgbox(1)", false},
		{"vbscript", "vbscript:msgbox(1)", false},
		{"file", "file:///etc/passwd", false},
		{"data valid image", "data:image/png;base64,abc123", true},
		{"data valid font", "data:font/woff2;base64,abc", true},
		{"data unsafe image svg", "data:image/svg+xml;base64,abc", false},
		{"data unsafe script", "data:text/html,<script>alert(1)</script>", false},
		{"data unsafe invalid media", "data:invalid/media,abc", false},
		{"data unsafe text", "data:text/plain,abc", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isSafeURIWithAudit(tt.uri, NoOpAuditRecorder{})
			if result != tt.safe {
				t.Errorf("isSafeURIWithAudit(%q) = %v, want %v", tt.uri, result, tt.safe)
			}
		})
	}
}

// protocolRelativeC0Cases are the URIs that must be rejected as dangerous
// protocol-relative references even when preceded by leading TARGET
// "Remove any leading and trailing C0 control or space" bytes.
//
// Regression for D-002 C-5: the "//" test ran on the C0-stripped string but
// the remainder was sliced from the unstripped one, so exactly two leading
// control bytes consumed the "//" and left "javascript:…" — which matched no
// "//javascript:" policy prefix and passed both gates.
var protocolRelativeC0Cases = []struct {
	name string
	uri  string
}{
	{"no prefix", "//javascript:alert(1)"},
	{"one C0 lead", "\x01//javascript:alert(1)"},
	{"two C0 leads", "\x01\x02//javascript:alert(1)"},
	{"three C0 leads", "\x01\x02\x03//javascript:alert(1)"},
	{"space then two C0", " \x01\x02//javascript:alert(1)"},
	{"two C0 then space", "\x01\x02 //javascript:alert(1)"},
	{"vbscript two C0", "\x01\x02//vbscript:msgbox(1)"},
	{"data two C0", "\x01\x02//data:text/html,x"},
	{"file two C0", "\x01\x02//file:///etc/passwd"},
	{"uppercase two C0", "\x01\x02//JavaScript:alert(1)"},
	{"tab after slashes and two C0", "\x01\x02//\tjavascript:alert(1)"},
}

// TestProtocolRelativeC0Bypass drives both entry points: the DOM sanitizer
// gate (isSafeURIWithAudit) and the non-sanitizing gate used by
// ExtractAllLinks and the raw-HTML media scan (containsDangerousScheme).
func TestProtocolRelativeC0Bypass(t *testing.T) {
	t.Parallel()

	for _, tt := range protocolRelativeC0Cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if isSafeURIWithAudit(tt.uri, NoOpAuditRecorder{}) {
				t.Errorf("isSafeURIWithAudit(%q) = true, want false", tt.uri)
			}
			if !containsDangerousScheme(tt.uri) {
				t.Errorf("containsDangerousScheme(%q) = false, want true", tt.uri)
			}
		})
	}
}

// TestProtocolRelativeSafeStillAllowed keeps the fix from over-blocking:
// ordinary protocol-relative and absolute URLs must still pass both gates.
func TestProtocolRelativeSafeStillAllowed(t *testing.T) {
	t.Parallel()

	for _, uri := range []string{
		"//example.com/a.png",
		"\x01\x02//example.com/a.png",
		"https://example.com/a.png",
		"\x01https://example.com/a.png",
	} {
		if !isSafeURIWithAudit(uri, NoOpAuditRecorder{}) {
			t.Errorf("isSafeURIWithAudit(%q) = false, want true", uri)
		}
		if containsDangerousScheme(uri) {
			t.Errorf("containsDangerousScheme(%q) = true, want false", uri)
		}
	}
}

func TestIsValidDataURL(t *testing.T) {
	tests := []struct {
		name  string
		url   string
		valid bool
	}{
		{"not data URL", "https://example.com", false},
		{"no comma", "data:text/html", false},
		{"just data:", "data:,", false},
		{"valid image png", "data:image/png;base64,iVBORw0KG", true},
		{"valid image gif", "data:image/gif;base64,R0lGODlh", true},
		{"valid font", "data:font/woff2;base64,ABC123", true},
		{"control characters", "data:text/html,\x00\x01", false},
		{"del character", "data:text/html,\x7f", false},
		{"valid base64", "data:image/png;base64,ABC123", true},
		{"invalid base64 chars with control", "data:image/png;base64,\x01\x02", false},
		{"unsafe text html", "data:text/html,<script>", false},
		{"unsafe text plain", "data:text/plain,abc", false},
		{"too large", "data:image/png;base64," + string(make([]byte, 100001)), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isValidDataURLWithAudit(tt.url, NoOpAuditRecorder{})
			if result != tt.valid {
				t.Errorf("isValidDataURLWithAudit(%q) = %v, want %v", tt.url, result, tt.valid)
			}
		})
	}
}

// TestNormalizeFullwidthToASCII covers the fullwidth->ASCII normalization used
// to defeat scheme/keyword obfuscation. This guard previously had zero direct
// coverage. Ranges used: U+FF01..U+FF5E shift by -0xFEE0.
func TestNormalizeFullwidthToASCII(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"ascii passthrough no fullwidth", "hello world", "hello world"},
		{"single fullwidth letter", "Ａ", "A"}, // Ａ -> A
		{"fullwidth digit", "１", "1"},         // １ -> 1
		{"fullwidth word", "Ｊａｖａ", "Java"},    // Ｊａｖａ -> Java
		{"fullwidth scheme bypass", "ｊａｖａｓｃｒｉｐｔ：", "javascript:"},
		{"mixed fullwidth and ascii", "ＡＢＣ" + "123", "ABC123"},
		{"range lower bound converts", "！", "!"},   // ！-> !
		{"range upper bound converts", "～", "~"},   // ～ -> ~
		{"just below range passthrough", "＀", "＀"}, // ￀ unchanged
		{"just above range passthrough", "｟", "｟"}, // ￟ unchanged
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := normalizeFullwidthToASCII(tt.in); got != tt.want {
				t.Errorf("normalizeFullwidthToASCII(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestFindBodyElement covers the success path and both nil-return paths of
// findBodyElement (non-DocumentNode input, and a DocumentNode with no body).
func TestFindBodyElement(t *testing.T) {
	t.Parallel()

	t.Run("document with direct body child returns body node", func(t *testing.T) {
		t.Parallel()
		// findBodyElement descends the subtree (FindElementByTag), so both this
		// hand-built direct-child shape and a parser-shaped document
		// (Document -> html -> body) resolve. Both are covered below.
		doc := &html.Node{Type: html.DocumentNode}
		body := &html.Node{Type: html.ElementNode, Data: "body"}
		doc.AppendChild(body)
		got := findBodyElement(doc)
		if got == nil {
			t.Fatal("findBodyElement returned nil for a document with a direct <body> child")
		}
		if got != body {
			t.Error("findBodyElement returned a node other than the body child")
		}
		if got.Data != "body" {
			t.Errorf("returned node Data = %q, want %q", got.Data, "body")
		}
	})

	t.Run("non document node returns nil", func(t *testing.T) {
		t.Parallel()
		// An element node named "body" must still be rejected: the function
		// only walks a DocumentNode.
		elem := &html.Node{Type: html.ElementNode, Data: "body"}
		if got := findBodyElement(elem); got != nil {
			t.Errorf("findBodyElement on an ElementNode returned %v, want nil", got)
		}
	})

	t.Run("document without body returns nil", func(t *testing.T) {
		t.Parallel()
		// Build a DocumentNode whose only child is <html> with no <body>.
		doc := &html.Node{Type: html.DocumentNode}
		htmlNode := &html.Node{Type: html.ElementNode, Data: "html"}
		doc.AppendChild(htmlNode)
		if got := findBodyElement(doc); got != nil {
			t.Errorf("findBodyElement on a body-less document returned %v, want nil", got)
		}
	})

	t.Run("parser-shaped document finds the nested body", func(t *testing.T) {
		t.Parallel()
		// The shape html.Parse actually produces: <body> is a grandchild of the
		// document node, below <html>. This is the case a direct-children scan
		// missed for every real document.
		doc := mustParseHTML(t, `<html><head><title>t</title></head><body><p>x</p></body></html>`)
		got := findBodyElement(doc)
		if got == nil {
			t.Fatal("findBodyElement returned nil for a parser-shaped document")
		}
		if got.Parent == nil || got.Parent.Data != "html" {
			t.Errorf("returned node's parent = %v, want the <html> element", got.Parent)
		}
	})
}

// TestSanitizeSVGDataURLAuditTruncation verifies the SVG data-URL block passes
// a truncated URL to the audit recorder. data: URLs are exempt from the
// maxURLLength gate in isSafeURIWithAudit and this branch runs before the
// maxDataURILength check inside isValidDataURLWithAudit, so it can receive a
// value as large as MaxInputSize; recording it verbatim would let a single
// attribute flood the audit log with megabytes (GEN-001 audit finding).
func TestSanitizeSVGDataURLAuditTruncation(t *testing.T) {
	t.Parallel()

	hugeSVG := "data:image/svg+xml," + strings.Repeat("A", 200_000)
	audit := &auditCapture{}
	if isSafeURIWithAudit(hugeSVG, audit) {
		t.Fatal("isSafeURIWithAudit should reject an SVG data URL")
	}
	if len(audit.blockedURLs) != 1 {
		t.Fatalf("recorded %d blocked URLs, want 1", len(audit.blockedURLs))
	}
	if got, want := audit.blockedURLs[0], TruncateAuditURL(hugeSVG); got != want {
		t.Errorf("recorded URL = %d bytes, want the truncated form (%d bytes)",
			len(got), len(want))
	}
	if !strings.HasSuffix(audit.blockedURLs[0], "...[truncated]") {
		t.Error("recorded URL should carry the truncation marker")
	}
}

// referenceContainsDangerousScheme is the pre-fast-path implementation of
// containsDangerousScheme, kept verbatim as the differential oracle for the
// printable-ASCII fast path now at the top of that function.
func referenceContainsDangerousScheme(uri string) bool {
	if uri == "" {
		return false
	}
	normalized := normalizeURIForSecurity(uri)
	trimmed := strings.TrimSpace(normalized)
	schemeStripped := strings.Trim(trimmed, c0ControlOrSpace)
	lowerURI := strings.ToLower(stripURLWhitespace(schemeStripped))

	if isDangerousScheme(lowerURI, "javascript:") ||
		isDangerousScheme(lowerURI, "vbscript:") ||
		isDangerousScheme(lowerURI, "file:") {
		return true
	}
	if strings.HasPrefix(schemeStripped, "//") {
		// Mirror production's protocolRelativeRemainder policy, which keys
		// the "//" test off schemeStripped (C0-stripped on both sides) and
		// strips the full C0-or-space set after the slashes. The pre-fix
		// reference keyed off trimmed (C0 prefix retained) with a
		// " \t\n\r"-only TrimLeft — both halves of the C0 bypass that
		// production fixed (see TestProtocolRelativeC0Bypass).
		restLower := strings.ToLower(stripURLWhitespace(strings.TrimLeft(schemeStripped[2:], c0ControlOrSpace)))
		if isDangerousScheme(restLower, "javascript:") ||
			isDangerousScheme(restLower, "vbscript:") ||
			isDangerousScheme(restLower, "data:") ||
			isDangerousScheme(restLower, "file:") {
			return true
		}
	}
	return false
}

// TestContainsDangerousSchemeFastPathEquivalence drives both the optimized
// containsDangerousScheme and its reference pipeline over a corpus of scheme
// disguises and requires identical verdicts.
func TestContainsDangerousSchemeFastPathEquivalence(t *testing.T) {
	corpus := []string{
		"javascript:alert(1)",
		"JavaScript:alert(1)",
		"JAVASCRIPT:alert(1)",
		"vbscript:msg",
		"file:///etc/passwd",
		"FILE:///x",
		"javascript\t:alert(1)",
		"\x01javascript:alert(1)",
		" javascript:alert(1)",
		"//javascript:alert(1)",
		"\x01\x02//javascript:alert(1)", // C0 before the scheme: the pre-fix oracle diverged here
		"// javascript:alert(1)",
		"//vbscript:x",
		"//data:text/html,x",
		"//file:/x",
		"ｊａｖａｓｃｒｉｐｔ:alert(1)", // fullwidth
		"https://ok.test/a.mp4",
		"/relative/path",
		"mailto:a@b.test",
		"data:image/png;base64,AAAA",
		"http://file.example.com/", // "file." substring, not a scheme
		"notjavascript:x",
		"xjavascript:x",
		"a\tb\rc\nd",
		"sp ace.js",
		";drop;",
		strings.Repeat("j", 64) + ":x",
	}
	for _, uri := range corpus {
		want := referenceContainsDangerousScheme(uri)
		got := containsDangerousScheme(uri)
		if got != want {
			t.Errorf("containsDangerousScheme(%q) = %v, reference = %v", uri, got, want)
		}
		// The exported wrapper (the root package's detected-base gate) must
		// stay behaviorally identical to the unexported predicate — invoke it
		// directly on the whole corpus so a copy of the policy cannot drift.
		if exported := ContainsDangerousScheme(uri); exported != want {
			t.Errorf("ContainsDangerousScheme(%q) = %v, reference = %v (exported wrapper drifted)", uri, exported, want)
		}
	}
}

// TestIsPlainPrintableASCIIPartitions pins the fast-path predicate: printable
// ASCII passes; whitespace, controls, DEL, and any 8-bit byte fail.
func TestIsPlainPrintableASCIIPartitions(t *testing.T) {
	for b := 0; b < 256; b++ {
		s := string([]byte{byte(b)})
		want := b >= 0x21 && b <= 0x7E
		if got := isPlainPrintableASCII(s); got != want {
			t.Errorf("isPlainPrintableASCII(%q) = %v, want %v", s, got, want)
		}
	}
	if isPlainPrintableASCII("") {
		t.Error("empty string must not be plain printable ASCII")
	}
}

// ---------------------------------------------------------------------------
// Audit-mode sanitization boundaries (from boundary_gaps_test.go)
// ---------------------------------------------------------------------------

// TestNoOpAuditRecorder pins that the no-op recorder accepts every call and
// records nothing — the guarantee sanitization relies on when audit is off.
func TestNoOpAuditRecorder(t *testing.T) {
	t.Parallel()

	var r AuditRecorder = NoOpAuditRecorder{}
	r.RecordBlockedTag("script")
	r.RecordBlockedAttr("onclick", "evil()")
	r.RecordBlockedURL("javascript:alert(1)", "javascript scheme")

	// No panic and no observable state is the entire contract.
}

// TestSanitizeHTMLWithAuditBoundaries covers the empty-input early return and
// the body extraction path of SanitizeHTMLWithAudit, asserting that blocked
// tags are reported through the recorder.
func TestSanitizeHTMLWithAuditBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("empty input returns empty", func(t *testing.T) {
		t.Parallel()
		if got := SanitizeHTMLWithAudit("", &auditCapture{}); got != "" {
			t.Errorf("SanitizeHTMLWithAudit(\"\") = %q, want empty", got)
		}
	})

	t.Run("dangerous tags removed and reported", func(t *testing.T) {
		t.Parallel()
		audit := &auditCapture{}
		got := SanitizeHTMLWithAudit(
			`<p>keep <b>this</b></p><script>alert(1)</script>`, audit)

		if strings.Contains(got, "<script>") || strings.Contains(got, "alert(1)") {
			t.Errorf("script tag survived sanitization: %q", got)
		}
		if !strings.Contains(got, "keep") {
			t.Errorf("benign content was dropped: %q", got)
		}
		found := false
		for _, tag := range audit.blockedTags {
			if tag == "script" {
				found = true
			}
		}
		if !found {
			t.Errorf("blocked <script> removal was not reported; got %v", audit.blockedTags)
		}
	})

	t.Run("NoOp recorder keeps sanitization silent", func(t *testing.T) {
		t.Parallel()
		// Contract note: SanitizeHTMLWithAudit requires a non-nil recorder —
		// a nil interface panics on the first blocked tag (sanitize.go calls
		// audit.RecordBlockedTag unconditionally). SanitizeHTML satisfies
		// this by always passing NoOpAuditRecorder{}; callers that want no
		// auditing must do the same.
		got := SanitizeHTMLWithAudit(`<p>content</p><script>x</script>`, NoOpAuditRecorder{})
		if strings.Contains(got, "<script>") {
			t.Errorf("script tag survived sanitization: %q", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Audit-URL truncation and srcset/ping sanitization (from p2_regression_test.go)
// ---------------------------------------------------------------------------

// TestTruncateAuditURLRuneSafe pins that audit-URL truncation never splits a
// multi-byte rune and leaves short URLs untouched.
func TestTruncateAuditURLRuneSafe(t *testing.T) {
	t.Parallel()
	url := strings.Repeat("中", 300)
	got := TruncateAuditURL(url)
	if !utf8.ValidString(got) {
		t.Errorf("TruncateAuditURL produced invalid UTF-8: %q", got)
	}
	if TruncateAuditURL("short") != "short" {
		t.Error("TruncateAuditURL altered a short URL")
	}
}

// TestSrcsetAndPingSanitized pins that javascript: srcset candidates and
// scriptable data: ping values are audited/blocked while legitimate srcset
// lists pass through unchanged.
func TestSrcsetAndPingSanitized(t *testing.T) {
	t.Parallel()
	rec := &auditCapture{}
	SanitizeHTMLWithAudit(`<img src="ok.png" srcset="javascript:alert(1) 1x">`, rec)
	if len(rec.blockedURLs) == 0 {
		t.Error("javascript: srcset value was not audited/blocked")
	}
	rec2 := &auditCapture{}
	SanitizeHTMLWithAudit(`<a href="ok.html" ping="data:text/html,x">y</a>`, rec2)
	if len(rec2.blockedURLs) == 0 {
		t.Error("scriptable data: ping value was not audited/blocked")
	}
	rec3 := &auditCapture{}
	out := SanitizeHTMLWithAudit(`<img src="ok.png" srcset="a.png 1x, b.png 2x">`, rec3)
	if len(rec3.blockedURLs) != 0 || !strings.Contains(out, `srcset="a.png 1x, b.png 2x"`) {
		t.Errorf("legitimate srcset altered or blocked: %q (blocked=%d)", out, len(rec3.blockedURLs))
	}
}

// ---------------------------------------------------------------------------
// Reader-mode DOM sanitizer boundaries ([FIX-001] boundary additions)
// ---------------------------------------------------------------------------

// TestSanitizeDOMReaderBoundaries pins the nil-document guard and the
// reader-mode <button> unwrap contract: a button inside a kept chrome region
// loses its control surface but preserves the visible label text.
func TestSanitizeDOMReaderBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("nil document is a no-op", func(t *testing.T) {
		t.Parallel()
		SanitizeDOMReader(nil, NoOpAuditRecorder{}) // must not panic
	})

	t.Run("button unwrapped, label kept", func(t *testing.T) {
		t.Parallel()
		doc, err := html.Parse(strings.NewReader(
			`<html><body><nav><button class="menu-toggle">Open menu</button><a href="/x">x</a></nav></body></html>`))
		if err != nil {
			t.Fatal(err)
		}
		SanitizeDOMReader(doc, NoOpAuditRecorder{})

		out := GetTextContent(doc)
		if !strings.Contains(out, "Open menu") {
			t.Errorf("button label lost in reader mode: %q", out)
		}
		hasButton := false
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n != nil {
				if n.Type == html.ElementNode && n.Data == "button" {
					hasButton = true
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
			}
		}
		walk(doc)
		if hasButton {
			t.Error("<button> element survived reader-mode sanitization")
		}
	})
}

// TestDataURLGatesDocumentedDivergence pins the documented, deliberate
// difference between the two data: URL gates: isValidDataURLWithAudit
// tolerates \r\n-folded base64 (the attribute may stay in the sanitized DOM —
// browsers strip the fold while decoding), while IsValidURL — whose accepted
// URLs enter output text as Markdown/HTML constructs, where a raw newline
// breaks the link destination — rejects it. The both-accept and both-reject
// cases frame the relationship; the policies and their rationale are
// documented at both scan sites.
func TestDataURLGatesDocumentedDivergence(t *testing.T) {
	t.Parallel()

	folded := "data:image/png;base64,AB\r\nCD"
	plain := "data:image/png;base64,ABCD"
	unsafe := "data:image/png;base64,A<B"

	if !isValidDataURLWithAudit(folded, NoOpAuditRecorder{}) {
		t.Error("sanitizer gate rejected folded base64 (it must tolerate the fold for DOM retention)")
	}
	if IsValidURL(folded) {
		t.Error("IsValidURL accepted folded base64 (the output-facing gate must reject raw newlines)")
	}
	if !isValidDataURLWithAudit(plain, NoOpAuditRecorder{}) || !IsValidURL(plain) {
		t.Error("both gates must accept a plain well-formed base64 data URL")
	}
	if isValidDataURLWithAudit(unsafe, NoOpAuditRecorder{}) || IsValidURL(unsafe) {
		t.Error("both gates must reject a data part with markup bytes")
	}
}

// ---- Direct guards: URI-attr and data-URL boundaries ----

// TestSanitizeDirectGuards drives the URI-policy helpers' boundary branches
// that document-shaped sanitization cannot produce: orphan unwrap, oversize
// URIs on both the fast and the full policy path, the fold-search length
// guard, and the data-URL media-type edges.
func TestSanitizeDirectGuards(t *testing.T) {
	t.Parallel()

	t.Run("unwrapNode orphan is a no-op", func(t *testing.T) {
		t.Parallel()
		orphan := &html.Node{Type: html.ElementNode, Data: "span"}
		unwrapNode(orphan) // must not panic or detach anything
	})

	t.Run("oversize URI blocked on the fast path", func(t *testing.T) {
		t.Parallel()
		audit := &auditCapture{}
		if isSafeURIWithAudit(strings.Repeat("a", maxURLLength+1), audit) {
			t.Error("oversize plain URI accepted")
		}
	})

	t.Run("oversize non-ASCII URI blocked on the full path", func(t *testing.T) {
		t.Parallel()
		audit := &auditCapture{}
		// Fullwidth bytes defeat the printable-ASCII fast path, forcing the
		// normalize-then-check route; the ceiling must still reject it.
		oversize := strings.Repeat("ａ", maxURLLength/3+10)
		if isSafeURIWithAudit(oversize, audit) {
			t.Error("oversize fullwidth URI accepted")
		}
	})

	t.Run("asciiFoldContains length guard", func(t *testing.T) {
		t.Parallel()
		if asciiFoldContains("ab", "abc") {
			t.Error("needle longer than haystack reported as contained")
		}
		if !asciiFoldContains("xJAVASCRIPTx", "javascript") {
			t.Error("case-folded containment missed")
		}
	})

	t.Run("containsDangerousScheme empty URI", func(t *testing.T) {
		t.Parallel()
		if containsDangerousScheme("") {
			t.Error("empty URI reported dangerous")
		}
	})

	t.Run("data-URL media-type edges", func(t *testing.T) {
		t.Parallel()
		audit := &auditCapture{}
		if isValidDataURLWithAudit("data:text/bogus;base64,SGVsbG8=", audit) {
			t.Error("non-whitelisted data media type accepted")
		}
		if _, ok := dataURLMediaType(""); ok {
			t.Error("empty media part accepted")
		}
	})
}
