package html_test

// links_test.go — tests for the links API surface, gathered from the former
// single-topic files (group_links_test.go, fragment_link_test.go):
//
//   - GroupLinksByType's grouping contract (empty input, per-type buckets,
//     empty types folded to "unknown", grouping over extracted links);
//   - page-internal navigation (fragment-only and query-only hrefs) produces
//     no link entry — IsValidURL rejects "#section" and "?page=2", and the
//     doc comments on Result.Links, LinkInfo and LinkResource state that
//     explicitly — while a rejected href still consumes its [LINK:n]
//     position so placeholders stay aligned with Result.Links.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/cybergodev/html"

	"github.com/cybergodev/html/internal/testutil"
)

func TestGroupLinksByType(t *testing.T) {
	t.Parallel()

	t.Run("empty slice returns empty map", func(t *testing.T) {
		result := html.GroupLinksByType(nil)
		if len(result) != 0 {
			t.Errorf("expected empty map, got %d entries", len(result))
		}
		result = html.GroupLinksByType([]html.LinkResource{})
		if len(result) != 0 {
			t.Errorf("expected empty map, got %d entries", len(result))
		}
	})

	t.Run("groups links by type", func(t *testing.T) {
		links := []html.LinkResource{
			{URL: "https://a.com", Type: "stylesheet", Title: "CSS"},
			{URL: "https://b.com", Type: "stylesheet", Title: "CSS2"},
			{URL: "https://c.com", Type: "canonical", Title: "Canon"},
			{URL: "https://d.com", Type: "icon", Title: "Favicon"},
		}
		grouped := html.GroupLinksByType(links)
		if len(grouped) != 3 {
			t.Fatalf("expected 3 groups, got %d", len(grouped))
		}
		if len(grouped["stylesheet"]) != 2 {
			t.Errorf("expected 2 stylesheet links, got %d", len(grouped["stylesheet"]))
		}
		if len(grouped["canonical"]) != 1 {
			t.Errorf("expected 1 canonical link, got %d", len(grouped["canonical"]))
		}
		if len(grouped["icon"]) != 1 {
			t.Errorf("expected 1 icon link, got %d", len(grouped["icon"]))
		}
	})

	t.Run("links with empty type grouped as unknown", func(t *testing.T) {
		links := []html.LinkResource{
			{URL: "https://a.com", Type: "", Title: "No type"},
			{URL: "https://b.com", Type: "", Title: "Also no type"},
			{URL: "https://c.com", Type: "stylesheet", Title: "CSS"},
		}
		grouped := html.GroupLinksByType(links)
		if len(grouped) != 2 {
			t.Fatalf("expected 2 groups, got %d", len(grouped))
		}
		if len(grouped["unknown"]) != 2 {
			t.Errorf("expected 2 unknown links, got %d", len(grouped["unknown"]))
		}
	})

	t.Run("groups from extracted links", func(t *testing.T) {
		htmlContent := []byte(`<html><head>
			<link rel="stylesheet" href="https://example.com/style.css">
			<link rel="icon" href="https://example.com/favicon.ico">
			<link rel="canonical" href="https://example.com/page">
		</head><body>
			<a href="https://example.com/link1">Link 1</a>
			<a href="https://example.com/link2">Link 2</a>
		</body></html>`)

		links, err := html.ExtractAllLinks(htmlContent)
		if err != nil {
			t.Fatalf("ExtractAllLinks() failed: %v", err)
		}

		grouped := html.GroupLinksByType(links)

		if len(grouped) == 0 {
			t.Fatal("expected non-empty grouped result")
		}

		for typ, group := range grouped {
			if typ == "" {
				t.Error("group type should never be empty (empty types become 'unknown')")
			}
			for _, link := range group {
				if link.URL == "" {
					t.Error("grouped link should have a URL")
				}
			}
		}
	})
}

func TestExtractAllLinksNonHTTPBaseFallsBackToCanonical(t *testing.T) {
	t.Parallel()

	// A <base> whose value normalizes to nothing (about:blank) is not a
	// usable base: detection must fall through to the canonical/og:url ladder
	// instead of disabling URL resolution for the whole document.
	doc := []byte(`<html><head>
		<base href="about:blank">
		<link rel="canonical" href="https://example.com/page/">
	</head><body><a href="rel.html">rel</a></body></html>`)

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 0
	links, err := html.ExtractAllLinks(doc, cfg)
	if err != nil {
		t.Fatalf("ExtractAllLinks: %v", err)
	}
	// The ladder reduces the canonical to the origin root (NormalizeBaseURL's
	// documented behavior), so the relative link resolves against the host.
	var found bool
	for _, l := range links {
		if l.URL == "https://example.com/rel.html" {
			found = true
		}
	}
	if !found {
		t.Fatalf("relative link not resolved via canonical after unusable <base>: %+v", links)
	}
}

// TestExtractAllLinksCanonicalCaseAndLadder pins the AD-002 base-inference
// unification: rel/property values match ASCII-case-insensitively with
// surrounding whitespace (the parser lowercases attribute KEYS, not values,
// so "Canonical" used to be missed here and relative links fell through to
// the first-absolute-href ladder), and the declared-source ladder follows the
// same priority Extract's metadata reports — link rel=canonical over og:url —
// so both APIs name one canonical location for the same document.
func TestExtractAllLinksCanonicalCaseAndLadder(t *testing.T) {
	t.Parallel()

	t.Run("uppercase rel value drives base inference", func(t *testing.T) {
		doc := []byte(`<html><head><link REL="Canonical" HREF="https://cdn.example.com/site/"></head>
			<body><a href="article/1">one</a></body></html>`)

		cfg := html.DefaultConfig()
		cfg.MaxCacheEntries = 0
		links, err := html.ExtractAllLinks(doc, cfg)
		if err != nil {
			t.Fatalf("ExtractAllLinks: %v", err)
		}
		// NormalizeBaseURL reduces the canonical to its origin root, so the
		// relative link resolves against the host (see
		// TestExtractAllLinksNonHTTPBaseFallsBackToCanonical).
		if len(links) != 1 || links[0].URL != "https://cdn.example.com/article/1" {
			t.Fatalf("links = %+v, want the single anchor resolved via the case-insensitive canonical", links)
		}
	})

	t.Run("link rel=canonical outranks og:url in base inference", func(t *testing.T) {
		doc := []byte(`<html><head>
			<meta property="og:url" content="https://og.example.com/page">
			<link rel="canonical" href="https://cdn.example.com/page/">
			</head><body><a href="article/1">one</a></body></html>`)

		cfg := html.DefaultConfig()
		cfg.MaxCacheEntries = 0
		links, err := html.ExtractAllLinks(doc, cfg)
		if err != nil {
			t.Fatalf("ExtractAllLinks: %v", err)
		}
		// The host distinguishes the tiers: the canonical's host must win over
		// og:url's (metadata's documented priority), origin-reduced as above.
		if len(links) != 1 || links[0].URL != "https://cdn.example.com/article/1" {
			t.Fatalf("links = %+v, want resolution via link[rel=canonical] (metadata's documented priority)", links)
		}

		res, err := html.Extract(doc, cfg)
		if err != nil {
			t.Fatalf("Extract: %v", err)
		}
		if res.CanonicalURL != "https://cdn.example.com/page/" {
			t.Fatalf("CanonicalURL = %q, want the same canonical the link extraction resolved against", res.CanonicalURL)
		}
	})
}

func TestFragmentAndQueryHrefsExcluded(t *testing.T) {
	t.Parallel()

	doc := []byte(`<html><body>
		<a href="#top">fragment</a>
		<a href="?page=2">query</a>
		<a href="#">empty fragment</a>
		<a href="/page.html">real link</a>
		<a href="https://example.com/x">absolute</a>
	</body></html>`)

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 0

	res, err := html.Extract(doc, cfg)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	for _, l := range res.Links {
		switch l.URL {
		case "#top", "?page=2", "#":
			t.Errorf("Result.Links contains page-internal navigation %q", l.URL)
		}
	}
	if len(res.Links) != 2 {
		t.Fatalf("Result.Links = %d entries, want 2 (the two real destinations): %+v", len(res.Links), res.Links)
	}

	links, err := html.ExtractAllLinks(doc, cfg)
	if err != nil {
		t.Fatalf("ExtractAllLinks: %v", err)
	}
	for _, l := range links {
		switch l.URL {
		case "#top", "?page=2", "#":
			t.Errorf("ExtractAllLinks contains page-internal navigation %q", l.URL)
		}
	}
}

// TestFragmentHrefStillConsumesPosition documents the counter contract: a
// rejected href still consumes its position number, so the [LINK:n]
// placeholders emitted into Result.Text stay aligned with Result.Links.
func TestFragmentHrefStillConsumesPosition(t *testing.T) {
	t.Parallel()

	doc := []byte(`<html><body><p>` +
		`<a href="#frag">first</a> ` +
		`<a href="/real.html">second</a>` +
		`</p></body></html>`)

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 0
	cfg.InlineLinkFormat = "markdown"

	res, err := html.Extract(doc, cfg)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(res.Links) != 1 {
		t.Fatalf("Result.Links = %d, want 1: %+v", len(res.Links), res.Links)
	}
	// The surviving link was emitted second in the document, so it keeps
	// position 2 — and its markdown must still carry its own URL, not the
	// fragment's.
	if res.Links[0].Position != 2 {
		t.Errorf("link Position = %d, want 2 (rejected href still consumes a number)", res.Links[0].Position)
	}
	if !strings.Contains(res.Text, "[second](/real.html)") {
		t.Errorf("markdown output lost the link: %q", res.Text)
	}
	if strings.Contains(res.Text, "[LINK:") || strings.Contains(res.Text, "[/LINK]") {
		t.Errorf("unmatched placeholder leaked into text: %q", res.Text)
	}
}

// TestEmbedLinkTitleFallbacks pins the embed link-title ladder through the
// public links API: an explicit title attribute wins, then the platform name
// recognized in the URL (YouTube / Vimeo / Dailymotion), then the generic
// "Embedded Video" for any other video URL.
func TestEmbedLinkTitleFallbacks(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		src   string
		title string // explicit title attribute; omitted when empty
		want  string
	}{
		{"explicit title", "https://www.youtube.com/embed/a", "Watch this", "Watch this"},
		{"youtube platform", "https://www.youtube.com/embed/a", "", "YouTube Video"},
		{"vimeo platform", "https://player.vimeo.com/video/1", "", "Vimeo Video"},
		{"dailymotion platform", "https://www.dailymotion.com/embed/video/x", "", "Dailymotion Video"},
		{"generic video fallback", "https://cdn.example.com/player.mp4", "", "Embedded Video"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			embed := `<embed src="` + tt.src + `"`
			if tt.title != "" {
				embed += ` title="` + tt.title + `"`
			}
			links, err := html.ExtractAllLinks([]byte(`<html><body>` + embed + `></body></html>`))
			if err != nil {
				t.Fatalf("ExtractAllLinks: %v", err)
			}
			for _, l := range links {
				if l.URL == tt.src {
					if l.Title != tt.want {
						t.Errorf("Title = %q, want %q", l.Title, tt.want)
					}
					if l.Type != "video" {
						t.Errorf("Type = %q, want %q", l.Type, "video")
					}
					return
				}
			}
			t.Errorf("embed URL %s missing from links: %+v", tt.src, links)
		})
	}
}

// ---------------------------------------------------------------------------
// Package-level links wrappers with context (from the dissolved boundary_test.go)
// ---------------------------------------------------------------------------

// TestPackageLevelLinksWithContext covers the WithContext entry points of the
// links family.
func TestPackageLevelLinksWithContext(t *testing.T) {
	t.Parallel()

	linkHTML := `<html><body><a href="https://example.com">Link</a></body></html>`

	t.Run("ExtractAllLinksWithContext", func(t *testing.T) {
		links, err := html.ExtractAllLinksWithContext(context.Background(), []byte(linkHTML))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(links) == 0 {
			t.Error("expected at least one link")
		}
	})

	t.Run("ExtractAllLinksFromFileWithContext", func(t *testing.T) {
		tmpFile := testutil.CreateTempHTML(t, linkHTML)

		links, err := html.ExtractAllLinksFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(links) == 0 {
			t.Error("expected at least one link")
		}
	})
}

// TestPackageLevelLinksWithContext_ErrorPaths covers the file-not-found error
// branch of the package-level ExtractAllLinksFromFileWithContext wrapper (the
// cancelled-context contract for the links family is pinned by
// layer_equivalence_test.go's TestPublicAPIPreCancelledContext and
// panic_test.go's TestPanicRecovery_LinksHostileInputsNoPanic).
func TestPackageLevelLinksWithContext_ErrorPaths(t *testing.T) {
	t.Parallel()

	t.Run("ExtractAllLinksFromFileWithContext non-existent file", func(t *testing.T) {
		t.Parallel()

		_, err := html.ExtractAllLinksFromFileWithContext(context.Background(), "nonexistent.html")
		if err == nil {
			t.Error("expected error for non-existent file")
		}
	})
}

func TestLinkFormatting(t *testing.T) {
	t.Parallel()

	// Each case builds its own processor (so subtests run in parallel) and
	// asserts inline-link formatting via required/forbidden substrings and an
	// optional minimum extracted-links count.
	tests := []struct {
		name            string
		html            string
		modify          func(*html.Config)
		wantContains    []string
		wantNotContains []string
		wantLinksMin    int
	}{
		{
			name: "markdown inline links",
			html: `
			<html><body>
				<p>Text before</p>
				<a href="https://go.dev/tour/">Go Tour</a>
				<p>Text middle</p>
				<a href="https://golang.org">Golang</a>
				<p>Text after</p>
			</body></html>
		`,
			modify:       func(c *html.Config) { c.InlineLinkFormat = "markdown" },
			wantContains: []string{"[Go Tour](https://go.dev/tour/)", "[Golang](https://golang.org)"},
		},
		{
			name: "html inline links",
			html: `
			<html><body>
				<p>Text before</p>
				<a href="https://go.dev/tour/" title="Go Tour">Go Tour</a>
				<p>Text after</p>
			</body></html>
		`,
			modify: func(c *html.Config) { c.InlineLinkFormat = "html" },
			wantContains: []string{
				`<a href="https://go.dev/tour/"`,
				`title="Go Tour"`,
				`>Go Tour</a>`,
			},
		},
		{
			name:            "none format default",
			html:            `<html><body><a href="https://go.dev">Go</a><p>Text</p></body></html>`,
			modify:          func(c *html.Config) { c.InlineLinkFormat = "none" },
			wantNotContains: []string{"[LINK:"},
			wantContains:    []string{"Go"},
			wantLinksMin:    1,
		},
		{
			name:         "empty href handling",
			html:         `<html><body><a href="">Empty Link</a><a href="https://go.dev">Valid Link</a></body></html>`,
			modify:       func(c *html.Config) { c.InlineLinkFormat = "markdown" },
			wantContains: []string{"[Valid Link](https://go.dev)"},
		},
		{
			name:         "empty text handling",
			html:         `<html><body><a href="https://go.dev"></a></body></html>`,
			modify:       func(c *html.Config) { c.InlineLinkFormat = "markdown" },
			wantContains: []string{"[Link 1](https://go.dev)"}, // fallback text for empty link
		},
		{
			name: "combined with image format",
			html: `
			<html><body>
				<p>Text before</p>
				<img src="image.jpg" alt="Test Image">
				<a href="https://go.dev">Go</a>
				<p>Text after</p>
			</body></html>
		`,
			modify: func(c *html.Config) {
				c.InlineImageFormat = "markdown"
				c.InlineLinkFormat = "markdown"
			},
			wantContains: []string{"![Test Image](image.jpg)", "[Go](https://go.dev)"},
		},
		{
			name:         "html escapes special characters",
			html:         `<html><body><a href="https://go.dev?a=1&b=2">Link with "quotes"</a></body></html>`,
			modify:       func(c *html.Config) { c.InlineLinkFormat = "html" },
			wantContains: []string{`href="https://go.dev?a=1&amp;b=2"`, `>Link with &#34;quotes&#34;</a>`},
		},
		{
			// A literal, unpaired "[LINK:n]" token in the source text must not
			// cause all following content to be dropped during link formatting.
			name: "unclosed link placeholder preserves trailing text",
			html: `<html><body><article>
<p>Intro text here.</p>
<a href="https://go.dev">Go</a>
<p>See [LINK:5] for notes. Trailing content must remain.</p>
</article></body></html>`,
			modify: func(c *html.Config) { c.InlineLinkFormat = "markdown" },
			wantContains: []string{
				"[Go](https://go.dev)",
				"[LINK:5]",                      // unclosed placeholder preserved verbatim
				"Trailing content must remain.", // trailing text not dropped
			},
		},
		{
			// Many literal, unpaired "[LINK:n]" tokens exercise the
			// noEndTagFrom fast path in formatInlineLinks: after the first
			// failed closing-tag scan, every later token's scan is skipped
			// entirely. All tokens must still be preserved verbatim — both
			// those whose number matches a real link and those that do not —
			// and no surrounding content may be dropped.
			name: "multiple unclosed link placeholders preserved verbatim",
			html: `<html><body><article>
<a href="https://go.dev">Go</a>
<p>See [LINK:1] and [LINK:2] and [LINK:3] for notes.</p>
</article></body></html>`,
			modify: func(c *html.Config) { c.InlineLinkFormat = "markdown" },
			wantContains: []string{
				"[Go](https://go.dev)",
				"[LINK:1]", // position matches the real link; still verbatim when unclosed
				"[LINK:2]", "[LINK:3]",
				"for notes.",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := html.DefaultConfig()
			if tt.modify != nil {
				tt.modify(&cfg)
			}
			p, err := html.New(cfg)
			if err != nil {
				t.Fatalf("html.New() failed: %v", err)
			}
			defer func() { _ = p.Close() }()

			result, err := p.Extract([]byte(tt.html))
			if err != nil {
				t.Fatalf("Extract() failed: %v", err)
			}

			for _, want := range tt.wantContains {
				if !strings.Contains(result.Text, want) {
					t.Errorf("expected text to contain %q, got: %s", want, result.Text)
				}
			}
			for _, avoid := range tt.wantNotContains {
				if strings.Contains(result.Text, avoid) {
					t.Errorf("expected text to NOT contain %q, got: %s", avoid, result.Text)
				}
			}
			if tt.wantLinksMin > 0 && len(result.Links) < tt.wantLinksMin {
				t.Errorf("expected at least %d extracted links, got %d", tt.wantLinksMin, len(result.Links))
			}
		})
	}
}

// TestMediaLinkURLShapes table-drives the URL-acceptance contract of the
// Extract image/link collectors: which src/href shapes produce entries, which
// are rejected as dangerous, and the LinkInfo flags on the surviving entries
// (absorbs the former TestLinkExtraction's flag and empty-href assertions).
func TestMediaLinkURLShapes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		html       string
		wantImages int // -1: no count assertion (reject rows check forbidAny instead)
		wantLinks  int
		forbidAny  []string // substrings that must not appear in any extracted URL
		check      func(t *testing.T, r *html.Result)
	}{
		{
			name:       "empty URL is invalid",
			html:       `<html><body><img src=""></body></html>`,
			wantImages: 0,
			wantLinks:  0,
		},
		{
			name: "valid absolute URLs",
			html: `<html><body>
				<img src="http://example.com/image.jpg">
				<img src="https://example.com/image.png">
				<a href="https://example.com/page">Link</a>
			</body></html>`,
			wantImages: 2,
			wantLinks:  1,
		},
		{
			name: "valid relative URLs",
			html: `<html><body>
				<img src="/images/photo.jpg">
				<img src="./relative.png">
				<img src="image.gif">
			</body></html>`,
			wantImages: 3,
		},
		{
			name: "protocol-relative URLs",
			html: `<html><body>
				<img src="//example.com/image.jpg">
			</body></html>`,
			wantImages: 1,
		},
		{
			name: "alphanumeric path URLs",
			html: `<html><body>
				<img src="img1.jpg">
				<img src="photo123.png">
				<img src="Image.GIF">
			</body></html>`,
			wantImages: 3,
		},
		{
			name: "data URL with special characters is rejected",
			html: `<html><body>
				<img src="data:image/png;base64,invalid<>chars">
			</body></html>`,
			wantImages: -1,
			forbidAny:  []string{"<>"},
		},
		{
			name: "URLs with dangerous characters are rejected",
			html: `<html><body>
				<img src="image.jpg<script>">
				<img src="photo.png onclick="attack()">
			</body></html>`,
			wantImages: -1,
			forbidAny:  []string{"<", ">", `"`, "'"},
		},
		{
			// Absorbs TestLinkExtraction's "links extracted with details" row:
			// LinkInfo.IsExternal is true for any absolute href (IsNoFollow
			// token matching is pinned by TestNoFollowTokenMatching).
			name: "link flags: absolute href external, relative not",
			html: `<html><body>
				<a href="https://example.com" title="Example">External Link</a>
				<a href="/internal" rel="nofollow">Internal Link</a>
			</body></html>`,
			wantImages: -1,
			wantLinks:  2,
			check: func(t *testing.T, r *html.Result) {
				if !r.Links[0].IsExternal {
					t.Error("absolute href should report IsExternal")
				}
				if r.Links[1].IsExternal {
					t.Error("relative href should not report IsExternal")
				}
				if !r.Links[1].IsNoFollow {
					t.Error("rel=nofollow should report IsNoFollow")
				}
			},
		},
		{
			// Absorbs TestLinkExtraction's "empty link handled" row: an empty
			// href is not a destination, so it produces no link entry.
			name:       "empty href anchor produces no link",
			html:       `<html><body><a href=""></a></body></html>`,
			wantImages: 0,
			wantLinks:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p, err := html.New()
			if err != nil {
				t.Fatalf("html.New() failed: %v", err)
			}
			defer func() { _ = p.Close() }()

			result, err := p.Extract([]byte(tt.html))
			if err != nil {
				t.Fatalf("Extract() failed: %v", err)
			}
			if tt.wantImages >= 0 && len(result.Images) != tt.wantImages {
				t.Errorf("got %d images, want %d", len(result.Images), tt.wantImages)
			}
			if tt.wantLinks > 0 || (tt.wantLinks == 0 && tt.wantImages >= 0) {
				if len(result.Links) != tt.wantLinks {
					t.Errorf("got %d links, want %d", len(result.Links), tt.wantLinks)
				}
			}
			for _, img := range result.Images {
				for _, bad := range tt.forbidAny {
					if strings.Contains(img.URL, bad) {
						t.Errorf("extracted URL %q contains forbidden %q", img.URL, bad)
					}
				}
			}
			if tt.check != nil {
				tt.check(t, result)
			}
		})
	}
}

// TestLinkTagExtraction table-drives the <link>/<script>/<embed>/<a> resource
// collectors of ExtractAllLinks: per-type counts, total counts, title
// fallbacks, and URL presence/absence, across the Include* config gates.
func TestLinkTagExtraction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		// mutate adjusts the config; nil keeps DefaultConfig.
		mutate func(c *html.Config)
		// wantTotal, when >= 0, asserts the exact link count.
		wantTotal int
		// wantTypes asserts exact per-type counts; wantTypesAtLeast asserts
		// lower bounds (for fixtures whose unrelated rel types are not pinned).
		wantTypes        map[string]int
		wantTypesAtLeast map[string]int
		// wantTitle, when non-empty, asserts a single link carrying it.
		wantTitle string
		// mustHaveURL / mustNotHaveURL assert URL membership (exact);
		// the Prefix variants match by prefix (data URLs carry payloads).
		mustHaveURL          []string
		mustNotHaveURL       []string
		mustHaveURLPrefix    string
		mustNotHaveURLPrefix string
	}{
		{
			name: "extract all link rel types",
			html: `
				<html><head>
					<link rel="stylesheet" href="style.css">
					<link rel="icon" href="favicon.ico">
					<link rel="shortcut icon" href="favicon2.ico">
					<link rel="apple-touch-icon" href="apple.png">
					<link rel="apple-touch-icon-precomposed" href="apple2.png">
					<link rel="canonical" href="https://example.com">
				</head><body></body></html>
			`,
			mutate: func(c *html.Config) {
				c.IncludeCSS = true
				c.IncludeIcons = true
			},
			wantTotal:        -1,
			wantTypesAtLeast: map[string]int{"css": 1, "icon": 1},
		},
		{
			name: "extract preload links by resource type",
			html: `
				<html><head>
					<link rel="preload" as="style" href="preload.css">
					<link rel="preload" as="script" href="preload.js">
					<link rel="preload" as="image" href="preload.jpg">
					<link rel="preload" as="video" href="preload.mp4">
					<link rel="preload" as="audio" href="preload.mp3">
				</head><body></body></html>
			`,
			mutate: func(c *html.Config) {
				c.IncludeCSS = true
				c.IncludeJS = true
				c.IncludeImages = true
				c.IncludeVideos = true
				c.IncludeAudios = true
			},
			wantTotal: -1,
			wantTypes: map[string]int{"css": 1, "js": 1, "image": 1, "video": 1, "audio": 1},
		},
		{
			name: "extract prefetch/preconnect/dns-prefetch links",
			html: `
				<html><head>
					<link rel="prefetch" as="style" href="prefetch.css">
					<link rel="preconnect" as="script" href="preconnect.js">
					<link rel="dns-prefetch" as="image" href="dns.jpg">
				</head><body></body></html>
			`,
			mutate: func(c *html.Config) {
				c.IncludeCSS = true
				c.IncludeJS = true
				c.IncludeImages = true
			},
			wantTotal: 3,
		},
		{
			name: "type-based detection for link tags",
			html: `
				<html><head>
					<link rel="alternate" type="text/css" href="alt-style.css">
					<link rel="alternate" type="text/javascript" href="alt-script.js">
				</head><body></body></html>
			`,
			mutate: func(c *html.Config) {
				c.IncludeCSS = true
				c.IncludeJS = true
			},
			wantTotal: -1,
			wantTypes: map[string]int{"css": 1, "js": 1},
		},
		{
			name: "link tag without href is ignored",
			html: `
				<html><head>
					<link rel="stylesheet">
				</head><body></body></html>
			`,
			wantTotal: 0,
		},
		{
			name: "link tag with data URL",
			html: `
				<html><head>
					<link rel="stylesheet" href="data:image/png;base64,iVBORw0KGgo=">
					<link rel="stylesheet" href="data:text/css;base64,Ym9keSB7YmFja2dyb3VuZDogcmVkO30=">
				</head><body></body></html>
			`,
			// Whitelisted data URLs are extracted; non-whitelisted media types
			// (text/css) are rejected by IsValidURL, which enforces the same
			// safeMediaTypes policy as the DOM sanitizer.
			wantTotal:            -1,
			mustHaveURLPrefix:    "data:image/png",
			mustNotHaveURLPrefix: "data:text/css",
		},
		{
			name: "link tag with title uses title",
			html: `
				<html><head>
					<link rel="stylesheet" href="style.css" title="My Stylesheet">
				</head><body></body></html>
			`,
			mutate:    func(c *html.Config) { c.IncludeCSS = true },
			wantTotal: 1,
			wantTitle: "My Stylesheet",
		},
		{
			name: "link tag without title uses filename",
			html: `
				<html><head>
					<link rel="stylesheet" href="/path/to/style.css">
				</head><body></body></html>
			`,
			mutate:    func(c *html.Config) { c.IncludeCSS = true },
			wantTotal: 1,
			wantTitle: "style.css",
		},
		{
			name: "extract script links",
			html: `
				<html><head>
					<script src="script1.js"></script>
					<script src="https://cdn.example.com/script2.js"></script>
					<script src="/path/to/script3.js" title="Main Script"></script>
				</head><body></body></html>
			`,
			mutate:    func(c *html.Config) { c.IncludeJS = true },
			wantTotal: 3,
			wantTypes: map[string]int{"js": 3},
		},
		{
			name: "script tag without src is ignored",
			html: `
				<html><head>
					<script>console.log("inline script");</script>
				</head><body></body></html>
			`,
			mutate:    func(c *html.Config) { c.IncludeJS = true },
			wantTotal: 0,
		},
		{
			name: "embed and object link extraction",
			html: `
				<html><body>
					<embed src="content.swf" type="application/x-shockwave-flash">
					<object data="video.flv" type="video/x-flv"></object>
					<iframe src="https://example.com/frame"></iframe>
				</body></html>
			`,
			mutate: func(c *html.Config) { c.IncludeVideos = true },
			// The .swf embed is not a recognized media type; the object's
			// .flv data resolves against the default base and is captured as
			// the one video link. The plain iframe (non-video URL) is not a
			// link source here.
			wantTotal:   1,
			wantTypes:   map[string]int{"video": 1},
			mustHaveURL: []string{"https://example.com/video.flv"},
		},
		{
			name: "extract internal vs external links",
			html: `
				<html><body>
					<a href="https://example.com/page1">Internal</a>
					<a href="https://other.com/page2">External</a>
					<a href="/absolute">Absolute</a>
					<a href="relative.html">Relative</a>
				</body></html>
			`,
			mutate: func(c *html.Config) {
				c.IncludeContentLinks = true
				c.IncludeExternalLinks = true
			},
			wantTotal: 4,
			// Relative hrefs are resolved against the default base URL by
			// ExtractAllLinks; every href must appear exactly once.
			mustHaveURL: []string{
				"https://example.com/page1",
				"https://other.com/page2",
				"https://example.com/absolute",
				"https://example.com/relative.html",
			},
		},
		{
			name: "image link extraction",
			html: `
				<html><body>
					<img src="image1.jpg" alt="Image 1">
					<img src="https://example.com/image2.png" alt="Image 2">
					<img src="/path/to/image3.gif" alt="Image 3">
				</body></html>
			`,
			mutate:    func(c *html.Config) { c.IncludeImages = true },
			wantTotal: 3,
			wantTypes: map[string]int{"image": 3},
		},
		{
			name: "anchor without href is ignored",
			html: `
				<html><body>
					<a name="anchor"></a>
					<a id="link2"></a>
				</body></html>
			`,
			wantTotal: 0,
		},
		{
			// Absorbs the grab-bag TestExtractAllLinks' "comprehensive link
			// extraction" row: all five resource kinds are collected from one
			// mixed document under the default config.
			name: "mixed resource kinds all collected",
			html: `
				<html>
				<head>
					<link rel="stylesheet" href="styles.css">
					<script src="app.js"></script>
				</head>
				<body>
					<a href="https://example.com">External Link</a>
					<a href="/internal">Internal Link</a>
					<img src="image.jpg" alt="Test Image">
					<video src="video.mp4"></video>
				</body>
				</html>
			`,
			wantTotal: -1,
			wantTypes: map[string]int{"css": 1, "js": 1, "link": 2, "image": 1, "video": 1},
		},
		{
			// Absorbs TestExtractAllLinks' "link deduplication" row: repeated
			// hrefs/srcs deduplicate to one entry per URL (four tags → exactly
			// one anchor entry and one image entry).
			name: "duplicate hrefs and srcs are deduplicated",
			html: `
				<html><body>
					<a href="page.html">Link 1</a>
					<a href="page.html">Link 2</a>
					<img src="img.jpg">
					<img src="img.jpg" alt="Same">
				</body></html>
			`,
			mutate:            func(c *html.Config) { c.IncludeImages = true },
			wantTotal:         2,
			wantTypes:         map[string]int{"link": 1, "image": 1},
			mustHaveURLPrefix: "page.html",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := html.DefaultConfig()
			if tt.mutate != nil {
				tt.mutate(&cfg)
			}
			p, err := html.New(cfg)
			if err != nil {
				t.Fatalf("html.New() failed: %v", err)
			}
			defer func() { _ = p.Close() }()

			links, err := p.ExtractAllLinks([]byte(tt.html))
			if err != nil {
				t.Fatalf("ExtractAllLinks() failed: %v", err)
			}

			if tt.wantTotal >= 0 && len(links) != tt.wantTotal {
				t.Fatalf("got %d links, want %d", len(links), tt.wantTotal)
			}

			typeCounts := make(map[string]int)
			urlCounts := make(map[string]int)
			for _, link := range links {
				typeCounts[link.Type]++
				urlCounts[link.URL]++
			}
			for typ, want := range tt.wantTypes {
				if typeCounts[typ] != want {
					t.Errorf("type %q: got %d links, want %d", typ, typeCounts[typ], want)
				}
			}
			for typ, min := range tt.wantTypesAtLeast {
				if typeCounts[typ] < min {
					t.Errorf("type %q: got %d links, want at least %d", typ, typeCounts[typ], min)
				}
			}
			for _, u := range tt.mustHaveURL {
				if urlCounts[u] != 1 {
					t.Errorf("URL %q found %d times, want exactly 1", u, urlCounts[u])
				}
			}
			for _, u := range tt.mustNotHaveURL {
				if urlCounts[u] > 0 {
					t.Errorf("URL %q extracted, want rejected", u)
				}
			}
			if tt.mustHaveURLPrefix != "" && !hasURLWithPrefix(urlCounts, tt.mustHaveURLPrefix) {
				t.Errorf("no extracted URL has prefix %q", tt.mustHaveURLPrefix)
			}
			if tt.mustNotHaveURLPrefix != "" && hasURLWithPrefix(urlCounts, tt.mustNotHaveURLPrefix) {
				t.Errorf("a URL with prefix %q was extracted, want rejected", tt.mustNotHaveURLPrefix)
			}

			if tt.wantTitle != "" {
				if len(links) != 1 {
					t.Fatalf("got %d links, want 1 for the title assertion", len(links))
				}
				if links[0].Title != tt.wantTitle {
					t.Errorf("Title = %q, want %q", links[0].Title, tt.wantTitle)
				}
			}
		})
	}
}

// hasURLWithPrefix reports whether any collected URL starts with prefix.
func hasURLWithPrefix(urlCounts map[string]int, prefix string) bool {
	for u := range urlCounts {
		if strings.HasPrefix(u, prefix) {
			return true
		}
	}
	return false
}

// TestExtractAllLinksEmptyInput pins the empty-input guards of the
// package-level and processor ExtractAllLinks entry points.
func TestExtractAllLinksEmptyInput(t *testing.T) {
	t.Parallel()

	for name, in := range map[string][]byte{
		"nil input":   nil,
		"empty input": {},
		"whitespace":  []byte("   \n\t  "),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			links, err := html.ExtractAllLinks(in)
			if err != nil {
				t.Fatalf("ExtractAllLinks(%s) failed: %v", name, err)
			}
			if len(links) != 0 {
				t.Errorf("ExtractAllLinks(%s) = %d links, want 0", name, len(links))
			}
		})
	}
}

// ============================================================================
// URL Resolution Against Base (absorbs the former TestProtocolRelativeURLResolution,
// TestSchemeLinksNotResolvedOntoBase, TestProtocolRelativeBasePreserved, and the
// "relative URL resolution with manual base URL" subtest of the grab-bag
// TestExtractAllLinks — all merged from regressions_test.go / html_links_test.go)
// ============================================================================

// TestURLResolutionAgainstBase table-drives relative-URL resolution against
// each base source: the manual Config.BaseURL (including a protocol-relative
// one), and a <base> tag (which does not feed ExtractAllLinks' base ladder).
// Scheme hrefs (mailto/tel) and protocol-relative hrefs must pass through
// untouched; plain relatives resolve.
func TestURLResolutionAgainstBase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		mutateCfg func(*html.Config)
		doc       string
		wantURLs  []string
		notURLs   []string
	}{
		{
			name:      "manual base resolves relative hrefs",
			mutateCfg: func(c *html.Config) { c.BaseURL = "https://mysite.com/" },
			doc: `
				<html><body>
					<a href="/about">About</a>
					<a href="contact.html">Contact</a>
					<img src="images/logo.jpg">
				</body></html>
			`,
			wantURLs: []string{
				"https://mysite.com/about",
				"https://mysite.com/contact.html",
				"https://mysite.com/images/logo.jpg",
			},
		},
		{
			name: "scheme links not resolved onto base",
			mutateCfg: func(c *html.Config) {
				c.BaseURL = "https://site.com/page"
				c.ResolveRelativeURLs = true
			},
			doc: `<html><body>
<a href="mailto:user@example.com">mail</a>
<a href="tel:+1-555-0100">call</a>
<a href="about.html">about</a>
</body></html>`,
			wantURLs: []string{"mailto:user@example.com", "tel:+1-555-0100", "https://site.com/about.html"},
		},
		{
			name: "protocol-relative base preserved",
			mutateCfg: func(c *html.Config) {
				c.BaseURL = "//cdn.example.com/assets/"
				c.ResolveRelativeURLs = true
			},
			doc:      `<html><body><a href="/clip.mp4">c</a></body></html>`,
			wantURLs: []string{"//cdn.example.com/clip.mp4"},
		},
		{
			// The <base> tag does not feed ExtractAllLinks' base ladder: root-
			// and document-relative hrefs resolve against the default base,
			// while the protocol-relative href stays as-is.
			name: "base tag resolves relatives, protocol-relative href stays",
			mutateCfg: func(c *html.Config) {
				c.ResolveRelativeURLs = true
				c.IncludeContentLinks = true
			},
			doc: `
				<html><head>
					<base href="https://example.com/path/">
				</head>
				<body>
					<a href="//cdn.example.com/resource">CDN Link</a>
					<a href="/absolute/path">Absolute Link</a>
					<a href="relative.html">Relative Link</a>
				</body></html>
			`,
			wantURLs: []string{
				"//cdn.example.com/resource",
				"https://example.com/absolute/path",
				"https://example.com/relative.html",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := html.DefaultConfig()
			if tt.mutateCfg != nil {
				tt.mutateCfg(&cfg)
			}
			p, err := html.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()

			links, err := p.ExtractAllLinks([]byte(tt.doc))
			if err != nil {
				t.Fatal(err)
			}
			got := make(map[string]bool, len(links))
			for _, l := range links {
				got[l.URL] = true
			}
			for _, want := range tt.wantURLs {
				if !got[want] {
					t.Errorf("expected URL %q missing from %v", want, links)
				}
			}
			for _, not := range tt.notURLs {
				if got[not] {
					t.Errorf("excluded URL %q present in %v", not, links)
				}
			}
		})
	}
}

// ============================================================================
// Link Filter-Arm Boundaries (per-type include flags)
// ============================================================================

// TestExtractAllLinksFilterArms pins the per-type include-flag filter arms of
// the link collectors: external/content toggles, invalid image sources, and
// the source-link media-type classification including mixed-case declarations.
func TestExtractAllLinksFilterArms(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		mutate   func(*html.Config)
		fixture  string
		wantURLs []string
		notURLs  []string
	}{
		{
			// No caller BaseURL, so the base is DETECTED from the document (first absolute
			// href: https://ext.example/). The external/internal classification follows the
			// OUTPUT form on a detected base: /local resolves to an absolute URL, so it is
			// classified external and excluded together with the absolute link — previously
			// a relative href kept its raw-form "internal" classification and slipped past
			// IncludeExternalLinks=false as an absolute attacker-origin URL.
			name:     "external links filtered out",
			mutate:   func(c *html.Config) { c.IncludeExternalLinks = false },
			fixture:  `<html><body><a href="https://ext.example/a">ext</a> <a href="/local">local</a></body></html>`,
			wantURLs: []string{},
			notURLs:  []string{"https://ext.example/a", "https://ext.example/local"},
		},
		{
			name:     "content links filtered out",
			mutate:   func(c *html.Config) { c.IncludeContentLinks = false },
			fixture:  `<html><body><a href="https://ext.example/a">ext</a> <a href="/local">local</a></body></html>`,
			wantURLs: []string{"https://ext.example/a", "https://ext.example/local"},
			notURLs:  []string{},
		},
		{
			name:     "image link with invalid src excluded",
			mutate:   func(c *html.Config) { c.IncludeImages = true },
			fixture:  `<html><body><img src="javascript:alert(1)" alt="bad"> <img src="/ok.png" alt="good"></body></html>`,
			wantURLs: []string{"/ok.png"},
			notURLs:  []string{"javascript:alert(1)"},
		},
		{
			name: "source link mixed-case video type",
			mutate: func(c *html.Config) {
				c.IncludeVideos = true
				c.IncludeAudios = true
			},
			fixture: `<html><body>
<video><source src="https://cdn.example/v.dat" type="VIDEO/MP4"></video>
<audio><source src="https://cdn.example/a.dat" type="AUDIO/MP3"></audio>
<video><source src="https://cdn.example/plain.mp4"></video>
</body></html>`,
			wantURLs: []string{"https://cdn.example/v.dat", "https://cdn.example/a.dat", "https://cdn.example/plain.mp4"},
		},
		{
			name: "source link with invalid src excluded",
			mutate: func(c *html.Config) {
				c.IncludeVideos = true
			},
			fixture:  `<html><body><video><source src="javascript:alert(1)" type="video/mp4"></video><video><source src="https://cdn.example/ok.mp4"></video></body></html>`,
			wantURLs: []string{"https://cdn.example/ok.mp4"},
			notURLs:  []string{"javascript:alert(1)"},
		},
		{
			// Absorbs the grab-bag TestExtractAllLinks' "selective extraction
			// by type" row: with the include flags off, those kinds produce no
			// entries.
			name: "images and videos excluded by include flags",
			mutate: func(c *html.Config) {
				c.IncludeImages = false
				c.IncludeVideos = false
			},
			fixture:  `<html><body><img src="image.jpg"> <video src="video.mp4"></video></body></html>`,
			wantURLs: []string{},
			notURLs:  []string{"image.jpg", "video.mp4"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := html.DefaultConfig()
			tc.mutate(&cfg)
			p, err := html.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()

			links, err := p.ExtractAllLinks([]byte(tc.fixture))
			if err != nil {
				t.Fatal(err)
			}
			got := make(map[string]bool, len(links))
			for _, l := range links {
				got[l.URL] = true
			}
			for _, want := range tc.wantURLs {
				if !got[want] {
					t.Errorf("expected URL %q missing from %v", want, links)
				}
			}
			for _, not := range tc.notURLs {
				if got[not] {
					t.Errorf("excluded URL %q present in %v", not, links)
				}
			}
		})
	}
}

// TestLinkAndImageTitleFallbacks pins the collector label edges: an empty <a>
// falls back to its href-derived "Link" label, and an image's title attribute
// is carried into the structured entry.
func TestLinkAndImageTitleFallbacks(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.IncludeImages = true
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	links, err := p.ExtractAllLinks([]byte(`<html><body>
<a href="/empty"></a>
<img src="/pic.png" alt="Pic" title="Picture title">
</body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	sawFallback := false
	for _, l := range links {
		if l.URL == "/empty" && l.Title == "Link" {
			sawFallback = true
		}
	}
	if !sawFallback {
		t.Errorf("empty-anchor Link-title fallback missing: %+v", links)
	}

	sawImgTitle := false
	for _, l := range links {
		if l.URL == "/pic.png" && l.Title == "Picture title" {
			sawImgTitle = true
		}
	}
	if !sawImgTitle {
		t.Errorf("image title attribute not carried through: %+v", links)
	}
}

// TestImageOnlyLinkLabelCollapsesAltWhitespace pins the images-only alt-join
// path: it used to return the raw strings.Join, bypassing collapseInlineSpace
// and letting newlines/tabs from alt attribute values (legal in HTML) leak
// verbatim into the markdown link label.
func TestImageOnlyLinkLabelCollapsesAltWhitespace(t *testing.T) {
	t.Parallel()

	doc := []byte("<html><body><p><a href=\"/home\"><img src=\"logo.png\" alt=\"Acme\nCorp  News\"></a></p></body></html>")

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 0
	cfg.InlineLinkFormat = "markdown"
	// The alt-join path feeds link labels from [IMAGE:n] placeholders, which
	// the placeholder image format emits into the label; the markdown image
	// format nests image markdown instead and the label falls back to
	// "Link N" (separate, pre-existing behavior).
	cfg.InlineImageFormat = "placeholder"

	res, err := html.Extract(doc, cfg)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if !strings.Contains(res.Text, "[Acme Corp News](/home)") {
		t.Errorf("markdown label not whitespace-collapsed: %q", res.Text)
	}
	if strings.Contains(res.Text, "Acme\nCorp") {
		t.Errorf("raw newline leaked into markdown link label: %q", res.Text)
	}
}

// TestNoFollowTokenMatching pins rel tokenization: rel is a space-separated
// token list, so "nofollow" matches as a whole token in any case or position,
// while a value that merely contains the string ("notnofollow") must not.
func TestNoFollowTokenMatching(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		rel  string
		want bool
	}{
		{"nofollow", true},
		{"NOFOLLOW", true},
		{"external nofollow", true},
		{"nofollow sponsored", true},
		{"notnofollow", false},
		{"dofollow", false},
		{"", false},
	} {
		doc := []byte(`<html><body><a href="/x" rel="` + tc.rel + `">x</a></body></html>`)
		res, err := html.Extract(doc)
		if err != nil {
			t.Fatalf("Extract(rel=%q): %v", tc.rel, err)
		}
		if len(res.Links) != 1 {
			t.Fatalf("rel=%q: links = %d, want 1", tc.rel, len(res.Links))
		}
		if res.Links[0].IsNoFollow != tc.want {
			t.Errorf("rel=%q: IsNoFollow = %v, want %v", tc.rel, res.Links[0].IsNoFollow, tc.want)
		}
	}
}

// TestCacheSkipsOversizedResults pins the per-entry cache byte gate: results
// whose Text exceeds maxCacheableTextBytes (64 KiB) are never stored, so they
// reprocess on every call. Without the gate a single entry's Text could reach
// MaxInputSize. (The plain small-doc hit behavior is pinned by html_test.go's
// TestCache.)
func TestCacheSkipsOversizedResults(t *testing.T) {
	t.Parallel()

	bigDoc := []byte(`<html><body><p>` + strings.Repeat("contentful prose ", 4096+64) + `</p></body></html>`)

	p, err := html.New(html.DefaultConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	for range 2 {
		if _, err := p.Extract(bigDoc); err != nil {
			t.Fatalf("Extract(bigDoc): %v", err)
		}
	}
	stats := p.GetStatistics()
	if stats.CacheMisses != 2 || stats.CacheHits != 0 {
		t.Errorf("oversized doc: misses=%d hits=%d, want 2 misses and 0 hits (never cached)", stats.CacheMisses, stats.CacheHits)
	}
}

// TestCacheByteBudgetEviction pins the MaxCacheMemoryBytes total budget: once
// the approximate byte total of cached results would exceed it, least-recently-
// used entries are evicted until the new result fits — so the oldest document
// misses again while the newest still hits. Without the budget, entry-count
// limits alone let thousands of large results pin gigabytes.
func TestCacheByteBudgetEviction(t *testing.T) {
	t.Parallel()

	makeDoc := func(id int) []byte {
		return []byte(`<html><body><p>` + strings.Repeat("word ", 300) + ` document ` + strconv.Itoa(id) + `</p></body></html>`)
	}

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 100
	cfg.MaxCacheMemoryBytes = 4096 // tiny budget so four ~1.5KB results force eviction deterministically

	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	const docs = 4
	for id := 1; id <= docs; id++ {
		if _, err := p.Extract(makeDoc(id)); err != nil {
			t.Fatalf("Extract(doc %d): %v", id, err)
		}
	}
	stats := p.GetStatistics()
	if stats.CacheMisses != docs {
		t.Errorf("after %d inserts: misses=%d, want %d", docs, stats.CacheMisses, docs)
	}

	// doc 1 was evicted (oldest) — re-extracting it must miss again;
	// doc 4 survived — re-extracting it must hit.
	if _, err := p.Extract(makeDoc(1)); err != nil {
		t.Fatalf("Extract(doc 1 again): %v", err)
	}
	if _, err := p.Extract(makeDoc(docs)); err != nil {
		t.Fatalf("Extract(doc %d again): %v", docs, err)
	}
	stats = p.GetStatistics()
	if stats.CacheHits != 1 {
		t.Errorf("hits=%d, want 1 (newest entry retained, oldest evicted)", stats.CacheHits)
	}
	if stats.CacheMisses != docs+1 {
		t.Errorf("misses=%d, want %d (re-extraction of evicted entry)", stats.CacheMisses, docs+1)
	}
}

// TestCacheByteBudgetSkipsLinkHeavyResults pins the budget against the
// link-heavy shape the per-entry Text gate cannot see: hundreds of links keep
// Text under the 64 KiB entry gate while the result's total footprint (link
// strings plus slice overhead) blows past MaxCacheMemoryBytes, so it is never
// cached and reprocesses on every call.
func TestCacheByteBudgetSkipsLinkHeavyResults(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	sb.WriteString(`<html><body>`)
	for i := range 500 {
		fmt.Fprintf(&sb, `<p>intro text</p><a href="/item-%d">anchor text %d</a>`, i, i)
	}
	sb.WriteString(`</body></html>`)
	linkDoc := []byte(sb.String())

	cfg := html.DefaultConfig()
	cfg.MaxCacheMemoryBytes = 4096 // far below the link payload this document produces

	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	for range 2 {
		if _, err := p.Extract(linkDoc); err != nil {
			t.Fatalf("Extract(linkDoc): %v", err)
		}
	}
	stats := p.GetStatistics()
	if stats.CacheMisses != 2 || stats.CacheHits != 0 {
		t.Errorf("link-heavy doc: misses=%d hits=%d, want 2 misses and 0 hits (never cached)", stats.CacheMisses, stats.CacheHits)
	}
}

// TestIsDecorativeTrimAware pins the trim-aware decorative definition: a
// whitespace-only alt carries no accessible name, so IsDecorative matches the
// formatter-side treatment of those images.
func TestIsDecorativeTrimAware(t *testing.T) {
	t.Parallel()

	doc := []byte(`<html><body>
		<img src="/a.png" alt="   ">
		<img src="/b.png" alt="real name">
		<img src="/c.png">
	</body></html>`)

	res, err := html.Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	decorative := map[string]bool{}
	for _, img := range res.Images {
		decorative[img.URL] = img.IsDecorative
	}
	if !decorative["/a.png"] {
		t.Error("whitespace-only alt: IsDecorative = false, want true")
	}
	if decorative["/b.png"] {
		t.Error("named alt: IsDecorative = true, want false")
	}
	if !decorative["/c.png"] {
		t.Error("missing alt: IsDecorative = false, want true")
	}
}
