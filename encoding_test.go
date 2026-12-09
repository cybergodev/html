package html_test

// encoding_test.go — black-box tests for charset detection and conversion as
// reached through the public Extract-family entry points (bytes input, file
// input, forced-charset override, and per-output-format variants). Merged from
// the encoding section of the former file_io_test.go grab-bag, where it sat
// unrelated to the file-I/O subject.

import (
	"os"
	"strings"
	"testing"

	"github.com/cybergodev/html"
	"github.com/cybergodev/html/internal/testutil"
)

// TestExtractWithEncodingDetection tests automatic encoding detection in Extract.
func TestExtractWithEncodingDetection(t *testing.T) {
	t.Run("Windows-1252 encoded HTML", func(t *testing.T) {
		// Read actual Windows-1252 file
		testFile := "dev_test/Source Files/a2025q310-qexx311.html"
		if _, err := os.Stat(testFile); os.IsNotExist(err) {
			t.Skip("Test file not found")
		}

		// Read file bytes
		htmlBytes, err := os.ReadFile(testFile)
		if err != nil {
			t.Fatalf("Failed to read test file: %v", err)
		}

		// Extract using bytes method (with encoding detection)
		result, err := html.Extract(htmlBytes)
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}

		// Verify UTF-8 output
		if !strings.Contains(result.Text, "registrant's") {
			t.Errorf("Expected UTF-8 apostrophes, got: %s", result.Text)
		}

		// Verify no garbled characters
		if strings.Contains(result.Text, "�") {
			t.Error("Found replacement character, encoding may not be detected correctly")
		}
	})

	t.Run("UTF-8 encoded HTML", func(t *testing.T) {
		htmlContent := `<html><head><meta charset="utf-8"></head><body><p>Hello 世界</p></body></html>`
		htmlBytes := []byte(htmlContent)

		result, err := html.Extract(htmlBytes)
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}

		if !strings.Contains(result.Text, "Hello 世界") {
			t.Errorf("Expected 'Hello 世界', got: %s", result.Text)
		}
	})

	t.Run("UTF-8 file detected correctly", func(t *testing.T) {
		// From-file variant (moved from file_io_test.go's
		// TestFileEncodingDetection; its "UTF-8 BOM handled" sibling was
		// subsumed by the stronger fast/slow-parity BOM regression,
		// TestExtractStripsUTF8BOM in regressions_internal_test.go).
		htmlContent := `<html><head><meta charset="UTF-8"></head><body><p>UTF-8 Content: 你好</p></body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		result, err := html.ExtractFromFile(tmpFile)
		if err != nil {
			t.Fatalf("ExtractFromFile failed: %v", err)
		}
		if !strings.Contains(result.Text, "你好") {
			t.Errorf("Should preserve Chinese characters, got: %s", result.Text)
		}
	})
}

// TestExtractToMarkdownEncoding tests automatic encoding detection in
// ExtractToMarkdown. (The former dev_test-fixture Windows-1252 subtest was
// removed: it asserted the same "registrant's" decode as
// TestExtractWithEncodingDetection through a wrapper sharing one detect path.)
func TestExtractToMarkdownEncoding(t *testing.T) {
	t.Run("UTF-8 to Markdown", func(t *testing.T) {
		htmlContent := `<html><body><p>Hello 世界 © 2025</p></body></html>`
		htmlBytes := []byte(htmlContent)

		cfg := html.MarkdownConfig()
		p, err := html.New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		markdown, err := p.ExtractToMarkdown(htmlBytes)
		if err != nil {
			t.Fatalf("ExtractToMarkdown failed: %v", err)
		}

		if !strings.Contains(markdown, "Hello 世界") {
			t.Errorf("Expected 'Hello 世界', got: %s", markdown)
		}

		if !strings.Contains(markdown, "©") {
			t.Errorf("Expected copyright symbol")
		}
	})
}

// TestExtractTextEncoding tests automatic encoding detection in ExtractText.
// (The former dev_test-fixture Windows-1252 subtest was removed for the same
// reason as in TestExtractToMarkdownEncoding above.)
func TestExtractTextEncoding(t *testing.T) {
	t.Run("UTF-8 text extraction", func(t *testing.T) {
		htmlContent := `<html><body><p>Hello 世界 — Test</p></body></html>`
		htmlBytes := []byte(htmlContent)

		text, err := html.ExtractText(htmlBytes)
		if err != nil {
			t.Fatalf("ExtractText failed: %v", err)
		}

		if !strings.Contains(text, "Hello 世界") {
			t.Errorf("Expected 'Hello 世界', got: %s", text)
		}
	})
}

// TestExtractAllLinksWithEncoding tests automatic encoding detection in ExtractAllLinks.
func TestExtractAllLinksWithEncoding(t *testing.T) {
	t.Run("UTF-8 HTML with links", func(t *testing.T) {
		htmlContent := `<html><body>
			<a href="https://example.com">Example</a>
			<a href="/relative">Relative Link</a>
		</body></html>`
		htmlBytes := []byte(htmlContent)

		p, err := html.New()
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		links, err := p.ExtractAllLinks(htmlBytes)
		if err != nil {
			t.Fatalf("ExtractAllLinks failed: %v", err)
		}

		if len(links) != 2 {
			t.Errorf("Expected 2 links, got %d", len(links))
		}
	})

	t.Run("Windows-1252 HTML with links", func(t *testing.T) {
		// Create Windows-1252 HTML with smart quotes in link text
		htmlBytes := []byte(`<html><head><meta charset="windows-1252"></head>
		<body><a href="/test">Company's Website</a></body></html>`)

		p, err := html.New()
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		links, err := p.ExtractAllLinks(htmlBytes)
		if err != nil {
			t.Fatalf("ExtractAllLinks failed: %v", err)
		}

		if len(links) != 1 {
			t.Fatalf("Expected 1 link, got %d", len(links))
		}

		// Verify the apostrophe is correctly decoded
		if !strings.Contains(links[0].Title, "Company's") {
			t.Errorf("Expected 'Company's', got: %s", links[0].Title)
		}
	})
}

// TestExtractWithForcedEncoding tests forced encoding override. The input uses
// Windows-1252 bytes (0x92 = right single quotation mark, U+2019), which are
// invalid UTF-8, so forcing windows-1252 genuinely exercises the override-decode
// path. Previously the input was plain ASCII and the forced-encoding branch was
// never hit.
func TestExtractWithForcedEncoding(t *testing.T) {
	// 0x92 is the Windows-1252 right single quotation mark; as a lone byte it is
	// invalid UTF-8, so auto-detection would fail without the forced charset.
	htmlBytes := []byte("<html><body><p>Company\x92s</p></body></html>")

	cfg := html.DefaultConfig()
	cfg.Encoding = "windows-1252"
	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	result, err := p.Extract(htmlBytes)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	// Forced windows-1252 decoding must turn 0x92 into U+2019.
	if !strings.Contains(result.Text, "Company’s") {
		t.Errorf("Expected forced windows-1252 decode of 0x92 to '’', got: %q", result.Text)
	}
	// And there must be no UTF-8 replacement character (mis-decode marker).
	if strings.Contains(result.Text, "�") {
		t.Errorf("Found replacement character, forced decode may be wrong: %q", result.Text)
	}
}
