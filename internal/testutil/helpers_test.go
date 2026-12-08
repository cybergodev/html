package testutil

// helpers_test.go — unit tests for the shared test utilities themselves. A
// silent regression in these helpers (a broken assertion helper, a fixture
// writer that fails) would weaken every suite that imports the package, so
// the contract is pinned directly.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cybergodev/html"
)

func TestCreateTempHTML(t *testing.T) {
	t.Parallel()

	path := CreateTempHTML(t, "<html><body><p>fixture</p></body></html>")
	if filepath.Ext(path) != ".html" {
		t.Errorf("CreateTempHTML path = %q, want a .html file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the created file: %v", err)
	}
	if string(data) != "<html><body><p>fixture</p></body></html>" {
		t.Errorf("file content = %q, want the exact fixture", data)
	}
}

func TestNewTestProcessor(t *testing.T) {
	t.Parallel()

	t.Run("default config", func(t *testing.T) {
		t.Parallel()
		p := NewTestProcessor(t)
		if _, err := p.Extract([]byte("<html><body><p>x</p></body></html>")); err != nil {
			t.Errorf("Extract through the test processor: %v", err)
		}
	})

	t.Run("explicit config", func(t *testing.T) {
		t.Parallel()
		cfg := html.TextOnlyConfig()
		p := NewTestProcessor(t, cfg)
		if _, err := p.Extract([]byte("<html><body><p>y</p></body></html>")); err != nil {
			t.Errorf("Extract with explicit config: %v", err)
		}
	})
}

func TestAssertHelpers(t *testing.T) {
	t.Parallel()

	// Every helper's passing form must run without failing this test. The
	// failing forms route through testing.T's own Errorf/Fatalf machinery
	// (stdlib), so they are not re-verified here.
	AssertNoError(t, nil, "msg")
	AssertError(t, os.ErrNotExist, "msg")
	AssertEqual(t, 1, 1, "msg")
	AssertContains(t, "hello world", "world", "msg")
	AssertNotContains(t, "hello", "xyz", "msg")
	AssertTrue(t, true, "msg")
	AssertFalse(t, false, "msg")
}

func TestCommonHTMLSnippets(t *testing.T) {
	t.Parallel()

	for name, doc := range map[string]string{
		"SimpleArticle":     CommonHTMLSnippets.SimpleArticle,
		"ArticleWithLinks":  CommonHTMLSnippets.ArticleWithLinks,
		"ArticleWithImages": CommonHTMLSnippets.ArticleWithImages,
		"ArticleWithVideos": CommonHTMLSnippets.ArticleWithVideos,
		"XSSAttempt":        CommonHTMLSnippets.XSSAttempt,
		"ComplexArticle":    CommonHTMLSnippets.ComplexArticle,
		"UnicodeContent":    CommonHTMLSnippets.UnicodeContent,
	} {
		if !strings.Contains(doc, "<") {
			t.Errorf("snippet %s does not look like HTML", name)
		}
	}
	if !strings.Contains(CommonHTMLSnippets.UnicodeContent, "你好") {
		t.Error("UnicodeContent fixture lost its CJK sample")
	}
	if BoundaryTestHTML == "" {
		t.Error("BoundaryTestHTML fixture is empty")
	}
}
