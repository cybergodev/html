package html

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// TestPackageLevelWrappers_ConfigErrors drives the two shared error branches
// that all package-level Extract*/ExtractText* convenience wrappers funnel
// through:
//
//  1. resolveConfig rejecting >=2 variadic configs (ErrMultipleConfigs) — the
//     "multiple configs" subtests. Covers resolveConfig's default branch and
//     each wrapper's `if err != nil` early return.
//  2. withProcessor failing when New(cfg) rejects an invalid single config —
//     the "invalid config" subtests (processor_pool.go: the New(cfg) error
//     path). A negative MaxInputSize is rejected by Config.Validate, so the
//     processor is never built.
//
// Both paths return before any I/O or context work, so the file path passed to
// the *FromFile variants need not exist.
func TestPackageLevelWrappers_ConfigErrors(t *testing.T) {
	t.Parallel()

	valid := DefaultConfig()
	invalid := DefaultConfig()
	invalid.MaxInputSize = -1 // Config.Validate rejects this
	ctx := context.Background()
	htmlBytes := []byte("<p>x</p>")

	wrappers := []struct {
		name       string
		multi      func() error // passes two configs -> ErrMultipleConfigs
		oneInvalid func() error // passes one invalid config -> New() failure
	}{
		{"Extract", func() error {
			_, err := Extract(htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := Extract(htmlBytes, invalid)
			return err
		}},
		{"ExtractFromFile", func() error {
			_, err := ExtractFromFile("does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := ExtractFromFile("does-not-exist.html", invalid)
			return err
		}},
		{"ExtractText", func() error {
			_, err := ExtractText(htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := ExtractText(htmlBytes, invalid)
			return err
		}},
		{"ExtractTextFromFile", func() error {
			_, err := ExtractTextFromFile("does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := ExtractTextFromFile("does-not-exist.html", invalid)
			return err
		}},
		{"ExtractWithContext", func() error {
			_, err := ExtractWithContext(ctx, htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := ExtractWithContext(ctx, htmlBytes, invalid)
			return err
		}},
		{"ExtractFromFileWithContext", func() error {
			_, err := ExtractFromFileWithContext(ctx, "does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := ExtractFromFileWithContext(ctx, "does-not-exist.html", invalid)
			return err
		}},
		{"ExtractTextWithContext", func() error {
			_, err := ExtractTextWithContext(ctx, htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := ExtractTextWithContext(ctx, htmlBytes, invalid)
			return err
		}},
		{"ExtractTextFromFileWithContext", func() error {
			_, err := ExtractTextFromFileWithContext(ctx, "does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := ExtractTextFromFileWithContext(ctx, "does-not-exist.html", invalid)
			return err
		}},
	}

	for _, w := range wrappers {
		t.Run(w.name+"/multiple configs", func(t *testing.T) {
			t.Parallel()
			if err := w.multi(); err == nil {
				t.Errorf("%s with two configs: expected ErrMultipleConfigs, got nil", w.name)
			} else if !errors.Is(err, ErrMultipleConfigs) {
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

// TestEscapeMarkdownText pins both branches of escapeMarkdownText. The fast path
// (input contains none of '\', '[', ']') returns the string unchanged without
// invoking the replacer; otherwise the replacer escapes those three characters so
// they cannot break Markdown link/image syntax. Link/image text almost never
// contains them, so the fast path is the hot one — both must be correct.
func TestEscapeMarkdownText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		// fast path: no escapable characters
		{"empty", "", ""},
		{"plain ascii", `plain text`, `plain text`},
		{"digits and spaces", `page 1 of 10`, `page 1 of 10`},
		{"unicode no escapable", `Hello 世界 café`, `Hello 世界 café`},
		// replacer path
		{"backslash", `a\b`, `a\\b`},
		{"open bracket", `a[b`, `a\[b`},
		{"close bracket", `a]b`, `a\]b`},
		{"all three", `a\b[c]d`, `a\\b\[c\]d`},
		{"only brackets", `[]`, `\[\]`},
		{"only backslash", `\`, `\\`},
		{"link-like text", `See [Section 5] \ref`, `See \[Section 5\] \\ref`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeMarkdownText(tt.in); got != tt.want {
				t.Errorf("escapeMarkdownText(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestEscapeMarkdownURLDest pins both branches of the Markdown destination
// escaper: destinations without parentheses pass through untouched, and any
// '(' / ')' is percent-encoded so it cannot terminate the destination early.
func TestEscapeMarkdownURLDest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"no parentheses passes through", "https://example.com/a/b.html", "https://example.com/a/b.html"},
		{"empty destination", "", ""},
		{"open paren encoded", "https://example.com/(a", "https://example.com/%28a"},
		{"close paren encoded", "https://example.com/a)", "https://example.com/a%29"},
		{"wikipedia-style parens", "https://en.wikipedia.org/wiki/Foo_(bar)", "https://en.wikipedia.org/wiki/Foo_%28bar%29"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := escapeMarkdownURLDest(tt.in); got != tt.want {
				t.Errorf("escapeMarkdownURLDest(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestEscapeMarkdownHTMLCharsPaths pins both branches of escapeMarkdownHTMLChars
// (extract_format.go): strings without '<' or '>' take the early-return path
// unchanged — other Markdown specials such as '[' ']' must pass through
// untouched — while anything carrying the delimiters is backslash-escaped
// ('<'→'\<', '>'→'\>') so composed Markdown output stays inert to downstream
// raw-HTML renderers.
func TestEscapeMarkdownHTMLCharsPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		// Early-return path (no '<' or '>' in the input).
		{"empty string", "", ""},
		{"plain ascii", "plain text", "plain text"},
		{"other specials unchanged", `a [b] (c) | d`, `a [b] (c) | d`},
		// Escaping path.
		{"escapes less-than", "a<b", `a\<b`},
		{"escapes greater-than", "b>c", `b\>c`},
		{"both delimiters", "1 < 2 > 0", `1 \< 2 \> 0`},
		// Mixed early-return and escaping in one string.
		{"mixed with specials", `<img src=x onerror=alert(1)> [link]`, `\<img src=x onerror=alert(1)\> [link]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := escapeMarkdownHTMLChars(tt.in); got != tt.want {
				t.Errorf("escapeMarkdownHTMLChars(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestImagePositionLookupBoundaries drives the [IMAGE:n] position-lookup
// helpers (extract_format.go) across the boundaries the formatting call
// cannot reach with collector-produced slices: empty input, single images,
// the direct-hit fast path, gap/out-of-range misses, non-positive and huge
// positions, and the linear fallback's agreement with the dispatched lookup
// on a non-ascending (hand-built) slice.
func TestImagePositionLookupBoundaries(t *testing.T) {
	t.Parallel()

	img := func(pos int, url string) ImageInfo { return ImageInfo{URL: url, Position: pos} }

	tests := []struct {
		name    string
		images  []ImageInfo
		pos     int
		wantURL string // "" = expected miss
	}{
		{"empty slice misses", nil, 1, ""},
		{"empty slice misses huge pos", nil, 999999999, ""},
		{"single image direct hit", []ImageInfo{img(1, "only.png")}, 1, "only.png"},
		{"single image misses other pos", []ImageInfo{img(1, "only.png")}, 2, ""},
		// Direct-hit fast path: pos == images[pos-1].Position.
		{"direct-hit fast path", []ImageInfo{img(1, "a.png"), img(2, "b.png"), img(3, "c.png")}, 2, "b.png"},
		{"gap position misses", []ImageInfo{img(1, "a.png"), img(2, "b.png"), img(4, "d.png")}, 3, ""},
		{"position after gap hits", []ImageInfo{img(1, "a.png"), img(2, "b.png"), img(4, "d.png")}, 4, "d.png"},
		{"pos zero misses", []ImageInfo{img(1, "a.png"), img(2, "b.png")}, 0, ""},
		{"negative pos misses", []ImageInfo{img(1, "a.png"), img(2, "b.png")}, -7, ""},
		{"huge pos misses", []ImageInfo{img(1, "a.png"), img(2, "b.png")}, 999999999, ""},
		{"out-of-range pos on populated slice misses", []ImageInfo{img(1, "a.png")}, 9, ""},
	}

	// Every implementation must agree on each scenario: the linear fallback,
	// the ascending binary search, and the dispatcher imageLookupFor chooses
	// for the slice.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wantOK := tt.wantURL != ""
			lookup := imageLookupFor(tt.images)
			for label, fn := range map[string]imageLookupFunc{
				"imageByPosition":          imageByPosition,
				"imageByPositionAscending": imageByPositionAscending,
				"imageLookupFor dispatch":  lookup,
			} {
				got, ok := fn(tt.images, tt.pos)
				if ok != wantOK {
					t.Errorf("%s: pos=%d ok=%v, want %v", label, tt.pos, ok, wantOK)
					continue
				}
				if ok && got.URL != tt.wantURL {
					t.Errorf("%s: pos=%d URL=%q, want %q", label, tt.pos, got.URL, tt.wantURL)
				}
			}
		})
	}

	// Non-ascending (hand-built) input: imagesAscending must reject it, so
	// imageLookupFor routes to the linear fallback — asserted behaviorally by
	// requiring agreement with imageByPosition on every probe position.
	t.Run("non-ascending slice routes to linear fallback", func(t *testing.T) {
		t.Parallel()

		images := []ImageInfo{img(2, "b.png"), img(1, "a.png"), img(2, "b-again.png"), img(5, "e.png")}
		if imagesAscending(images) {
			t.Fatal("fixture slice unexpectedly reports ascending")
		}
		if !imagesAscending([]ImageInfo{img(1, "a.png"), img(2, "b.png")}) {
			t.Error("ascending fixture not reported ascending")
		}

		lookup := imageLookupFor(images)
		for pos := -1; pos <= len(images)+2; pos++ {
			want, wantOK := imageByPosition(images, pos)
			got, ok := lookup(images, pos)
			if ok != wantOK || got != want {
				t.Errorf("pos=%d: dispatched lookup = (%+v, %v), want the linear fallback result (%+v, %v)",
					pos, got, ok, want, wantOK)
			}
		}
		// The huge hostile position the binary search exists for also misses.
		if got, ok := lookup(images, 999999999); ok {
			t.Errorf("huge pos returned %+v, want a miss", got)
		}
	})

	// The linear scan resolves a duplicated position to its FIRST match.
	t.Run("duplicate position returns first match on linear path", func(t *testing.T) {
		t.Parallel()

		images := []ImageInfo{img(2, "first.png"), img(1, "a.png"), img(2, "second.png")}
		got, ok := imageByPosition(images, 2)
		if !ok || got.URL != "first.png" {
			t.Errorf("linear fallback pos=2 = (%+v, %v), want the first match first.png", got, ok)
		}
	})
}

// TestProcessorNilGuardMethods pins the nil-receiver guards of the Processor
// convenience methods (processor.go): a nil Processor must be a silent no-op /
// nil return, never a panic.
func TestProcessorNilGuardMethods(t *testing.T) {
	t.Parallel()

	var p *Processor
	if got := p.GetAuditLog(); got != nil {
		t.Errorf("GetAuditLog() on nil = %v, want nil", got)
	}
	p.ClearAuditLog()   // must not panic
	p.ClearCache()      // must not panic
	p.ResetStatistics() // must not panic
}

// findElementByClass walks root depth-first and returns the first element
// node whose class attribute equals class.
func findElementByClass(root *html.Node, class string) *html.Node {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil || n == nil {
			return
		}
		if n.Type == html.ElementNode {
			for _, attr := range n.Attr {
				if attr.Key == "class" && attr.Val == class {
					found = n
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return found
}

// TestExpandToArticleClusterGuards drives the cluster-widening guard chain
// (extract.go) directly on parsed nodes. The end-to-end behavior is pinned by
// article_test.go; this unit test reaches every individual guard branch so a
// future edit cannot silently disable one of them.
func TestExpandToArticleClusterGuards(t *testing.T) {
	t.Parallel()

	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	parse := func(t *testing.T, markup string) *html.Node {
		t.Helper()
		doc, err := html.Parse(strings.NewReader(markup))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return doc
	}

	t.Run("nil node returns nil", func(t *testing.T) {
		if got := p.expandToArticleCluster(nil); got != nil {
			t.Errorf("expandToArticleCluster(nil) = %v, want nil", got)
		}
	})

	t.Run("role=article container returned unchanged", func(t *testing.T) {
		doc := parse(t, `<body><div role="article" class="best"><p>text</p></div></body>`)
		best := findElementByClass(doc, "best")
		if got := p.expandToArticleCluster(best); got != best {
			t.Error("role=article node was widened although it already delimits the article")
		}
	})

	t.Run("body-level parent not widened", func(t *testing.T) {
		doc := parse(t, `<body><div class="best"><p>`+strings.Repeat("word ", 30)+`</p></div></body>`)
		best := findElementByClass(doc, "best")
		if got := p.expandToArticleCluster(best); got != best {
			t.Error("node directly under <body> was widened")
		}
	})

	t.Run("chrome parent not widened", func(t *testing.T) {
		doc := parse(t, `<body><nav><div class="best"><p>`+strings.Repeat("word ", 30)+`</p></div></nav></body>`)
		best := findElementByClass(doc, "best")
		if got := p.expandToArticleCluster(best); got != best {
			t.Error("node with a removal-marked parent (<nav>) was widened")
		}
	})

	t.Run("dominance guard blocks rival sibling", func(t *testing.T) {
		// The sibling holds far more text than best, so best does not dominate
		// the parent: competing sections, not a split article.
		doc := parse(t, `<body><div class="wrap"><div class="best"><p>tiny block</p></div>`+
			`<div><p>`+strings.Repeat("rival ", 200)+`</p></div></div></body>`)
		best := findElementByClass(doc, "best")
		if got := p.expandToArticleCluster(best); got != best {
			t.Error("node widened although a rival sibling holds most of the parent text")
		}
	})

	t.Run("short or inline siblings block widening", func(t *testing.T) {
		// The only sibling is a short block (< minArticleSiblingChars of text)
		// plus an inline <span>: neither qualifies, so no widening.
		doc := parse(t, `<body><div class="wrap"><div class="best"><p>`+strings.Repeat("word ", 30)+`</p></div>`+
			`<div><p>short</p></div><span>inline</span></div></body>`)
		best := findElementByClass(doc, "best")
		if got := p.expandToArticleCluster(best); got != best {
			t.Error("node widened although no content-bearing block sibling exists")
		}
	})

	t.Run("content sibling under wrapper widens to parent", func(t *testing.T) {
		doc := parse(t, `<body><div class="wrap"><div class="best"><p>`+strings.Repeat("word ", 60)+`</p></div>`+
			`<div><p>`+strings.Repeat("sibling ", 10)+`</p></div></div></body>`)
		best := findElementByClass(doc, "best")
		parent := findElementByClass(doc, "wrap")
		if got := p.expandToArticleCluster(best); got != parent {
			t.Error("split-article shape was not widened to the content wrapper")
		}
	})
}

// TestContainsLowConfidencePhrase drives the paywall/consent phrase scan
// directly, including the rune-boundary back-off on inputs longer than
// paywallScanChars (800) that the public API only reaches incidentally.
func TestContainsLowConfidencePhrase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want bool
	}{
		{"short matching phrase", "Please subscribe to continue reading this article.", true},
		{"short non-matching text", "The quarterly report covers three regions.", false},
		{"empty text", "", false},
		{"phrase beyond the scan window of a long text", strings.Repeat("x", 900) + " we use cookies and track you", false},
		{"phrase inside the scan window of a long text", strings.Repeat("x", 700) + " accept to continue " + strings.Repeat("y", 200), true},
		// A CJK lead-in longer than the byte cap forces the rune-boundary
		// back-off loop before the phrase is scanned.
		{"multibyte lead-in beyond the window", strings.Repeat("中文内容", 250) + " subscribe to read more", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := containsLowConfidencePhrase(tt.text); got != tt.want {
				t.Errorf("containsLowConfidencePhrase(len=%d) = %v, want %v", len(tt.text), got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Position lookup and body-length boundaries ([FIX-001] boundary additions)
// ---------------------------------------------------------------------------

// TestLinkByPositionBoundaries pins linkByPosition's guard and lookup
// branches: non-positive positions stay not-found, skipped positions in an
// ascending slice miss, and a non-ascending (hand-built) slice is routed to
// linkByPositionLinear by formatInlineLinks' linksAscending check — the
// last-wins contract itself is pinned on the linear lookup in
// TestLinkByPositionLinear, since linkByPosition is binary-search-only.
func TestLinkByPositionBoundaries(t *testing.T) {
	t.Parallel()

	ascending := []LinkInfo{
		{URL: "a", Position: 1},
		{URL: "b", Position: 2},
		{URL: "c", Position: 4}, // ascending, position 3 skipped
	}
	if l, ok := linkByPosition(ascending, 2); !ok || l.URL != "b" {
		t.Errorf("linkByPosition(ascending, 2) = (%v, %v), want (b, true)", l.URL, ok)
	}
	if _, ok := linkByPosition(ascending, 3); ok {
		t.Error("linkByPosition(ascending, 3) found a skipped position, want not-found")
	}
	if _, ok := linkByPosition(ascending, 9); ok {
		t.Error("linkByPosition(ascending, 9) = found, want not-found past the end")
	}
	for _, pos := range []int{0, -1} {
		if _, ok := linkByPosition(ascending, pos); ok {
			t.Errorf("linkByPosition(ascending, %d) = found, want not-found for non-positive positions", pos)
		}
	}

	// A hand-built non-ascending slice routes through linkByPositionLinear
	// (selected once per formatInlineLinks call). These rows only survive the
	// binary search by coincidence of the data; the linear contract is pinned
	// separately below.
	manual := []LinkInfo{
		{URL: "first", Position: 2},
		{URL: "second", Position: 1},
		{URL: "dup-late", Position: 2},
	}
	if linksAscending(manual) {
		t.Fatal("manual slice must be non-ascending for this test to exercise the linear fallback routing")
	}
	if l, ok := linkByPositionLinear(manual, 2); !ok || l.URL != "dup-late" {
		t.Errorf("linkByPositionLinear(non-ascending, 2) = (%v, %v), want last-wins (dup-late, true)", l.URL, ok)
	}
	if _, ok := linkByPositionLinear(manual, 3); ok {
		t.Error("linkByPositionLinear(non-ascending, 3) = found, want not-found")
	}
	for _, pos := range []int{0, -1} {
		if _, ok := linkByPositionLinear(manual, pos); ok {
			t.Errorf("linkByPositionLinear(non-ascending, %d) = found, want not-found for non-positive positions", pos)
		}
	}
}

// TestBodyTextLengthBoundaries pins bodyTextLength's no-body fallback: a
// fragment node with no <body> descendant measures zero instead of panicking,
// while a full document measures its body text.
func TestBodyTextLengthBoundaries(t *testing.T) {
	t.Parallel()

	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	fragment := &html.Node{Type: html.ElementNode, Data: "div"}
	if got := p.bodyTextLength(fragment); got != 0 {
		t.Errorf("bodyTextLength(body-less fragment) = %d, want 0", got)
	}

	doc, err := html.Parse(strings.NewReader(`<html><body><p>hello world</p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.bodyTextLength(doc); got == 0 {
		t.Error("bodyTextLength(full document) = 0, want the body's text length")
	}
}

// TestExtractInlineDataURLImage pins C-2 end to end: a base64 inline image
// between maxURLLength and maxDataURILength is collected. IsValidURL's flat
// maxURLLength gate used to reject every real inline image before its data:
// branch (and its 100KB ceiling) could ever run, silently dropping it from
// Result.Images while the DOM sanitizer kept the attribute.
func TestExtractInlineDataURLImage(t *testing.T) {
	t.Parallel()

	src := "data:image/png;base64," + strings.Repeat("A", 3000) // > maxURLLength (2000), < maxDataURILength (100000)
	doc := `<html><body><article><h1>Title</h1><img src="` + src + `" alt="chart"><p>Body text long enough for stable article selection by the scoring pass.</p></article></body></html>`

	res, err := Extract([]byte(doc))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(res.Images) != 1 {
		t.Fatalf("images = %d, want 1 (a data URL within maxDataURILength must be collected)", len(res.Images))
	}
	if res.Images[0].URL != src {
		t.Fatalf("image URL = %.40s…, want the data URL verbatim", res.Images[0].URL)
	}
}

// TestExtractOverflowHiddenCardKept pins C-3 end to end: Tailwind's
// overflow-hidden wrapper (a paint clip, fully visible content) must not
// remove the card subtree from the extraction. Before the visible-compound
// exemption, matchesHiddenClassToken matched the trailing "hidden" of
// "overflow-hidden" and ShouldRemove dropped the whole card.
func TestExtractOverflowHiddenCardKept(t *testing.T) {
	t.Parallel()

	doc := `<html><body><nav>Home News About</nav><article><h1>Card demo</h1><div class="rounded-xl overflow-hidden shadow"><img src="/shot.png" alt="screenshot"><p>CARD BODY TEXT with plenty of words so the card carries substantial visible content for the check.</p></div><p>Trailing paragraph outside the card, also with a fair number of words for selection stability.</p></article><footer>Copyright</footer></body></html>`

	res, err := Extract([]byte(doc))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if !strings.Contains(res.Text, "CARD BODY TEXT") {
		t.Fatalf("text = %q, want the visible overflow-hidden card kept", res.Text)
	}
	if len(res.Images) != 1 {
		t.Fatalf("images = %d, want 1 (the card's image must survive with it)", len(res.Images))
	}
}

// TestExtractTableTemplateRowsNotRendered pins M-2: rows nested inside a
// <template> between table rows are inert content — never rendered by a
// browser — and must not appear in the rendered table on either path. The
// plain path (both inline formats "none", the DefaultConfig) used to descend
// into the template and render its rows while the token path dropped them, so
// an unrelated format knob changed the table's content.
func TestExtractTableTemplateRowsNotRendered(t *testing.T) {
	t.Parallel()

	doc := `<html><body><article>
		<table>
			<tr><th>Name</th></tr>
			<template><tr><td>TPLROW</td></tr></template>
			<tr><td>RealRow</td></tr>
		</table>
		<p>Tail paragraph with enough text for article selection to be stable.</p>
		</article></body></html>`

	plain, err := ExtractText([]byte(doc))
	if err != nil {
		t.Fatalf("ExtractText: %v", err)
	}
	if strings.Contains(plain, "TPLROW") {
		t.Fatalf("plain path rendered the template row: %q", plain)
	}
	if !strings.Contains(plain, "RealRow") {
		t.Fatalf("plain path lost the real row: %q", plain)
	}

	md, err := ExtractToMarkdown([]byte(doc))
	if err != nil {
		t.Fatalf("ExtractToMarkdown: %v", err)
	}
	if strings.Contains(md, "TPLROW") {
		t.Fatalf("token path rendered the template row: %q", md)
	}
	if !strings.Contains(md, "RealRow") {
		t.Fatalf("token path lost the real row: %q", md)
	}
}

// TestExtractSkipsInvisibleUIText pins the AD-002 skip-policy fix: <template>
// boilerplate (row templates, menu templates — inert in a browser) must not
// reach Result.Text on the default config, and the same must hold for
// <svg>/<math> text when EnableSanitization is disabled — the extraction pass
// skips ExtractionSkipTag subtrees itself instead of relying on SanitizeDOM
// having removed them, matching the scoring pass (metricsSkipTags) and the
// image/link collector.
func TestExtractSkipsInvisibleUIText(t *testing.T) {
	t.Parallel()

	doc := `<!DOCTYPE html><html><head><title>T</title></head><body><article>
		<h1>H</h1><p>Para one with words.</p>
		<template><p>template-only boilerplate</p></template>
		<p>Para two.</p></article></body></html>`

	res, err := Extract([]byte(doc), DefaultConfig())
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if strings.Contains(res.Text, "template-only boilerplate") {
		t.Fatalf("template content leaked into Text: %q", res.Text)
	}
	if !strings.Contains(res.Text, "Para two.") {
		t.Fatalf("Text lost real content: %q", res.Text)
	}

	nosanitize := `<!DOCTYPE html><html><body><article><h1>H</h1>
		<p>Para one with words.</p>
		<svg><text>svg badge label</text></svg>
		<p>Para two.</p></article></body></html>`
	cfg := DefaultConfig()
	cfg.EnableSanitization = false
	res2, err := Extract([]byte(nosanitize), cfg)
	if err != nil {
		t.Fatalf("Extract with sanitization off: %v", err)
	}
	if strings.Contains(res2.Text, "svg badge label") {
		t.Fatalf("svg text leaked into Text with sanitization disabled: %q", res2.Text)
	}
	if !strings.Contains(res2.Text, "Para two.") {
		t.Fatalf("Text lost real content with sanitization disabled: %q", res2.Text)
	}
}

// TestExtractBodyModeExcludesHead pins the AD-002 body-mode fix: with
// ExtractArticle disabled, extraction runs on <body> (the mode's documented
// contract, examples/01_quick_start), so the page <title> — metadata every
// real page declares — must not be prepended to Text or inflate
// WordCount/ReadingTime. Result.Title still resolves from <title>.
func TestExtractBodyModeExcludesHead(t *testing.T) {
	t.Parallel()

	doc := `<!DOCTYPE html><html><head><title>My Secret Page Title</title></head><body>
		<h1>Real Heading</h1><p>Real body paragraph with content.</p></body></html>`

	cfg := DefaultConfig()
	cfg.ExtractArticle = false
	res, err := Extract([]byte(doc), cfg)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if strings.Contains(res.Text, "My Secret Page Title") {
		t.Fatalf("page <title> leaked into body-mode Text: %q", res.Text)
	}
	if !strings.Contains(res.Text, "Real body paragraph") {
		t.Fatalf("body-mode Text lost real content: %q", res.Text)
	}
	// "My Secret Page Title" is five words; the body text is seven. Pinning
	// the count catches the leak through WordCount even if a future Text
	// assertion is loosened.
	if res.WordCount != 7 {
		t.Fatalf("WordCount = %d, want 7 (the five title words must not inflate the count)", res.WordCount)
	}
	if res.Title != "My Secret Page Title" {
		t.Fatalf("Title = %q, want the page title (title resolution is unaffected)", res.Title)
	}
}

// ============================================================================
// Timeout Watchdog Ceiling Boundary
// ============================================================================

// TestMaxTimeoutWatchdogsGuard pins the goroutine-leak guard: with the
// watchdog census at its ceiling, a timed extraction must be rejected with
// ErrTooManyConcurrentOps instead of spawning another watchdog goroutine.
// Serial on purpose: it manipulates the shared activeTimeoutGoroutines
// counter (restored on cleanup); serial tests cannot interleave with
// suspended parallel tests.
func TestMaxTimeoutWatchdogsGuard(t *testing.T) {
	prev := activeTimeoutGoroutines.Load()
	t.Cleanup(func() { activeTimeoutGoroutines.Store(prev) })
	activeTimeoutGoroutines.Store(int64(maxTimeoutGoroutines))

	cfg := DefaultConfig()
	cfg.ProcessingTimeout = time.Second
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	_, err = p.Extract([]byte("<p>must be rejected by the watchdog ceiling</p>"))
	if !errors.Is(err, ErrTooManyConcurrentOps) {
		t.Fatalf("watchdog ceiling: err = %v, want ErrTooManyConcurrentOps", err)
	}
}

// ============================================================================
// Processing-Deadline Mid-Pipeline Boundary
// ============================================================================

// TestProcessingDeadlineInterruptsMidPipeline drives an already-expired
// processing deadline (ProcessingTimeout=1ns) through the three extraction
// pipelines. The cooperative cancellation checks that sit BETWEEN the early
// entry guards and the parse (covered only when the deadline expires after
// encoding detection) execute here — either in-line or in the straggler
// goroutine, both of which record coverage.
func TestProcessingDeadlineInterruptsMidPipeline(t *testing.T) {
	// Serial: spawns watchdog straggler goroutines that touch shared counters,
	// and each run rides a 1ns deadline, so no t.Parallel — the runs are
	// timing-sensitive.
	doc := []byte(strings.Repeat("<html><body><p>Deadline fires before this paragraph is processed. </p>", 4000) + "</body></html>")

	newTimed := func() *Processor {
		cfg := DefaultConfig()
		cfg.ProcessingTimeout = time.Nanosecond
		p, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// The three pipelines differ only in the call under test; a map keeps the
	// rows name→call (iteration order is intentionally order-free).
	pipelines := map[string]func(p *Processor) error{
		"Extract":         func(p *Processor) error { _, err := p.Extract(doc); return err },
		"ExtractAllLinks": func(p *Processor) error { _, err := p.ExtractAllLinks(doc); return err },
		"ReadPage":        func(p *Processor) error { _, err := p.ReadPage(doc); return err },
	}

	for name, run := range pipelines {
		t.Run(name, func(t *testing.T) {
			p := newTimed()
			defer func() { _ = p.Close() }()
			if err := run(p); !errors.Is(err, ErrProcessingTimeout) {
				t.Fatalf("err = %v, want ErrProcessingTimeout", err)
			}
		})
	}
}

// TestExtractContentCooperativeCancellationStages pins that every cancellation
// checkpoint from processContentWithContext through extractFromDocument
// (entry, pre-parse, pre-depth, post-sanitize, post-selection, post-collect,
// post-media) returns the caller's context error. The countdown counts only
// Done() probes — the explicit stage selects — and the walks between them
// probe ctx.Err() without decrementing it, so each row cancels at exactly one
// checkpoint.
func TestExtractContentCooperativeCancellationStages(t *testing.T) {
	t.Parallel()

	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	const doc = `<html><body><article><h1>Title</h1><p>Body text with a <a href="/x">link</a>.</p></article></body></html>`
	stages := []string{"entry", "pre-parse", "pre-depth", "post-sanitize", "post-selection", "post-collect", "post-media"}

	for i, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			res, err := p.processContentWithContext(newCancelAfter(int32(i+1)), doc)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("processContentWithContext(cancel at %s) error = %v, want context.Canceled", stage, err)
			}
			if res != nil {
				t.Errorf("processContentWithContext(cancel at %s) = %+v, want nil result", stage, res)
			}
		})
	}
}

// TestExtractAllLinksCooperativeCancellationStages pins the links pipeline's
// checkpoints (post-parse, post-depth, post-walk): the final one guarantees a
// cancelled link walk reports the error instead of returning the partial map.
func TestExtractAllLinksCooperativeCancellationStages(t *testing.T) {
	t.Parallel()

	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	const doc = `<html><body><a href="/a">one</a><a href="/b">two</a></body></html>`
	stages := []string{"post-parse", "post-depth", "post-walk"}

	for i, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			links, err := p.extractAllLinksFromContent(newCancelAfter(int32(i+1)), doc)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("extractAllLinksFromContent(cancel at %s) error = %v, want context.Canceled", stage, err)
			}
			if links != nil {
				t.Errorf("extractAllLinksFromContent(cancel at %s) = %d links, want nil", stage, len(links))
			}
		})
	}
}

// ============================================================================
// Parser Micro-Boundaries (white-box, unreachable via public API)
// ============================================================================

// TestExtractTitleNilDocument pins extractTitle's nil-document guard, which
// the public pipeline cannot reach (processContentWithContext always passes a
// parsed document) but a future caller could trip over.
func TestExtractTitleNilDocument(t *testing.T) {
	p := &Processor{}
	if got := p.extractTitle(context.Background(), nil, nil, ""); got != "" {
		t.Errorf("extractTitle(nil) = %q, want empty", got)
	}
}

// ---- Direct guards: helper edges the extraction pipeline cannot produce ----

// TestExtractionHelperGuards drives the extraction helpers' guard and
// fallback branches directly: nil-document/nil-context article finding,
// cache size estimation degenerate values, position lookups over hand-built
// slices, unknown inline formats, the wantLinks=false walk, and the
// confidence ladder's low tiers.
func TestExtractionHelperGuards(t *testing.T) {
	t.Parallel()

	t.Run("extractArticleNode nil guards", func(t *testing.T) {
		t.Parallel()
		p := &Processor{}
		node, method := p.extractArticleNode(context.Background(), nil)
		if node != nil || method != extractionMethodBody {
			t.Errorf("nil doc = (%v, %q), want (nil, body)", node, method)
		}
		// A nil context is normalized to Background before the scoring walk,
		// so a real processor tolerates it; the zero-value processor's nil
		// scorer is the domain of the panic-protection suite, not this guard.
		real, err := New(DefaultConfig())
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		defer func() { _ = real.Close() }()
		doc, err := html.Parse(strings.NewReader(`<html><body><p>x</p></body></html>`))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if _, m := real.extractArticleNode(nil, doc); m == "" { //nolint:staticcheck // deliberately nil
			t.Error("nil ctx produced empty method")
		}
	})

	t.Run("cache size estimation degenerate values", func(t *testing.T) {
		t.Parallel()
		if got := estimateResultSize(nil); got != 0 {
			t.Errorf("estimateResultSize(nil) = %d, want 0", got)
		}
		if got := cacheResultSize("not a result"); got != 0 {
			t.Errorf("cacheResultSize(non-Result) = %d, want 0", got)
		}
	})

	t.Run("imageByPosition fast path and fallback", func(t *testing.T) {
		t.Parallel()
		ascending := []ImageInfo{{Position: 1}, {Position: 2}, {Position: 3, Alt: "third"}}
		if img, ok := imageByPosition(ascending, 3); !ok || img.Alt != "third" {
			t.Errorf("imageByPosition fast path = (%+v, %v), want the third image", img, ok)
		}
		if _, ok := imageByPosition(ascending, 9); ok {
			t.Error("imageByPosition beyond the list returned a hit")
		}
		// Non-sequential positions defeat the direct index and take the scan.
		sparse := []ImageInfo{{Position: 5, Alt: "five"}}
		if img, ok := imageByPosition(sparse, 5); !ok || img.Alt != "five" {
			t.Errorf("imageByPosition sparse = (%+v, %v), want the fifth-position image", img, ok)
		}
	})

	t.Run("formatInline* unknown formats keep tokens readable", func(t *testing.T) {
		t.Parallel()
		p := &Processor{}
		images := []ImageInfo{{Position: 1, URL: "https://x.example/a.png", Alt: "a"}}
		if got := p.formatInlineImages("before [IMAGE:1]alt[/IMAGE] after", images, ""); !strings.Contains(got, "before") {
			t.Errorf("unknown image format output = %q", got)
		}
		links := []LinkInfo{{Position: 1, URL: "https://x.example/", Text: "l"}}
		if got := p.formatInlineLinks("[LINK:1]l[/LINK]", links, nil, "", "none"); !strings.Contains(got, "l") || strings.Contains(got, "[LINK:1]") {
			t.Errorf("unknown link format output = %q", got)
		}
	})

	t.Run("formatInlineLinks linear fallback for non-ascending positions", func(t *testing.T) {
		t.Parallel()
		p := &Processor{}
		// Hand-built non-ascending slice: the binary-search precondition is
		// violated, so every lookup must route through the linear scan.
		links := []LinkInfo{{Position: 3, URL: "https://x.example/three", Text: "three"}}
		got := p.formatInlineLinks("[LINK:3]three[/LINK]", links, nil, "markdown", "none")
		if !strings.Contains(got, "https://x.example/three") {
			t.Errorf("linear fallback lost the link: %q", got)
		}
	})

	t.Run("extractImagesAndLinks honors wantLinks=false", func(t *testing.T) {
		t.Parallel()
		p := &Processor{}
		doc, err := html.Parse(strings.NewReader(`<body><a href="https://x.example/">l</a><img src="https://x.example/i.png" alt="i"></body>`))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		var body *html.Node
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if body == nil && n.Type == html.ElementNode && n.Data == "body" {
				body = n
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		_, links := p.extractImagesAndLinks(context.Background(), body, true, false, false)
		if len(links) != 0 {
			t.Errorf("wantLinks=false collected %d links, want 0", len(links))
		}
	})

	t.Run("title split and strip guards", func(t *testing.T) {
		t.Parallel()
		if _, _, ok := splitAtLastSeparator(" - ", " - "); ok {
			t.Error("separator with empty sides reported a valid split")
		}
		p := &Processor{}
		if got := p.stripSiteName(""); got != "" {
			t.Errorf("stripSiteName(empty) = %q, want empty", got)
		}
	})

	t.Run("confidence ladder low tiers", func(t *testing.T) {
		t.Parallel()
		short := "tiny"
		if got := computeExtractionConfidence(extractionMethodListing, "List item one. List item two. List item three.", 500); got != 0.6 {
			t.Errorf("listing confidence = %v, want 0.6", got)
		}
		if got := computeExtractionConfidence(extractionMethodArticle, short, 10); got >= 0.6 {
			t.Errorf("short-article confidence = %v, want below the 0.6 tier", got)
		}
	})
}
