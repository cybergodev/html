package internal

// metadata_test.go — unit tests for CollectMetadata at the internal layer.
// The root package exercises it end-to-end through Extract/ReadPage (title
// suffix stripping, quality scoring); these rows pin each source's
// precedence and parsing rules directly: article-typed JSON-LD blocks over
// OpenGraph over classic <meta>, the author property's three shapes, the
// WebPage-name last resort, canonical over og:url, and malformed or
// non-ld+json scripts leaving fields empty.

import (
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestCollectMetadata(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		doc  string
		want Metadata
	}{
		{
			name: "open graph over classic meta",
			doc: `<html><head>
				<meta property="og:title" content="OG Title">
				<meta property="og:description" content="OG blurb">
				<meta property="og:site_name" content="OG Site">
				<meta property="og:url" content="https://e.com/og">
				<meta property="article:published_time" content="2026-03-04">
				<meta name="author" content="Meta Author">
				<meta name="description" content="Meta blurb">
			</head><body></body></html>`,
			want: Metadata{
				Title:         "OG Title",
				Author:        "Meta Author",
				PublishedTime: "2026-03-04",
				Description:   "OG blurb",
				SiteName:      "OG Site",
				CanonicalURL:  "https://e.com/og",
			},
		},
		{
			name: "article json-ld wins scoped fields, og still owns description",
			doc: `<html><head>
				<meta property="og:title" content="OG Title">
				<meta property="og:description" content="OG blurb">
				<meta name="author" content="Meta Author">
				<script type="application/ld+json">
					{"@type":"NewsArticle","headline":"LD Head","author":{"name":"Ada Lovelace"},
					 "datePublished":"2026-01-02","description":"LD desc","publisher":{"name":"PubCo"}}
				</script>
			</head><body></body></html>`,
			want: Metadata{
				Title:         "LD Head",
				Author:        "Ada Lovelace",
				PublishedTime: "2026-01-02",
				Description:   "OG blurb",
				SiteName:      "PubCo",
			},
		},
		{
			name: "website name is only the title of last resort",
			doc: `<html><head>
				<script type="application/ld+json">{"@type":"WebSite","name":"Site Wide"}</script>
				<script type="application/ld+json">{"@type":"Article","headline":"Art Head"}</script>
			</head><body></body></html>`,
			want: Metadata{
				Title:    "Art Head",
				SiteName: "Site Wide",
			},
		},
		{
			name: "author array joins display names",
			doc: `<html><head>
				<script type="application/ld+json">
					{"@type":"Article","headline":"H","author":["First",{"@type":"Person","name":"Second"}]}
				</script>
			</head><body></body></html>`,
			want: Metadata{Title: "H", Author: "First, Second"},
		},
		{
			name: "malformed ld block falls back to open graph",
			doc: `<html><head>
				<meta property="og:title" content="OG Fallback">
				<script type="application/ld+json">{"headline": not json</script>
			</head><body></body></html>`,
			want: Metadata{Title: "OG Fallback"},
		},
		{
			name: "canonical link beats og:url, non-ld scripts ignored",
			doc: `<html><head>
				<meta property="og:url" content="https://e.com/og">
				<link rel="canonical" href="https://e.com/canonical">
				<script type="application/json">{"headline":"Ignored"}</script>
			</head><body></body></html>`,
			want: Metadata{CanonicalURL: "https://e.com/canonical"},
		},
		{
			// sanitizeCanonicalCandidate gates both canonical sources (this
			// pass runs before SanitizeDOM, so the sanitizer never sees these
			// attribute values): a javascript: og:url and a padded data: link
			// href must leave CanonicalURL empty, not leak into the public
			// Result.CanonicalURL field.
			name: "dangerous canonical and og:url values are dropped",
			doc: `<html><head>
				<meta property="og:url" content="javascript:alert(1)">
				<link rel="canonical" href="  data:text/html,<b>x</b>  ">
			</head><body></body></html>`,
			want: Metadata{},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			doc, err := parseHTML(tt.doc)
			if err != nil {
				t.Fatalf("parseHTML: %v", err)
			}
			got := CollectMetadata(doc)
			if got != tt.want {
				t.Errorf("CollectMetadata =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}

	if got := CollectMetadata(nil); got != (Metadata{}) {
		t.Errorf("CollectMetadata(nil) = %+v, want zero Metadata", got)
	}
}

// ---------------------------------------------------------------------------
// scriptText boundaries ([FIX-001] boundary additions)
// ---------------------------------------------------------------------------

// TestScriptTextLimits pins scriptText's byte-cap and multi-node behavior via
// a {limit, want} table: text past the limit is truncated (byte-counted like
// production), non-text children are skipped, and a single long text node
// stops exactly at the limit.
func TestScriptTextLimits(t *testing.T) {
	t.Parallel()

	script := &html.Node{Type: html.ElementNode, Data: "script"}
	script.AppendChild(&html.Node{Type: html.CommentNode, Data: "not text"})
	script.AppendChild(&html.Node{Type: html.TextNode, Data: "abcdefghij"})
	script.AppendChild(&html.Node{Type: html.TextNode, Data: "KLMNOP"})

	for _, tt := range []struct {
		name  string
		limit int
		want  string
	}{
		{"truncated inside the first node", 5, "abcde"},
		{"cap lands inside the second node", 15, "abcdefghijKLMNO"},
		{"no truncation", 100, "abcdefghijKLMNOP"},
		{"limit equals the total length", 16, "abcdefghijKLMNOP"},
		{"zero limit yields empty", 0, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := scriptText(script, tt.limit); got != tt.want {
				t.Errorf("scriptText(limit=%d) = %q, want %q", tt.limit, got, tt.want)
			}
		})
	}

	if got := scriptText(&html.Node{Type: html.ElementNode, Data: "script"}, 10); got != "" {
		t.Errorf("scriptText(empty script) = %q, want empty", got)
	}
	if !strings.Contains(scriptText(script, 100), "abcdefghij") {
		t.Error("comment child was not skipped")
	}
}

// TestSanitizeCanonicalCandidateBoundaries pins sanitizeCanonicalCandidate's
// scheme gate at every branch: trimming; http(s), protocol-relative,
// scheme-less, and fragment values kept verbatim; every other scheme-bearing
// value dropped; the protocol-relative dangerous forms (//javascript:,
// //data:) dropped by the shared dangerous-scheme policy; and the
// control-character-disguised scheme spelled around the fast path.
func TestSanitizeCanonicalCandidateBoundaries(t *testing.T) {
	t.Parallel()

	long := "https://example.com/" + strings.Repeat("p/", 500) + "end"

	tests := []struct {
		name      string
		candidate string
		want      string
	}{
		{"empty", "", ""},
		{"whitespace only", "  \t\n", ""},
		{"plain https kept", "https://example.com/page", "https://example.com/page"},
		{"http kept", "http://example.com", "http://example.com"},
		{"uppercase scheme kept verbatim", "HTTPS://EXAMPLE.COM/Page", "HTTPS://EXAMPLE.COM/Page"},
		{"protocol-relative kept", "//example.com/page", "//example.com/page"},
		{"relative path kept", "/path/to/page", "/path/to/page"},
		{"fragment kept", "#section", "#section"},
		{"scheme-less host kept", "example.com/page", "example.com/page"},
		{"whitespace padded trimmed", "  https://example.com  ", "https://example.com"},
		{"control-character padded trimmed", "\t\n https://example.com \r", "https://example.com"},
		{"javascript scheme dropped", "javascript:alert(1)", ""},
		{"padded javascript scheme dropped", " javascript:alert(1) ", ""},
		{"data scheme dropped", "data:text/html;base64,AAAA", ""},
		{"mailto scheme dropped", "mailto:user@example.com", ""},
		{"ftp scheme dropped", "ftp://files.example.com/x", ""},
		{"mixed-case scheme disguise dropped", "JaVaScRiPt:alert(1)", ""},
		{"protocol-relative javascript dropped", "//javascript:alert(1)", ""},
		{"protocol-relative data dropped", "//data:text/html,hi", ""},
		{"tab-disguised scheme dropped", "java\tscript:alert(1)", ""},
		{"over-long candidate kept", long, long},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizeCanonicalCandidate(tt.candidate); got != tt.want {
				t.Errorf("sanitizeCanonicalCandidate(%q) = %q, want %q", tt.candidate, got, tt.want)
			}
		})
	}
}

// TestMetaPropertyPredicates table-drives the exported meta-property
// predicates sharing isMetaProperty: matching is case-insensitive and
// whitespace-trimming on both sides. IsCanonicalProperty exists for links.go's
// base-URL inference only — CollectMetadata deliberately does not treat it as
// a CanonicalURL source — so this is the pin for that narrow contract.
func TestMetaPropertyPredicates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		val              string
		ogURL, canonical bool
	}{
		{"og:url", true, false},
		{" OG:URL ", true, false},
		{"canonical", false, true},
		{"Canonical", false, true},
		{" canonical ", false, true},
		{"canonical-x", false, false},
		{"", false, false},
	}
	for _, tt := range tests {
		if got := IsOgURLProperty(tt.val); got != tt.ogURL {
			t.Errorf("IsOgURLProperty(%q) = %v, want %v", tt.val, got, tt.ogURL)
		}
		if got := IsCanonicalProperty(tt.val); got != tt.canonical {
			t.Errorf("IsCanonicalProperty(%q) = %v, want %v", tt.val, got, tt.canonical)
		}
	}
}

// ---- Direct guards: malformed JSON-LD and author shapes ----

// TestMetadataParseGuards drives parseLDBlock and authorFromJSON across the
// malformed shapes the collection paths pass through: whitespace-only
// blocks, JSON that is neither object nor array, and arrays of unnameable
// items.
func TestMetadataParseGuards(t *testing.T) {
	t.Parallel()

	t.Run("parseLDBlock malformed and empty shapes", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name  string
			block string
			want  int // node count, -1 for nil
		}{
			{"empty", "", -1},
			{"whitespace only", "   \n\t ", -1},
			{"malformed array", `[{"name": "x",}`, -1},
			{"malformed object", `{"name": "x"`, -1},
			{"valid object", `{"name": "Ada"}`, 1},
			{"valid array flattens", `[{"name":"A"},{"name":"B"}]`, 2},
		}
		for _, tt := range tests {
			nodes := parseLDBlock(tt.block)
			if tt.want == -1 {
				if nodes != nil {
					t.Errorf("%s: parseLDBlock(%q) = %+v, want nil", tt.name, tt.block, nodes)
				}
				continue
			}
			if len(nodes) != tt.want {
				t.Errorf("%s: parseLDBlock(%q) = %d nodes, want %d", tt.name, tt.block, len(nodes), tt.want)
			}
		}
	})

	t.Run("authorFromJSON non-container shapes", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []json.RawMessage{
			json.RawMessage(`42`),
			json.RawMessage(`null`),
			json.RawMessage(`true`),
			json.RawMessage(`[]`),             // array with no nameable items
			json.RawMessage(`[{"nope": 1}]`),  // items without names
			json.RawMessage(`{"name": "  "}`), // blank name
		} {
			if got := authorFromJSON(raw); got != "" {
				t.Errorf("authorFromJSON(%s) = %q, want empty", raw, got)
			}
		}
	})
}
