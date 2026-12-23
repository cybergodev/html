package internal

import (
	"context"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// The shared scorer satisfies the Scorer interface at compile time (moved
// here from the former "scorer implements Scorer interface" runtime subtest).
var _ Scorer = NewDefaultScorerWithConfig(&ScoringConfig{})

func TestScoreContentNode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		html      string
		checkFunc func(int) bool
	}{
		{
			name:      "article tag high score",
			html:      `<article><p>Content</p></article>`,
			checkFunc: func(score int) bool { return score > 500 },
		},
		{
			name:      "main tag high score",
			html:      `<main><p>Content</p></main>`,
			checkFunc: func(score int) bool { return score > 500 },
		},
		{
			name:      "div with paragraphs",
			html:      `<div><p>P1</p><p>P2</p><p>P3</p></div>`,
			checkFunc: func(score int) bool { return score > 0 },
		},
		{
			name:      "long text content",
			html:      `<div>` + strings.Repeat("word ", 100) + `</div>`,
			checkFunc: func(score int) bool { return score > 300 },
		},
		// Row merged from TestScoreContentNodeEdgeCases with its stricter
		// bound: very long content must reach the high-score band.
		{
			name:      "very long text content",
			html:      `<div>` + strings.Repeat("word ", 1000) + `</div>`,
			checkFunc: func(score int) bool { return score >= 500 },
		},
		{
			name:      "short text penalty",
			html:      `<div>Short</div>`,
			checkFunc: func(score int) bool { return score < 0 },
		},
		{
			name:      "high link density penalty",
			html:      `<div><a href="#">Link1</a><a href="#">Link2</a>Text</div>`,
			checkFunc: func(score int) bool { return score < 100 },
		},
		{
			name:      "positive class names",
			html:      `<div class="article-content"><p>Content</p></div>`,
			checkFunc: func(score int) bool { return score > 200 },
		},
		{
			name:      "negative class names",
			html:      `<div class="sidebar"><p>Content</p></div>`,
			checkFunc: func(score int) bool { return score == 0 }, // ShouldRemove guard: removable nodes score 0
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			var targetNode *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && (n.Data == "article" || n.Data == "main" || n.Data == "div") {
					targetNode = n
					return false
				}
				return true
			})

			if targetNode == nil {
				t.Fatal("Could not find target node")
			}

			score := ScoreContentNode(targetNode)
			if !tt.checkFunc(score) {
				t.Errorf("ScoreContentNode() = %d, failed check", score)
			}
		})
	}
}

// TestScoreContentNodeHeadingBonus replaces the former tautological
// "with headings"/"with commas" rows of TestScoreContentNode (checkFunc
// always true): adding one heading to the same document must raise the
// score by the deterministic heading bonus.
func TestScoreContentNodeHeadingBonus(t *testing.T) {
	t.Parallel()

	scoreFirstDiv := func(markup string) int {
		t.Helper()
		doc, err := parseHTML(markup)
		if err != nil {
			t.Fatal(err)
		}
		var div *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if n.Type == html.ElementNode && n.Data == "div" && div == nil {
				div = n
			}
			return true
		})
		if div == nil {
			t.Fatal("no div in fixture")
		}
		return ScoreContentNode(div)
	}

	without := scoreFirstDiv(`<div><p>Content paragraph text here.</p></div>`)
	with := scoreFirstDiv(`<div><p>Content paragraph text here.</p><h1>Title</h1></div>`)
	if with <= without {
		t.Errorf("heading bonus not applied: with=<%d> without=<%d>, want with > without", with, without)
	}
}

// TestScoringNilGuards merges the former per-function nil-guard tests
// (TestScoreContentNodeNil, TestScoreAttributesNil, TestCountTagsNil,
// TestCountDescendantElementsNil, TestShouldRemoveElementNil): every scoring
// helper must return its zero value for a nil node instead of panicking.
func TestScoringNilGuards(t *testing.T) {
	t.Parallel()

	if got := ScoreContentNode(nil); got != 0 {
		t.Errorf("ScoreContentNode(nil) = %d, want 0", got)
	}
	if got := ScoreAttributes(nil); got != 0 {
		t.Errorf("ScoreAttributes(nil) = %d, want 0", got)
	}
	if got := CountTags(nil); got != 0 {
		t.Errorf("CountTags(nil) = %d, want 0", got)
	}
	if got := CountDescendantElements(nil, "p"); got != 0 {
		t.Errorf("CountDescendantElements(nil, \"p\") = %d, want 0", got)
	}
	if got := CalculateContentDensity(nil); got != 0 {
		t.Errorf("CalculateContentDensity(nil) = %f, want 0", got)
	}
	if ShouldRemoveElement(nil) {
		t.Error("ShouldRemoveElement(nil) = true, want false")
	}
}

func TestScoreContentNodeTextNode(t *testing.T) {
	t.Parallel()

	textNode := &html.Node{
		Type: html.TextNode,
		Data: "text",
	}

	score := ScoreContentNode(textNode)
	if score != 0 {
		t.Errorf("ScoreContentNode(textNode) = %d, want 0", score)
	}
}

func TestScoreContentNodeNonContent(t *testing.T) {
	t.Parallel()

	doc, _ := html.Parse(strings.NewReader(`<script>code</script>`))
	var scriptNode *html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "script" {
			scriptNode = n
			return false
		}
		return true
	})

	score := ScoreContentNode(scriptNode)
	if score != 0 {
		t.Errorf("ScoreContentNode(script) = %d, want 0", score)
	}
}

func TestScoreAttributes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		html      string
		checkFunc func(int) bool
	}{
		{
			name:      "positive class",
			html:      `<div class="article-content"></div>`,
			checkFunc: func(score int) bool { return score > 0 },
		},
		{
			name:      "negative class",
			html:      `<div class="sidebar"></div>`,
			checkFunc: func(score int) bool { return score < 0 },
		},
		{
			name:      "positive id",
			html:      `<div id="main-content"></div>`,
			checkFunc: func(score int) bool { return score > 0 },
		},
		{
			name:      "negative id",
			html:      `<div id="navigation"></div>`,
			checkFunc: func(score int) bool { return score < 0 },
		},
		{
			name:      "role main",
			html:      `<div role="main"></div>`,
			checkFunc: func(score int) bool { return score > 0 },
		},
		{
			name:      "role navigation",
			html:      `<div role="navigation"></div>`,
			checkFunc: func(score int) bool { return score < 0 },
		},
		{
			name:      "no attributes",
			html:      `<div></div>`,
			checkFunc: func(score int) bool { return score == 0 },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			var divNode *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && n.Data == "div" {
					divNode = n
					return false
				}
				return true
			})

			if divNode == nil {
				t.Fatal("Could not find div node")
			}

			score := ScoreAttributes(divNode)
			if !tt.checkFunc(score) {
				t.Errorf("ScoreAttributes() = %d, failed check", score)
			}
		})
	}
}

// Removed TestScoreAttributesNil and TestMatchesPattern: the nil guard lives
// in TestScoringNilGuards above, and the multi-pattern rows of TestMatchesPattern
// were folded into TestPatternMatchesEdgeCases as single-pattern rows.

func TestCalculateContentDensity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		html      string
		checkFunc func(float64) bool
	}{
		{
			name:      "high density - lots of text",
			html:      `<div>` + strings.Repeat("word ", 100) + `</div>`,
			checkFunc: func(d float64) bool { return d > 0.5 },
		},
		{
			name:      "low density - many tags",
			html:      `<div><span><span><span>word</span></span></span></div>`,
			checkFunc: func(d float64) bool { return d < 0.5 },
		},
		{
			name:      "no text",
			html:      `<div><span></span></div>`,
			checkFunc: func(d float64) bool { return d == 0 },
		},
		{
			name:      "plain text",
			html:      `<p>text only</p>`,
			checkFunc: func(d float64) bool { return d > 0 },
		},
		// NBSP rows merged from helpers_test.go's
		// TestCalculateContentDensityWithNbsp: the density calculation must
		// treat NBSP-separated text as real content, not tag noise.
		{
			name:      "pure text with nbsp",
			html:      `<p>Hello&nbsp;World</p>`,
			checkFunc: func(d float64) bool { return d >= 0.2 },
		},
		{
			name:      "text with tags and nbsp",
			html:      `<div><p>Hello&nbsp;World</p><p>Test&nbsp;Content</p></div>`,
			checkFunc: func(d float64) bool { return d >= 0.3 },
		},
		// Rows merged from TestCalculateContentDensityEdgeCases with their
		// stricter bounds.
		{
			name:      "single tag with text",
			html:      `<p>Hello</p>`,
			checkFunc: func(d float64) bool { return d > 0 },
		},
		{
			name:      "many tags little text",
			html:      strings.Repeat("<div>", 100) + "text" + strings.Repeat("</div>", 100),
			checkFunc: func(d float64) bool { return d <= 0.1 },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			density := CalculateContentDensity(doc)

			if !tt.checkFunc(density) {
				t.Errorf("CalculateContentDensity() = %f, failed check", density)
			}
		})
	}
}

func TestCountTags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		want int
	}{
		{
			name: "single tag",
			html: `<div></div>`,
			want: 1,
		},
		{
			name: "nested tags",
			html: `<div><p><span>text</span></p></div>`,
			want: 3,
		},
		{
			name: "multiple siblings",
			html: `<div><p></p><p></p><p></p></div>`,
			want: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			count := CountTags(doc)

			if count < tt.want {
				t.Errorf("CountTags() = %d, want at least %d", count, tt.want)
			}
		})
	}
}

// Removed TestCountTagsNil: covered by TestScoringNilGuards.

// TestBlockDensityIgnoresInlineMarkup guards the P1 density redefinition: content
// density counts block elements, not inline formatting tags, so prose with heavy
// <span>/<em> markup is not misread as low density. Two subtrees with identical
// visible text — one plain, one wrapped in inline tags — must have equal density.
func TestBlockDensityIgnoresInlineMarkup(t *testing.T) {
	t.Parallel()

	plain, err := parseHTML(`<div><p>This is a plain sentence with ordinary prose content.</p></div>`)
	if err != nil {
		t.Fatal(err)
	}
	formatted, err := parseHTML(`<div><p><span>This</span> <em>is</em> <span>a</span> <strong>plain</strong> <span>sentence</span> <em>with</em> <span>ordinary</span> <strong>prose</strong> <em>content</em><b>.</b></p></div>`)
	if err != nil {
		t.Fatal(err)
	}

	plainDensity := CalculateContentDensity(plain)
	formattedDensity := CalculateContentDensity(formatted)

	if plainDensity != formattedDensity {
		t.Errorf("inline markup skewed density: plain=%f formatted=%f (want equal)", plainDensity, formattedDensity)
	}
}

// countSentenceTerminators is the reference oracle for countTextSignals' sentence
// stream (it lived in scoring.go until the fused scan made it test-only): the ASCII
// sentence terminators plus the CJK forms — ideographic full stop 。(U+3002,
// E3 80 82) and fullwidth ！(U+FF01, EF BC 81) ？(U+FF1F, EF BC 9F) — matched by
// their distinct UTF-8 lead/prefix bytes.
func countSentenceTerminators(text string) int {
	count := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '.', '!', '?':
			count++
		case 0xE3:
			// 。 U+3002 = E3 80 82.
			if i+2 < len(text) && text[i+1] == 0x80 && text[i+2] == 0x82 {
				count++
			}
			i += 2
		case 0xEF:
			// ！ U+FF01 = EF BC 81, ？ U+FF1F = EF BC 9F.
			if i+2 < len(text) && text[i+1] == 0xBC {
				switch text[i+2] {
				case 0x81, 0x9F:
					count++
				}
			}
			i += 2
		}
	}
	return count
}

// TestCountSentenceTerminators pins the sentence-counting helper, including the
// CJK fullwidth terminators (。！？) that carry the prose signal for CJK text,
// which has no ASCII commas.
func TestCountSentenceTerminators(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
		want int
	}{
		{"empty", "", 0},
		{"no terminators", "plain text without punctuation", 0},
		{"ascii period", "one. two. three.", 3},
		{"mixed ascii", "a! b? c.", 3},
		{"cjk full stop", "第一句。第二句。", 2},
		{"fullwidth exclaim and question", "真的吗？太好了！", 2},
		{"ellipsis counts each dot", "wait...", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := countSentenceTerminators(tc.text); got != tc.want {
				t.Errorf("countSentenceTerminators(%q) = %d, want %d", tc.text, got, tc.want)
			}
		})
	}
}

// TestCountTextSignalsMatchesReference locks the fused countTextSignals scan to
// its reference computations: strings.Count for the two comma forms and
// countSentenceTerminators for the sentence tally (the digit tally has no
// remaining standalone reference and is compared against a direct inline byte
// count). The case list covers truncated multi-byte sequences at both ends,
// lead bytes whose continuation does not form a counted character, and
// deterministic pseudo-random byte strings over the relevant alphabet — the
// boundary shapes where a fused scan most plausibly diverges from the
// per-signal originals.
func TestCountTextSignalsMatchesReference(t *testing.T) {
	t.Parallel()

	fixed := []string{
		"",
		"plain text",
		"a,b.c!d?e",
		"，，。。！！？？",
		"trailing，",
		"trailing。",
		"mixed 中文，with, punctuation。and! digits 123？",
		// Lead bytes with a non-counting continuation (E3 80 81 is "、" — not
		// a terminator; EF BC 85 is "％" — not comma/terminator).
		"，、。％，！",
		// Truncated sequences: the third continuation byte missing.
		"\xE3\x80",
		"\xEF\xBC",
		"\xE3",
		"\xEF",
		// Lone continuation bytes.
		"\x80\x82\xBC\x81",
		// Terminator spanning to the last byte.
		"x\xEF\xBC\x81",
		"。\xE3\x80\x82",
		// Fullwidth comma at the very end must be counted (strings.Count
		// semantics), and a truncated "，" must not.
		"末尾全角逗号，",
		"\xEF\xBC\x8C",
		// Lead bytes whose sentence-scan blind spot swallows the following
		// fullwidth sequence: the comma stream must still count the "，"
		// (strings.Count has no blind spots) while the sentence stream must
		// not count a swallowed "！"/"？".
		"\xE3\xEF\xBC\x8C",
		"\xE3\xEF\xBC\x81",
		"\xE3\xEF\xBC\x9F",
		"\xEF\xEF\xBC\x8C",
		"\xEF\xE3\x80\x82",
		"\xE3\x80\x82\xEF\xBC\x8C",
		"\xE3\xEF\xBC\x8C\xE3\x80\x82",
		"\xEF\xBC\x8C\xE3\xEF\xBC\x8C",
		// Digits and ASCII commas inside a lead's blind spot.
		"\xE3,\xE3 9\xEF,\xEF1",
	}
	// Deterministic pseudo-random strings assembled from fragments: whole
	// counted characters, their individual UTF-8 bytes, lead/continuation
	// pairs, and filler. Fragment composition aligns pathological byte
	// patterns (a lead immediately followed by another fullwidth sequence)
	// orders of magnitude more often than single-byte sampling does.
	fragments := []string{
		"，", "。", "！", "？", ",", ".", "!", "?", "0", "9", "a", " ",
		"\xE3", "\xEF", "\xBC", "\x80", "\x82", "\x8C", "\x81", "\x9F",
		"\x85", "\xB0", "\x01",
		"\xE3\x80", "\xEF\xBC", "\xBC\x8C", "\xE3\xEF", "\xEF\xE3",
		"\xE3\x80\x82", "\xEF\xBC\x8C", "\xEF\xBC\x81",
	}
	rng := rand.New(rand.NewSource(20261209))
	for range 2000 {
		var sb strings.Builder
		for range rng.Intn(10) {
			sb.WriteString(fragments[rng.Intn(len(fragments))])
		}
		fixed = append(fixed, sb.String())
	}

	for _, text := range fixed {
		wantComma := strings.Count(text, ",") + strings.Count(text, "，")
		wantSentence := countSentenceTerminators(text)
		wantDigit := 0
		for i := 0; i < len(text); i++ {
			if text[i] >= '0' && text[i] <= '9' {
				wantDigit++
			}
		}
		gotComma, gotSentence, gotDigit := countTextSignals(text)
		if gotComma != wantComma || gotSentence != wantSentence || gotDigit != wantDigit {
			t.Errorf("countTextSignals(%q) = (%d, %d, %d), want (%d, %d, %d)",
				text, gotComma, gotSentence, gotDigit, wantComma, wantSentence, wantDigit)
		}
	}
}

// TestCJKProseGetsSentenceBonus verifies the sentence bonus lifts a CJK prose
// block (which has no ASCII commas) so it scores as content rather than being
// short-text-penalized like a tag cloud. This is the end-to-end effect of the
// sentenceCount metric for non-Latin prose.
func TestCJKProseGetsSentenceBonus(t *testing.T) {
	t.Parallel()

	doc, err := parseHTML(`<div><p>这是第一段正文内容。这里有几个完整的句子作为统计信号。</p><p>这是第二段正文内容。同样包含句号来体现正文特征。</p><p>第三段也在这里。继续提供句号信号。</p></div>`)
	if err != nil {
		t.Fatal(err)
	}

	score := ScoreContentNode(findScoreElement(doc, "div", ""))
	if score <= 0 {
		t.Errorf("CJK prose scored %d, want > 0", score)
	}
}

func TestIsNonContentElement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tag  string
		want bool
	}{
		{"script", true},
		{"style", true},
		{"noscript", true},
		{"nav", true},
		{"aside", true},
		{"footer", true},
		{"header", true},
		{"form", false},
		{"div", false},
		{"p", false},
		{"article", false},
		{"main", false},
	}

	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			result := IsNonContentElement(tt.tag)
			if result != tt.want {
				t.Errorf("IsNonContentElement(%q) = %v, want %v", tt.tag, result, tt.want)
			}
		})
	}
}

func TestCountDescendantElements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		tag  string
		want int
	}{
		{
			name: "count paragraphs",
			html: `<div><p>1</p><p>2</p><p>3</p></div>`,
			tag:  "p",
			want: 3,
		},
		{
			name: "count nested",
			html: `<div><div><p>1</p></div><p>2</p></div>`,
			tag:  "p",
			want: 2,
		},
		{
			name: "no matches",
			html: `<div><span>text</span></div>`,
			tag:  "p",
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			var divNode *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && n.Data == "div" {
					divNode = n
					return false
				}
				return true
			})

			count := CountDescendantElements(divNode, tt.tag)
			if count != tt.want {
				t.Errorf("CountDescendantElements() = %d, want %d", count, tt.want)
			}
		})
	}
}

// Removed TestCountDescendantElementsNil: covered by TestScoringNilGuards.

func TestShouldRemoveElement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		want bool
	}{
		{
			name: "script tag",
			html: `<script>code</script>`,
			want: true,
		},
		{
			name: "nav tag",
			html: `<nav>menu</nav>`,
			want: true,
		},
		{
			name: "sidebar class",
			html: `<div class="sidebar">content</div>`,
			want: true,
		},
		{
			name: "navigation id",
			html: `<div id="navigation">menu</div>`,
			want: true,
		},
		{
			name: "hidden attribute",
			html: `<div hidden>content</div>`,
			want: true,
		},
		{
			name: "display none",
			html: `<div style="display:none">content</div>`,
			want: true,
		},
		{
			name: "display none with space",
			html: `<div style="display: none">content</div>`,
			want: true,
		},
		{
			name: "normal div",
			html: `<div>content</div>`,
			want: false,
		},
		{
			name: "article",
			html: `<article>content</article>`,
			want: false,
		},
		{
			// Regression: <article class="post-with-sidebar"> is the article body
			// in a sidebar layout, NOT a sidebar. The "-" delimiter previously
			// made "post-with-sidebar" match the "sidebar" removal pattern and
			// discard the entire article. The semantic <article> tag must be
			// protected from the class/id heuristic.
			name: "article with sidebar-layout class",
			html: `<article class="post-with-sidebar post-92883 category-news">content</article>`,
			want: false,
		},
		{
			name: "main with nav-ish class",
			html: `<main class="nav-primary">content</main>`,
			want: false,
		},
		{
			name: "div with role main and sidebar class",
			html: `<div role="main" class="sidebar-layout">content</div>`,
			want: false,
		},
		{
			// A plain div matching a removal pattern is still removed — only
			// semantic primary-content containers (<article>, <main>) and
			// class/id values carrying a content-area signal ("content",
			// "article") alongside the removal pattern are protected.
			name: "div with sidebar class still removed",
			html: `<div class="post-with-sidebar">content</div>`,
			want: true,
		},
		{
			// Compound layout class names like "content-sidebar" describe a
			// CSS grid/flex layout that wraps BOTH the main content area and
			// a sidebar column, not the sidebar itself. The "content" signal
			// overrides the "sidebar" removal so the article body nested
			// inside survives.
			name: "div content-sidebar layout wrapper",
			html: `<div class="content-sidebar grid-layout">article body</div>`,
			want: false,
		},
		{
			// Real-world regression: The Motley Fool uses
			// "foolcom-grid-content-sidebar mt-9" on the div that wraps
			// #article-body and the sidebar. Without the content-area-signal
			// override, CleanContentNode removed this div and discarded the
			// entire article, yielding empty extraction output.
			name: "foolcom-grid-content-sidebar (real-world regression)",
			html: `<div class="foolcom-grid-content-sidebar mt-9">article body</div>`,
			want: false,
		},
		{
			// "article" is also a valid content-area signal in class names.
			name: "div article-sidebar layout wrapper",
			html: `<div class="article-sidebar">article body</div>`,
			want: false,
		},
		{
			// The override applies to the id attribute as well.
			name: "id content-sidebar layout wrapper",
			html: `<div id="content-sidebar">article body</div>`,
			want: false,
		},
		{
			// A genuinely non-content element inside the layout wrapper is
			// still removed — the override only protects the wrapper itself,
			// not its children.
			name: "sidebar child still removed inside content wrapper",
			html: `<div class="sidebar">nav links</div>`,
			want: true,
		},
		{
			// Class-based hiding (not the hidden attribute or inline style) marks
			// visually absent content — consent walls, folded "read more" regions,
			// SEO filler — that must not leak into extracted text.
			name: "hidden class token",
			html: `<div class="hidden">content</div>`,
			want: true,
		},
		{
			name: "bootstrap d-none class",
			html: `<div class="d-none">content</div>`,
			want: true,
		},
		{
			name: "visually-hidden class",
			html: `<div class="visually-hidden">content</div>`,
			want: true,
		},
		{
			name: "sr-only class",
			html: `<div class="sr-only">content</div>`,
			want: true,
		},
		{
			name: "hidden token within longer class list",
			html: `<div class="container is-hidden">content</div>`,
			want: true,
		},
		{
			name: "aria-hidden true",
			html: `<div aria-hidden="true">content</div>`,
			want: true,
		},
		{
			name: "aria-hidden false is not hidden",
			html: `<div aria-hidden="false">content</div>`,
			want: false,
		},
		{
			// "hidden" inside an unrelated word must not trigger: the trailing
			// boundary check rejects a token that continues into alphanumeric
			// bytes, so only a token-shaped occurrence can fire — never
			// "not-hiddenize". Guarded so a careless future token ("hid", ...)
			// cannot silently widen this to a substring match over
			// "schoold..." etc.
			name: "hidden as part of unrelated word",
			html: `<div class="not-hiddenize">content</div>`,
			want: false,
		},
		{
			// Bootstrap 3 responsive visibility: "hidden-sm" means hidden only on
			// small screens, VISIBLE on larger ones — it must NOT be stripped.
			name: "responsive hidden-sm is visible elsewhere",
			html: `<div class="hidden-sm">content</div>`,
			want: false,
		},
		{
			name: "responsive hidden-md-up is visible elsewhere",
			html: `<div class="hidden-md-up">content</div>`,
			want: false,
		},
		{
			name: "responsive hidden-lg-down is visible elsewhere",
			html: `<div class="hidden-lg-down">content</div>`,
			want: false,
		},
		{
			// Tailwind's overflow clipping utilities are fully visible: their
			// trailing "hidden" token describes the paint clip, not visibility
			// (C-3). Before the visible-compound exemption this dropped whole
			// cards on Tailwind sites.
			name: "overflow-hidden utility is visible",
			html: `<div class="rounded-xl overflow-hidden shadow">content</div>`,
			want: false,
		},
		{
			name: "overflow-x-hidden utility is visible",
			html: `<div class="overflow-x-hidden">content</div>`,
			want: false,
		},
		{
			name: "scrollbar-hide utility is visible",
			html: `<div class="scrollbar-hide">content</div>`,
			want: false,
		},
		{
			// A breakpoint-prefixed "hidden" hides only at that breakpoint and
			// above; a viewport-less extractor cannot resolve it, so it is
			// kept — the same rule the reader path applies. Any Tailwind
			// variant prefix ends with ':' and receives the same treatment.
			name: "breakpoint xl:hidden is kept",
			html: `<div class="prose xl:hidden">content</div>`,
			want: false,
		},
		{
			name: "interaction variant hover:hidden is kept",
			html: `<div class="hover:hidden">content</div>`,
			want: false,
		},
		{
			name: "print variant print:hidden is kept",
			html: `<div class="print:hidden">content</div>`,
			want: false,
		},
		{
			// The exemption is narrow: an unknown hyphen compound still hides.
			// This is the no-leading-boundary rule's real beneficiary.
			name: "x-hidden compound still hides",
			html: `<div class="x-hidden">content</div>`,
			want: true,
		},
		{
			// Sitemap blocks are large link directories, never main content.
			// The standard delimited class is matched by RemovePatterns.
			name: "sitemap class",
			html: `<div class="sitemap">links</div>`,
			want: true,
		},
		{
			// Real-world ids such as "divSiteMap" prefix the token with letters,
			// which defeats word-boundary matching; SubstringRemovePatterns
			// catches these prefixed forms.
			name: "divSiteMap id (prefixed token)",
			html: `<div id="divSiteMap">links</div>`,
			want: true,
		},
		{
			// Suffixed forms such as "sitemap2" (digit suffix) also defeat word
			// boundaries and are caught by SubstringRemovePatterns.
			name: "sitemap2 id (digit suffix)",
			html: `<div id="sitemap2">links</div>`,
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			var targetNode *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && n.Data != "html" && n.Data != "head" && n.Data != "body" {
					targetNode = n
					return false
				}
				return true
			})

			if targetNode == nil {
				t.Fatal("Could not find target node")
			}

			result := ShouldRemoveElement(targetNode)
			if result != tt.want {
				t.Errorf("ShouldRemoveElement() = %v, want %v", result, tt.want)
			}
		})
	}
}

// Removed TestShouldRemoveElementNil: covered by TestScoringNilGuards.

// TestIsHiddenElementReader asserts the reader-mode hidden predicate keeps
// elements hidden only by the bare "hidden"/"hide" class or a responsive
// breakpoint (Tailwind's "hidden md:block", "xl:hidden") — hover/click
// disclosure panels a viewport-less, pointer-less reader must preserve — while
// still stripping the always-hidden classes and the unambiguous signals
// (d-none, sr-only, the hidden attribute, aria-hidden, inline display:none).
func TestIsHiddenElementReader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		want bool
	}{
		{name: "bare hidden is an interaction hook, kept", html: `<div class="hidden">x</div>`, want: false},
		{name: "bare hide is an interaction hook, kept", html: `<div class="hide">x</div>`, want: false},
		{name: "dropdown panel kept", html: `<div class="nav-dropdown shadow-md hidden">x</div>`, want: false},
		{name: "d-none stays hidden", html: `<div class="d-none">x</div>`, want: true},
		{name: "sr-only stays hidden", html: `<div class="sr-only">x</div>`, want: true},
		{name: "visually-hidden stays hidden", html: `<div class="visually-hidden">x</div>`, want: true},
		{name: "is-hidden stays hidden", html: `<div class="is-hidden">x</div>`, want: true},
		{name: "invisible stays hidden", html: `<div class="invisible">x</div>`, want: true},
		{name: "responsive hidden md:block is kept", html: `<div class="hidden md:block">x</div>`, want: false},
		{name: "responsive hidden lg:flex is kept", html: `<div class="hidden lg:flex">x</div>`, want: false},
		{name: "responsive hidden 2xl:grid is kept", html: `<div class="hidden 2xl:grid">x</div>`, want: false},
		{name: "prefixed xl:hidden is kept", html: `<div class="xl:hidden">x</div>`, want: false},
		{name: "bootstrap hidden-sm is kept", html: `<div class="hidden-sm">x</div>`, want: false},
		{name: "responsive in longer class list", html: `<div class="flex items-center hidden md:inline-flex">x</div>`, want: false},
		{name: "d-none plus responsive stays hidden", html: `<div class="d-none hidden md:block">x</div>`, want: true},
		{name: "hidden attribute stays hidden", html: `<div hidden>visible-ish</div>`, want: true},
		{name: "aria-hidden true stays hidden", html: `<div aria-hidden="true">x</div>`, want: true},
		{name: "inline display none stays hidden", html: `<div style="display:none">x</div>`, want: true},
		{name: "not hidden", html: `<div class="container">x</div>`, want: false},
		{name: "hidden as part of unrelated word", html: `<div class="not-hiddenize">x</div>`, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			var target *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && n.Data == "div" {
					target = n
					return false
				}
				return true
			})
			if target == nil {
				t.Fatal("could not find div")
			}
			if got := IsHiddenElementReader(target); got != tt.want {
				t.Errorf("IsHiddenElementReader() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestIsHiddenElementReaderStrict asserts the main-root reader variant: for
// non-landmark main wrappers (token-classed divs) the bare "hidden" token
// still hides (an SPA shell, not a menu) while the responsive forms
// ("hidden md:block", "xl:hidden") stay kept; semantic <main> roots never
// reach the class test at all (the primary-container exemption), so only the
// unambiguous signals hide them.
func TestIsHiddenElementReaderStrict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tag  string
		html string
		want bool
	}{
		{name: "landmark main class-exempt", tag: "main", html: `<main class="hidden">x</main>`, want: false},
		{name: "landmark main hidden attribute hides", tag: "main", html: `<main hidden>x</main>`, want: true},
		{name: "wrapper bare hidden collapses", tag: "div", html: `<div class="article hidden">x</div>`, want: true},
		{name: "responsive hidden md:block kept", tag: "div", html: `<div class="article hidden md:block">x</div>`, want: false},
		{name: "prefixed xl:hidden kept", tag: "div", html: `<div class="article xl:hidden">x</div>`, want: false},
		{name: "bootstrap hidden-sm kept", tag: "div", html: `<div class="article hidden-sm">x</div>`, want: false},
		{name: "d-none collapses", tag: "div", html: `<div class="article d-none">x</div>`, want: true},
		{name: "d-none plus responsive collapses", tag: "div", html: `<div class="article d-none hidden lg:block">x</div>`, want: true},
		{name: "visible wrapper", tag: "div", html: `<div class="article container">x</div>`, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := html.Parse(strings.NewReader(tt.html))
			var target *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && n.Data == tt.tag {
					target = n
					return false
				}
				return true
			})
			if target == nil {
				t.Fatalf("could not find %s", tt.tag)
			}
			if got := IsHiddenElementReaderStrict(target); got != tt.want {
				t.Errorf("IsHiddenElementReaderStrict() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestShouldRemoveElementTextNode(t *testing.T) {
	t.Parallel()

	textNode := &html.Node{
		Type: html.TextNode,
		Data: "text",
	}

	result := ShouldRemoveElement(textNode)
	if result != false {
		t.Error("ShouldRemoveElement(textNode) should return false")
	}
}

// TestIsBlockElement was removed: its rows not already covered by
// TestBlockElementClassification (extraction_test.go) — h2, blockquote, ul,
// ol, li, table, hr — moved into that table.

func BenchmarkScoreContentNode(b *testing.B) {
	htmlContent := `<article class="main-content"><h1>Title</h1><p>Paragraph 1</p><p>Paragraph 2</p></article>`
	doc, _ := html.Parse(strings.NewReader(htmlContent))
	var articleNode *html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "article" {
			articleNode = n
			return false
		}
		return true
	})

	b.ResetTimer()
	for b.Loop() {
		ScoreContentNode(articleNode)
	}
}

func BenchmarkCalculateContentDensity(b *testing.B) {
	htmlContent := `<div><p>` + strings.Repeat("word ", 50) + `</p></div>`
	doc, _ := html.Parse(strings.NewReader(htmlContent))

	b.ResetTimer()
	for b.Loop() {
		CalculateContentDensity(doc)
	}
}

func TestPatternMatchesEdgeCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   string
		pattern string
		want    bool
	}{
		{
			name:    "empty value",
			value:   "",
			pattern: "test",
			want:    false,
		},
		{
			name:    "empty pattern",
			value:   "test",
			pattern: "",
			want:    false,
		},
		{
			name:    "both empty",
			value:   "",
			pattern: "",
			want:    false, // Empty pattern never matches
		},
		{
			name:    "pattern longer than value",
			value:   "test",
			pattern: "testing",
			want:    false,
		},
		{
			name:    "exact match",
			value:   "article",
			pattern: "article",
			want:    true,
		},
		{
			name:    "hyphenated word match",
			value:   "article-content",
			pattern: "article",
			want:    true,
		},
		{
			name:    "underscore separated match - underscore is NOT a word boundary",
			value:   "article_content",
			pattern: "article",
			want:    true, // Underscore is not treated as a word boundary by patternMatches
		},
		{
			name:    "digit suffix matches (digits are boundary chars)",
			value:   "article123",
			pattern: "article",
			want:    true, // Digits are boundary chars: menu3 matches menu, article1 matches article
		},
		{
			name:    "match at start",
			value:   "article-body",
			pattern: "article",
			want:    true,
		},
		{
			name:    "match at end",
			value:   "main-article",
			pattern: "article",
			want:    true,
		},
		{
			name:    "match in middle",
			value:   "the-article-body",
			pattern: "article",
			want:    true,
		},
		{
			name:    "case sensitive match",
			value:   "Article",
			pattern: "article",
			want:    false,
		},
		{
			name:    "special characters",
			value:   "article.content",
			pattern: "article",
			want:    false,
		},
		{
			name:    "numbers in pattern",
			value:   "h1-content",
			pattern: "h1",
			want:    true,
		},
		{
			name:    "multiple hyphens",
			value:   "article-body-content",
			pattern: "body",
			want:    true,
		},
		{
			name:    "pattern with hyphen",
			value:   "post-article-content",
			pattern: "article-content",
			want:    true,
		},
		// Rows folded in from the former TestMatchesPattern (multi-pattern maps
		// expressed as their decisive single pattern).
		{
			name:    "first of several patterns hits",
			value:   "navigation-menu",
			pattern: "menu",
			want:    true,
		},
		{
			name:    "no pattern in a populated map matches",
			value:   "sidebar",
			pattern: "article",
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Use MatchesPattern which internally calls patternMatches
			patterns := map[string]bool{tt.pattern: true}
			result := MatchesPattern(tt.value, patterns)
			if result != tt.want {
				t.Errorf("MatchesPattern(%q, %q) = %v, want %v", tt.value, tt.pattern, result, tt.want)
			}
		})
	}
}

// TestScoreContentNodeEdgeCases and TestCalculateContentDensityEdgeCases were
// removed: their unique rows moved into TestScoreContentNode and
// TestCalculateContentDensity (long-text and density bounds), and the nil-node
// density guard into TestScoringNilGuards.

// ============================================================================
// NewDefaultScorerWithConfig Tests
// ============================================================================

func TestNewDefaultScorerWithConfig(t *testing.T) {
	t.Parallel()

	t.Run("creates scorer with custom config", func(t *testing.T) {
		config := &ScoringConfig{
			PositiveStrongPatterns: map[string]int{"custom": 500},
			TagScores:              map[string]int{"article": 1000},
		}
		scorer := NewDefaultScorerWithConfig(config)

		if scorer == nil {
			t.Fatal("NewDefaultScorerWithConfig returned nil")
		}
		if scorer.config != config {
			t.Error("Scorer config not set correctly")
		}
	})

	t.Run("nil config uses default", func(t *testing.T) {
		scorer := NewDefaultScorerWithConfig(nil)

		if scorer == nil {
			t.Fatal("NewDefaultScorerWithConfig(nil) returned nil")
		}
		// nil config is replaced with default config for safety
		if scorer.config == nil {
			t.Error("Config should not be nil when nil is passed (should use default)")
		}
		// Verify default config is used by checking for expected patterns
		if len(scorer.config.PositiveStrongPatterns) == 0 {
			t.Error("Default config should have positive patterns")
		}
	})

	t.Run("custom config affects scoring", func(t *testing.T) {
		// Create custom config with different patterns
		config := &ScoringConfig{
			PositiveStrongPatterns: map[string]int{"content": 500, "article": 500},
			TagScores:              map[string]int{"article": 1000},
		}
		scorer := NewDefaultScorerWithConfig(config)

		// Test with article element
		htmlContent := `<article class="content"><p>Test content here.</p></article>`
		doc, _ := html.Parse(strings.NewReader(htmlContent))

		var articleNode *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if n.Type == html.ElementNode && n.Data == "article" {
				articleNode = n
				return false
			}
			return true
		})

		score := scorer.Score(articleNode)
		// Score should be affected by custom config
		if score <= 0 {
			t.Errorf("Score with custom config = %d, want > 0", score)
		}
	})

	// The Scorer-interface satisfaction check lives at package level above
	// TestScoreContentNode (compile-time, no runtime subtest needed).
}

func TestScoringConfigDefaults(t *testing.T) {
	t.Parallel()

	t.Run("default config values are reasonable", func(t *testing.T) {
		config := DefaultScoringConfig()

		if len(config.PositiveStrongPatterns) == 0 {
			t.Error("PositiveStrongPatterns should not be empty")
		}
		if len(config.NegativeStrongPatterns) == 0 {
			t.Error("NegativeStrongPatterns should not be empty")
		}
		if len(config.TagScores) == 0 {
			t.Error("TagScores should not be empty")
		}
		if len(config.RemovePatterns) == 0 {
			t.Error("RemovePatterns should not be empty")
		}
		if len(config.SubstringRemovePatterns) == 0 {
			t.Error("SubstringRemovePatterns should not be empty")
		}
		if !config.SubstringRemovePatterns["sitemap"] {
			t.Error("SubstringRemovePatterns should contain sitemap")
		}
		if !config.RemovePatterns["sitemap"] {
			t.Error("RemovePatterns should contain sitemap")
		}
	})
}

// TestSharedDefaultScorer verifies the sync.Once-backed singleton: every call
// returns the same instance, and it is usable for scoring.
func TestSharedDefaultScorer(t *testing.T) {
	t.Parallel()

	s1 := SharedDefaultScorer()
	if s1 == nil {
		t.Fatal("SharedDefaultScorer() returned nil")
	}

	// Pointer identity across calls proves the singleton is cached, not rebuilt.
	s2 := SharedDefaultScorer()
	if s1 != s2 {
		t.Fatal("SharedDefaultScorer() returned distinct instances; expected a shared singleton")
	}

	// It must be interchangeable with a freshly built default scorer.
	if NewDefaultScorer() == nil {
		t.Fatal("NewDefaultScorer() returned nil")
	}
}

// TestIsHiddenByStyle verifies the style-based hidden-element detection used by
// ShouldRemove. It pins the tokenized property-name comparison so that CSS
// custom properties are not false positives and CSS-escaped names are not false
// negatives.
func TestIsHiddenByStyle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		style string
		want  bool
	}{
		{"display none", "display:none", true},
		{"display none with spaces", "display: none", true},
		{"display none uppercase", "DISPLAY: NONE", true},
		{"display none in declaration list", "color:red;display:none", true},
		// A newline between declarations (template-formatted multi-line style)
		// used to leave the second property name as "\ndisplay", which the
		// space/tab-only trim never equaled with "display" — the hidden
		// element survived the style check.
		{"display none after newline", "color:red;\ndisplay:none", true},
		{"visibility hidden", "visibility:hidden", true},
		{"visibility hidden with space", "visibility: hidden", true},
		{"display block", "display:block", false},
		{"color only", "color:red", false},
		{"empty", "", false},
		// Custom property whose name merely ends in "display" must NOT be
		// treated as display:none (previous substring match false positive).
		{"custom property ending in display", "--my-display:none", false},
		// CSS escape in the property name (di\splay == display) must still hide.
		{"escaped display name", `di\splay:none`, true},
		{"escaped visibility name", `vi\sibility:hidden`, true},
		// A bare colon / empty property is not a hidden declaration.
		{"no property before colon", ":none", false},

		// Rows merged from hardening_internal_test.go's
		// TestIsHiddenByStyleBypassSpellings: CSS comments, value escapes, and
		// the grammar-legal "! important" priority whitespace are all
		// browser-honored spellings of display:none that used to evade the
		// exact match.
		{"display none with bang important", "display:none !important", true},
		{"display none with bang important whitespace", "display:none ! important", true},
		{"display none with comment in value", "display:none/*!x*/", true},
		{"display none with comment swallowing declaration split", "display:none/*;*/", true},
		{"display none value escape", `display:n\one`, true},
		{"visibility hidden bang important", "visibility:hidden!important", true},
		{"display none uppercase no space", "DISPLAY:NONE", true},
		{"display inline with important is visible", "display:inline !important", false},
		{"important without bang does not strip the value", "color: something-important", false},
		{"visibility visible", "visibility:visible", false},
		// Form feed (U+000C) is CSS whitespace like the other four ASCII bytes —
		// the CSS <whitespace-token> set — so browsers parse these spellings as
		// real hiding declarations. The trim set used to omit \f and every one of
		// them leaked hidden content (the "!important" strip already treated \f as
		// whitespace, making the omission internally inconsistent).
		{"display none after form feed", "color:red;\fdisplay:none", true},
		{"form feed in property name", "display\f:none", true},
		{"form feed in value", "display:\fnone", true},
		{"form feed before visibility name", "\fvisibility:hidden", true},
		{"tab control still hides", "\tdisplay:none", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isHiddenByStyle(tt.style); got != tt.want {
				t.Errorf("isHiddenByStyle(%q) = %v, want %v", tt.style, got, tt.want)
			}
		})
	}
}

// TestHasContentAreaSignal pins hasContentAreaSignal, the scan that exempts
// CSS layout wrappers (content-sidebar grids) from the class/id removal
// heuristic so the article body nested inside them survives. Covered: every
// token in contentAreaSignalList as a word-bounded match, the lookalikes the
// boundary checks must reject, ASCII case variants, and the non-ASCII values
// that force the Unicode-lowered restart branch of the scan.
func TestHasContentAreaSignal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		want  bool
	}{
		// Positive signals: the contentAreaSignalList tokens, word-bounded.
		{"bare content token", "content", true},
		{"bare article token", "article", true},
		{"hyphenated compound", "main-content", true},
		{"layout wrapper class", "content-sidebar", true},
		{"real-world regression class", "foolcom-grid-content-sidebar mt-9", true},
		{"article compound", "article-sidebar", true},
		{"digit suffix stays a boundary", "content1", true},
		{"underscore stays a boundary", "post_article", true},

		// ASCII case variants fold per byte on the fast path.
		{"upper case compound", "MAIN-CONTENT", true},
		{"mixed case with space separator", "Main Content", true},
		{"upper case bare token", "CONTENT", true},

		// Non-bounded lookalikes must not match: letters on either side of the
		// token are not boundaries.
		{"prefix letters", "discontent", false},
		{"suffix letters", "contents", false},
		{"suffix letters on article", "articles", false},
		{"unrelated token", "sidebar", false},
		{"empty value", "", false},

		// Non-ASCII values restart the scan on the Unicode-lowered string:
		// a fullwidth lookalike is NOT folded to ASCII by ToLower, so it is no
		// signal, while a non-ASCII prefix before a hyphen still yields the
		// ASCII token behind a valid boundary.
		{"fullwidth lookalike is not a signal", "ｍａｉｎ-ｃｏｎｔｅｎｔ", false},
		{"non-ASCII prefix before hyphenated signal", "hävoc-content", true},
		{"non-ASCII glued prefix is not a boundary", "ñcontent", false},
		{"non-ASCII separator with folded token", "ñ-CONTENT", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := hasContentAreaSignal(tt.value); got != tt.want {
				t.Errorf("hasContentAreaSignal(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

// ============================================================================
// Scoring regressions, naive-loop equivalence oracle and benchmarks (merged
// from scoring_regression_test.go, scoring_metrics_equivalence_test.go and
// scoring_bench_test.go)
// ============================================================================

// findScoreElement returns the first element matching tag and (optionally) the
// exact class attribute, walking the parsed tree in document order. An empty
// class matches any element of tag.
func findScoreElement(doc *html.Node, tag, class string) *html.Node {
	var found *html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if n.Type != html.ElementNode || n.Data != tag {
			return true
		}
		if class != "" {
			for _, a := range n.Attr {
				if a.Key == "class" && a.Val == class {
					found = n
					return false
				}
			}
			return true
		}
		found = n
		return false
	})
	return found
}

// TestCollectMetricsIgnoresScriptText verifies that text inside <script> is not
// counted toward a candidate's content metrics. Without the skip, a page that
// inlines a large script payload (e.g. VitePress SSR data) would have its
// container's score driven by script text, not real content.
func TestCollectMetricsIgnoresScriptText(t *testing.T) {
	t.Parallel()

	plain := `<div><p>Real article content goes here.</p></div>`
	withScript := `<div><p>Real article content goes here.</p><script>` +
		strings.Repeat("var data = 1; ", 1000) + `</script></div>`

	plainDoc, err := parseHTML(plain)
	if err != nil {
		t.Fatal(err)
	}
	scriptDoc, err := parseHTML(withScript)
	if err != nil {
		t.Fatal(err)
	}

	plainScore := ScoreContentNode(findScoreElement(plainDoc, "div", ""))
	scriptScore := ScoreContentNode(findScoreElement(scriptDoc, "div", ""))

	if scriptScore != plainScore {
		t.Errorf("script text leaked into content metrics: plain=%d withScript=%d (want equal)",
			plainScore, scriptScore)
	}
}

// TestCollectMetricsIgnoresNavAndSvgText verifies that nav/header/svg subtrees
// do not inflate content metrics.
func TestCollectMetricsIgnoresNavAndSvgText(t *testing.T) {
	t.Parallel()

	plain := `<div><p>Body content here now.</p></div>`
	withNoise := `<div><p>Body content here now.</p>` +
		`<nav>` + strings.Repeat("menu link ", 200) + `</nav>` +
		`<header>` + strings.Repeat("site header ", 200) + `</header>` +
		`<svg><text>` + strings.Repeat("glyph ", 200) + `</text></svg></div>`

	plainDoc, err := parseHTML(plain)
	if err != nil {
		t.Fatal(err)
	}
	noiseDoc, err := parseHTML(withNoise)
	if err != nil {
		t.Fatal(err)
	}

	plainScore := ScoreContentNode(findScoreElement(plainDoc, "div", ""))
	noiseScore := ScoreContentNode(findScoreElement(noiseDoc, "div", ""))

	if noiseScore != plainScore {
		t.Errorf("nav/header/svg text leaked into content metrics: plain=%d noisy=%d (want equal)",
			plainScore, noiseScore)
	}
}

// TestLinkDensityPenaltyGatedByTextLength verifies the link-density penalty
// applies to short link-dense nodes (navigation) but is skipped for substantial
// link-wrapped content (card/portfolio grids).
func TestLinkDensityPenaltyGatedByTextLength(t *testing.T) {
	t.Parallel()

	scorer := NewDefaultScorer()

	// Small, link-dense node: a handful of short links. Nav-like, MUST be
	// penalized.
	smallDoc, err := parseHTML(`<div><a href="#">Link1</a><a href="#">Link2</a>Text</div>`)
	if err != nil {
		t.Fatal(err)
	}

	// Large, link-wrapped content: well over the 500-char threshold, all text
	// inside <a>, as on a project-card grid.
	var cards strings.Builder
	cards.WriteString(`<div>`)
	for i := 0; i < 30; i++ {
		cards.WriteString(`<a href="#p` + strconv.Itoa(i) + `">` +
			`Project card description with enough prose to exceed the threshold.` +
			`</a> `)
	}
	cards.WriteString(`</div>`)
	largeDoc, err := parseHTML(cards.String())
	if err != nil {
		t.Fatal(err)
	}

	smallScore := scorer.Score(findScoreElement(smallDoc, "div", ""))
	largeScore := scorer.Score(findScoreElement(largeDoc, "div", ""))

	if smallScore >= 100 {
		t.Errorf("small link-dense node should be penalized, got %d", smallScore)
	}
	// The large card grid must clear a score the x0.2 penalty would prevent.
	if largeScore < 400 {
		t.Errorf("large link-wrapped content should not be penalized, got %d", largeScore)
	}
	if largeScore <= smallScore {
		t.Errorf("large content must out-score small nav: large=%d small=%d", largeScore, smallScore)
	}
}

// TestScorePrefersCardContentOverHero is the end-to-end regression for the
// reported issue: a VitePress-style landing page where a small "main" hero
// block sits next to a larger set of link-wrapped project cards. Before the
// fix, the cards container was crushed by the link-density penalty and the hero
// (boosted by its "main" class) won article selection, discarding every card.
func TestScorePrefersCardContentOverHero(t *testing.T) {
	t.Parallel()

	hero := `<div class="main"><h1>CyberGo</h1><p>tagline here</p></div>`

	cardDesc := "这是一个项目卡片的描述文本，需要足够长以便在统计内容指标时超过文本阈值，" +
		"从而验证链接密度惩罚不会误伤被锚点元素包裹的真实正文内容。"
	var projects strings.Builder
	projects.WriteString(`<div class="home-projects">`)
	for i := 0; i < 6; i++ {
		projects.WriteString(`<div class="project-card"><a class="card-main" href="#p` +
			strconv.Itoa(i) + `">` + cardDesc + `</a></div>`)
	}
	projects.WriteString(`</div>`)

	doc, err := parseHTML(hero + projects.String())
	if err != nil {
		t.Fatal(err)
	}

	heroNode := findScoreElement(doc, "div", "main")
	projNode := findScoreElement(doc, "div", "home-projects")
	if heroNode == nil || projNode == nil {
		t.Fatalf("could not locate nodes: hero=%v projects=%v", heroNode != nil, projNode != nil)
	}

	heroScore := ScoreContentNode(heroNode)
	projScore := ScoreContentNode(projNode)

	if projScore <= heroScore {
		t.Errorf("project cards should out-score hero after fix: hero=%d projects=%d",
			heroScore, projScore)
	}
}

// TestScoreArticleCandidatesMatchesNaiveLoop is the correctness guard for the
// article-scoring fast path. It asserts that ScoreArticleCandidates (the O(N)
// bottom-up fold) produces the identical candidate→score map as the
// pre-optimization loop — walk every non-inline element and call Score(n), which
// re-walks each subtree via collectContentMetrics. If this fails, the fast path
// must not ship: article selection would silently drift.
//
// The cases deliberately stress the parts where a bottom-up fold could diverge
// from a fresh per-node collectContentMetrics: skip-tag subtrees whose
// descendants are still scored (svg/math/nav/aside/footer), a block nested inside
// an <a> (linkTextLength), NBSP text, comma-rich prose, and deep nesting.
func TestScoreArticleCandidatesMatchesNaiveLoop(t *testing.T) {
	cases := []struct {
		name   string
		markup string
	}{
		{"plain article", `<html><body><article><h1>Title</h1><p>alpha, beta, gamma.</p><p>second paragraph here.</p></article></body></html>`},
		{"link dense nav", `<html><body><nav><a href="/a">A</a><a href="/b">B</a><a href="/c">C</a></nav><article><p>real content, here.</p></article></body></html>`},
		{"candidate inside anchor", `<html><body><a href="/x"><div><p>block inside a link</p><p>more text</p></div></a></body></html>`},
		// A skip-marked anchor (class-matched for removal) wrapping scored
		// candidates: the anchor sets insideLink for its subtree even though it is
		// itself skip-marked — Score() derives initialInsideLink from the ancestor
		// chain regardless of the anchor's own removal marks. Without this shape the
		// fold inherited insideLink=false under the marked anchor and scored its
		// descendants 5× higher than the reference (the density penalty never fired).
		{"skip-marked anchor wraps candidates", `<html><body><a class="menu" href="/x"><div><p>` + strings.Repeat("prose inside a marked link, with commas, long enough to clear the text threshold. ", 3) + `</p><a href="/z">ab</a></div></a></body></html>`},
		{"nbsp text", "<html><body><p>non\u00a0breaking\u00a0space</p></body></html>"},
		// A literal ASCII "00a0" in visible text (e.g. a hex colour) must not be
		// treated as an NBSP: foldAndScore once shipped strings.Contains(data,
		// "00a0"), which rewrote it and made the folded metrics disagree with
		// collectContentMetrics for any document containing that substring.
		{"literal 00a0 text", `<html><body><div class="wrap">` + strings.Repeat("00a0 ", 12) + `</div></body></html>`},
		{"skip tag subtrees with candidates", `<html><head><title>t</title></head><body><script>x</script><style>x</style><nav>n</nav><svg><text>s</text></svg><math><mi>m</mi></math><aside>a</aside><footer>f</footer><article><p>real, comma, content.</p></article></body></html>`},
		{"comma rich prose", `<html><body><article><p>one, two, three, four, five, six.</p><p>` + "，" + `fullwidth` + "，" + `test。</p></article></body></html>`},
		{"sentence dense prose", `<html><body><article><p>First sentence ends here. Second sentence ends here too! A third? Yes.</p><p>Another paragraph of prose with a full stop.</p></article></body></html>`},
		{"link count metrics", `<html><body><div><a href="/a">A</a><a href="/b">B</a><a href="/c">C</a><p>text</p></div></body></html>`},
		{"block count inline markup", `<html><body><article><p>text with <span>inline</span> and <em>emphasis</em>.</p></article></body></html>`},
		{"nested deep", `<html><body><div><div><div><section><p>deep, text.</p></section></div></div></div></body></html>`},
		{"empty body", `<html><body></body></html>`},
		{"mixed inline and block", `<html><body><article><h2>Head</h2><p>text with <a href="/l">a link</a> and <em>emphasis</em>.</p><ul><li>one</li><li>two</li></ul></article></body></html>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := mustParseHTML(t, tc.markup)
			ds := SharedDefaultScorer()

			// Naive: the pre-optimization per-node loop (extractArticleNode's old shape).
			naive := make(map[*html.Node]int)
			WalkNodes(doc, func(n *html.Node) bool {
				if n.Type == html.ElementNode && !IsInlineElement(n.Data) {
					if sc := ds.Score(n); sc > 0 {
						naive[n] = sc
					}
				}
				return true
			})

			fast := ds.ScoreArticleCandidates(context.Background(), doc)

			if len(naive) != len(fast) {
				// Report the differing nodes to make a regression actionable.
				missing, extra := diffCandidates(naive, fast)
				t.Fatalf("candidate count mismatch: naive=%d fast=%d\n  only-in-naive(score>0): %s\n  only-in-fast: %s",
					len(naive), len(fast), missing, extra)
			}
			for n, want := range naive {
				if got := fast[n]; got != want {
					t.Errorf("score mismatch for <%s>: naive=%d fast=%d", n.Data, want, got)
				}
			}
		})
	}
}

// parseMetricsDoc was removed: the shared mustParseHTML helper
// (testhelpers_test.go) replaces it.

// diffCandidates returns human-readable summaries of nodes present in one map but
// not the other, to help diagnose a candidate-set regression.
func diffCandidates(naive, fast map[*html.Node]int) (missing, extra string) {
	tags := func(n *html.Node) string { return "<" + n.Data + ">" }
	for n, sc := range naive {
		if _, ok := fast[n]; !ok {
			if missing != "" {
				missing += ", "
			}
			missing += tags(n) + "(" + strconv.Itoa(sc) + ")"
		}
	}
	for n := range fast {
		if _, ok := naive[n]; !ok {
			if extra != "" {
				extra += ", "
			}
			extra += tags(n)
		}
	}
	return missing, extra
}

// benchArticleDoc builds a rich article document comparable to the realistic
// extraction workload: nav, many sections (heading + paragraph + link), images,
// and a table. This is the input shape that made extractArticleNode's per-candidate
// collectContentMetrics re-walks O(N²).
func benchArticleDoc(b *testing.B) *html.Node {
	b.Helper()
	var sb strings.Builder
	sb.WriteString(`<html><head><title>Bench</title></head><body>`)
	sb.WriteString(`<nav><a href="/home">Home</a><a href="/about">About</a></nav>`)
	sb.WriteString(`<article><h1>Main Title</h1>`)
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&sb, "<h2>Section %d</h2>", i)
		fmt.Fprintf(&sb, `<p>Paragraph %d has <a href="/p/%d">a link</a> and prose, with commas, here.</p>`, i, i)
		if i%5 == 0 {
			fmt.Fprintf(&sb, `<img src="/img/%d.jpg" alt="Image %d">`, i, i)
		}
	}
	sb.WriteString(`<table>`)
	for r := 0; r < 10; r++ {
		sb.WriteString("<tr><td>a</td><td>b</td><td>c</td></tr>")
	}
	sb.WriteString(`</table></article><aside>x</aside><footer>f</footer></body></html>`)

	doc, err := html.Parse(strings.NewReader(sb.String()))
	if err != nil {
		b.Fatalf("parse: %v", err)
	}
	return doc
}

// BenchmarkArticleScoring_Naive reproduces the pre-optimization loop: walk the
// tree and call Score(n) per non-inline element, where each Score re-walks n's
// subtree via collectContentMetrics. This is the baseline for the O(N²) cost.
func BenchmarkArticleScoring_Naive(b *testing.B) {
	doc := benchArticleDoc(b)
	ds := SharedDefaultScorer()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		candidates := make(map[*html.Node]int, 32)
		WalkNodes(doc, func(n *html.Node) bool {
			if n.Type == html.ElementNode && !IsInlineElement(n.Data) {
				if sc := ds.Score(n); sc > 0 {
					candidates[n] = sc
				}
			}
			return true
		})
		_ = candidates
	}
}

// BenchmarkArticleScoring_Fast measures ScoreArticleCandidates: a single bottom-up
// fold that scores each candidate from its just-computed metrics, with no subtree
// re-walk. Run alongside the naive benchmark so both share the same machine state —
// the fast/naive ratio is the speedup, independent of absolute load.
func BenchmarkArticleScoring_Fast(b *testing.B) {
	doc := benchArticleDoc(b)
	ds := SharedDefaultScorer()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = ds.ScoreArticleCandidates(context.Background(), doc)
	}
}

// TestFindBestArticleNode pins the production article-selection path. The root
// package calls DefaultScorer.FindBestArticleNode (extract.go extractArticleNode)
// through the internal.Scorer interface, so cross-package coverage never reaches
// it from the internal package's own tests. It must agree with
// ScoreArticleCandidates on the winner, return nil when nothing scores above 0,
// and resolve exact ties first-wins (the map path resolves ties by map-iteration
// order, so the two legitimately disagree only on ties).
func TestFindBestArticleNode(t *testing.T) {
	ds := SharedDefaultScorer()

	cases := []struct {
		name    string
		markup  string
		wantNil bool
	}{
		{"plain article picks article", `<html><body><article><h1>T</h1><p>alpha, beta, gamma.</p><p>second paragraph.</p></article></body></html>`, false},
		{"link dense nav skipped", `<html><body><nav><a href="/a">A</a><a href="/b">B</a></nav><article><p>real content, here.</p></article></body></html>`, false},
		{"empty body scores nothing", `<html><body></body></html>`, true},
		{"comment only scores nothing", `<html><body><!-- no elements --></body></html>`, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := mustParseHTML(t, tc.markup)
			best := ds.FindBestArticleNode(context.Background(), doc)
			if tc.wantNil {
				if best != nil {
					t.Fatalf("FindBestArticleNode = <%s>, want nil", best.Data)
				}
				return
			}
			if best == nil {
				t.Fatal("FindBestArticleNode = nil, want a non-nil article node")
			}

			// Agree with the map path on the winner, and on the winner's score.
			cands := ds.ScoreArticleCandidates(context.Background(), doc)
			maxScore := 0
			var winners []*html.Node
			for n, sc := range cands {
				if sc > maxScore {
					maxScore = sc
					winners = winners[:0]
					winners = append(winners, n)
				} else if sc == maxScore {
					winners = append(winners, n)
				}
			}
			if len(winners) == 1 && best != winners[0] {
				t.Errorf("FindBestArticleNode = <%s>, ScoreArticleCandidates winner = <%s>", best.Data, winners[0].Data)
			}
			if got := cands[best]; got != maxScore {
				t.Errorf("FindBestArticleNode picked <%s> with score %d, want the max score %d", best.Data, got, maxScore)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// P2 text-quality rules, listing detection, and climb guards
// (from scoring_p2_test.go — applyScoringRules data-grid/label-soup penalties,
// FindListingContainer, climbToContentWrapper guard branches)
// ---------------------------------------------------------------------------

// scoreDivWithMetrics applies the default scorer's rules to a parsed <div>
// with the given metrics, isolating the rule under test from markup effects.
func scoreDivWithMetrics(t *testing.T, m contentMetrics) int {
	t.Helper()
	doc, err := parseHTML(`<div></div>`)
	if err != nil {
		t.Fatalf("parseHTML: %v", err)
	}
	var div *html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "div" && div == nil {
			div = n
		}
		return true
	})
	if div == nil {
		t.Fatal("no div in parsed document")
	}
	scorer := NewDefaultScorer()
	return scorer.applyScoringRules(div, m)
}

// TestApplyScoringRulesQualityPenalties merges the former
// TestApplyScoringRulesDataGridPenalty, TestApplyScoringRulesLabelSoupPenalty
// and TestApplyScoringRulesShortTextExemptFromQualityPenalties: the P2
// text-quality penalties (digit-heavy data grids, punctuation-free label soup)
// must demote those metrics below prose, while short fragments stay exempt.
func TestApplyScoringRulesQualityPenalties(t *testing.T) {
	t.Parallel()

	gridProse := contentMetrics{
		paragraphCount: 4, headingCount: 0, blockCount: 10,
		textLength: 400, digitCount: 40, sentenceCount: 8, commaCount: 10,
	}
	labelProse := contentMetrics{
		paragraphCount: 4, blockCount: 10,
		textLength: 400, sentenceCount: 12, commaCount: 10,
	}

	grid := gridProse
	grid.digitCount = 200 // 50% digits — screener/stat-card shape

	labels := labelProse
	labels.sentenceCount = 0
	labels.commaCount = 0 // 400 chars, zero punctuation — tag-cloud shape

	tests := []struct {
		name     string
		metrics  contentMetrics
		baseline *contentMetrics // nil = no prose baseline (absolute assertion)
		judge    func(base, got int) string
	}{
		{
			name:     "digit heavy data grid scores below prose",
			metrics:  grid,
			baseline: &gridProse,
			judge: func(base, got int) string {
				if got >= base {
					return fmt.Sprintf("digit-heavy metrics scored %d, want below the prose baseline %d", got, base)
				}
				return ""
			},
		},
		{
			name:     "punctuation free label soup scores below prose",
			metrics:  labels,
			baseline: &labelProse,
			judge: func(base, got int) string {
				if got >= base {
					return fmt.Sprintf("punctuation-free metrics scored %d, want below the prose baseline %d", got, base)
				}
				return ""
			},
		},
		{
			// Short fragments (captions, headings, small table rows) must not be
			// penalized even when digit-heavy or punctuation-free: the features
			// are gated on longTextThreshold.
			name:    "short digit heavy fragment exempt from quality penalties",
			metrics: contentMetrics{textLength: 120, digitCount: 110, blockCount: 2},
			judge: func(base, got int) string {
				if got == 0 {
					return "short digit-heavy fragment scored 0; quality penalties must not gate on short text"
				}
				return ""
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := scoreDivWithMetrics(t, tt.metrics)
			var base int
			if tt.baseline != nil {
				base = scoreDivWithMetrics(t, *tt.baseline)
			}
			if msg := tt.judge(base, got); msg != "" {
				t.Error(msg)
			}
		})
	}
}

// TestFindListingContainerContract merges the former TestFindListingContainer,
// TestFindListingContainerRejectsChromeWrapper and
// TestFindListingContainerNeedsThreeArticles into one table over a shared
// fixture builder. Each row pins one decisive gate of isListingContainer:
// the link-density pass on a real card feed, the removal-marked-chrome
// rejection, and the three-article minimum.
func TestFindListingContainerContract(t *testing.T) {
	t.Parallel()

	// listingFeed builds a wrapper div carrying the given class around cardCount
	// article cards, each with a headline link and a text excerpt (the real card
	// shape whose link density clears listingArticleLinkDensity).
	listingFeed := func(t *testing.T, wrapperClass string, cardCount int) *html.Node {
		t.Helper()
		var sb strings.Builder
		sb.WriteString(`<body><div class="` + wrapperClass + `">`)
		for i := 1; i <= cardCount; i++ {
			sb.WriteString(`<article><h2><a href="/` + strconv.Itoa(i) + `">Card headline `)
			for j := 0; j < i; j++ {
				sb.WriteString("very ") // distinct card text per card
			}
			sb.WriteString(`good</a></h2><p>Excerpt with some more words here.</p></article>`)
		}
		sb.WriteString(`</div></body>`)
		doc, err := parseHTML(sb.String())
		if err != nil {
			t.Fatalf("parseHTML: %v", err)
		}
		return doc
	}

	tests := []struct {
		name         string
		cardCount    int
		wrapperClass string
		wantNil      bool
	}{
		{"three card link dense feed is a listing", 3, "feed", false},
		{"removal marked chrome wrapper is rejected", 3, "related", true},
		{"two cards stay below the minimum", 2, "feed", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := listingFeed(t, tt.wrapperClass, tt.cardCount)
			got := FindListingContainer(context.Background(), doc)
			if tt.wantNil && got != nil {
				t.Fatalf("FindListingContainer = %v, want nil", got)
			}
			if !tt.wantNil && got == nil {
				t.Fatal("FindListingContainer = nil, want the listing container")
			}
		})
	}
}

// TestFindListingContainerMemoEquivalence pins the correctness half of the
// metrics memo FindListingContainer carries for the O(N·depth) → O(N) rewrite
// of the per-candidate subtree re-walks (see the memo comment in scoring.go):
// on a nested card spine — the shape where the same descendant is a direct
// article child of every ancestor level — the memoized verdict must equal a
// fresh-memo re-evaluation of the same container, at every spine level.
func TestFindListingContainerMemoEquivalence(t *testing.T) {
	t.Parallel()

	// Build a spine: depth levels of nested <article> wrappers, each carrying
	// two link-dense sibling cards (plain text, so the density gate keeps
	// failing and every level stays a candidate) plus the next spine level.
	const depth = 12
	var sb strings.Builder
	sb.WriteString("<body><div class=\"feed\">")
	for i := 0; i < depth; i++ {
		sb.WriteString(`<article><h2><a href="/a">Card link text</a></h2>`)
		sb.WriteString(`<p>Spine prose without links for density gating.</p></article>`)
		sb.WriteString(`<article><h2><a href="/b">Another card link</a></h2>`)
		sb.WriteString(`<p>More spine prose without links.</p></article>`)
		sb.WriteString(`<article>`)
	}
	sb.WriteString(`<p>innermost</p></article>`)
	sb.WriteString(strings.Repeat(`</article>`, depth))
	sb.WriteString(`</div></body>`)
	doc, err := parseHTML(sb.String())
	if err != nil {
		t.Fatalf("parseHTML: %v", err)
	}

	// Collect every spine article (each is a direct article child of its parent).
	var spine []*html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "article" {
			spine = append(spine, n)
		}
		return true
	})
	if len(spine) != depth*3 {
		t.Fatalf("fixture built %d articles, want %d", len(spine), depth*3)
	}

	for i, node := range spine {
		// The production path (memo carried across candidates)…
		production := FindListingContainer(context.Background(), node)
		// …must agree with a fresh-memo evaluation of the same node.
		fresh := isListingContainerCached(node, make(map[*html.Node]contentMetrics))
		if (production != nil) != fresh {
			t.Fatalf("spine level %d: FindListingContainer found=%v, fresh isListingContainerCached=%v",
				i, production != nil, fresh)
		}
	}
}

// findNodeByClass returns the first element with the given class attribute.
func findNodeByClass(t *testing.T, root *html.Node, class string) *html.Node {
	t.Helper()
	var found *html.Node
	WalkNodes(root, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if n.Type == html.ElementNode {
			for _, attr := range n.Attr {
				if attr.Key == "class" && attr.Val == class {
					found = n
					return false
				}
			}
		}
		return true
	})
	if found == nil {
		t.Fatalf("no element with class %q", class)
	}
	return found
}

// TestClimbToContentWrapperGuards drives the climb's individual stop
// conditions directly. The end-to-end selection is pinned by the root
// package's article tests; here every guard branch (nil parent, body/html
// ceiling, removal-marked parent, dominance, score regression) is reached
// deterministically by passing bestScore explicitly.
func TestClimbToContentWrapperGuards(t *testing.T) {
	t.Parallel()

	scorer := NewDefaultScorer()
	climb := scorer.climbToContentWrapper

	t.Run("node directly under body stays", func(t *testing.T) {
		t.Parallel()
		doc, err := parseHTML(`<body><div class="prose"><p>body text here</p></div></body>`)
		if err != nil {
			t.Fatal(err)
		}
		best := findNodeByClass(t, doc, "prose")
		if got := climb(best, 100); got != best {
			t.Error("node under <body> was climbed past the body ceiling")
		}
	})

	t.Run("detached node stays", func(t *testing.T) {
		t.Parallel()
		doc, err := parseHTML(`<body><div class="prose"><p>text</p></div></body>`)
		if err != nil {
			t.Fatal(err)
		}
		best := findNodeByClass(t, doc, "prose")
		best.Parent.RemoveChild(best) // best becomes root: parent nil
		if got := climb(best, 100); got != best {
			t.Error("detached node was climbed")
		}
	})

	t.Run("removal-marked parent stops the climb", func(t *testing.T) {
		t.Parallel()
		doc, err := parseHTML(`<body><nav><div class="prose"><p>nav text content</p></div></nav></body>`)
		if err != nil {
			t.Fatal(err)
		}
		best := findNodeByClass(t, doc, "prose")
		if got := climb(best, 1); got != best {
			t.Error("climb entered a removal-marked parent (<nav>)")
		}
	})

	t.Run("dominance guard stops the climb", func(t *testing.T) {
		t.Parallel()
		// The sibling holds far more text than best, so best does not carry
		// at least half the parent's text.
		doc, err := parseHTML(`<body><div class="wrap"><div class="prose"><p>tiny</p></div><div><p>` +
			strings.Repeat("rival ", 300) + `</p></div></div></body>`)
		if err != nil {
			t.Fatal(err)
		}
		best := findNodeByClass(t, doc, "prose")
		if got := climb(best, 1); got != best {
			t.Error("climb widened past a rival sibling despite the dominance guard")
		}
	})

	t.Run("score regression stops the climb", func(t *testing.T) {
		t.Parallel()
		// A bestScore no ancestor can match (1<<30) must stop the first step.
		doc, err := parseHTML(`<body><div class="wrap"><div class="prose"><p>` + strings.Repeat("body ", 60) + `</p></div></div></body>`)
		if err != nil {
			t.Fatal(err)
		}
		best := findNodeByClass(t, doc, "prose")
		if got := climb(best, 1<<30); got != best {
			t.Error("climb continued although the parent scored below best")
		}
	})

	t.Run("dominating parent with a healthy score is climbed to", func(t *testing.T) {
		t.Parallel()
		// bestScore of 1 is matched by the wrapper (positive "post" class,
		// prose content), and best holds most of the parent's text.
		doc, err := parseHTML(`<body><div class="post"><div class="prose"><p>` + strings.Repeat("body ", 60) + `</p></div><p>tail</p></div></body>`)
		if err != nil {
			t.Fatal(err)
		}
		best := findNodeByClass(t, doc, "prose")
		parent := findNodeByClass(t, doc, "post")
		got := climb(best, 1)
		if got != parent {
			gotData := "<nil>"
			if got != nil {
				gotData = got.Data
			}
			t.Errorf("climb = %s, want the dominating wrapper .post (score gate should pass)", gotData)
		}
	})
}

// TestGetTagScoreDegenerateReceivers pins the nil guards; unknown tags score
// zero on a configured scorer.
func TestGetTagScoreDegenerateReceivers(t *testing.T) {
	t.Parallel()

	var nilScorer *DefaultScorer
	if got := nilScorer.getTagScore("article"); got != 0 {
		t.Errorf("nil scorer getTagScore = %d, want 0", got)
	}
	if got := (&DefaultScorer{}).getTagScore("article"); got != 0 {
		t.Errorf("nil-config getTagScore = %d, want 0", got)
	}
	if got := NewDefaultScorer().getTagScore("definitely-not-a-real-tag"); got != 0 {
		t.Errorf("unknown tag score = %d, want 0", got)
	}
}

// ---------------------------------------------------------------------------
// Scoring benchmarks (folded in from the former scoring_bench_test.go)
// ---------------------------------------------------------------------------

// benchClassHeavyHTML is the class/id-dense shape ShouldRemove sees on
// real-world CMS output: every element carries multi-token class values that
// force the fold + hidden-token + removal-pattern scans.
var benchClassHeavyHTML = `<div class="site-header header-wrapper" id="page-header">` +
	`<nav class="main-navigation nav-menu"><ul class="menu-list">` +
	strings.Repeat(`<li class="menu-item item-a"><a class="nav-link" href="/n">Nav</a></li>`, 40) +
	`</ul></nav></div>` +
	`<main class="content-area main-content" role="main">` +
	strings.Repeat(`<section class="section-block"><h2 class="section-title">H</h2>`+
		`<div class="text-wrapper prose"><p class="paragraph text-body">Body text, with commas, and more.</p></div></section>`, 60) +
	`</main>` +
	`<footer class="site-footer footer-bottom"><p class="copyright">© 2026</p></footer>`

// benchElements parses doc and returns its element nodes in document order.
func benchElements(b *testing.B, doc string) []*html.Node {
	b.Helper()
	parsed, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		b.Fatal(err)
	}
	var elems []*html.Node
	WalkNodes(parsed, func(n *html.Node) bool {
		if n.Type == html.ElementNode {
			elems = append(elems, n)
		}
		return true
	})
	return elems
}

// BenchmarkShouldRemoveClassHeavy measures the removal decision the scoring
// fold and content cleaning make once per element on every extraction. The
// class-heavy shape is the worst case for the class/id scanning path.
func BenchmarkShouldRemoveClassHeavy(b *testing.B) {
	s := getDefaultScorer()
	elems := benchElements(b, benchClassHeavyHTML)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		remove := false
		for _, e := range elems {
			if s.ShouldRemove(e) {
				remove = !remove
			}
		}
		_ = remove
	}
}

// BenchmarkFoldAndScoreClassHeavy measures the full bottom-up scoring pass
// (per-element ShouldRemove + per-text-node metric folding) that selects the
// article node on every ExtractArticle extraction.
func BenchmarkFoldAndScoreClassHeavy(b *testing.B) {
	s := getDefaultScorer()
	parsed, err := html.Parse(strings.NewReader(benchClassHeavyHTML))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cc := &candidateCollector{bestScore: -1}
		s.foldAndScore(context.Background(), parsed, false, cc)
	}
}

// ---- Direct guards: degenerate receivers, cancellation, pattern edges ----

// TestScorerDirectGuards drives the scorer's guard branches that the public
// extraction path only reaches incidentally: nil receivers and configs, nil
// and cancelled contexts, and pattern-scoring edge inputs. Each guard is a
// documented no-panic/no-score contract, so it is driven directly.
func TestScorerDirectGuards(t *testing.T) {
	t.Parallel()

	parsed := func(t *testing.T, src string) *html.Node {
		t.Helper()
		doc, err := html.Parse(strings.NewReader(src))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return doc
	}

	t.Run("buildRemoveWordIndex skips empty pattern", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultScoringConfig()
		cfg.RemovePatterns[""] = true
		index := buildRemoveWordIndex(cfg)
		for _, bucket := range index {
			for _, entry := range bucket {
				if entry == "" {
					t.Error("empty pattern registered in remove-word index")
				}
			}
		}
	})

	t.Run("scoreWithMetrics degenerate inputs score 0", func(t *testing.T) {
		t.Parallel()
		s := NewDefaultScorer()
		if got := s.scoreWithMetrics(nil, contentMetrics{}); got != 0 {
			t.Errorf("nil node score = %d, want 0", got)
		}
		doc := parsed(t, `<div class="sidebar"><p>x</p></div>`)
		var textNode *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if n.Type == html.TextNode && textNode == nil {
				textNode = n
			}
			return true
		})
		if got := s.scoreWithMetrics(textNode, contentMetrics{}); got != 0 {
			t.Errorf("text-node score = %d, want 0", got)
		}
		if got := s.scoreWithMetrics(doc, contentMetrics{}); got != 0 {
			t.Errorf("document-node score = %d, want 0", got)
		}
		// A removal-classed node is never a candidate root. A semantic
		// <article> stays eligible even with the same class, so the fixture
		// uses a plain div.
		var sidebar *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if n.Type == html.ElementNode && n.Data == "div" && sidebar == nil {
				sidebar = n
			}
			return true
		})
		if sidebar == nil {
			t.Fatal("fixture error: article node not found")
		}
		if got := s.scoreWithMetrics(sidebar, contentMetrics{}); got != 0 {
			t.Errorf("ShouldRemove-classed node score = %d, want 0", got)
		}
	})

	t.Run("nil contexts are tolerated", func(t *testing.T) {
		t.Parallel()
		s := NewDefaultScorer()
		doc := parsed(t, `<article><p>prose sentence. Another one.</p></article>`)
		if got := s.ScoreArticleCandidates(nil, doc); len(got) == 0 { //nolint:staticcheck // deliberately nil
			t.Error("ScoreArticleCandidates(nil ctx) returned no candidates")
		}
		if got := s.FindBestArticleNode(nil, doc); got == nil { //nolint:staticcheck // deliberately nil
			t.Error("FindBestArticleNode(nil ctx) = nil, want a node")
		}
	})

	t.Run("foldAndScore nil node and cancelled context", func(t *testing.T) {
		t.Parallel()
		s := NewDefaultScorer()
		if m := s.foldAndScore(context.Background(), nil, false, &candidateCollector{}); m != (contentMetrics{}) {
			t.Errorf("nil-node metrics = %+v, want zero", m)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		doc := parsed(t, `<article><p>x</p></article>`)
		if m := s.foldAndScore(ctx, doc, false, &candidateCollector{}); m != (contentMetrics{}) {
			t.Errorf("cancelled-ctx metrics = %+v, want zero", m)
		}
	})

	t.Run("ShouldRemove degenerate receivers", func(t *testing.T) {
		t.Parallel()
		var nilScorer *DefaultScorer
		if nilScorer.ShouldRemove(nil) {
			t.Error("nil scorer ShouldRemove(nil) = true, want false")
		}
		if (&DefaultScorer{}).ShouldRemove(nil) {
			t.Error("nil-config ShouldRemove(nil) = true, want false")
		}
		if IsPrimaryContentContainer(nil) {
			t.Error("IsPrimaryContentContainer(nil) = true, want false")
		}
	})

	t.Run("calculatePatternScore edges", func(t *testing.T) {
		t.Parallel()
		s := NewDefaultScorer()
		if got := s.calculatePatternScore(""); got != 0 {
			t.Errorf("empty value score = %d, want 0", got)
		}
		// The byte fold populates the present-char index for upper-case
		// values, but hasWordBoundary matches case-sensitively — so an
		// upper-case class value probes the pattern bucket yet scores 0.
		// Pinned here: changing the fold must not silently re-enable it.
		if got := s.calculatePatternScore("CONTENT"); got != 0 {
			t.Errorf("upper-case value score = %d, want 0 (boundary match is case-sensitive)", got)
		}
		if got := s.calculatePatternScore("content"); got == 0 {
			t.Error("lower-case pattern value scored 0, want non-zero")
		}
	})
}

// buildNestedSpineDoc builds the nested card-spine fixture shared by the listing-memo
// tests: depth levels of nested <article> wrappers, each carrying two link-dense sibling
// cards (plain text, so the density gate keeps failing and every level stays a candidate)
// plus the next spine level. Returns the document, the feed container, and the innermost
// spine article.
func buildNestedSpineDoc(t *testing.T, depth int) (*html.Node, *html.Node, *html.Node) {
	t.Helper()

	var sb strings.Builder
	sb.WriteString("<body><div class=\"feed\">")
	for i := 0; i < depth; i++ {
		sb.WriteString(`<article><h2><a href="/a">Card link text</a></h2>`)
		sb.WriteString(`<p>Spine prose without links for density gating.</p></article>`)
		sb.WriteString(`<article><h2><a href="/b">Another card link</a></h2>`)
		sb.WriteString(`<p>More spine prose without links.</p></article>`)
		sb.WriteString(`<article>`)
	}
	sb.WriteString(`<p>innermost</p></article>`)
	sb.WriteString(strings.Repeat(`</article>`, depth))
	sb.WriteString(`</div></body>`)
	doc, err := parseHTML(sb.String())
	if err != nil {
		t.Fatalf("parseHTML: %v", err)
	}

	var feed, innermost *html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if n.Data == "div" && feed == nil {
			feed = n
		}
		if n.Data == "article" {
			innermost = n // articles appear in document order; the last is the innermost
		}
		return true
	})
	if feed == nil || innermost == nil {
		t.Fatal("fixture missing feed container or innermost spine article")
	}
	return doc, feed, innermost
}

// TestListingMemoCoversNestedSpine is the mechanical (timing-free) linearity pin for the
// walk-scoped metrics memo: measuring the feed container ONCE must store metrics for the
// INNERMOST spine article, because the fold stores every article node it composes. The
// pre-fix shape stored only direct article children of gate-passing containers — the
// innermost entry was missing, so every deeper container re-folded the shared deep text
// (O(text × depth): a 400-deep spine over 8MB of text measured ~3.9s) while all
// verdict-equivalence assertions still passed.
func TestListingMemoCoversNestedSpine(t *testing.T) {
	t.Parallel()

	_, feed, innermost := buildNestedSpineDoc(t, 12)

	memo := make(map[*html.Node]contentMetrics)
	isListingContainerCached(feed, memo)
	if len(memo) == 0 {
		t.Fatal("measurement stored no memo entries — fixture no longer passes the container gates")
	}
	if _, ok := memo[innermost]; !ok {
		t.Errorf("memo covers %d articles after one measurement but the innermost spine article is missing — deeper containers re-fold the shared text (the quadratic returns)", len(memo))
	}

	// The second measurement of a deeper spine level must be served by the memo: a fresh
	// entry set for the innermost article's metrics must already be present, and measuring
	// the innermost article itself must not grow the memo (hit, no descent).
	before := len(memo)
	if got := collectContentMetricsMemo(innermost, memo); got.textLength == 0 {
		t.Errorf("innermost article measured empty: %+v", got)
	}
	if len(memo) != before {
		t.Errorf("measuring the innermost article grew the memo from %d to %d entries — the hit path skipped a descent", before, len(memo))
	}
}
