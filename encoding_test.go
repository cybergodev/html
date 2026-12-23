package html_test

// encoding_test.go — black-box tests for charset detection and conversion as
// reached through the public Extract-family entry points. The table-driven
// entry-point test feeds each API inline windows-1252 bytes (the 0x92
// smart-quote byte is invalid UTF-8, so only a correct windows-1252 decode
// yields U+2019 — no optional dev_test fixture required), plus one UTF-8
// passthrough representative. Forced-charset override keeps its own focused
// test below.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cybergodev/html"
)

// TestEncodingDetectionEntryPoints drives automatic charset detection through
// each public entry point. The FromFile wrappers funnel through the same
// detection path (their content/path boundaries are covered by
// file_io_test.go), so one bytes-input row per entry point pins the shared
// behavior.
func TestEncodingDetectionEntryPoints(t *testing.T) {
	t.Parallel()

	// win1252Doc wraps body markup in a document whose meta charset declares
	// windows-1252; the 0x92 byte is its right single quotation mark.
	win1252Doc := func(body string) []byte {
		return []byte(`<html><head><meta charset="windows-1252"></head><body>` + body + `</body></html>`)
	}
	utf8Doc := []byte(`<html><head><meta charset="utf-8"></head><body><p>Hello 世界 © 2025</p></body></html>`)

	tests := []struct {
		name         string
		input        []byte
		entry        func([]byte) (string, error)
		wantContains []string
		denyContains []string
	}{
		{
			name:  "Extract decodes windows-1252 smart quote",
			input: win1252Doc("<p>Company\x92s</p>"),
			entry: func(b []byte) (string, error) {
				r, err := html.Extract(b)
				if err != nil {
					return "", err
				}
				return r.Text, nil
			},
			wantContains: []string{"Company’s"},
			denyContains: []string{"\uFFFD"},
		},
		{
			name:  "ExtractToMarkdown decodes windows-1252 smart quote",
			input: win1252Doc("<p>Company\x92s © 2026</p>"),
			entry: func(b []byte) (string, error) {
				return html.ExtractToMarkdown(b, html.MarkdownConfig())
			},
			wantContains: []string{"Company’s", "©"},
			denyContains: []string{"\uFFFD"},
		},
		{
			name:  "ExtractText decodes windows-1252 smart quote",
			input: win1252Doc("<p>Company\x92s</p>"),
			entry: func(b []byte) (string, error) {
				return html.ExtractText(b)
			},
			wantContains: []string{"Company’s"},
			denyContains: []string{"\uFFFD"},
		},
		{
			name: "ExtractAllLinks decodes windows-1252 anchor title",
			input: []byte("<html><head><meta charset=\"windows-1252\"></head>" +
				"<body><a href=\"/test\">Company\x92s Website</a></body></html>"),
			entry: func(b []byte) (string, error) {
				links, err := html.ExtractAllLinks(b)
				if err != nil {
					return "", err
				}
				if len(links) != 1 {
					return "", fmt.Errorf("got %d links, want 1: %+v", len(links), links)
				}
				return links[0].Title + " " + links[0].URL, nil
			},
			wantContains: []string{"Company’s Website", "/test"},
			denyContains: []string{"\uFFFD"},
		},
		{
			// The single UTF-8 passthrough representative (the former per-entry
			// UTF-8 subtests all asserted the same decode on their own API).
			name:  "UTF-8 passthrough preserved on Extract",
			input: utf8Doc,
			entry: func(b []byte) (string, error) {
				r, err := html.Extract(b)
				if err != nil {
					return "", err
				}
				return r.Text, nil
			},
			wantContains: []string{"Hello 世界", "©"},
			denyContains: []string{"\uFFFD"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := tt.entry(tt.input)
			if err != nil {
				t.Fatalf("entry point failed: %v", err)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(got, want) {
					t.Errorf("output missing %q, got: %q", want, got)
				}
			}
			for _, deny := range tt.denyContains {
				if strings.Contains(got, deny) {
					t.Errorf("output contains mis-decode marker %q, got: %q", deny, got)
				}
			}
		})
	}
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
