// hardening_internal_test.go pins the internal-package hardening fixes from the full
// security audit: the <ol> ordinal cache, the empty-paragraph scoring gate and bonus
// cap, word-boundary whitespace, meta-charset attribute tokenization,
// undeclared-CJK arbitration, the sample-derived utf-8 fallback, the fullwidth
// data: gate, and the pool/TTL fixes. (The hidden-style bypass spellings and
// the charset-alias rows moved into scoring_test.go's TestIsHiddenByStyle and
// encoding_test.go's TestNormalizeCharset during test-suite consolidation.)

package internal

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	stdxhtml "golang.org/x/net/html"
)

// ---------------------------------------------------------------------------
// <ol> ordinal cache (quadratic prefix pass)
// ---------------------------------------------------------------------------

// TestBlockListPrefixOrdinalCacheLinear pins listOrdinalCache: prefixes for a long
// list must cost one scan per list, not one scan per item (k(k-1)/2 element visits
// measured ~10-25s of CPU per MB of hostile <ol> input).
func TestBlockListPrefixOrdinalCacheLinear(t *testing.T) {
	t.Parallel()

	const items = 50000
	var sb strings.Builder
	sb.WriteString("<html><body><ol>")
	for i := 0; i < items; i++ {
		sb.WriteString("<li>item</li>")
	}
	sb.WriteString("</ol></body></html>")
	doc, err := stdxhtml.Parse(strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}

	cache := newListOrdinalCache()
	var first, last string
	walkCount := 0
	WalkNodes(doc, func(n *stdxhtml.Node) bool {
		if n.Type != stdxhtml.ElementNode || n.Data != "li" {
			return true
		}
		walkCount++
		prefix := blockListPrefix(n, cache)
		if first == "" {
			first = prefix
		}
		last = prefix
		return true
	})
	if walkCount != items {
		t.Fatalf("visited %d <li>, want %d", walkCount, items)
	}
	if first != "1. " {
		t.Errorf("first prefix = %q, want %q", first, "1. ")
	}
	if last != strconv.Itoa(items)+". " {
		t.Errorf("last prefix = %q, want %q", last, strconv.Itoa(items)+". ")
	}

	// Mechanical linearity pin: the FIRST request must warm the WHOLE list into the
	// cache (one O(k) walk), not just the prefix up to the requested item. An
	// abort-at-node revision made every later request re-walk the prefix — k² map
	// visits overall, the exact quadratic this cache exists to remove — while all
	// correctness assertions still passed; this assertion catches that shape
	// deterministically, without timing.
	cache2 := newListOrdinalCache()
	var firstNode *stdxhtml.Node
	WalkNodes(doc, func(n *stdxhtml.Node) bool {
		if n.Type == stdxhtml.ElementNode && n.Data == "li" && firstNode == nil {
			firstNode = n
			return false
		}
		return true
	})
	if got := blockListPrefix(firstNode, cache2); got != "1. " {
		t.Errorf("first prefix = %q, want %q", got, "1. ")
	}
	if len(cache2.ordinals) != items {
		t.Errorf("cache warmed %d ordinals after the first request, want %d (abort-at-node reintroduces the quadratic)", len(cache2.ordinals), items)
	}

	// Uncached fallback agrees (standalone/test path).
	if got := blockListPrefix(nil, nil); got != "" {
		t.Errorf("blockListPrefix(nil, nil) = %q, want empty", got)
	}
}

// TestListOrdinalBrowserSemantics pins the list-scoped ordinal: a <li> inside a wrapper
// element still occupies its place in the list's document-order sequence (1,2,3,4 —
// what a browser's list-item counter shows), not a parent-local renumbering. A nested
// list's items belong to the NESTED list's counter and must not consume — or be counted
// into — the outer list's sequence.
func TestListOrdinalBrowserSemantics(t *testing.T) {
	t.Parallel()

	doc, err := stdxhtml.Parse(strings.NewReader(
		`<html><body><ol><li>one</li><div><li>two</li><li>three</li></div><li>four</li></ol></body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	cache := newListOrdinalCache()
	WalkNodes(doc, func(n *stdxhtml.Node) bool {
		if n.Type == stdxhtml.ElementNode && n.Data == "li" {
			got = append(got, blockListPrefix(n, cache))
		}
		return true
	})
	want := []string{"1. ", "2. ", "3. ", "4. "}
	if len(got) != len(want) {
		t.Fatalf("prefixes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("li %d prefix = %q, want %q (browser list-counter semantics)", i+1, got[i], want[i])
		}
	}

	// Nested list: outer items count only outer lis; nested items count from 1 again
	// (browser rendering: "1. a" / "1. b" / "2. c").
	doc2, err := stdxhtml.Parse(strings.NewReader(
		`<html><body><ol><li>a<ul><li>b</li></ul></li><li>c</li></ol></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	var got2 []string
	cache2 := newListOrdinalCache()
	WalkNodes(doc2, func(n *stdxhtml.Node) bool {
		if n.Type == stdxhtml.ElementNode && n.Data == "li" {
			got2 = append(got2, blockListPrefix(n, cache2))
		}
		return true
	})
	want2 := []string{"1. ", "  - ", "2. "}
	if len(got2) != len(want2) {
		t.Fatalf("nested prefixes = %v, want %v", got2, want2)
	}
	for i := range want2 {
		if got2[i] != want2[i] {
			t.Errorf("nested li %d prefix = %q, want %q", i+1, got2[i], want2[i])
		}
	}
}

// TestCollectContentMetricsAnchorWrappedRoot pins the root-ancestor link accounting:
// an anchor-wrapped candidate (valid HTML5, the card-grid shape) must keep its text
// counted as link text — the old parent-chain walk saw the <a> above the fold root,
// and isListingContainer consumes that ratio.
func TestCollectContentMetricsAnchorWrappedRoot(t *testing.T) {
	t.Parallel()

	doc, err := stdxhtml.Parse(strings.NewReader(
		`<html><body><div class="grid"><a href="https://e.com/1"><article>Long enough card body text for the ratio</article></a><a href="https://e.com/2"><article>Second card body text also long enough here</article></a><a href="https://e.com/3"><article>Third card body text likewise long enough</article></a></div></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	var article *stdxhtml.Node
	WalkNodes(doc, func(n *stdxhtml.Node) bool {
		if n.Type == stdxhtml.ElementNode && n.Data == "article" && article == nil {
			article = n
			return false
		}
		return true
	})
	if article == nil {
		t.Fatal("no article found")
	}
	m := collectContentMetrics(article)
	if m.textLength == 0 || m.linkTextLength != m.textLength {
		t.Errorf("anchor-wrapped root metrics = %+v, want linkTextLength == textLength (ancestor <a> counted)", m)
	}
}

// ---------------------------------------------------------------------------
// Paragraph gate and bonus cap
// ---------------------------------------------------------------------------

// TestCollectContentMetricsEmptyParagraphGate pins the gate: an empty <p> (the
// parser auto-closes them, ~4 input bytes each) must not count toward the paragraph
// bonus, or millions of them hijack node selection.
func TestCollectContentMetricsEmptyParagraphGate(t *testing.T) {
	t.Parallel()

	parse := func(body string) *stdxhtml.Node {
		doc, err := stdxhtml.Parse(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}

	empty := collectContentMetrics(parse("<div><p></p><p></p><p></p></div>"))
	if empty.paragraphCount != 0 {
		t.Errorf("empty <p> count = %d, want 0", empty.paragraphCount)
	}

	filled := collectContentMetrics(parse("<div><p>a</p><p>b</p><p>c</p></div>"))
	if filled.paragraphCount != 3 {
		t.Errorf("text-bearing <p> count = %d, want 3", filled.paragraphCount)
	}

	// A <p> whose subtree carries text (nested inline) counts.
	nested := collectContentMetrics(parse("<div><p><span>text</span></p></div>"))
	if nested.paragraphCount != 1 {
		t.Errorf("nested-text <p> count = %d, want 1", nested.paragraphCount)
	}
}

// TestApplyScoringRulesParagraphBonusCap pins maxCountedParagraphs: the bonus is
// capped, so millions of (text-bearing) paragraphs cannot drive the score past 10⁹
// and hijack selection.
func TestApplyScoringRulesParagraphBonusCap(t *testing.T) {
	t.Parallel()

	scorer := getDefaultScorer()
	doc, err := stdxhtml.Parse(strings.NewReader("<html><body><div class=\"article-body\">x</div></body></html>"))
	if err != nil {
		t.Fatal(err)
	}
	var div *stdxhtml.Node
	WalkNodes(doc, func(n *stdxhtml.Node) bool {
		if n.Type == stdxhtml.ElementNode && n.Data == "div" && div == nil {
			div = n
			return false
		}
		return true
	})

	m := contentMetrics{paragraphCount: 1000000, textLength: 100, blockCount: 10}
	score := scorer.applyScoringRules(div, m)
	if score > 5000+150*maxCountedParagraphs+500 {
		t.Errorf("score = %d, exceeds the capped paragraph bonus bound", score)
	}
}

// ---------------------------------------------------------------------------
// Word-boundary whitespace
// ---------------------------------------------------------------------------

// TestHasWordBoundaryHTML5Whitespace pins the HTML5 class-token separators: a
// class attribute pretty-printed across lines is two tokens to every browser, and
// the boundary scans must see the LF/CR/FF separators.
func TestHasWordBoundaryHTML5Whitespace(t *testing.T) {
	t.Parallel()

	cases := []struct{ class, pattern string }{
		{"ad\nbanner", "ad"},
		{"ad\rbanner", "banner"},
		{"menu\flinks", "menu"},
		{"menu\tlinks", "links"},
	}
	for _, tc := range cases {
		if !hasWordBoundary(tc.class, tc.pattern) {
			t.Errorf("hasWordBoundary(%q, %q) = false, want true (HTML5 whitespace is a token separator)", tc.class, tc.pattern)
		}
	}
	if hasWordBoundary("advertising", "ad") {
		t.Error("hasWordBoundary inside a word must stay false")
	}
}

// ---------------------------------------------------------------------------
// Meta-charset attribute tokenization
// ---------------------------------------------------------------------------

// TestExtractCharsetFromMetaTagHijackRejected pins the WHATWG prescan fidelity:
// "charset" is honored only as a standalone attribute or inside the content= of
// http-equiv=Content-Type — not anywhere in the tag span.
func TestExtractCharsetFromMetaTagHijackRejected(t *testing.T) {
	t.Parallel()

	rejected := []string{
		`<meta name="description" content="charset=big5 test">`,          // inside another value
		`<meta data-charset="big5">`,                                     // inside a name
		`<meta http-equiv="X-Custom" content="text/html; charset=big5">`, // wrong http-equiv
		`<p title="charset=big5">`,                                       // not even a meta tag
	}
	for _, tag := range rejected {
		if got := extractCharsetFromMetaTag([]byte(tag)); got != "" {
			t.Errorf("extractCharsetFromMetaTag(%q) = %q, want empty (hijack rejected)", tag, got)
		}
	}

	accepted := []struct{ tag, want string }{
		{`<meta charset="gbk">`, "gbk"},
		{`<meta charset = "gbk">`, "gbk"},
		// Interpreted string: a real form feed inside the attribute word (\f terminates
		// the name per the HTML5 tokenizer, so the parser reads charset="gbk").
		{"<meta charset\f=\"gbk\">", "gbk"},
		{`<meta http-equiv="Content-Type" content="text/html; charset=windows-1251">`, "windows-1251"},
		{`<meta content="text/html; charset=shift_jis" http-equiv="Content-Type">`, "shift_jis"},
	}
	for _, tc := range accepted {
		if got := extractCharsetFromMetaTag([]byte(tc.tag)); got != tc.want {
			t.Errorf("extractCharsetFromMetaTag(%q) = %q, want %q", tc.tag, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Undeclared legacy double-byte arbitration + fallback
// ---------------------------------------------------------------------------

// TestUndeclaredGBKDetectionArbitration pins the default-verdict fix: an undeclared GBK
// document must arbitrate to a double-byte CJK charset instead of coming back as
// windows-1252 mojibake with a nil error.
func TestUndeclaredGBKDetectionArbitration(t *testing.T) {
	t.Parallel()

	// "你好世界，这是一个测试文档。" in GBK: dense double-byte text, no declaration.
	gbkText := []byte{
		0xC4, 0xE3, 0xBA, 0xC3, 0xCA, 0xC0, 0xBD, 0xE7, 0xA3, 0xAC,
		0xD5, 0xE2, 0xCA, 0xC7, 0xD2, 0xBB, 0xB8, 0xF6, 0xB2, 0xE2,
		0xCA, 0xD4, 0xCE, 0xC4, 0xB5, 0xB5, 0xA1, 0xA3,
	}
	ed := NewEncodingDetector()
	match := ed.DetectCharsetSmart(gbkText)
	switch match.Charset {
	case "gbk", "gb18030":
	default:
		t.Errorf("undeclared GBK detected as %q (confidence %d), want a double-byte CJK charset", match.Charset, match.Confidence)
	}

	// The declared form still wins immediately.
	declared := append([]byte("<html><head><meta charset=\"gbk\"></head><body>"), gbkText...)
	if got := ed.DetectCharset(declared); got != "gbk" {
		t.Errorf("declared GBK = %q, want gbk", got)
	}

	// Decoding round-trips.
	converted, charset, err := ed.DetectAndConvert(gbkText)
	if err != nil {
		t.Fatal(err)
	}
	if charset != match.Charset {
		t.Errorf("DetectAndConvert charset = %q, want %q", charset, match.Charset)
	}
	if !strings.Contains(string(converted), "你好") {
		t.Errorf("converted text %q lost 你好", converted)
	}
}

// TestCharsetAliasWHATWGLabels was removed: all its rows (cp936/ms936/936/
// gb_2312/csiso58gb231280/ms932/windows-31j/iso-8859-11/ibm866/cp866 and
// their servable-encoding assertions) were merged into encoding_test.go's
// TestNormalizeCharset.

// TestUnsupportedDeclaredCharsetIgnored pins the servability gate: a declared name
// no encoding can serve is ignored (the scan falls through) instead of becoming a
// verdict that hard-fails conversion.
func TestUnsupportedDeclaredCharsetIgnored(t *testing.T) {
	t.Parallel()

	ed := NewEncodingDetector()
	data := []byte("<html><head><meta charset=\"bogus-xyz-123\"></head><body><p>caf\xE9</p></body></html>")
	got := ed.DetectCharset(data)
	if getEncoding(normalizeCharset(got)) == nil {
		t.Errorf("DetectCharset honored an unservable declaration: %q", got)
	}
	if got != "windows-1252" {
		t.Errorf("DetectCharset = %q, want the windows-1252 default after ignoring the bogus declaration", got)
	}
}

// TestSampleDerivedUTF8FallsBackToLegacy pins the auto-utf-8 fallback: a long ASCII
// head followed by a legacy-encoded body must decode as the legacy default instead of
// failing the extraction with "declared charset utf-8 but data is not valid UTF-8".
func TestSampleDerivedUTF8FallsBackToLegacy(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	sb.WriteString("<html><head><title>plain ascii head</title></head><body><p>")
	for i := 0; i < 3000; i++ { // ~21KB pure-ASCII head: beyond the 1KB sample and the 10KB scoring sample
		sb.WriteString("filler text line\n")
	}
	sb.WriteString("</p><p>caf\xE9 r\xE9sum\xE9 legacy tail</p></body></html>")
	data := []byte(sb.String())

	ed := NewEncodingDetector()
	converted, charset, err := ed.DetectAndConvert(data)
	if err != nil {
		t.Fatalf("legacy tail after ASCII head must not hard-fail: %v", err)
	}
	if charset != "windows-1252" {
		t.Errorf("charset = %q, want windows-1252 fallback", charset)
	}
	if !strings.Contains(string(converted), "café") {
		t.Errorf("legacy tail decoded wrong: %q", tailOf(converted))
	}

	// A DECLARED utf-8 keeps the strict error (lying <meta>): the declaration's sample
	// must look valid (early CJK, so the declared branch fires) while the tail is invalid,
	// and the data must be untolerable.
	var dsb strings.Builder
	dsb.WriteString("<html><head><meta charset=\"utf-8\"></head><body><p>世界</p><p>")
	for i := 0; i < 1200; i++ {
		dsb.WriteString("filler line\n")
	}
	dsb.WriteString("</p><p>caf\xE9 tail</p></body></html>")
	converted, cs, err := ed.DetectAndConvert([]byte(dsb.String()))
	if err == nil {
		t.Errorf("declared utf-8 on invalid data must error, got %q (%s)", tailOf(converted), cs)
	}
}

func tailOf(b []byte) string {
	if len(b) > 80 {
		return string(b[len(b)-80:])
	}
	return string(b)
}

// ---------------------------------------------------------------------------
// Sanitizer gates
// ---------------------------------------------------------------------------

// TestFullwidthDataURLBlocked pins the pipeline fold: a fullwidth ＤＡＴＡ: prefix used
// to skip the data-URL size/whitelist gates entirely while the same spelling of
// javascript: was blocked.
func TestFullwidthDataURLBlocked(t *testing.T) {
	t.Parallel()

	cases := []string{
		`<img src="ＤＡＴＡ:text/html,<script>alert(1)</script>">`,
		`<a href="ＤＡＴＡ:image/svg+xml,<svg onload=alert(1)>">x</a>`,
	}
	for _, in := range cases {
		out := SanitizeHTML(in)
		if strings.Contains(out, "src=") || strings.Contains(out, "href=") {
			t.Errorf("fullwidth data URL survived sanitization: %q -> %q", in, out)
		}
	}
}

// TestStyleValueBackslashDropped pins the fail-closed rule: a style value carrying
// CSS escapes ("\65xpression(alert(1))") contains none of the literal blocklist
// substrings, so a backslash anywhere in the value drops the attribute.
func TestStyleValueBackslashDropped(t *testing.T) {
	t.Parallel()

	out := SanitizeHTML(`<div style="\65 xpression(alert(1))">x</div>`)
	if strings.Contains(out, "expression") || strings.Contains(out, `\65`) {
		t.Errorf("escape-spelled CSS survived sanitization: %q", out)
	}
	if strings.Contains(out, "style=") {
		t.Errorf("style attribute with a backslash must be dropped: %q", out)
	}
}

// ---------------------------------------------------------------------------
// Pool and TTL fixes
// ---------------------------------------------------------------------------

// TestSlicePoolPutClearsReferences pins the reference clear: stale string-carrying
// elements must not stay pinned in the pool's backing array after Put.
func TestSlicePoolPutClearsReferences(t *testing.T) {
	t.Parallel()

	type scratch struct {
		url string
		alt string
	}

	pool := NewSlicePool[scratch](4)
	s := pool.Get()
	*s = append(*s, scratch{url: "https://secret.example/leak.png", alt: "secret"})
	pool.Put(s)

	s2 := pool.Get()
	backing := (*s2)[:cap(*s2)]
	if len(backing) == 0 || backing[0].url != "" {
		t.Errorf("pooled backing array retains stale references: %+v", backing[:min(1, len(backing))])
	}
	pool.Put(s2)
}

// TestExpiresAtFromOverflowGuard pins the TTL overflow guard: a huge ttl must clamp
// to MaxInt64 instead of wrapping negative (negative expiry read as never-expiring).
func TestExpiresAtFromOverflowGuard(t *testing.T) {
	t.Parallel()

	now := time.Now().UnixNano()
	// 1<<62 nanoseconds (~146 years) stays inside int64 for a present-day now:
	// it exercises the plain now+ttl path, not the clamp.
	if got := expiresAtFrom(now, time.Duration(1)<<62); got <= now {
		t.Errorf("expiresAtFrom with a huge ttl = %d, want clamped above now", got)
	}
	// The clamp branch itself: time.Duration's maximum (~292 years) overflows
	// now+ttl for any positive now, so the guard must return MaxInt64 —
	// wrapping would produce a negative expiry, read as never-expiring.
	if got := expiresAtFrom(now, time.Duration(math.MaxInt64)); got != math.MaxInt64 {
		t.Errorf("expiresAtFrom with the maximum ttl = %d, want math.MaxInt64", got)
	}
	if got := expiresAtFrom(now, time.Minute); got != now+int64(time.Minute) {
		t.Errorf("expiresAtFrom with a normal ttl = %d, want now+ttl", got)
	}
}
