// hardening_internal_test.go pins the production-hardening fixes from the full security audit:
// quadratic passes made linear (stripLinkTokens, image lookup, section merge), the
// batch zero-worker deadlock, detected-base classification and trimming, the
// CanonicalURL scheme gate, and the table render-width caps.

package html

import (
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Quadratic passes made linear
// ---------------------------------------------------------------------------

// TestReaderStripLinkTokensLinearOnUnmatchedTokens pins the noEndTagFrom floor in
// stripLinkTokens: page text dense with unmatched "[LINK:n]" markers (no [/LINK]
// anywhere) must not rescan the whole tail per marker. The quadratic form spent
// ~31s of CPU per MB (the formatInlineLinks sibling measurement); if the floor is
// removed this test effectively hangs the suite instead of failing fast.
func TestReaderStripLinkTokensLinearOnUnmatchedTokens(t *testing.T) {
	t.Parallel()

	const markers = 300000
	var sb strings.Builder
	sb.Grow(markers * 12)
	for i := 0; i < markers; i++ {
		sb.WriteString("[LINK:1]")
	}
	text := sb.String()

	got := stripLinkTokens(text)
	if got != text {
		t.Errorf("unmatched markers must pass through verbatim, got %d bytes for %d in", len(got), len(text))
	}

	// Paired tokens still resolve: label kept, marker removed.
	if got := stripLinkTokens("a[LINK:2]label[/LINK]b"); got != "alabelb" {
		t.Errorf("paired tokens = %q, want %q", got, "alabelb")
	}
	// Multiple pairs resolve in order (the floor must not swallow later matches).
	if got := stripLinkTokens("a[LINK:1]x[/LINK]b[LINK:2]y[/LINK]c"); got != "axbyc" {
		t.Errorf("multiple pairs = %q, want %q", got, "axbyc")
	}
	// Greedy pairing semantics are unchanged: an opener pairs with the FIRST closer
	// after it, so an intervening well-formed opener is label text (original behavior).
	if got := stripLinkTokens("[LINK:1]u[LINK:2]v[/LINK]"); got != "u[LINK:2]v" {
		t.Errorf("greedy pairing = %q, want %q", got, "u[LINK:2]v")
	}
}

// TestImageTokenSpamFormattingLinear pins the binary position lookup: a page dense
// with out-of-range [IMAGE:n] tokens must pay O(log n) per token against the image
// list, not a full linear scan per token (500K tokens x 900K images was quadratic CPU).
func TestImageTokenSpamFormattingLinear(t *testing.T) {
	t.Parallel()

	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	images := make([]ImageInfo, 1000)
	for i := range images {
		images[i] = ImageInfo{Position: i + 1, URL: "https://e.com/x.png", Alt: "x"}
	}
	const tokens = 20000
	var sb strings.Builder
	sb.Grow(tokens * 16)
	for i := 0; i < tokens; i++ {
		sb.WriteString("[IMAGE:999999999]")
	}
	text := sb.String()

	got := p.formatInlineImages(text, images, FormatMarkdown)
	if got != text {
		t.Errorf("unresolvable tokens must pass through verbatim")
	}
	// In-range positions still format.
	if got := p.formatInlineImages("[IMAGE:1]", images, FormatMarkdown); !strings.Contains(got, "](https://e.com/x.png)") {
		t.Errorf("in-range token formatted = %q", got)
	}
}

// TestMergeAdjacentSectionsLinear pins the builder-based merge: thousands of adjacent
// same-kind sections must not re-copy accumulated text per merge (the += form was
// O(total x sections) — a memcpy amplifier on hostile input).
func TestMergeAdjacentSectionsLinear(t *testing.T) {
	t.Parallel()

	const sections = 30000
	secs := make([]PageSection, sections)
	for i := range secs {
		secs[i] = PageSection{Kind: SectionMain, Text: strings.Repeat("x", 50), PlainText: strings.Repeat("y", 50), WordCount: 1}
	}
	got := mergeAdjacentSections(secs)
	if len(got) != 1 {
		t.Fatalf("merged %d sections into %d, want 1", sections, len(got))
	}
	if got[0].WordCount != sections {
		t.Errorf("WordCount = %d, want %d", got[0].WordCount, sections)
	}
	if n := strings.Count(got[0].Text, "\n\n"); n != sections-1 {
		t.Errorf("separator count = %d, want %d", n, sections-1)
	}
	if n := strings.Count(got[0].PlainText, "\n\n"); n != sections-1 {
		t.Errorf("PlainText separator count = %d, want %d", n, sections-1)
	}
	if strings.Count(got[0].Text, "x") != sections*50 {
		t.Errorf("text content lost: %d x's, want %d", strings.Count(got[0].Text, "x"), sections*50)
	}
}

// ---------------------------------------------------------------------------
// Batch zero-worker clamp
// ---------------------------------------------------------------------------

// TestExtractBatchZeroWorkerPoolSizeDoesNotDeadlock pins the clamp on a hand-built
// config: WorkerPoolSize == 0 made the acquire select block forever (unbuffered
// channel, workers spawn only after acquire) instead of panicking into the recover
// backstop — a silent deadlock.
func TestExtractBatchZeroWorkerPoolSizeDoesNotDeadlock(t *testing.T) {
	t.Parallel()

	p := &Processor{config: &Config{WorkerPoolSize: 0}}
	done := make(chan *BatchResult, 1)
	go func() {
		done <- p.ExtractBatch([][]byte{[]byte("<p>x</p>")})
	}()

	select {
	case br := <-done:
		if br == nil {
			t.Fatal("nil BatchResult")
		}
		if len(br.Results) != 1 {
			t.Fatalf("results = %d, want 1", len(br.Results))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ExtractBatch with WorkerPoolSize=0 deadlocked")
	}
}

// ---------------------------------------------------------------------------
// Detected base: trimming, absolute-only, and resolved-form classification
// ---------------------------------------------------------------------------

// TestBaseHijackCannotSlipPastExternalFilter pins the resolved-form classification:
// with a DETECTED attacker base, a relative href classified "internal" on its raw
// form must not slip past IncludeExternalLinks=false as an absolute cross-origin URL.
func TestBaseHijackCannotSlipPastExternalFilter(t *testing.T) {
	t.Parallel()

	fixture := `<html><head><base href="https://evil.example/"></head><body><a href="/login">sign in</a></body></html>`

	tests := []struct {
		name            string
		includeExternal bool
		includeContent  bool
		want            []string // exact expected link URL list, in order
	}{
		{
			// The resolved cross-origin URL must not leak past the external
			// filter even though the raw href is same-origin-relative.
			name:            "external filter blocks resolved attacker URL",
			includeExternal: false,
			includeContent:  true,
			want:            nil,
		},
		{
			name:            "external inclusion resolves the attacker base",
			includeExternal: true,
			includeContent:  false,
			want:            []string{"https://evil.example/login"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := DefaultConfig()
			cfg.IncludeExternalLinks = tt.includeExternal
			cfg.IncludeContentLinks = tt.includeContent
			links, err := ExtractAllLinks([]byte(fixture), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(links) != len(tt.want) {
				t.Fatalf("%s: links = %v, want exactly %v", tt.name, links, tt.want)
			}
			for i, want := range tt.want {
				if links[i].URL != want {
					t.Errorf("%s: links[%d].URL = %q, want %q", tt.name, i, links[i].URL, want)
				}
			}
		})
	}
}

// TestRelativeBaseCandidateFallsThrough pins usableDetectedBase: a relative
// <base>/canonical/og:url declaration is not a usable base (resolving against it
// leaves every link still relative, breaking the absolute-URL contract) and must
// fall through the ladder to the next tier.
func TestRelativeBaseCandidateFallsThrough(t *testing.T) {
	t.Parallel()

	fixture := `<html><head><base href="/app/"><meta property="og:url" content="https://cdn.example.com/page/"></head><body><a href="img.png">x</a></body></html>`

	links, err := ExtractAllLinks([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	// The og:url tier wins (the relative base fell through) and normalizes to
	// scheme://host/, so the relative href resolves under the host root. Resolving
	// against the RELATIVE base would have produced the still-relative "/app/img.png".
	if len(links) != 1 || links[0].URL != "https://cdn.example.com/img.png" {
		t.Errorf("links = %v, want resolution against the og:url tier, not the relative base", links)
	}
}

// TestPaddedBaseCandidateTrimmed pins the whitespace trim: template padding around a
// base candidate used to defeat the scheme test and steer the value into the relative
// branch, garbling every URL resolved against it.
func TestPaddedBaseCandidateTrimmed(t *testing.T) {
	t.Parallel()

	fixture := `<html><head><meta property="og:url" content=" https://cdn.example.com/a/ "></head><body><a href="img.png">x</a></body></html>`

	links, err := ExtractAllLinks([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	// The base normalizes to scheme://host/ (first path slash), so the relative href
	// resolves under the host root — the point is the trim: an untrimmed candidate
	// fell into the relative branch and produced a garbled non-URL.
	if len(links) != 1 || links[0].URL != "https://cdn.example.com/img.png" {
		t.Errorf("links = %v, want trimmed og:url base resolution", links)
	}
}

// TestBaseCandidateControlByteRejected pins the detected-candidate byte-class gate in
// usableDetectedBase: og:url/canonical values are attribute contents that preserve
// interior LF/CR/tab, the scheme gate strips them only for its own comparison, and
// resolution composes the base raw into every URL it steers — a raw LF inside a
// Markdown destination terminates it for every conforming renderer. A candidate
// carrying a control byte must fall through the ladder like a rejected scheme.
func TestBaseCandidateControlByteRejected(t *testing.T) {
	t.Parallel()

	// No clean tier behind the rejected og:url: no usable base means the relative
	// href stays relative (pre-fix it resolved against the LF-bearing base and
	// inherited the raw byte).
	const fixture = `<html><head><meta property="og:url" content="https://cdn.example.com&#10;INJECTED/"></head><body><a href="img.png">x</a></body></html>`
	links, err := ExtractAllLinks([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].URL != "img.png" {
		t.Errorf("links = %v, want the relative href unresolved against the rejected LF-bearing base", links)
	}
	for _, l := range links {
		if strings.ContainsAny(l.URL, "\n\r\t\x00") || strings.Contains(l.URL, "INJECTED") {
			t.Errorf("control-byte base adopted: %v", links)
		}
	}

	// A rejected tier falls through to the next one, like the scheme gate: the bad
	// canonical is ignored and the clean og:url steers resolution.
	const fixtureFall = `<html><head><link rel="canonical" href="https://bad.example&#10;INJECTED/"><meta property="og:url" content="https://cdn.example.com/a/"></head><body><a href="img.png">x</a></body></html>`
	linksFall, err := ExtractAllLinks([]byte(fixtureFall))
	if err != nil {
		t.Fatal(err)
	}
	if len(linksFall) != 1 || linksFall[0].URL != "https://cdn.example.com/img.png" {
		t.Errorf("links = %v, want resolution against the clean fallback tier", linksFall)
	}

	// The reader path renders section links against the same base ladder: the
	// rejected candidate must leave no trace of the tainted value in any rendered
	// destination.
	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	r, err := p.ReadPage([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range r.Sections {
		if strings.Contains(s.Text, "INJECTED") {
			t.Errorf("control-byte base leaked into rendered section text:\n%s", s.Text)
		}
	}
}

// ---------------------------------------------------------------------------
// CanonicalURL scheme gate
// ---------------------------------------------------------------------------

// TestCanonicalURLSchemePolicy pins the metadata gate: attacker-chosen
// javascript:/data: values in og:url content or a canonical href must not reach the
// public Result.Metadata.CanonicalURL (the metadata pass runs pre-sanitization, and
// content= is not a URI attribute the sanitizer checks).
func TestCanonicalURLSchemePolicy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		fixture string
		want    string
	}{
		{
			name:    "og:url javascript blocked",
			fixture: `<html><head><meta property="og:url" content="javascript:alert(1)"></head><body><p>x</p></body></html>`,
			want:    "",
		},
		{
			name:    "canonical href javascript blocked",
			fixture: `<html><head><link rel="canonical" href="javascript:alert(1)"></head><body><p>x</p></body></html>`,
			want:    "",
		},
		{
			name:    "og:url data blocked",
			fixture: `<html><head><meta property="og:url" content="data:text/html,<script>alert(1)</script>"></head><body><p>x</p></body></html>`,
			want:    "",
		},
		{
			name:    "legitimate https canonical preserved",
			fixture: `<html><head><link rel="canonical" href="https://example.com/page"></head><body><p>x</p></body></html>`,
			want:    "https://example.com/page",
		},
		{
			// Interior control byte (LF via the &#10; entity): the same byte class
			// IsValidURL enforces on every collected URL gates the canonical value too —
			// the raw byte would reach Result.CanonicalURL and JSON consumers unescaped.
			name:    "canonical with interior LF blocked",
			fixture: `<html><head><link rel="canonical" href="https://example.com&#10;INJECTED"></head><body><p>x</p></body></html>`,
			want:    "",
		},
		{
			name:    "blocked canonical falls through to next tier",
			fixture: `<html><head><link rel="canonical" href="javascript:alert(1)"><meta property="og:url" content="https://fallback.example/"></head><body><p>x</p></body></html>`,
			want:    "https://fallback.example/",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result, err := Extract([]byte(tc.fixture))
			if err != nil {
				t.Fatal(err)
			}
			if result.CanonicalURL != tc.want {
				t.Errorf("CanonicalURL = %q, want %q", result.CanonicalURL, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Table render-width caps
// ---------------------------------------------------------------------------

// TestTableColumnCapBoundsOutput pins maxTableColumns: a hostile colspan-inflated row
// must not drive the rendered grid to maxExpandedCells columns — the padding of every
// short sibling row to that width measured 27KB of input at 2.18MB of output and
// ~424MB of allocation churn.
func TestTableColumnCapBoundsOutput(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	sb.WriteString("<table><tbody><tr>")
	for i := 0; i < 10000; i++ {
		sb.WriteString(`<td colspan="1">c</td>`)
	}
	sb.WriteString("</tr>")
	// Short rows: each would be padded out to the widest row's column count.
	for i := 0; i < 200; i++ {
		sb.WriteString("<tr><td>s</td></tr>")
	}
	sb.WriteString("</tbody></table>")

	result, err := Extract([]byte(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	// 1000-column cap: output stays two orders of magnitude under the uncapped shape.
	const bound = 4 * 1000 * 200 * 8 // generous: cols x rows x ~6 rendered bytes
	if len(result.Text) > bound {
		t.Errorf("table output = %d bytes, want <= %d (render-width cap not applied)", len(result.Text), bound)
	}
	if !strings.Contains(result.Text, "c") || !strings.Contains(result.Text, "s") {
		t.Error("table content lost")
	}
}

// ---------------------------------------------------------------------------
// File-size reporting clamp (32-bit)
// ---------------------------------------------------------------------------

// TestErrFileTooLargeReportsPositiveSize pins that the oversize *InputError never
// carries a non-positive size (int(size) wraps on 32-bit builds for >2GiB files).
func TestErrFileTooLargeReportsPositiveSize(t *testing.T) {
	t.Parallel()

	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	huge := int64(8) << 30 // 8 GiB
	ferr := p.errFileTooLarge(true, huge, "ExtractFromFile")
	if ferr == nil {
		t.Fatal("8GiB file must be rejected")
	}
	ie, ok := ferr.(*InputError)
	if !ok {
		t.Fatalf("error type = %T, want *InputError", ferr)
	}
	if ie.Size <= 0 {
		t.Errorf("InputError.Size = %d, want positive", ie.Size)
	}
}

// ---------------------------------------------------------------------------
// EscapeMarkdownHTMLChars (opt-in downstream-renderer de-fanging)
// ---------------------------------------------------------------------------

// TestEscapeMarkdownHTMLChars pins the opt-in escape: entity-decoded page text that
// reads as a literal HTML tag must reach Markdown output escaped when the flag is on,
// unchanged when off (byte-identical default), and untouched for HTML inline formats
// (those constructs are intentional raw HTML).
func TestEscapeMarkdownHTMLChars(t *testing.T) {
	t.Parallel()

	// The sanitizer removes the REAL element; the page then displays the escaped text
	// literally, which extraction carries into output as raw "<img …>" bytes.
	fixture := `<html><body><p>&lt;img src=x onerror=alert(1)&gt;</p><a href="https://e.com/a">link</a></body></html>`

	// Default: verbatim (byte-identical contract for existing consumers).
	result, err := Extract([]byte(fixture), MarkdownConfig())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "<img src=x onerror=alert(1)>") {
		t.Errorf("default output must stay verbatim: %q", result.Text)
	}

	// Flag on: the delimiters are escaped, text and links otherwise identical.
	cfg := MarkdownConfig()
	cfg.EscapeMarkdownHTMLChars = true
	escaped, err := Extract([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := "\\<img src=x onerror=alert(1)\\>\n\n[link](https://e.com/a)"
	if escaped.Text != want {
		t.Errorf("escaped output = %q, want %q", escaped.Text, want)
	}
	if !strings.Contains(escaped.Text, "](https://e.com/a)") {
		t.Errorf("markdown link construct damaged: %q", escaped.Text)
	}

	// HTML inline format: intentional raw HTML must survive untouched.
	cfgHTML := DefaultConfig()
	cfgHTML.EscapeMarkdownHTMLChars = true
	cfgHTML.InlineLinkFormat = FormatHTML
	htmlOut, err := Extract([]byte(fixture), cfgHTML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(htmlOut.Text, `<a href="https://e.com/a"`) {
		t.Errorf("HTML inline anchor escaped: %q", htmlOut.Text)
	}

	// Link-label backtick: CommonMark resolves code spans before links, so an unescaped
	// label backtick pairs with the next backtick in the paragraph — swallowing the link
	// construct and the text between into one code span. The link-label escaper must
	// carry the same escape set as the image-alt one.
	tick := `<html><body><a href="https://e.com/x">a ` + "`" + ` b</a> tail ` + "`" + ` end</body></html>`
	out, err := Extract([]byte(tick), MarkdownConfig())
	if err != nil {
		t.Fatal(err)
	}
	// Only the LABEL backtick is escaped (the escaper covers the construct's label);
	// the body-text backtick stays raw — with the label's escaped, it can no longer pair
	// into a code span that swallows the construct, so the link survives rendering.
	if strings.Count(out.Text, "\\`") != 1 {
		t.Errorf("label backtick not escaped: %q", out.Text)
	}
	if !strings.Contains(out.Text, "](https://e.com/x)") {
		t.Errorf("link construct destroyed: %q", out.Text)
	}
}

// TestProtocolRelativeDangerousBaseRejected pins the scheme gate on detected base
// candidates: a protocol-relative dangerous declaration ("//javascript:…") passes the
// IsExternalURL shape test and normalizes non-empty, but adopting it as the base made
// every resolved link carry the scheme prefix — output the library's own policy rejects.
func TestProtocolRelativeDangerousBaseRejected(t *testing.T) {
	t.Parallel()

	cases := []string{
		`<html><head><base href="//javascript:alert(1)"></head><body><a href="/page.html">x</a></body></html>`,
		`<html><head><link rel="canonical" href="//javascript:alert(1)"></head><body><a href="/page.html">x</a></body></html>`,
		`<html><head><meta property="og:url" content="//data:text/html,evil"></head><body><a href="/page.html">x</a></body></html>`,
	}
	for _, fixture := range cases {
		links, err := ExtractAllLinks([]byte(fixture))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range links {
			if strings.HasPrefix(l.URL, "//javascript:") || strings.HasPrefix(l.URL, "//data:") {
				t.Errorf("dangerous protocol-relative base adopted: %v (fixture %s)", links, fixture)
			}
		}
	}
}

// TestCallerBaseURLTrimmed pins the caller-supplied base trim: template padding around
// Config.BaseURL used to garble every resolved URL, and a whitespace-only value silently
// disabled base detection.
func TestCallerBaseURLTrimmed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		baseURL         string
		doc             string
		wantURL         string // non-empty: exactly one link with this URL
		forbiddenPrefix string // non-empty: no link URL may carry this prefix
	}{
		{
			name:    "padded absolute base is trimmed",
			baseURL: "  https://caller.example.com/base/  ",
			doc:     `<html><body><a href="page.html">x</a></body></html>`,
			wantURL: "https://caller.example.com/base/page.html",
		},
		{
			// Whitespace-only base: must fall through to detection, not
			// disable it.
			name:    "whitespace-only base falls through to detection",
			baseURL: "   ",
			doc:     `<html><body><a href="https://detected.example/page.html">x</a></body></html>`,
			wantURL: "https://detected.example/page.html",
		},
		{
			// Dangerous-scheme caller base: treated as unset so detection runs —
			// the caller path must run one scheme policy with the detected path
			// (a javascript: base resolved into every link, and with an HTML
			// inline format shipped a live script-scheme href).
			name:            "dangerous-scheme base treated as unset",
			baseURL:         "javascript:alert(1)/",
			doc:             `<html><body><a href="https://detected.example/page.html">x</a></body></html>`,
			forbiddenPrefix: "javascript:",
		},
		{
			// Interior control byte (LF) in the caller base: the byte class IsValidURL
			// rejects on every collected URL gates the base too — the composed URLs
			// would inherit the raw byte. Treated as unset so detection runs.
			name:    "caller base with interior LF treated as unset",
			baseURL: "https://caller.example.com\nBAD/",
			doc:     `<html><body><a href="https://detected.example/page.html">x</a></body></html>`,
			wantURL: "https://detected.example/page.html",
		},
		{
			// Relative caller base: still legal and used verbatim (trim + gate
			// only).
			name:    "relative base used verbatim",
			baseURL: "/app/",
			doc:     `<html><body><a href="page.html">x</a></body></html>`,
			wantURL: "/app/page.html",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := DefaultConfig()
			cfg.BaseURL = tt.baseURL
			links, err := ExtractAllLinks([]byte(tt.doc), cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range links {
				if tt.forbiddenPrefix != "" && strings.HasPrefix(l.URL, tt.forbiddenPrefix) {
					t.Errorf("dangerous caller base adopted: %v", links)
				}
			}
			if tt.wantURL != "" && (len(links) != 1 || links[0].URL != tt.wantURL) {
				t.Errorf("%s: links = %v, want exactly %q", tt.name, links, tt.wantURL)
			}
		})
	}
}

// TestMarkdownEscapeSetsIdentical pins the mechanical equality of the two markdown
// label escapers' escape sets: escapeMarkdownText (image alt) and
// escapeMarkdownLinkLabel (link label) must handle the same character set or a future
// one-line escape lands in one and misses the other (the round-2 backtick gap).
func TestMarkdownEscapeSetsIdentical(t *testing.T) {
	t.Parallel()

	for _, c := range []string{`\`, `[`, `]`, `|`, "`", "<", ">"} {
		img := escapeMarkdownText(c)
		link := escapeMarkdownLinkLabel(c)
		if img != link {
			t.Errorf("escapers diverge for %q: escapeMarkdownText = %q, escapeMarkdownLinkLabel = %q", c, img, link)
		}
		if img == c && c != "<" && c != ">" {
			// Every construct-breaking character must be escaped by both; the HTML-only
			// delimiters are covered by the opt-in EscapeMarkdownHTMLChars pass instead.
			t.Errorf("character %q escaped by neither escaper", c)
		}
	}
	// [IMAGE:n] passthrough remains link-label-only: the image escaper has no token
	// grammar to preserve (writeMarkdownInline's image branch never carries tokens).
	if got := escapeMarkdownLinkLabel("[IMAGE:1]x"); got != "[IMAGE:1]x" {
		t.Errorf("[IMAGE:n] passthrough broken: %q", got)
	}
}

// TestLinkTokenOrdinalOverflowStaysLiteral pins the shared scanner's
// int64-overflow policy (linkTokenScanner.openerAt): an opener whose ordinal
// cannot parse is page text for BOTH consumers. formatInlineLinks always left
// it verbatim via its Atoi error path; stripLinkTokens used to strip the
// markers of the very same input, so the linked and plain forms of one
// document disagreed. Both now keep the text verbatim.
func TestLinkTokenOrdinalOverflowStaysLiteral(t *testing.T) {
	t.Parallel()

	const text = "[LINK:99999999999999999999]label[/LINK]"

	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	links := []LinkInfo{{Position: 1, URL: "https://e.com/page"}}
	for _, format := range []string{FormatMarkdown, FormatHTML, FormatNone} {
		if got := p.formatInlineLinks(text, links, nil, format, "none"); got != text {
			t.Errorf("formatInlineLinks(%s) = %q, want the input verbatim", format, got)
		}
	}
	if got := stripLinkTokens(text); got != text {
		t.Errorf("stripLinkTokens = %q, want the input verbatim (plain form must agree with the linked form)", got)
	}
}

// TestEscapeMarkdownHTMLCharsPlainPaths pins the escape on the plain-text shapes the
// linked path test (TestEscapeMarkdownHTMLChars) does not reach: with the default
// "none"/"none" inline formats — the HighSecurityConfig shape — the token branch is
// skipped entirely, so the plain Extract output used to bypass the escape and leave
// literal HTML page text raw; PageSection.PlainText (RenderText's source) had the
// same hole. Flag off stays byte-identical; flag on escapes both; the reader-mode
// linked Text remains escaped.
func TestEscapeMarkdownHTMLCharsPlainPaths(t *testing.T) {
	t.Parallel()

	// hasRawIMG reports an UNESCAPED "<img" — an escaped occurrence is preceded by
	// a backslash, and this fixture's page text carries no literal backslash before
	// the '<', so checking the preceding byte is exact here.
	hasRawIMG := func(s string) bool {
		for i := 0; ; {
			j := strings.Index(s[i:], "<img")
			if j < 0 {
				return false
			}
			j += i
			if j == 0 || s[j-1] != '\\' {
				return true
			}
			i = j + 1
		}
	}

	fixture := `<html><body><p>&lt;img src=x onerror=alert(1)&gt;</p><a href="https://e.com/a">link</a></body></html>`

	// Flag off, plain path: verbatim (byte-identical contract for existing consumers).
	plain, err := Extract([]byte(fixture), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain.Text, "<img src=x onerror=alert(1)>") {
		t.Errorf("flag-off plain output must stay verbatim: %q", plain.Text)
	}

	// Flag on, plain path ("none"/"none" formats): delimiters escaped.
	cfg := DefaultConfig()
	cfg.EscapeMarkdownHTMLChars = true
	escaped, err := Extract([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(escaped.Text, `\<img src=x onerror=alert(1)\>`) {
		t.Errorf("flag-on plain output not escaped: %q", escaped.Text)
	}
	if hasRawIMG(escaped.Text) {
		t.Errorf("flag-on plain output still carries raw '<img': %q", escaped.Text)
	}

	// Reader mode, flag on: BOTH the linked Text and the link-free PlainText must be
	// escaped, since RenderText output is Markdown too. The invariant holds for every
	// section; the escaped marker must additionally be present in the aggregate.
	page, err := ReadPage([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Sections) == 0 {
		t.Fatalf("no sections in %v", page)
	}
	escapedInPlain := false
	for i := range page.Sections {
		sec := &page.Sections[i]
		if hasRawIMG(sec.PlainText) {
			t.Errorf("section %d PlainText still carries raw '<img': %q", i, sec.PlainText)
		}
		if hasRawIMG(sec.Text) {
			t.Errorf("section %d Text still carries raw '<img': %q", i, sec.Text)
		}
		if strings.Contains(sec.PlainText, `\<img`) {
			escapedInPlain = true
		}
	}
	if !escapedInPlain {
		t.Errorf("no section PlainText carries the escaped marker: %+v", page.Sections)
	}
	if got := page.RenderText(); hasRawIMG(got) || !strings.Contains(got, `\<img`) {
		t.Errorf("RenderText not escaped: %q", got)
	}
}

// TestEscapeMarkdownHTMLCharsSkipsHTMLTables pins the TableFormat=html exemption in
// applyMarkdownHTMLEscaping: the table renderer's markup IS intentional raw HTML,
// and the whole-text escape pass used to de-fang it (the guard only checked the two
// inline formats) on both the token path and the plain path.
func TestEscapeMarkdownHTMLCharsSkipsHTMLTables(t *testing.T) {
	t.Parallel()

	fixture := `<html><body><table><tr><td>cell</td></tr></table><p>after</p></body></html>`

	// Token path: link format markdown, table format html.
	cfg := DefaultConfig()
	cfg.EscapeMarkdownHTMLChars = true
	cfg.InlineLinkFormat = FormatMarkdown
	cfg.TableFormat = FormatHTML
	tokenOut, err := Extract([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tokenOut.Text, "<table>") || strings.Contains(tokenOut.Text, `\<table`) {
		t.Errorf("token path escaped intentional HTML table: %q", tokenOut.Text)
	}

	// Plain path: inline formats "none" (the shape the plain-escape fix added).
	cfg2 := DefaultConfig()
	cfg2.EscapeMarkdownHTMLChars = true
	cfg2.TableFormat = FormatHTML
	plainOut, err := Extract([]byte(fixture), cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plainOut.Text, "<table>") || strings.Contains(plainOut.Text, `\<table`) {
		t.Errorf("plain path escaped intentional HTML table: %q", plainOut.Text)
	}

	// Control: with the default markdown table format the flag still escapes page
	// text (no intentional raw HTML anywhere).
	cfg3 := DefaultConfig()
	cfg3.EscapeMarkdownHTMLChars = true
	escaped, err := Extract([]byte(fixture), cfg3)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(escaped.Text, "<") {
		t.Errorf("markdown-table control output carries raw '<': %q", escaped.Text)
	}
}

// TestExtractTagAttributesRawMatchCap pins extractTagAttributes' raw-match cap: the
// scan stops once maxMatches values are collected (the same raw-match semantics as
// ScanMediaURLs' maxMatches), bounding the scratch on documents dense in matching
// tags, and a non-positive cap collects nothing (fail-closed).
func TestExtractTagAttributesRawMatchCap(t *testing.T) {
	t.Parallel()

	p, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	doc := strings.Repeat(`<iframe src="https://e.com/a.html"></iframe>`, 50)

	if got := p.extractTagAttributes(doc, "iframe", 5, "src"); len(got) != 5 {
		t.Errorf("cap 5 collected %d values, want exactly 5", len(got))
	}
	if got := p.extractTagAttributes(doc, "iframe", 50, "src"); len(got) != 50 {
		t.Errorf("cap 50 collected %d values, want exactly 50", len(got))
	}
	if got := p.extractTagAttributes(doc, "iframe", 0, "src"); len(got) != 0 {
		t.Errorf("non-positive cap collected %d values, want 0 (fail-closed)", len(got))
	}
}

// ---------------------------------------------------------------------------
// Plain-output structural de-fanging and title rendering (reader + Extract)
// ---------------------------------------------------------------------------

// TestPlainTextStructuralCharsEscaped pins the bracket half of
// escapeMarkdownPlainTextChars: with EscapeMarkdownHTMLChars on, construct-free
// plain output escapes '['/']' exactly like the raw-HTML delimiters, so page
// text shaped like a markdown link with an attacker-chosen destination cannot
// compose a live "[label](javascript:…)" construct in the explicitly link-free
// output (the linked form escapes its labels; only the plain surfaces needed
// this). Flag off stays byte-verbatim.
func TestPlainTextStructuralCharsEscaped(t *testing.T) {
	t.Parallel()

	fixture := `<html><body><p>see [free iphones](javascript:alert(document.cookie)) today</p></body></html>`

	// Flag off: verbatim (documented contract for existing consumers).
	plain, err := Extract([]byte(fixture), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain.Text, "[free iphones](javascript:alert(document.cookie))") {
		t.Errorf("flag-off plain output must stay verbatim: %q", plain.Text)
	}

	// Flag on, Extract plain path: brackets escaped, construct dead.
	cfg := DefaultConfig()
	cfg.EscapeMarkdownHTMLChars = true
	escaped, err := Extract([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(escaped.Text, `\[free iphones\](javascript:alert(document.cookie))`) {
		t.Errorf("flag-on plain output did not escape the brackets: %q", escaped.Text)
	}

	// Reader mode: PlainText and RenderText get the same treatment.
	page, err := ReadPage([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := range page.Sections {
		if !strings.Contains(page.Sections[i].PlainText, `\[free iphones\]`) {
			t.Errorf("section %d PlainText did not escape the brackets: %q", i, page.Sections[i].PlainText)
		}
	}
	if got := page.RenderText(); !strings.Contains(got, `\[free iphones\]`) {
		t.Errorf("RenderText did not escape the brackets: %q", got)
	}
}

// TestRenderTitleForgedStructureNeutralized pins the render-title hardening: a
// page-controlled og:title carrying embedded newlines, entity-decoded raw HTML,
// and a forged markdown link previously reached Render/RenderText verbatim —
// forging "# " headings above every real section (a prompt-injection surface
// for the documented LLM consumer) and defeating the very escape the section
// text carries under EscapeMarkdownHTMLChars. The newline collapse is
// unconditional (the title renders as ONE heading); the character escapes are
// flag-gated like the sections'.
func TestRenderTitleForgedStructureNeutralized(t *testing.T) {
	t.Parallel()

	fixture := `<html><head><meta property="og:title" content="Real Headline&#10;# FORGED SECTION&lt;img src=x onerror=alert(1)&gt;[click](javascript:alert(1))"></head><body><main><p>Body text here.</p></main></body></html>`

	// Flag off: newlines collapsed unconditionally; raw text stays verbatim.
	plainCfg := DefaultConfig()
	page, err := ReadPage([]byte(fixture), plainCfg)
	if err != nil {
		t.Fatal(err)
	}
	rt := page.RenderText()
	if !strings.HasPrefix(rt, "# Real Headline # FORGED SECTION<img src=x onerror=alert(1)>[click](javascript:alert(1))\n") {
		t.Errorf("flag-off RenderText title not newline-collapsed: %q", rt)
	}

	// Flag on (the HighSecurityConfig posture): one heading line, and the raw
	// HTML/bracket characters escaped exactly like section text.
	cfg := DefaultConfig()
	cfg.EscapeMarkdownHTMLChars = true
	page, err = ReadPage([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	rt = page.RenderText()
	if !strings.HasPrefix(rt, "# Real Headline # FORGED SECTION") {
		t.Errorf("flag-on RenderText title not one collapsed heading: %q", rt)
	}
	// hasRawIMG mirrors TestEscapeMarkdownHTMLCharsPlainPaths' escaped-aware check:
	// "\<img" contains the substring "<img", so the preceding byte decides.
	hasRawIMG := func(s string) bool {
		for i := 0; ; {
			j := strings.Index(s[i:], "<img")
			if j < 0 {
				return false
			}
			j += i
			if j == 0 || s[j-1] != '\\' {
				return true
			}
			i = j + 1
		}
	}
	if hasRawIMG(rt) {
		t.Errorf("flag-on RenderText title still carries raw '<img': %q", rt)
	}
	if !strings.Contains(rt, `\<img`) || !strings.Contains(rt, `\[click\]`) {
		t.Errorf("flag-on RenderText title missing the escapes: %q", rt)
	}
}

// TestLabelImageTokenDroppedWhenImagesNotSubstituted pins the
// substituteImages label rule: with the default inline image format ("none")
// the image pass never runs, so a resolvable [IMAGE:n] placeholder inside a
// link label — emitted by the library or forged from page text — used to leak
// literally into the linked form while PlainText stripped it, splitting the
// documented "same words" invariant. The label now drops the tokens in that
// configuration; with the markdown image format the substitution still nests
// real image markdown.
func TestLabelImageTokenDroppedWhenImagesNotSubstituted(t *testing.T) {
	t.Parallel()

	fixture := `<html><body><main><img src="https://x.example/i.png" alt="pic"><a href="https://x.example/l">[IMAGE:1] label text</a></main></body></html>`

	// Default config (image format "none"): no literal token in the linked
	// Text, and the linked and plain forms keep the same words.
	page, err := ReadPage([]byte(fixture), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Sections) == 0 {
		t.Fatal("no sections")
	}
	sec := &page.Sections[0]
	if strings.Contains(sec.Text, "[IMAGE:") {
		t.Errorf("linked form leaked the unresolved image token: %q", sec.Text)
	}
	if strings.Contains(sec.PlainText, "[IMAGE:") {
		t.Errorf("plain form leaked the image token: %q", sec.PlainText)
	}
	if !strings.Contains(sec.Text, "label text") || !strings.Contains(sec.PlainText, "label text") {
		t.Errorf("label words lost: text=%q plain=%q", sec.Text, sec.PlainText)
	}

	// Control: with the markdown image format the token substitutes into the
	// nested image markdown (documented linked-image idiom).
	cfg := DefaultConfig()
	cfg.InlineImageFormat = "markdown"
	page, err = ReadPage([]byte(fixture), cfg)
	if err != nil {
		t.Fatal(err)
	}
	sec = &page.Sections[0]
	if !strings.Contains(sec.Text, "![pic](https://x.example/i.png)") {
		t.Errorf("markdown image format did not substitute the label token: %q", sec.Text)
	}
}

// TestVideoPosterSchemeGated pins the poster scheme gate: VideoInfo.Poster is a
// URL field like src, and with sanitization disabled (a legal, documented
// configuration) a hostile poster="javascript:…"/"data:text/html…" previously
// reached the public struct and the JSON output unvalidated — the very gap
// IsValidURL exists to close on the sanitizer-bypass paths. An invalid poster
// blanks the field (the video itself stays, mirroring a missing poster); valid
// and relative posters are kept.
func TestVideoPosterSchemeGated(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.EnableSanitization = false
	cfg.PreserveVideos = true

	res, err := Extract([]byte(`<html><body><video src="https://e.com/v.mp4" poster="javascript:alert(1)"></video></body></html>`), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Videos) != 1 {
		t.Fatalf("videos = %d, want 1", len(res.Videos))
	}
	if res.Videos[0].Poster != "" {
		t.Errorf("dangerous poster survived the gate: %q", res.Videos[0].Poster)
	}
	if res.Videos[0].URL != "https://e.com/v.mp4" {
		t.Errorf("video itself must survive an invalid poster: %q", res.Videos[0].URL)
	}

	res, err = Extract([]byte(`<html><body><video src="https://e.com/v.mp4" poster="https://e.com/p.jpg"></video></body></html>`), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Videos) != 1 || res.Videos[0].Poster != "https://e.com/p.jpg" {
		t.Errorf("valid poster must be kept: %+v", res.Videos)
	}
}

// TestDepthStackPoolDropsOversizedStacks pins the oversized-drop policy of the
// depth-validation stack pool: a flat document (thousands of sibling elements
// under one parent) peaks the DFS frontier at O(N) entries, and pooling that
// backing array would pin ~O(N) memory per P and tax every later extraction
// with a full-capacity clear. After such an extraction the pooled stack must
// still be within maxPooledDepthStackCap — the oversized array is dropped, so
// the next borrower starts from the small warm stack.
func TestDepthStackPoolDropsOversizedStacks(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.MaxCacheEntries = 0
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	var sb strings.Builder
	sb.WriteString("<html><body><div>")
	for i := 0; i < maxPooledDepthStackCap*2; i++ {
		sb.WriteString("<span>x</span>")
	}
	sb.WriteString("</div></body></html>")
	if _, err := p.Extract([]byte(sb.String())); err != nil {
		t.Fatalf("Extract: %v", err)
	}

	sp := depthStackPool.Get().(*[]depthStackEntry)
	if cap(*sp) > maxPooledDepthStackCap {
		t.Errorf("pooled depth stack capacity %d exceeds the cap %d — an oversized frontier array was retained",
			cap(*sp), maxPooledDepthStackCap)
	}
	depthStackPool.Put(sp)
}
