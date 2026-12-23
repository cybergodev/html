package html_test

// article_test.go — tests for the article-selection model and the structured
// metadata channel, gathered from the former single-topic files
// (article_cluster_regression_test.go, article_landmark_regression_test.go,
// article_selection_p2_test.go, hidden_class_regression_test.go,
// metadata_test.go, confidence_test.go,
// title_strip_site_name_regression_test.go, and the selection/heading halves
// of p3_features_test.go):
//
//   - P0-1 cluster widening: an article split across sibling blocks under one
//     content wrapper is widened to the parent so the whole article survives;
//     semantic <article>/<main> containers and body-level splits stay untouched;
//   - P0-2 landmarks: header/footer/aside are page chrome only OUTSIDE a
//     primary-content container; nested inside one they are article furniture
//     and survive. <nav> is hard non-content everywhere;
//   - P0-3 hiding: class/ARIA-based hiding (sr-only, d-none, aria-hidden)
//     strips content; responsive-visibility classes (hidden-sm) are preserved;
//   - P2 selection: the score-guarded ancestor climb excludes penalized
//     sibling chrome, captures headlines in outer wrappers, and recognizes
//     listing pages (card feeds) without misfiring on full articles;
//   - the ArticleFinder hook lets a custom Scorer bypass the Score
//     enumeration, and its nil verdict falls back to <body>;
//   - role=presentation tables are flattened into prose, not rendered as
//     Markdown data tables;
//   - the metadata channel: JSON-LD/OpenGraph/classic meta, rel=canonical,
//     title priority and the site-name suffix strip, confidence tiers,
//     heading markers and per-script reading time.

import (
	"strings"
	"testing"
	"time"

	"github.com/cybergodev/html"
)

// extractFor runs Extract with the default config and returns the Result,
// failing the test on error.
func extractFor(t *testing.T, markup string) *html.Result {
	t.Helper()
	p, err := html.New()
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()
	result, err := p.Extract([]byte(markup))
	if err != nil {
		t.Fatalf("Extract() failed: %v", err)
	}
	return result
}

// extractArticleText extracts Text with the default config (ExtractArticle=true)
// and returns it, failing the test on error.
func extractArticleText(t *testing.T, markup string) string {
	t.Helper()
	return extractFor(t, markup).Text
}

// longParagraph builds filler prose of roughly n characters (>= 200) so an
// article node clears the confidentTextChars threshold.
func longParagraph(n int) string {
	base := "The measurement campaign ran for several months and produced consistent readings across every site, which the analysts took as strong evidence for the model. "
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(base)
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// P0-1 — split-article cluster widening
// ---------------------------------------------------------------------------

// TestSplitArticleSiblingsAreRejoined splits a real article into a headline div,
// a body div, and an author-note div under one wrapper. Each block is long
// enough to be a candidate, so before P0-1 only one block survived; now the
// wrapper is selected and all three survive.
func TestSplitArticleSiblingsAreRejoined(t *testing.T) {
	t.Parallel()

	text := extractArticleText(t, `<html><body>
		<div class="article-wrapper">
			<div class="article-head">
				<h1>A Complete Analysis of the Quarterly Results</h1>
				<p>The company reported revenue growth across all business segments this quarter.</p>
			</div>
			<div class="article-body">
				<p>Revenue grew twelve percent year over year, driven by the launch of the new product line.</p>
				<p>Operating margin expanded three hundred basis points as the company reduced structural costs.</p>
				<p>Management guided to continued double digit growth in the coming fiscal year.</p>
			</div>
			<div class="article-foot">
				<p>Jane Doe is a senior markets reporter covering technology and industrials.</p>
			</div>
		</div>
	</body></html>`)

	for _, fragment := range []string{
		"A Complete Analysis of the Quarterly Results",
		"Revenue grew twelve percent",
		"Operating margin expanded",
		"Management guided to continued",
		"Jane Doe is a senior markets reporter",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("split article fragment %q missing from text:\n%s", fragment, text)
		}
	}
}

// TestLandmarkAndHidingContract table-drives the P0-2/P0-3 landmark and hiding
// rules, consolidated from twelve former single-scenario tests. Each row pins
// one placement/visibility decision: which landmarks survive inside a
// primary-content container, which stay page chrome outside it, and which
// hiding mechanisms strip content.
func TestLandmarkAndHidingContract(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		fixture    string
		wantText   []string // fragments that must survive into Text
		wantHidden []string // fragments that must be stripped from Text
	}{
		{
			// An <article> container is returned as-is: a sibling <aside>
			// (even a content-bearing one) outside it must not be pulled in.
			name: "semantic article not expanded",
			fixture: `<html><body>
				<article>
					<h1>Title</h1>
					<p>Body content one.</p>
					<p>Body content two.</p>
				</article>
				<aside><p>This related story is not part of the article body.</p></aside>
			</body></html>`,
			wantText:   []string{"Body content two"},
			wantHidden: []string{"This related story is not part"},
		},
		{
			// Conservative boundary: a winner directly under <body> (no
			// semantic or content wrapper) is not widened — a competing
			// body-level sibling is more likely unrelated than a split.
			name: "body level split not expanded",
			fixture: `<html><body>
				<div class="article-content">
					<p>Main article body paragraph one with enough length to win the scorer.</p>
					<p>Main article body paragraph two with enough length to win the scorer.</p>
					<p>Main article body paragraph three with enough length to win the scorer.</p>
				</div>
				<div><p>This is a separate callout box that should not be merged into the article.</p></div>
			</body></html>`,
			wantText:   []string{"Main article body paragraph one"},
			wantHidden: []string{"separate callout box"},
		},
		{
			name: "article inner header preserved",
			fixture: `<html><body>
				<article>
					<header><h1>Headline</h1><p class="byline">By Jane Doe</p></header>
					<p>Body paragraph one.</p>
					<p>Body paragraph two.</p>
				</article>
			</body></html>`,
			wantText: []string{"By Jane Doe", "Body paragraph two"},
		},
		{
			name: "article inner footer preserved",
			fixture: `<html><body>
				<article>
					<h1>Title</h1>
					<p>Body content.</p>
					<footer><p>About the author: a staff writer.</p></footer>
				</article>
			</body></html>`,
			wantText: []string{"About the author"},
		},
		{
			name: "page level footer still removed",
			fixture: `<html><body>
				<article>
					<h1>Title</h1>
					<p>Body content.</p>
				</article>
				<footer><p>Copyright 2026 Example Corp. All rights reserved.</p></footer>
			</body></html>`,
			wantText:   []string{"Body content"},
			wantHidden: []string{"Copyright 2026"},
		},
		{
			name: "article inner aside preserved",
			fixture: `<html><body>
				<article>
					<h1>Title</h1>
					<p>Body content.</p>
					<aside><p>A pull-quote worth keeping.</p></aside>
				</article>
			</body></html>`,
			wantText: []string{"pull-quote worth keeping"},
		},
		{
			name: "main inner footer preserved",
			fixture: `<html><body>
				<main>
					<h1>Documentation</h1>
					<p>Body content.</p>
					<footer><p>Last updated 2026-10-25.</p></footer>
				</main>
			</body></html>`,
			wantText: []string{"Last updated"},
		},
		{
			// Div-based extension of the P0-2 rule: a non-semantic div whose
			// class carries a primary-content token (article/post/story/
			// entry/body/main) is a content wrapper, so inner landmarks survive.
			name: "div wrapper inner landmarks preserved",
			fixture: `<html><body>
				<div class="entry-content">
					<header><p>By Jane Doe, staff reporter</p></header>
					<p>This is the first paragraph of body content.</p>
					<p>This is the second paragraph of body content.</p>
					<footer><p>About the author notes here.</p></footer>
				</div>
			</body></html>`,
			wantText: []string{"By Jane Doe, staff reporter", "This is the first paragraph", "About the author notes here"},
		},
		{
			// Boundary of the div extension: no primary-content token, so the
			// inner <footer> is still page chrome and stripped.
			name: "plain div inner landmarks still removed",
			fixture: `<html><body>
				<div class="layout">
					<p>Body content one.</p>
					<footer><p>Copyright 2026 Example Corp.</p></footer>
				</div>
			</body></html>`,
			wantText:   []string{"Body content one"},
			wantHidden: []string{"Copyright 2026"},
		},
		{
			// <nav> is hard non-content regardless of position: a menu inside
			// an <article> is still navigation, not prose.
			name: "article inner nav still removed",
			fixture: `<html><body>
				<article>
					<nav><a href="/prev">Previous</a> <a href="/next">Next</a></nav>
					<p>Body content.</p>
				</article>
			</body></html>`,
			wantText:   []string{"Body content"},
			wantHidden: []string{"Previous", "Next"},
		},
		{
			name: "hidden class content stripped",
			fixture: `<html><body>
				<article>
					<h1>Title</h1>
					<p>Visible body content.</p>
					<div class="sr-only">Screen reader only filler.</div>
					<div class="d-none">Bootstrap hidden filler.</div>
					<div aria-hidden="true">ARIA hidden filler.</div>
				</article>
			</body></html>`,
			wantText:   []string{"Visible body content"},
			wantHidden: []string{"Screen reader only", "Bootstrap hidden", "ARIA hidden"},
		},
		{
			// Responsive-visibility classes are visibility hints, not hiding.
			name: "responsive hidden class preserved",
			fixture: `<html><body>
				<article>
					<h1>Title</h1>
					<p>Visible body content.</p>
					<div class="hidden-sm">Visible on larger screens.</div>
				</article>
			</body></html>`,
			wantText: []string{"Visible on larger screens"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			text := extractArticleText(t, tc.fixture)
			for _, frag := range tc.wantText {
				if !strings.Contains(text, frag) {
					t.Errorf("required fragment %q missing from text:\n%s", frag, text)
				}
			}
			for _, frag := range tc.wantHidden {
				if strings.Contains(text, frag) {
					t.Errorf("hidden fragment %q leaked into text:\n%s", frag, text)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// P2 — score-guarded climb and listing pages
// ---------------------------------------------------------------------------

// TestScoreClimbExcludesPenalizedSiblingChrome locks the climb's score guard.
// The wrapper holds the story and an unmarked short-link block; the junk
// pushes the wrapper's link density over the penalty threshold, so the
// wrapper scores below the story body and the selection must stay on the
// story body rather than widen into the junk.
func TestScoreClimbExcludesPenalizedSiblingChrome(t *testing.T) {
	t.Parallel()

	var links strings.Builder
	for _, label := range []string{"Markets", "Earnings", "Deals", "Tech", "Funds", "Rates", "Crypto", "Energy", "Retail", "IPOs", "FX", "Bonds"} {
		links.WriteString(`<a href="/x">` + label + `</a> `)
	}

	text := extractArticleText(t, `<html><body>
<div class="post-wrap">
  <div class="story-body">
    <h1>The Story Headline</h1>
    <p>`+longParagraph(220)+`</p>
    <p>`+longParagraph(180)+`</p>
  </div>
  <div class="coverage">`+links.String()+`</div>
</div>
</body></html>`)

	if !strings.Contains(text, "The Story Headline") || !strings.Contains(text, "measurement campaign") {
		t.Errorf("story body missing from extraction:\n%s", text)
	}
	for _, junk := range []string{"Markets", "Earnings", "Crypto"} {
		if strings.Contains(text, junk) {
			t.Errorf("penalized link-chrome sibling leaked into extraction:\n%s", text)
		}
	}
}

// TestMultiLevelWrapperHeadlineCaptured locks that a headline sitting outside
// the innermost content block (two wrapper levels up, as a sibling of the
// block's parent) still reaches the output.
func TestMultiLevelWrapperHeadlineCaptured(t *testing.T) {
	t.Parallel()

	text := extractArticleText(t, `<html><body>
<div class="page"><div class="entry">
  <div class="headline-block"><h1>Deep Wrapper Headline</h1></div>
  <div class="entry-inner"><div class="prose">
    <p>`+longParagraph(240)+`</p>
    <p>`+longParagraph(200)+`</p>
  </div></div>
</div></div>
</body></html>`)

	if !strings.Contains(text, "Deep Wrapper Headline") {
		t.Errorf("headline outside the innermost block missing:\n%s", text)
	}
	if !strings.Contains(text, "measurement campaign") {
		t.Errorf("body missing:\n%s", text)
	}
}

// TestListingDetection table-drives the listing-page (card feed) classifier:
// when it fires and when full-text articles or a stray card section must keep
// the "article" method.
func TestListingDetection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		fixture         string
		wantMethod      string
		wantConf        *float64 // nil: no confidence assertion
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "card feed page detected as listing",
			fixture: `<html><head><title>Tech News - Example Wire</title></head><body>
<nav><a href="/">Home</a> <a href="/tech">Tech</a></nav>
<div class="feed">
  <article><h2><a href="/1">First card headline about quantum chips</a></h2><p>Excerpt text for the first card, summarizing the story in a couple of sentences.</p></article>
  <article><h2><a href="/2">Second card headline about climate models</a></h2><p>Excerpt text for the second card, summarizing the story in a couple of sentences.</p></article>
  <article><h2><a href="/3">Third card headline about market moves</a></h2><p>Excerpt text for the third card, summarizing the story in a couple of sentences.</p></article>
  <article><h2><a href="/4">Fourth card headline about space launches</a></h2><p>Excerpt text for the fourth card, summarizing the story in a couple of sentences.</p></article>
</div>
<footer><p>© Example Wire</p></footer>
</body></html>`,
			wantMethod:      "listing",
			wantConf:        confPtr(0.6),
			wantContains:    []string{"quantum chips", "climate models", "market moves", "space launches"},
			wantNotContains: []string{"Home"},
		},
		{
			name: "full-text posts are not a listing",
			fixture: `<html><body>
<div class="multi">
  <article><h2>First Full Post</h2><p>` + longParagraph(300) + `</p><p>` + longParagraph(200) + `</p></article>
  <article><h2>Second Full Post</h2><p>` + longParagraph(300) + `</p><p>` + longParagraph(200) + `</p></article>
  <article><h2>Third Full Post</h2><p>` + longParagraph(300) + `</p><p>` + longParagraph(200) + `</p></article>
</div>
</body></html>`,
			wantMethod: "article",
		},
		{
			name: "stray card section does not turn an article page into a listing",
			fixture: `<html><body>
<article class="main-post"><h1>The Real Article</h1><p>` + longParagraph(300) + `</p><p>` + longParagraph(250) + `</p></article>
<div class="more">
  <article><a href="/a">Card one headline</a></article>
  <article><a href="/b">Card two headline</a></article>
  <article><a href="/c">Card three headline</a></article>
</div>
</body></html>`,
			wantMethod:      "article",
			wantContains:    []string{"The Real Article", "measurement campaign"},
			wantNotContains: []string{"Card one headline"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := extractFor(t, tt.fixture)
			if result.ExtractionMethod != tt.wantMethod {
				t.Errorf("ExtractionMethod = %q, want %q", result.ExtractionMethod, tt.wantMethod)
			}
			if tt.wantConf != nil && result.Confidence != *tt.wantConf {
				t.Errorf("Confidence = %v, want %v", result.Confidence, *tt.wantConf)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(result.Text, want) {
					t.Errorf("required fragment %q missing from text:\n%s", want, result.Text)
				}
			}
			for _, not := range tt.wantNotContains {
				if strings.Contains(result.Text, not) {
					t.Errorf("fragment %q leaked into text:\n%s", not, result.Text)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Custom-scorer ArticleFinder hook (from p3_features_test.go)
// ---------------------------------------------------------------------------

// pickScorer is a custom Scorer that delegates selection to an ArticleFinder
// hook returning a fixed node, proving the hook bypasses the per-element
// Score enumeration.
type pickScorer struct{}

func (pickScorer) Score(html.ContentNode) int         { return 0 }
func (pickScorer) ShouldRemove(html.ContentNode) bool { return false }

func (pickScorer) FindArticleNode(root html.ContentNode) html.ContentNode {
	var found html.ContentNode
	var walk func(html.ContentNode)
	walk = func(n html.ContentNode) {
		if n == nil || found != nil {
			return
		}
		if n.Type() == "element" && n.AttrValue("id") == "custom-pick" {
			found = n
			return
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			walk(c)
		}
	}
	walk(root)
	return found
}

func TestArticleFinderHookSelectsCustomNode(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.Scorer = pickScorer{}
	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New(cfg) failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	result, err := p.Extract([]byte(`<html><body>
<div id="other"><p>Unrelated block that must not be extracted.</p></div>
<div id="custom-pick"><h2>Picked Section</h2><p>The custom scorer chose this node.</p></div>
</body></html>`))
	if err != nil {
		t.Fatalf("Extract() failed: %v", err)
	}

	if result.ExtractionMethod != "article" {
		t.Errorf("ExtractionMethod = %q, want %q", result.ExtractionMethod, "article")
	}
	if !strings.Contains(result.Text, "The custom scorer chose this node.") {
		t.Errorf("hook-selected node missing from extraction:\n%s", result.Text)
	}
	if strings.Contains(result.Text, "Unrelated block") {
		t.Errorf("non-selected sibling leaked into extraction:\n%s", result.Text)
	}
}

// nilPickScorer's hook always returns nil: the scorer's "no article" verdict
// must fall back to <body> rather than running the Score enumeration.
type nilPickScorer struct{}

func (nilPickScorer) Score(html.ContentNode) int         { return 999 }
func (nilPickScorer) ShouldRemove(html.ContentNode) bool { return false }
func (nilPickScorer) FindArticleNode(html.ContentNode) html.ContentNode {
	return nil
}

func TestArticleFinderHookNilFallsBackToBody(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.Scorer = nilPickScorer{}
	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New(cfg) failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	result, err := p.Extract([]byte(`<html><body><div><p>Body fallback content.</p></div></body></html>`))
	if err != nil {
		t.Fatalf("Extract() failed: %v", err)
	}
	if result.ExtractionMethod != "body" {
		t.Errorf("ExtractionMethod = %q, want %q (hook's nil verdict must not re-run enumeration)", result.ExtractionMethod, "body")
	}
}

// foreignContentNode is a ContentNode implementation foreign to the library —
// not one of the adapter values the library itself hands out.
type foreignContentNode struct{}

func (foreignContentNode) Type() string                  { return "element" }
func (foreignContentNode) Data() string                  { return "div" }
func (foreignContentNode) AttrValue(string) string       { return "" }
func (foreignContentNode) Attrs() []html.NodeAttr        { return nil }
func (foreignContentNode) FirstChild() html.ContentNode  { return nil }
func (foreignContentNode) NextSibling() html.ContentNode { return nil }
func (foreignContentNode) Parent() html.ContentNode      { return nil }

// foreignPickScorer's hook always returns a foreign node. Per the ArticleFinder
// contract, a foreign return is ignored and the default per-element Score
// enumeration runs — a present-but-unusable pick must not silently steer
// selection to <body>.
type foreignPickScorer struct{}

func (foreignPickScorer) Score(n html.ContentNode) int {
	if n.Type() == "element" && n.Data() == "article" {
		return 100
	}
	return 0
}
func (foreignPickScorer) ShouldRemove(html.ContentNode) bool { return false }
func (foreignPickScorer) FindArticleNode(html.ContentNode) html.ContentNode {
	return foreignContentNode{}
}

func TestArticleFinderForeignNodeRunsEnumeration(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.Scorer = foreignPickScorer{}
	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New(cfg) failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	result, err := p.Extract([]byte(`<html><body><article><h2>Real Article</h2><p>Enumerated selection content.</p></article></body></html>`))
	if err != nil {
		t.Fatalf("Extract() failed: %v", err)
	}
	if result.ExtractionMethod != "article" {
		t.Errorf("ExtractionMethod = %q, want %q (foreign hook return must fall through to enumeration)", result.ExtractionMethod, "article")
	}
	if !strings.Contains(result.Text, "Enumerated selection content.") {
		t.Errorf("enumerated article content missing from extraction:\n%s", result.Text)
	}
}

// ---------------------------------------------------------------------------
// role=presentation layout tables (from p3_features_test.go)
// ---------------------------------------------------------------------------

func TestPresentationRoleTableFlattened(t *testing.T) {
	t.Parallel()

	const table = `<table%role%><tr><td>Label One</td><td>Value One</td></tr><tr><td>Label Two</td><td>Value Two</td></tr></table>`

	presented := extractArticleText(t, strings.ReplaceAll(table, "%role%", ` role="presentation"`))
	for _, cell := range []string{"Label One", "Value One", "Label Two", "Value Two"} {
		if !strings.Contains(presented, cell) {
			t.Errorf("cell %q missing from flattened layout table:\n%s", cell, presented)
		}
	}
	if strings.Contains(presented, "|") {
		t.Errorf("role=presentation table rendered as a Markdown data table:\n%s", presented)
	}

	// Control: the same table without the role still renders as a data table.
	data := extractArticleText(t, strings.ReplaceAll(table, "%role%", ""))
	if !strings.Contains(data, "|") {
		t.Errorf("table without presentational role lost its Markdown table rendering:\n%s", data)
	}
}

// ============================================================================
// Structured Metadata Channel (merged from metadata_test.go)
// ============================================================================

// metaBody is the shared article body for the metadata rows: long enough for
// the article scorer to select the article node on this small page.
const metaBody = `<article><h1>t</h1><p>Body copy that is comfortably long enough for the article scorer to select this node as the page content.</p></article>`

// metaStrPtr/metaTimePtr mark a field for assertion; nil leaves it unasserted
// (a non-nil pointer to "" asserts the field must be empty).
func metaStrPtr(s string) *string        { return &s }
func metaTimePtr(t time.Time) *time.Time { return &t }
func confPtr(f float64) *float64         { return &f }

// TestMetadataExtraction table-drives the metadata channel: JSON-LD (article,
// @graph, author arrays, WebSite nodes), OpenGraph, classic meta fallbacks,
// rel=canonical/og:url priority, malformed-JSON-LD tolerance, and the
// site-name suffix strip. All rows share one article body.
func TestMetadataExtraction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		headHTML      string
		wantTitle     *string
		wantAuthor    *string
		wantPublished *time.Time
		wantDesc      *string
		wantSiteName  *string
		wantCanonical *string
	}{
		{
			name: "JSON-LD article beats title tag and DOM h1",
			headHTML: `<title>Ignored Title Tag - Example.com</title>
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"NewsArticle",
 "headline":"Real Headline from JSON-LD",
 "author":{"@type":"Person","name":"Jane Doe"},
 "datePublished":"2026-10-25T10:30:00Z",
 "description":"A summary from JSON-LD.",
 "publisher":{"@type":"Organization","name":"Example News"}}
</script>`,
			wantTitle:     metaStrPtr("Real Headline from JSON-LD"),
			wantAuthor:    metaStrPtr("Jane Doe"),
			wantPublished: metaTimePtr(time.Date(2026, 10, 25, 10, 30, 0, 0, time.UTC)),
			wantDesc:      metaStrPtr("A summary from JSON-LD."),
			wantSiteName:  metaStrPtr("Example News"),
		},
		{
			name: "JSON-LD @graph with author array",
			headHTML: `<script type="application/ld+json">
{"@context":"https://schema.org","@graph":[
 {"@type":"Organization","name":"Example Corp","url":"https://example.com"},
 {"@type":"BlogPosting",
  "headline":"Graph Headline",
  "author":[{"@type":"Person","name":"Ada"},{"@type":"Person","name":"Lin"}],
  "datePublished":"2026-09-01"}]}
</script>`,
			wantTitle:     metaStrPtr("Graph Headline"),
			wantAuthor:    metaStrPtr("Ada, Lin"),
			wantPublished: metaTimePtr(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)),
			wantSiteName:  metaStrPtr("Example Corp"),
		},
		{
			name: "OpenGraph fields outrank classic meta and title tag",
			headHTML: `<title>Page Title Tag - Example.com</title>
<meta property="og:title" content="OG Title">
<meta property="og:description" content="OG description">
<meta property="og:site_name" content="OG Site">
<meta property="og:url" content="https://example.com/og-url">
<meta name="description" content="meta description">`,
			wantTitle:     metaStrPtr("OG Title"),
			wantDesc:      metaStrPtr("OG description"),
			wantSiteName:  metaStrPtr("OG Site"),
			wantCanonical: metaStrPtr("https://example.com/og-url"),
		},
		{
			name: "link rel=canonical outranks og:url",
			headHTML: `<meta property="og:url" content="https://example.com/og">
<link rel="canonical" href="https://example.com/canonical">`,
			wantCanonical: metaStrPtr("https://example.com/canonical"),
		},
		{
			name: "classic meta fallbacks",
			headHTML: `<meta name="description" content="classic description">
<meta name="author" content="Classic Author">`,
			wantDesc:   metaStrPtr("classic description"),
			wantAuthor: metaStrPtr("Classic Author"),
		},
		{
			name: "malformed JSON-LD ignored, title tag fallback",
			headHTML: `<title>Fallback Title - Example.com</title>
<script type="application/ld+json">{"headline": "broken"</script>
<script type="application/ld+json">not json at all</script>`,
			wantTitle:  metaStrPtr("Fallback Title"),
			wantAuthor: metaStrPtr(""),
		},
		{
			name: "site-name suffix stripped on exact match",
			headHTML: `<meta property="og:title" content="An Article Title - Example News">
<meta property="og:site_name" content="Example News">`,
			wantTitle: metaStrPtr("An Article Title"),
		},
		{
			name: "non-matching subtitle tail preserved",
			headHTML: `<meta property="og:title" content="GDP Falls 0.3% - Worst Quarter Since 2020">
<meta property="og:site_name" content="Example News">`,
			wantTitle: metaStrPtr("GDP Falls 0.3% - Worst Quarter Since 2020"),
		},
		{
			name: "og:title beats WebSite node name",
			headHTML: `<meta property="og:title" content="The Actual Page Title">
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"WebSite","name":"Example News","url":"https://example.com"}
</script>`,
			wantTitle:    metaStrPtr("The Actual Page Title"),
			wantSiteName: metaStrPtr("Example News"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := extractFor(t, `<html><head>`+tt.headHTML+`</head><body>`+metaBody+`</body></html>`)
			if tt.wantTitle != nil && result.Title != *tt.wantTitle {
				t.Errorf("Title = %q, want %q", result.Title, *tt.wantTitle)
			}
			if tt.wantAuthor != nil && result.Author != *tt.wantAuthor {
				t.Errorf("Author = %q, want %q", result.Author, *tt.wantAuthor)
			}
			if tt.wantPublished != nil && !result.PublishedTime.Equal(*tt.wantPublished) {
				t.Errorf("PublishedTime = %v, want %v", result.PublishedTime, *tt.wantPublished)
			}
			if tt.wantDesc != nil && result.Description != *tt.wantDesc {
				t.Errorf("Description = %q, want %q", result.Description, *tt.wantDesc)
			}
			if tt.wantSiteName != nil && result.SiteName != *tt.wantSiteName {
				t.Errorf("SiteName = %q, want %q", result.SiteName, *tt.wantSiteName)
			}
			if tt.wantCanonical != nil && result.CanonicalURL != *tt.wantCanonical {
				t.Errorf("CanonicalURL = %q, want %q", result.CanonicalURL, *tt.wantCanonical)
			}
		})
	}
}

func TestMetadataDisabledByConfig(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.ExtractMetadata = false
	p, err := html.New(cfg)
	if err != nil {
		t.Fatalf("New(cfg) failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	result, err := p.Extract([]byte(`<html><head>
<title>Title Tag - Example.com</title>
<meta property="og:title" content="OG Title">
<meta property="og:site_name" content="OG Site">
</head><body><article><h1>t</h1><p>Body copy that the scorer can find as the article of this small page without trouble.</p></article></body></html>`))
	if err != nil {
		t.Fatalf("Extract() failed: %v", err)
	}

	if result.Title != "Title Tag" {
		t.Errorf("Title = %q, want <title>-based ladder when metadata disabled", result.Title)
	}
	if result.Author != "" || result.SiteName != "" || result.CanonicalURL != "" || result.Description != "" {
		t.Errorf("metadata fields not empty with ExtractMetadata=false: %+v", result)
	}
	if !result.PublishedTime.IsZero() {
		t.Errorf("PublishedTime = %v, want zero with ExtractMetadata=false", result.PublishedTime)
	}
}

func TestMetadataSiteNameSuffixStrippedOnlyOnExactMatch(t *testing.T) {
	t.Parallel()

	// The suffix is stripped when it exactly matches the declared site name.
	stripped := extractFor(t, `<html><head>
<meta property="og:title" content="An Article Title - Example News">
<meta property="og:site_name" content="Example News">
</head><body><article><h1>t</h1><p>Body content that is definitely long enough to be chosen as this page's article.</p></article></body></html>`)
	if stripped.Title != "An Article Title" {
		t.Errorf("Title = %q, want exact-matching site-name suffix stripped", stripped.Title)
	}

	// A " - " subtitle whose tail does not match the site name must survive:
	// metadata headlines legitimately carry subtitles.
	subtitle := extractFor(t, `<html><head>
<meta property="og:title" content="GDP Falls 0.3% - Worst Quarter Since 2020">
<meta property="og:site_name" content="Example News">
</head><body><article><h1>t</h1><p>Body content that is definitely long enough to be chosen as this page's article.</p></article></body></html>`)
	if subtitle.Title != "GDP Falls 0.3% - Worst Quarter Since 2020" {
		t.Errorf("Title = %q, want the subtitle preserved", subtitle.Title)
	}
}

func TestMetadataOGTitleBeatsWebsiteNodeName(t *testing.T) {
	t.Parallel()

	// A WebSite graph node's name is the SITE's name, not the page's title;
	// og:title is page-scoped and must win over it.
	result := extractFor(t, `<html><head>
<meta property="og:title" content="The Actual Page Title">
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"WebSite","name":"Example News","url":"https://example.com"}
</script>
</head><body><article><h1>t</h1><p>Body text that is comfortably long enough for the article scorer on this small page.</p></article></body></html>`)

	if result.Title != "The Actual Page Title" {
		t.Errorf("Title = %q, want og:title over the WebSite node name", result.Title)
	}
	if result.SiteName != "Example News" {
		t.Errorf("SiteName = %q, want the WebSite node name as site name", result.SiteName)
	}
}

func TestResultJSONIncludesMetadataFields(t *testing.T) {
	t.Parallel()

	p, err := html.New()
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	data, err := p.ExtractToJSON([]byte(`<html><head>
<meta property="og:title" content="JSON Fields">
<meta property="article:published_time" content="2026-10-25T08:00:00Z">
</head><body><article><h1>t</h1><p>Enough body text for the article scoring pass to select this node as the page content.</p></article></body></html>`))
	if err != nil {
		t.Fatalf("ExtractToJSON() failed: %v", err)
	}
	out := string(data)
	for _, want := range []string{`"title":"JSON Fields"`, `"published_time":"2026-10-25T08:00:00Z"`, `"confidence"`, `"extraction_method":"article"`} {
		if !strings.Contains(out, want) {
			t.Errorf("JSON output missing %s:\n%s", want, out)
		}
	}
	// Zero/empty metadata must be omitted, not serialized as zero values.
	if strings.Contains(out, "0001-01-01") || strings.Contains(out, `"author":""`) {
		t.Errorf("JSON output serializes empty metadata:\n%s", out)
	}
}

// ---------------------------------------------------------------------------
// <title> site-name suffix strip (from title_strip_site_name_regression_test.go)
// ---------------------------------------------------------------------------

// TestTitleStripsSiteName table-drives the <title> site-name suffix strip and
// its keep/reject arms (absorbing the former TestTitleKeepsLongSeparatorParts,
// TestTitleMixedSeparatorsPickRightmostSplit, TestTitleKeepsPlainTitle, and
// TestTitleSeparatorEmptySidesRejectsStrip): a "title - site" pair is split at
// the rightmost viable separator; over-cap tails, plain titles, and
// empty-sided separators keep the title whole (whitespace trim aside).
func TestTitleStripsSiteName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		title string
		want  string
	}{
		{"hyphen separator", "My Article Title - Example News", "My Article Title"},
		{"pipe separator", "Quarterly Results | Acme Corp", "Quarterly Results"},
		{"middot separator", "A Guide to Go · Developer Blog", "A Guide to Go"},
		{"en dash separator", "Release Notes – Product Site", "Release Notes"},
		{"em dash separator", "Announcement — Company", "Announcement"},
		{
			// The tail after the separator is longer than the 30-char cap, so
			// this is a genuine two-part title, not "title + site name".
			name:  "long separator tail is not a site name",
			title: "An Extended Discussion of the Topic - With a Substantially Longer Second Part",
			want:  "An Extended Discussion of the Topic - With a Substantially Longer Second Part",
		},
		{
			// The first separator in list order (" - ") matches, but its tail
			// is a 19-char subtitle; " | " yields the short site-name tail —
			// the rightmost viable split wins.
			name:  "rightmost separator wins when first tail is a subtitle",
			title: "GDP Falls 0.3% - Q2 Report | Reuters",
			want:  "GDP Falls 0.3% - Q2 Report",
		},
		{"plain title without separator", "Simple Title", "Simple Title"},
		{"empty side before separator rejects strip", " - Example News", "- Example News"},
		{"empty side after separator rejects strip", "Example News - ", "Example News -"},
		{"separator only rejects strip", " - ", "-"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := extractFor(t, `<html><head><title>`+tc.title+`</title></head><body><article><p>content</p></article></body></html>`).Title
			if got != tc.want {
				t.Errorf("Title = %q, want %q", got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Extraction-confidence tiers (from confidence_test.go)
// ---------------------------------------------------------------------------
// TestExtractionConfidenceTiers table-drives the confidence tiers and their
// ExtractionMethod markers, consolidated from six former single-tier tests.
func TestExtractionConfidenceTiers(t *testing.T) {
	t.Parallel()

	confidentArticle := `<html><body><nav><a href="/">Home</a> <a href="/x">X</a></nav>
<article><h1>Confident Extraction</h1><p>` + longParagraph(600) + `</p></article>
<footer>Copyright</footer></body></html>`
	subscribingArticle := `<html><body><article><h1>Normal Article</h1><p>` + longParagraph(800) + `</p><p>Readers can subscribe to continue reading coverage like this in our weekly edition.</p></article></body></html>`

	tests := []struct {
		name       string
		fixture    string
		wantMethod string
		wantConf   float64
	}{
		{
			name:       "full article",
			fixture:    confidentArticle,
			wantMethod: "article",
			wantConf:   1.0,
		},
		{
			// A body that clears the 50-char floor but not confidentTextChars
			// lands in the mid tier (row folded in from the former
			// TestConfidenceListingWithoutBoilerplate; the listing half of
			// that test duplicated TestListingDetection's fixture).
			name:       "mid-length article",
			fixture:    `<html><body><article><h1>Short Note</h1><p>` + strings.Repeat("A short body sentence. ", 4) + `</p></article></body></html>`,
			wantMethod: "article",
			wantConf:   0.6,
		},
		{
			// Nothing scores above zero (no headings, one tiny paragraph),
			// so extraction falls back to <body> with very little text.
			name:       "body fallback with short text",
			fixture:    `<html><body><p>Hello</p></body></html>`,
			wantMethod: "body",
			wantConf:   0.2,
		},
		{
			name:       "paywall boilerplate",
			fixture:    `<html><body><div class="metered"><p>Subscribe to continue reading this article. Subscribe for full access.</p></div></body></html>`,
			wantMethod: "",
			wantConf:   0.4,
		},
		{
			name:       "consent-wall boilerplate",
			fixture:    `<html><body><div class="gate"><p>We use cookies and similar technologies to personalize content. Accept to continue.</p></div></body></html>`,
			wantMethod: "",
			wantConf:   0.4,
		},
		{
			// A long, genuine article whose body merely mentions subscribing
			// must not be downgraded: the paywall tier applies only to short
			// extractions.
			name:       "long article mentioning subscribing unaffected",
			fixture:    subscribingArticle,
			wantMethod: "article",
			wantConf:   1.0,
		},
		{
			name:       "empty extraction",
			fixture:    `<html><body></body></html>`,
			wantMethod: "",
			wantConf:   0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := extractFor(t, tc.fixture)
			if tc.wantMethod != "" && result.ExtractionMethod != tc.wantMethod {
				t.Errorf("ExtractionMethod = %q, want %q", result.ExtractionMethod, tc.wantMethod)
			}
			if result.Confidence != tc.wantConf {
				t.Errorf("Confidence = %v, want %v", result.Confidence, tc.wantConf)
			}
		})
	}
}

// Heading markers and reading time (from p3_features_test.go)
// ---------------------------------------------------------------------------

func TestHeadingMarkersInText(t *testing.T) {
	t.Parallel()

	result := extractFor(t, `<html><body><article>
<h1>Top Title</h1>
<p>Intro paragraph.</p>
<h3>Subsection</h3>
<p>Subsection body.</p>
</article></body></html>`)

	if !strings.Contains(result.Text, "# Top Title") {
		t.Errorf("h1 marker missing:\n%q", result.Text)
	}
	if !strings.Contains(result.Text, "### Subsection") {
		t.Errorf("h3 marker missing:\n%q", result.Text)
	}
	// The ATX markers must not inflate WordCount.
	if result.WordCount != 7 { // Top Title Intro paragraph. Subsection Subsection body.
		t.Errorf("WordCount = %d, want 7 (heading markers are not words)", result.WordCount)
	}
}

func TestReadingTimeUsesCJKRate(t *testing.T) {
	t.Parallel()

	// 660 CJK characters in the paragraph plus 4 in the h1, at 350 chars/min;
	// the old single rate (200 words/min for the same 664 "words") would
	// overestimate the time by 75%.
	cjkParagraph := strings.Repeat("经济增长平稳", 100) // 600 chars
	cjkParagraph += strings.Repeat("政策持续发力", 10)  // +60 chars

	result := extractFor(t, `<html><body><article><h1>经济数据</h1><p>`+cjkParagraph+`</p></article></body></html>`)

	if result.WordCount != 664 { // 660 CJK paragraph chars + h1 经济数据 (4)
		t.Fatalf("WordCount = %d, want 664", result.WordCount)
	}
	want := time.Duration(664 * int(time.Minute) / 350)
	tolerance := 10 * time.Second
	if d := result.ReadingTime - want; d < -tolerance || d > tolerance {
		t.Errorf("ReadingTime = %v, want ≈ %v (664 CJK chars at 350 chars/min)", result.ReadingTime, want)
	}
}

// ============================================================================
// Article Hiding & Title-Ladder Regressions (merged from regressions_test.go, D-002)
// ============================================================================

func TestHiddenByStyleImportant(t *testing.T) {
	t.Parallel()

	p, err := html.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	res, err := p.Extract([]byte(`<html><body><main>
<p>Visible article text.</p>
<div style="display:none !important">HIDDEN_BY_DISPLAY</div>
<div style="visibility:hidden!important">HIDDEN_BY_VISIBILITY</div>
<div style="display: none">HIDDEN_PLAIN</div>
</main></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"HIDDEN_BY_DISPLAY", "HIDDEN_BY_VISIBILITY", "HIDDEN_PLAIN"} {
		if strings.Contains(res.Text, secret) {
			t.Errorf("hidden content leaked into Text: %q", res.Text)
		}
	}
	if !strings.Contains(res.Text, "Visible article text.") {
		t.Errorf("visible content lost: %q", res.Text)
	}
}

func TestTitleFallbackPrefersFirstHeading(t *testing.T) {
	t.Parallel()

	p, err := html.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// Empty <title> (no text) forces the h1 fallback; the FIRST h1 must win.
	res, err := p.Extract([]byte(`<html><head><title></title></head><body>
<h1>First heading</h1><p>para</p><h1>Second heading</h1>
</body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "First heading" {
		t.Errorf("Title = %q, want %q (first h1)", res.Title, "First heading")
	}

	// No <title> at all and no h1: the first h2 wins.
	res2, err := p.Extract([]byte(`<html><body><h2>Early</h2><p>p</p><h2>Late</h2></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Title != "Early" {
		t.Errorf("Title = %q, want %q (first h2)", res2.Title, "Early")
	}
}

// ---------------------------------------------------------------------------
// Confidence & Published-Time Boundary Rows
// ---------------------------------------------------------------------------

// TestPublishedTimeUnparseableIsZero pins the layout-exhaustion fallback: a
// metadata timestamp matching no known layout leaves PublishedTime at the
// zero time instead of inventing a parse.
func TestPublishedTimeUnparseableIsZero(t *testing.T) {
	t.Parallel()

	result := extractFor(t, `<html><head>
<meta property="article:published_time" content="definitely not a timestamp">
</head><body><article><h1>t</h1><p>Body copy long enough for the article scorer to pick this article element.</p></article></body></html>`)
	if !result.PublishedTime.IsZero() {
		t.Errorf("PublishedTime = %v, want zero for unparseable metadata timestamp", result.PublishedTime)
	}
}

// TestCustomScorerNilHandling tests custom scorer edge cases.
func TestCustomScorerNilHandling(t *testing.T) {
	t.Parallel()

	t.Run("nil scorer uses default", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.Scorer = nil
		p, err := html.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		result, err := p.Extract([]byte(`<html><body><p>Test</p></body></html>`))
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if result.Text == "" {
			t.Error("Expected text extraction with nil scorer")
		}
	})

	t.Run("custom scorer implementation", func(t *testing.T) {
		// Custom scorer that boosts article scores
		cfg := html.DefaultConfig()
		cfg.Scorer = &testScorer{scoreCalled: new(bool)}
		p, err := html.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><article><p>Test content</p></article></body></html>`
		_, _ = p.Extract([]byte(htmlContent))

		// Custom scorer should have been called
		if !*cfg.Scorer.(*testScorer).scoreCalled {
			t.Error("Expected custom scorer to be called")
		}
	})
}

// testScorer is a simple test implementation of the Scorer interface.
type testScorer struct {
	scoreCalled *bool
}

func (s *testScorer) Score(node html.ContentNode) int {
	*s.scoreCalled = true
	if node.Type() == "article" {
		return 200
	}
	return 100
}

func (s *testScorer) ShouldRemove(node html.ContentNode) bool {
	return false
}
