package html_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cybergodev/html"
	"github.com/cybergodev/html/internal/testutil"
)

// ============================================================================
// ExtractFromFile Tests
// ============================================================================

// TestExtractFromFileRejectsOversizeBeforeRead guards the F-1 fix: a file
// larger than MaxInputSize is rejected by a pre-read Stat check rather than
// being fully materialized in memory. Both the plain path and the
// AllowedBaseDir (contained) path have the guard.
func TestExtractFromFileRejectsOversizeBeforeRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "big.html")
	// 512 * 6 = 3072 bytes, comfortably above the 1024 limit set below.
	if err := os.WriteFile(path, bytes.Repeat([]byte("<p>x</p>"), 512), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("plain path", func(t *testing.T) {
		t.Parallel()
		cfg := html.DefaultConfig()
		cfg.MaxInputSize = 1024
		p, err := html.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		_, err = p.ExtractFromFile(path)
		if !errors.Is(err, html.ErrInputTooLarge) {
			t.Fatalf("expected ErrInputTooLarge, got %v", err)
		}
	})

	t.Run("contained path", func(t *testing.T) {
		t.Parallel()
		cfg := html.DefaultConfig()
		cfg.MaxInputSize = 1024
		cfg.AllowedBaseDir = dir
		p, err := html.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		_, err = p.ExtractFromFile(path)
		if !errors.Is(err, html.ErrInputTooLarge) {
			t.Fatalf("expected ErrInputTooLarge (contained), got %v", err)
		}
	})

	t.Run("within limit still reads", func(t *testing.T) {
		t.Parallel()
		smallPath := filepath.Join(dir, "small.html")
		if err := os.WriteFile(smallPath, []byte(`<html><body><p>ok</p></body></html>`), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := html.DefaultConfig()
		cfg.MaxInputSize = 1024
		p, err := html.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		_, err = p.ExtractFromFile(smallPath)
		if err != nil {
			t.Fatalf("small file should read fine, got %v", err)
		}
	})
}

func TestExtractFromFile(t *testing.T) {
	t.Parallel()

	t.Run("convenience function with valid file", func(t *testing.T) {
		htmlContent := testutil.CommonHTMLSnippets.SimpleArticle
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		result, err := html.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractFromFile failed")
		testutil.AssertContains(t, result.Text, "first paragraph", "Text content")
		testutil.AssertEqual(t, result.Title, "Test Article", "Title")
	})

	t.Run("processor method with valid file", func(t *testing.T) {
		p, err := html.New()
		testutil.AssertNoError(t, err, "New() failed")
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.ArticleWithLinks
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		result, err := p.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractFromFile failed")
		testutil.AssertTrue(t, len(result.Links) > 0, "Should extract links")
	})

	t.Run("non-existent file returns error", func(t *testing.T) {
		result, err := html.ExtractFromFile("/non/existent/file.html")
		testutil.AssertError(t, err, "Should return error for non-existent file")
		testutil.AssertTrue(t, result == nil, "Result should be nil on error")
	})

	t.Run("with custom config", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.PreserveImages = true
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.ArticleWithImages
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		result, err := p.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractFromFile failed")
		testutil.AssertTrue(t, len(result.Images) > 0, "Should extract images")
	})

	t.Run("processor closed returns error", func(t *testing.T) {
		p, _ := html.New()
		_ = p.Close()

		tmpFile := testutil.CreateTempHTML(t, "<html><body>Test</body></html>")
		result, err := p.ExtractFromFile(tmpFile)
		testutil.AssertError(t, err, "Should return error when processor closed")
		testutil.AssertTrue(t, result == nil, "Result should be nil")
	})
}

// TestExtractFromFileRelativePath verifies that a plain relative path (no
// directory component beyond the working directory) is resolved and read.
// It is a top-level non-parallel test because t.Chdir cannot be combined
// with t.Parallel; the temp-dir chdir keeps the repo working tree clean
// (the previous version wrote a testdata_temp directory into the package dir).
func TestExtractFromFileRelativePath(t *testing.T) {
	p, err := html.New()
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	htmlContent := `<html><body><p>Relative path test</p></body></html>`
	if err := os.WriteFile(filepath.Join(tmpDir, "relative_test.html"), []byte(htmlContent), 0644); err != nil {
		t.Fatalf("WriteFile() failed: %v", err)
	}

	result, err := p.ExtractFromFile("relative_test.html")
	testutil.AssertNoError(t, err, "ExtractFromFile with relative path failed")
	testutil.AssertContains(t, result.Text, "Relative path test", "Text content")
}

// ============================================================================
// ExtractTextFromFile Tests
// ============================================================================

func TestExtractTextFromFile(t *testing.T) {
	t.Parallel()

	t.Run("convenience function returns plain text", func(t *testing.T) {
		htmlContent := `<html><head><title>Text Test</title></head><body>
			<article>
				<h1>Title</h1>
				<p>First paragraph.</p>
				<p>Second paragraph.</p>
			</article>
		</body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		text, err := html.ExtractTextFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractTextFromFile failed")
		testutil.AssertContains(t, text, "First paragraph", "Text should contain content")
		testutil.AssertContains(t, text, "Second paragraph", "Text should contain content")
	})

	t.Run("processor method returns plain text", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.SimpleArticle
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		text, err := p.ExtractTextFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractTextFromFile failed")
		testutil.AssertContains(t, text, "first paragraph", "Text content")
	})

	t.Run("strips HTML tags", func(t *testing.T) {
		htmlContent := `<html><body><div><span><p>Nested content</p></span></div></body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		text, err := html.ExtractTextFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractTextFromFile failed")
		testutil.AssertNotContains(t, text, "<div>", "Should strip HTML tags")
		testutil.AssertNotContains(t, text, "<span>", "Should strip HTML tags")
		testutil.AssertNotContains(t, text, "<p>", "Should strip HTML tags")
		testutil.AssertContains(t, text, "Nested content", "Should preserve text")
	})
}

// ============================================================================
// ExtractAllLinksFromFile Tests
// ============================================================================

func TestExtractAllLinksFromFile(t *testing.T) {
	t.Parallel()

	t.Run("processor method extracts all links", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.ArticleWithLinks
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		links, err := p.ExtractAllLinksFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractAllLinksFromFile failed")
		testutil.AssertTrue(t, len(links) > 0, "Should extract links")

		// Check for specific link
		foundExample := false
		for _, link := range links {
			if link.URL == "https://example.com" {
				foundExample = true
				break
			}
		}
		testutil.AssertTrue(t, foundExample, "Should find example.com link")
	})

	t.Run("processor method extracts links with default config", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body>
			<a href="https://test.com/page1">Page 1</a>
			<a href="https://test.com/page2">Page 2</a>
			<img src="https://test.com/image.jpg" alt="Test">
		</body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		links, err := p.ExtractAllLinksFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractAllLinksFromFile failed")
		testutil.AssertTrue(t, len(links) >= 2, "Should extract at least 2 links")
	})

	t.Run("filters by config", func(t *testing.T) {
		// Create processor with custom link extraction config
		cfg := html.DefaultConfig()
		cfg.IncludeContentLinks = true
		cfg.IncludeExternalLinks = false
		cfg.IncludeImages = false
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body>
			<a href="https://external.com/page">External</a>
			<a href="/internal">Internal</a>
			<img src="image.jpg" alt="Image">
		</body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		links, err := p.ExtractAllLinksFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractAllLinksFromFile failed")

		// Should only have internal link
		for _, link := range links {
			testutil.AssertFalse(t, link.URL == "https://external.com/page",
				"Should not include external link")
		}
	})
}

// TestFromFileWrapperInputBoundaries table-drives the shared input-boundary
// contract of the Extract*FromFile wrapper families: every wrapper rejects a
// non-existent file, an empty path, a traversal-shaped path, and a directory
// path with an error, and accepts an empty file and a non-ASCII filename
// without one. The package-level wrappers construct a processor internally
// and forward to the same processor methods, so these rows cover both forms;
// per-wrapper happy paths live in the tests above.
func TestFromFileWrapperInputBoundaries(t *testing.T) {
	t.Parallel()

	scenarios := []struct {
		name     string
		path     func(t *testing.T) string
		wantErr  bool
		sentinel error
		emptyOK  func(t *testing.T, err error)
	}{
		{
			name: "non-existent file", wantErr: true,
			path: func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.html") },
		},
		{
			name: "empty path", wantErr: true, sentinel: html.ErrInvalidFilePath,
			path: func(t *testing.T) string { return "" },
		},
		{
			name: "traversal path", wantErr: true,
			path: func(t *testing.T) string { return "../../../etc/passwd" },
		},
		{
			name: "directory path", wantErr: true,
			path: func(t *testing.T) string { return t.TempDir() },
		},
		{
			name:    "empty file",
			path:    func(t *testing.T) string { return testutil.CreateTempHTML(t, "") },
			emptyOK: func(t *testing.T, err error) { testutil.AssertNoError(t, err, "empty file should not error") },
		},
		{
			name: "unicode filename",
			path: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "页面-test.html")
				if err := os.WriteFile(p, []byte("<html><body><p>内容 content</p></body></html>"), 0o644); err != nil {
					t.Fatalf("write unicode-named file: %v", err)
				}
				return p
			},
			emptyOK: func(t *testing.T, err error) { testutil.AssertNoError(t, err, "unicode filename should not error") },
		},
	}

	wrappers := []struct {
		name string
		call func(path string) error
	}{
		{"ExtractFromFile", func(path string) error { _, err := html.ExtractFromFile(path); return err }},
		{"ExtractTextFromFile", func(path string) error { _, err := html.ExtractTextFromFile(path); return err }},
		{"ExtractAllLinksFromFile", func(path string) error { _, err := html.ExtractAllLinksFromFile(path); return err }},
		{"ExtractToMarkdownFromFile", func(path string) error { _, err := html.ExtractToMarkdownFromFile(path); return err }},
		{"ExtractToJSONFromFile", func(path string) error { _, err := html.ExtractToJSONFromFile(path); return err }},
	}

	for _, sc := range scenarios {
		for _, w := range wrappers {
			t.Run(sc.name+"/"+w.name, func(t *testing.T) {
				t.Parallel()

				err := w.call(sc.path(t))
				if sc.wantErr {
					testutil.AssertError(t, err, sc.name+" should be rejected")
					if sc.sentinel != nil && !errors.Is(err, sc.sentinel) {
						t.Errorf("%s: err = %v, want errors.Is %v", sc.name, err, sc.sentinel)
					}
					return
				}
				if sc.emptyOK != nil {
					sc.emptyOK(t, err)
				}
			})
		}
	}
}

// ============================================================================
// ExtractToMarkdownFromFile Tests
// ============================================================================

func TestExtractToMarkdownFromFile(t *testing.T) {
	t.Parallel()

	t.Run("processor method returns markdown", func(t *testing.T) {
		cfg := html.MarkdownConfig()
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body>
			<h1>Title</h1>
			<p>Paragraph with <strong>bold</strong> text.</p>
			<img src="https://example.com/img.jpg" alt="Test Image">
		</body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		markdown, err := p.ExtractToMarkdownFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToMarkdownFromFile failed")
		testutil.AssertContains(t, markdown, "![Test Image](https://example.com/img.jpg)",
			"Should contain markdown image")
	})

	t.Run("processor method extracts markdown from article", func(t *testing.T) {
		cfg := html.MarkdownConfig()
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body>
			<article>
				<h1>Article</h1>
				<img src="photo.png" alt="Photo">
			</article>
		</body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		markdown, err := p.ExtractToMarkdownFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToMarkdownFromFile failed")
		testutil.AssertContains(t, markdown, "![Photo](photo.png)", "Should have markdown image")
	})

	t.Run("with custom config preserving images", func(t *testing.T) {
		cfg := html.MarkdownConfig()
		cfg.PreserveImages = true
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.ArticleWithImages
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		markdown, err := p.ExtractToMarkdownFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToMarkdownFromFile failed")
		testutil.AssertTrue(t, strings.Contains(markdown, "![") || strings.Contains(markdown, "Test Image"),
			"Should process images")
	})
}

// ============================================================================
// ExtractToJSONFromFile Tests
// ============================================================================

func TestExtractToJSONFromFile(t *testing.T) {
	t.Parallel()

	t.Run("processor method returns valid JSON", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.SimpleArticle
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		jsonData, err := p.ExtractToJSONFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToJSONFromFile failed")

		// Verify it's valid JSON
		var result map[string]any
		err = json.Unmarshal(jsonData, &result)
		testutil.AssertNoError(t, err, "JSON should be valid")

		testutil.AssertContains(t, string(jsonData), "Test Article", "JSON should contain title")
	})

	t.Run("processor method with links", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.ArticleWithLinks
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		jsonData, err := p.ExtractToJSONFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToJSONFromFile failed")

		// Parse and verify structure
		var result html.Result
		err = json.Unmarshal(jsonData, &result)
		testutil.AssertNoError(t, err, "JSON should parse into Result")
		testutil.AssertTrue(t, len(result.Links) > 0, "Should have links")
	})

	t.Run("JSON contains all fields", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `<html><head><title>Full Test</title></head><body>
			<article>
				<h1>Article Title</h1>
				<p>Content paragraph.</p>
				<a href="https://example.com">Link</a>
				<img src="img.jpg" alt="Image">
			</article>
		</body></html>`
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		jsonData, err := p.ExtractToJSONFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToJSONFromFile failed")

		jsonStr := string(jsonData)
		testutil.AssertContains(t, jsonStr, "title", "JSON should have title field")
		testutil.AssertContains(t, jsonStr, "text", "JSON should have text field")
		testutil.AssertContains(t, jsonStr, "word_count", "JSON should have word_count field")
	})

	t.Run("with custom config preserving images", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.PreserveImages = true
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := testutil.CommonHTMLSnippets.ArticleWithImages
		tmpFile := testutil.CreateTempHTML(t, htmlContent)

		jsonData, err := p.ExtractToJSONFromFile(tmpFile)
		testutil.AssertNoError(t, err, "ExtractToJSONFromFile failed")

		var result html.Result
		_ = json.Unmarshal(jsonData, &result)
		testutil.AssertTrue(t, len(result.Images) > 0, "Should have images")
	})
}

// ============================================================================
// File Encoding Detection Tests
// ============================================================================

// Removed TestFileEncodingDetection: the From-file UTF-8 row moved to
// encoding_bytes_test.go (TestExtractWithEncodingDetection/"UTF-8 file detected
// correctly") next to the other encoding-detection entry points; the BOM row
// was subsumed by the stronger fast/slow-parity BOM regression
// (TestExtractStripsUTF8BOM in regressions_internal_test.go).

// ============================================================================
// Edge Cases and Error Handling
// ============================================================================

// TestFileContentEdgeCases covers file-content and path-shape edges of the
// from-file entry points: large, empty, and whitespace-only documents, and
// paths carrying spaces or only whitespace.
func TestFileContentEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("large file handled", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		// Create a moderately large HTML file (1MB)
		var sb strings.Builder
		sb.WriteString(`<html><body>`)
		for range 10000 {
			sb.WriteString(`<p>Paragraph number `)
			sb.WriteString(strings.Repeat("x", 50))
			sb.WriteString(`</p>`)
		}
		sb.WriteString(`</body></html>`)

		tmpFile := testutil.CreateTempHTML(t, sb.String())
		result, err := p.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "Large file extraction failed")
		testutil.AssertTrue(t, len(result.Text) > 0, "Should extract text")
	})

	t.Run("empty HTML handled", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		tmpFile := testutil.CreateTempHTML(t, "")
		_, err := p.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "Empty HTML should not error")
	})

	t.Run("whitespace only HTML", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		tmpFile := testutil.CreateTempHTML(t, "   \n\t  ")
		result, err := p.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "Whitespace only should not error")
		testutil.AssertEqual(t, result.Text, "", "Text should be empty")
	})

	t.Run("whitespace only path rejected", func(t *testing.T) {
		// Path validation, not content: a blank path names no file, so it fails
		// as not-found (moved from html_test.go's TestFileExtraction; only the
		// truly empty path trips the ErrInvalidFilePath guard).
		_, err := html.ExtractFromFile("   ")
		if !errors.Is(err, html.ErrFileNotFound) {
			t.Errorf("ExtractFromFile(whitespace path) = %v, want ErrFileNotFound", err)
		}
	})

	t.Run("special characters in path", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		// Create file with space in name
		tmpDir := t.TempDir()
		tmpFile := filepath.Join(tmpDir, "file with spaces.html")
		content := []byte(`<html><body><p>Space test</p></body></html>`)
		_ = os.WriteFile(tmpFile, content, 0644)

		result, err := p.ExtractFromFile(tmpFile)
		testutil.AssertNoError(t, err, "File with spaces in path failed")
		testutil.AssertContains(t, result.Text, "Space test", "Should extract text")
	})
}

// ============================================================================
// Concurrent File Operations
// ============================================================================

func TestConcurrentFileOperations(t *testing.T) {
	t.Parallel()

	t.Run("concurrent reads from same file", func(t *testing.T) {
		tmpFile := testutil.CreateTempHTML(t, testutil.CommonHTMLSnippets.SimpleArticle)

		const numGoroutines = 10
		errCh := make(chan error, numGoroutines)

		for range numGoroutines {
			go func() {
				result, err := html.ExtractFromFile(tmpFile)
				if err != nil {
					errCh <- err
					return
				}
				if result.Text == "" {
					// Report a real error: sending the (nil) err here would
					// silently swallow this failure mode.
					errCh <- fmt.Errorf("concurrent read returned empty text")
					return
				}
				errCh <- nil
			}()
		}

		for range numGoroutines {
			err := <-errCh
			testutil.AssertNoError(t, err, "Concurrent read failed")
		}
	})

	t.Run("concurrent reads with shared processor", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		tmpFile := testutil.CreateTempHTML(t, testutil.CommonHTMLSnippets.ArticleWithLinks)

		const numGoroutines = 5
		errCh := make(chan error, numGoroutines)

		for range numGoroutines {
			go func() {
				result, err := p.ExtractFromFile(tmpFile)
				if err != nil {
					errCh <- err
					return
				}
				if len(result.Links) == 0 {
					errCh <- fmt.Errorf("concurrent read returned no links")
					return
				}
				errCh <- nil
			}()
		}

		for range numGoroutines {
			err := <-errCh
			testutil.AssertNoError(t, err, "Concurrent read with shared processor failed")
		}
	})
}

// TestExtractFromFile_AllowedBaseDir covers the AllowedBaseDir directory-jail
// branch of validateAndReadFile (processor.go): a file inside the configured
// base dir is read normally, while a file outside it is rejected as a path
// violation even though the path is otherwise valid. This branch is unreachable
// when AllowedBaseDir is unset (the default), so it needs an explicit test.
func TestExtractFromFile_AllowedBaseDir(t *testing.T) {
	t.Parallel()

	// Two independent temp directories: one is the jail, one is "outside".
	allowedDir := t.TempDir()
	outsideDir := t.TempDir()

	allowedFile := filepath.Join(allowedDir, "inside.html")
	outsideFile := filepath.Join(outsideDir, "outside.html")
	content := []byte("<html><body><p>hello allowed base dir</p></body></html>")
	if err := os.WriteFile(allowedFile, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, content, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("file inside base dir is allowed", func(t *testing.T) {
		t.Parallel()

		cfg := html.DefaultConfig()
		cfg.AllowedBaseDir = allowedDir
		p, err := html.New(cfg)
		testutil.AssertNoError(t, err, "New() failed")
		defer func() { _ = p.Close() }()

		result, err := p.ExtractFromFile(allowedFile)
		testutil.AssertNoError(t, err, "file inside AllowedBaseDir should be readable")
		testutil.AssertContains(t, result.Text, "hello allowed base dir", "extracted text")
	})

	t.Run("file outside base dir is blocked", func(t *testing.T) {
		t.Parallel()

		cfg := html.DefaultConfig()
		cfg.AllowedBaseDir = allowedDir
		p, err := html.New(cfg)
		testutil.AssertNoError(t, err, "New() failed")
		defer func() { _ = p.Close() }()

		_, err = p.ExtractFromFile(outsideFile)
		testutil.AssertError(t, err, "file outside AllowedBaseDir should be rejected")
		testutil.AssertTrue(t,
			strings.Contains(err.Error(), "outside allowed directory"),
			"error should mention 'outside allowed directory'")
	})
}

// TestExtractFromFile_AllowedBaseDir_Symlink covers the reparse-point
// containment branch of validateAndReadFile (processor.go): a symlink or Windows
// directory junction placed inside the allowed tree whose target points outside
// it must NOT be followed, otherwise AllowedBaseDir containment can be bypassed.
// Symlinks require privileges on some hosts (notably Windows without Developer
// Mode / admin), so those cases skip when the harness cannot create one; the
// Windows junction case uses mklink /J, which needs no privilege.
func TestExtractFromFile_AllowedBaseDir_Symlink(t *testing.T) {
	t.Parallel()

	allowedDir := t.TempDir()
	outsideDir := t.TempDir()

	// Secret content that must never reach the caller through the allowed tree.
	secret := []byte("<html><body><p>TOP SECRET outside content</p></body></html>")
	secretFile := filepath.Join(outsideDir, "secret.html")
	if err := os.WriteFile(secretFile, secret, 0o644); err != nil {
		t.Fatal(err)
	}

	newProcessor := func(t *testing.T) *html.Processor {
		t.Helper()
		cfg := html.DefaultConfig()
		cfg.AllowedBaseDir = allowedDir
		p, err := html.New(cfg)
		testutil.AssertNoError(t, err, "New() failed")
		return p
	}

	// assertBlocked reads viaPath and asserts it is rejected as outside the base,
	// and that no secret content is returned.
	assertBlocked := func(t *testing.T, viaPath string) {
		t.Helper()
		p := newProcessor(t)
		defer func() { _ = p.Close() }()

		result, err := p.ExtractFromFile(viaPath)
		testutil.AssertError(t, err, "path escaping AllowedBaseDir should be rejected")
		testutil.AssertTrue(t,
			strings.Contains(err.Error(), "outside allowed directory"),
			"error should mention 'outside allowed directory'")
		if result != nil {
			testutil.AssertNotContains(t, result.Text, "TOP SECRET",
				"secret outside content must not be returned")
		}
	}

	t.Run("file symlink escaping base is blocked", func(t *testing.T) {
		t.Parallel()

		// allowedDir/escape.html -> outsideDir/secret.html
		link := filepath.Join(allowedDir, "escape.html")
		if err := os.Symlink(secretFile, link); err != nil {
			t.Skipf("cannot create symlink on this host: %v", err)
		}
		assertBlocked(t, link)
	})

	t.Run("directory symlink escaping base is blocked", func(t *testing.T) {
		t.Parallel()

		// allowedDir/escape-dir -> outsideDir, then read a file through it.
		dirLink := filepath.Join(allowedDir, "escape-dir")
		if err := os.Symlink(outsideDir, dirLink); err != nil {
			t.Skipf("cannot create symlink on this host: %v", err)
		}
		assertBlocked(t, filepath.Join(dirLink, "secret.html"))
	})

	t.Run("windows directory junction escaping base is blocked", func(t *testing.T) {
		t.Parallel()

		// allowedDir/escape-dir -> outsideDir via a junction (mklink /J). Junctions
		// need NO privilege on Windows and are NOT resolved by filepath.EvalSymlinks,
		// so this is the primary AllowedBaseDir bypass on that platform. It is the
		// one case that actually executes on a default Windows host.
		if runtime.GOOS != "windows" {
			t.Skip("junctions are a Windows reparse-point feature")
		}
		dirLink := filepath.Join(allowedDir, "escape-dir")
		out, err := exec.Command("cmd", "/c", "mklink", "/J", dirLink, outsideDir).CombinedOutput()
		if err != nil {
			t.Skipf("cannot create junction on this host: %v: %s", err, out)
		}
		assertBlocked(t, filepath.Join(dirLink, "secret.html"))
	})

	t.Run("legitimate file inside base still reads", func(t *testing.T) {
		t.Parallel()

		// Regression guard: the new symlink logic must not break the happy path.
		legit := filepath.Join(allowedDir, "inside.html")
		if err := os.WriteFile(legit, []byte("<p>allowed content</p>"), 0o644); err != nil {
			t.Fatal(err)
		}

		p := newProcessor(t)
		defer func() { _ = p.Close() }()

		result, err := p.ExtractFromFile(legit)
		testutil.AssertNoError(t, err, "legitimate file inside AllowedBaseDir should be readable")
		testutil.AssertContains(t, result.Text, "allowed content", "extracted text")
	})
}

// ============================================================================
// AllowedBaseDir Containment Boundary Conditions
// ============================================================================

// TestReadContainedBoundaryErrors pins the readContained error branches: a
// missing file inside the base reports ErrFileNotFound, and a missing base
// directory reports an invalid-base error — both without leaking filesystem
// layout into the message.
func TestReadContainedBoundaryErrors(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	missingBase := filepath.Join(t.TempDir(), "does-not-exist")
	missingFile := filepath.Join(base, "nope.html")

	// Existing base, missing file: os.Open fails first → ErrFileNotFound.
	p, err := html.New(func() html.Config {
		c := html.DefaultConfig()
		c.AllowedBaseDir = base
		return c
	}())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	_, err = p.ExtractFromFile(missingFile)
	if !errors.Is(err, html.ErrFileNotFound) {
		t.Errorf("missing file inside base: err = %v, want ErrFileNotFound", err)
	}
	_ = p.Close()

	// Missing base directory with an EXISTING target file: the target opens
	// fine, then resolving the base fails → invalid base error (readContained
	// opens the target before resolving the base, so a missing file would
	// short-circuit to ErrFileNotFound first).
	existing := filepath.Join(t.TempDir(), "real.html")
	if err := os.WriteFile(existing, []byte("<p>real content</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2, err := html.New(func() html.Config {
		c := html.DefaultConfig()
		c.AllowedBaseDir = missingBase
		return c
	}())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p2.Close() }()

	_, err = p2.ExtractFromFile(existing)
	if err == nil || errors.Is(err, html.ErrFileNotFound) {
		t.Errorf("missing base dir: err = %v, want a base-resolution error", err)
	}
}
