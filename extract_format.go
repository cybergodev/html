// extract_format.go holds the output-formatting stage of the pipeline: Markdown/HTML inline rendering,
// placeholder substitution, and the escaping helpers they share.

package html

import (
	"context"
	htmlstd "html"
	"strconv"
	"strings"

	"github.com/cybergodev/html/internal"
	"github.com/cybergodev/html/internal/table"
	stdxhtml "golang.org/x/net/html"
)

// markdownEscapeReplacer escapes characters that could break Markdown link/image syntax.

var markdownEscapeReplacer = strings.NewReplacer(
	`\`, `\\`,
	`[`, `\[`,
	`]`, `\]`,
	`|`, `\|`,
	"`", "\\`",
)

// escapeMarkdownText escapes characters that could break Markdown link/image syntax.
// Escapes ], [, \, |, and ` to prevent injection of arbitrary Markdown content;
// a raw '|' inside a label ends the cell when the construct is substituted into a rendered Markdown table (the table escaper sees only the pre-substitution [LINK:n] text, so it cannot cover this).
// The backtick matters because CommonMark resolves code spans before link labels:
// an unescaped backtick in a label pairs with the next backtick anywhere later in the paragraph,
// swallowing the rest of the construct — and the text between — into one code span.

func escapeMarkdownText(s string) string {
	// Fast path: strings.(*Replacer).Replace allocates a new string even when nothing matches,
	// so scan first and skip the replacer entirely when the text contains none of the five escapable characters.
	// Link and image text almost never contains them, so this avoids an allocation per call.
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '[', ']', '|', '`':
			return markdownEscapeReplacer.Replace(s)
		}
	}
	return s
}

// collapseInlineSpace trims s and collapses internal whitespace runs (space,
// tab, newline, CR) to single spaces.
// A link label captured between block elements inside one anchor (an icon <div> followed by a text <span>, the common "icon-list-item" shape) otherwise carries newlines into the rendered [label](URL), splitting the construct across lines and breaking most renderers' inline parsing.
// Also makes whitespace-only labels empty, so the "Link N" fallback fires for them.
//
// Fast path: a label whose only whitespace is single internal spaces — no tab/newline/CR,
// no whitespace run, no leading/trailing whitespace — is already in collapsed form,
// so it is returned without the builder copy.
// formatInlineLinks calls this once per link label, and the common label shape ("link 42",
// "Read more") needs no rewriting.

func collapseInlineSpace(s string) string {
	if !strings.ContainsAny(s, " \t\n\r") {
		return s
	}
	// needsRewrite reports whether any whitespace in s would be changed by the collapsing pass below: an edge whitespace byte,
	// a whitespace run, or a non-space whitespace byte.
	needsRewrite := false
	prevSpace := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ':
			if i == 0 || i == len(s)-1 || prevSpace {
				needsRewrite = true
			}
			prevSpace = true
			continue
		case '\t', '\n', '\r':
			needsRewrite = true
		}
		prevSpace = false
	}
	if !needsRewrite {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ', '\t', '\n', '\r':
			inSpace = true
		default:
			if inSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			inSpace = false
			b.WriteByte(c)
		}
	}
	return b.String()
}

// markdownURLDestReplacer percent-encodes the bytes that would break a Markdown link/image destination.

var markdownURLDestReplacer = strings.NewReplacer(
	"(", "%28",
	")", "%29",
	" ", "%20",
	"|", "%7C",
	`\`, "%5C",
)

// escapeMarkdownURLDest percent-encodes the parentheses, spaces, pipes,
// and backslashes in a Markdown link/image destination.
// An unescaped ')' terminates the destination early and spills the rest of the URL into rendered text, and per CommonMark unescaped whitespace also terminates it — so a destination like "my file.png" rendered as broken text rather than a link.
// A raw '|' does not terminate the destination inline,
// but when the construct lands in a rendered Markdown table it terminates the CELL (the table escaper sees only the pre-substitution [LINK:n] text), shifting every following column.
// The backslash is encoded because backslash escapes are legal inside destinations:
// a URL ending in '\' would escape the ')' the writer emits right after it, leaving the destination unterminated so it runs on to the next unescaped ')' in the paragraph.
// Percent-encoding — rather than backslash-escaping — keeps the destination a valid URL that survives copy-paste.
// Fast path: most destinations contain none of these bytes.

func escapeMarkdownURLDest(url string) string {
	if !strings.ContainsAny(url, `() |\`) {
		return url
	}
	return markdownURLDestReplacer.Replace(url)
}

// markdownHTMLCharReplacer backslash-escapes the raw-HTML delimiters in composed
// Markdown output.

var markdownHTMLCharReplacer = strings.NewReplacer(
	"<", `\<`,
	">", `\>`,
)

// escapeMarkdownHTMLChars backslash-escapes '<' and '>' in composed Markdown output.
// Body text is emitted verbatim (the escaping helpers cover only the constructs the
// library itself generates), so entity-decoded page text such as a literal
// "<img src=x onerror=alert(1)>" reaches the Markdown output raw — inert to the
// library, but live HTML to any downstream renderer with raw-HTML enabled (GFM,
// markdown-it html:true, chat/LLM UIs). CommonMark renders \< and \> as literal
// characters, so escaping preserves the text exactly while de-fanging every downstream
// renderer. Markdown constructs never contain raw < or >, so the pass cannot damage
// the library's own links, images, or tables — but it MUST NOT run when any format
// emits intentional raw HTML (an inline format set to HTML, or TableFormat=html):
// those constructs ARE intentional raw HTML (see applyMarkdownHTMLEscaping).
func escapeMarkdownHTMLChars(s string) string {
	if !strings.ContainsAny(s, "<>") {
		return s
	}
	return markdownHTMLCharReplacer.Replace(s)
}

// applyMarkdownHTMLEscaping applies Config.EscapeMarkdownHTMLChars to composed
// output text — the formatted Markdown section and the plain (inline formats
// "none") text alike, which carries the same entity-decoded literal-HTML page text.
// It is skipped when any configured format emits intentional raw HTML — an inline
// format set to HTML (anchors/images the caller asked for) or TableFormat=html
// (the table renderer's own markup): the escape is a whole-text pass and cannot
// spare those constructs, so any one of the three disables it.
func (p *Processor) applyMarkdownHTMLEscaping(text, linkFormat, imageFormat string) string {
	if !p.config.EscapeMarkdownHTMLChars || linkFormat == FormatHTML || imageFormat == FormatHTML || p.tableFormat == FormatHTML {
		return text
	}
	return escapeMarkdownHTMLChars(text)
}

// markdownStructureCharReplacer backslash-escapes the markdown link/image
// structure delimiters in construct-free plain output.

var markdownStructureCharReplacer = strings.NewReplacer(
	"[", `\[`,
	"]", `\]`,
)

// escapeMarkdownPlainTextChars backslash-escapes the characters that make raw
// page text dangerous in composed Markdown when the text carries NO
// library-generated inline constructs: '<'/'>' (raw HTML, live in downstream
// renderers with raw HTML enabled) and '['/']' (link/image syntax — page text
// shaped like "[label](javascript:…)" composed a live, attacker-chosen
// destination in the explicitly link-free plain output, where no label escaper
// runs). CommonMark renders every one of these escapes as the literal
// character, so the text survives rendering byte-faithfully. NEVER use this on
// the linked forms: they carry the library's own [label](URL) constructs,
// which a whole-text bracket escape would de-fang (those surfaces keep
// applyMarkdownHTMLEscaping).
func escapeMarkdownPlainTextChars(s string) string {
	if !strings.ContainsAny(s, "<>[]") {
		return s
	}
	return markdownStructureCharReplacer.Replace(markdownHTMLCharReplacer.Replace(s))
}

// applyMarkdownPlainTextEscaping is applyMarkdownHTMLEscaping for construct-free
// plain output — the Extract plain path (inline formats "none") and the reader
// mode's PlainText sections: the same Config.EscapeMarkdownHTMLChars gate and
// intentional-raw-HTML exemptions, with the extended escape set of
// escapeMarkdownPlainTextChars.
func (p *Processor) applyMarkdownPlainTextEscaping(text, linkFormat, imageFormat string) string {
	if !p.config.EscapeMarkdownHTMLChars || linkFormat == FormatHTML || imageFormat == FormatHTML || p.tableFormat == FormatHTML {
		return text
	}
	return escapeMarkdownPlainTextChars(text)
}

func (p *Processor) extractTextContent(ctx context.Context, node *stdxhtml.Node, tableFormat string) string {
	// A pooled TrackedBuilder retains its capacity across calls (unlike a pooled *strings.Builder, whose Reset nils the buffer),
	// so the document-length text is appended into a buffer that is already large enough after warmup — no per-call growth allocations or the GC churn they cause.
	// On cancellation tb holds a partial result; the caller's next checkpoint reports the error and the text is discarded.
	tb := internal.GetTrackedBuilder()
	internal.ExtractTextWithStructureAndImages(ctx, node, tb, nil, nil, tableFormat)
	// CleanTextBytes reads the builder's buffer directly,
	// skipping the tb.String() intermediate copy the string entry point would make (the returned string is a fresh allocation and never aliases the pooled buffer).
	result := internal.CleanTextBytes(tb.Bytes())
	internal.PutTrackedBuilder(tb)
	return result
}

// writeMarkdownInline writes a Markdown inline link — or, when image is true,
// the image form of the same construct (a leading '!')
// — escaping the label and destination exactly as both inline formatters require.
// It is the single place those rules live:
// images and links previously assembled the identical construct in two different ways,
// so an escaping fix could land in one and miss the other.

func writeMarkdownInline(tb *table.TrackedBuilder, image bool, label, url string) {
	if image {
		_ = tb.WriteByte('!')
	}
	_ = tb.WriteByte('[')
	if image {
		_, _ = tb.WriteString(escapeMarkdownText(label))
	} else {
		// A link label may still carry [IMAGE:n] placeholders (links are substituted before images);
		// they must survive verbatim so the image pass can nest real image markdown inside the construct — [text ![alt](img)](url),
		// the linked-image idiom.
		_, _ = tb.WriteString(escapeMarkdownLinkLabel(label))
	}
	_, _ = tb.WriteString("](")
	_, _ = tb.WriteString(escapeMarkdownURLDest(url))
	_ = tb.WriteByte(')')
}

// escapeMarkdownLinkLabel escapes a link label exactly like escapeMarkdownText except that [IMAGE:n] placeholders pass through verbatim (see writeMarkdownInline): escaping them would turn the later nested image markdown into literal bracket text.
// The escape set must track escapeMarkdownText's — a label backtick pairs with the next
// backtick anywhere later in the paragraph (CommonMark resolves code spans before links),
// swallowing the rest of the construct and the text between into one code span.

func escapeMarkdownLinkLabel(s string) string {
	if !strings.ContainsAny(s, "\\[]|`") {
		return s
	}
	if !strings.Contains(s, "[IMAGE:") {
		// No image placeholder to preserve: the semantics are exactly
		// escapeMarkdownText's, so delegate instead of keeping a second spelling
		// of the escape set in sync by comment discipline.
		return escapeMarkdownText(s)
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		if s[i] == '[' && strings.HasPrefix(s[i:], "[IMAGE:") {
			if end := imageTokenEnd(s, i); end > 0 {
				b.WriteString(s[i:end])
				i = end
				continue
			}
		}
		switch s[i] {
		case '\\', '[', ']', '|', '`':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// imageTokenEnd returns the index just past a well-formed [IMAGE:<digits>] token starting at i,
// or 0 when the span starting there is not one.

func imageTokenEnd(s string, i int) int {
	j := i + len("[IMAGE:")
	start := j
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	if j > start && j < len(s) && s[j] == ']' {
		return j + 1
	}
	return 0
}

// linkOpenTag/linkCloseTag are the [LINK:n] placeholder markers.
// The grammar and the failed-scan floor live only in linkTokenScanner;
// formatInlineLinks (substitution) and stripLinkTokens (stripping) are its two consumers.

const (
	linkOpenTag  = "[LINK:"
	linkCloseTag = "[/LINK]"
)

// linkTokenScanner locates [LINK:n]…[/LINK] spans in placeholder text.
// It is the single spelling of the token grammar (opener parse, closing-marker scan,
// noEndTagFrom floor) shared by formatInlineLinks and read.go's stripLinkTokens —
// the floor's quadratic-rescan fix previously had to be hand-ported between two copies.
//
// Floor semantics: a closing scan that runs to the end without a match proves no
// [/LINK] exists at or after its label start, so one failure permanently marks that
// tail (closeFrom then returns -1 for every later label start without rescanning —
// the measured ~31s-per-MB quadratic-rescan guard). Later openers therefore never
// rescan: their markers are emitted literally by the callers.
type linkTokenScanner struct {
	text         string
	noEndTagFrom int // smallest index from which a [/LINK] scan is known to fail; initially len+1
}

func newLinkTokenScanner(text string) *linkTokenScanner {
	return &linkTokenScanner{text: text, noEndTagFrom: len(text) + 1}
}

// openerAt reports the well-formed [LINK:<digits>] token whose '[' sits at i:
// position is the parsed ordinal (0 is legal and resolves to no link — the callers'
// position lookups reject it; a number beyond int64 makes Atoi fail and the token is
// NOT a token), and labelStart is the index just past the ']'.
func (s *linkTokenScanner) openerAt(i int) (position, labelStart int, ok bool) {
	n := len(s.text)
	if i+len(linkOpenTag) > n || s.text[i:i+len(linkOpenTag)] != linkOpenTag {
		return 0, 0, false
	}
	j := i + len(linkOpenTag)
	numStart := j
	for j < n && s.text[j] >= '0' && s.text[j] <= '9' {
		j++
	}
	if j == numStart || j >= n || s.text[j] != ']' {
		return 0, 0, false
	}
	position, err := strconv.Atoi(s.text[numStart:j])
	if err != nil {
		// Digit count beyond int64: treated as page text that looks like a token,
		// the same verdict both consumers gave it via their own Atoi error paths.
		return 0, 0, false
	}
	return position, j + 1, true
}

// closeFrom returns the index of the [/LINK] marker at or after labelStart,
// or -1 when none exists at or after the scanner's floor. -1 covers both a real
// failed scan (which lowers the floor to labelStart) and a floor-skipped label
// start (already proven marker-free) — the callers emit the opener literally either way.
func (s *linkTokenScanner) closeFrom(labelStart int) int {
	if labelStart >= s.noEndTagFrom {
		return -1
	}
	if k := strings.Index(s.text[labelStart:], linkCloseTag); k >= 0 {
		return labelStart + k
	}
	s.noEndTagFrom = labelStart
	return -1
}

// normalizeLinkLabelText reshapes a link label that contains image placeholders (links are substituted before images):
//   - decorative images (empty alt) are dropped — a menu icon carries nothing
//     a text consumer needs;
//   - a label left with images only (a logo link) becomes the non-decorative
//     images' alt texts joined by spaces — the accessible-name convention;
//   - a mixed label keeps its text plus the non-decorative image placeholders,
//     so the image pass can nest real image markdown inside the construct —
//     whichever order the text and images appear in;
//   - a well-formed marker that matches no image is page text that looks like
//     a token; it stays literally (the same policy as an unpaired [LINK:n]
//     marker) instead of being deleted only on image-bearing pages.
//
// substituteImages tells the label whether preserved placeholders have a
// consumer: the image pass substitutes them for markdown/html, and the
// placeholder format (plus unknown formats, whose formatter keeps tokens
// verbatim by design) leaves them as intentional visible output. Only
// FormatNone has neither — its tokens would leak literally into linked output,
// and the plain path strips every well-formed token unconditionally — so the
// label drops them there and the two forms keep the same words.
//
// The result is whitespace-collapsed;
// a label reduced to nothing keeps the caller's "Link N" fallback intact (empty return).
//
// imageLookup is the caller's once-per-call position-lookup choice (see imageLookupFor);
// re-verifying ascending order per label would reintroduce the O(labels × images) shape the links-side lookup split exists to prevent.

func normalizeLinkLabelText(label string, images []ImageInfo, imageLookup imageLookupFunc, substituteImages bool) string {
	if !strings.Contains(label, "[IMAGE:") {
		return label
	}
	if !substituteImages {
		// The image pass will not run (FormatNone keeps tokens verbatim by
		// design, and an unknown format has no formatter): preserving tokens
		// "for the image pass" would leak them literally into linked output,
		// and the plain path's stripImageTokens removes every well-formed token
		// unconditionally — so the label drops them here, keeping the linked
		// and plain forms on the same words. Resolvable tokens vanish like the
		// decorative ones; page-text look-alikes vanish like the plain path
		// strips them.
		var b strings.Builder
		b.Grow(len(label))
		for i := 0; i < len(label); {
			if label[i] == '[' && strings.HasPrefix(label[i:], "[IMAGE:") {
				if end := imageTokenEnd(label, i); end > 0 {
					i = end
					continue
				}
			}
			b.WriteByte(label[i])
			i++
		}
		return collapseInlineSpace(b.String())
	}
	if len(images) == 0 {
		return label
	}
	var b strings.Builder
	b.Grow(len(label))
	hasText := false
	var alts []string
	i := 0
	for i < len(label) {
		if label[i] == '[' && strings.HasPrefix(label[i:], "[IMAGE:") {
			if end := imageTokenEnd(label, i); end > 0 {
				span := label[i:end]
				if pos, err := strconv.Atoi(span[len("[IMAGE:") : len(span)-1]); err == nil {
					if img, ok := imageLookup(images, pos); ok {
						// Decorative images (empty alt) are dropped.
						// Non-decorative ones keep their token unconditionally: a mixed label keeps it whether the text was seen before OR after the token (the image pass nests its markdown inside the construct),
						// and the images-only case below returns the alt-text join and discards b wholesale — so an icon that precedes the label text is not silently lost.
						if alt := strings.TrimSpace(img.Alt); alt != "" {
							alts = append(alts, alt)
							b.WriteString(span)
						}
						i = end
						continue
					}
				}
				// A well-formed marker that resolves to no image is page text that looks like a token: emit it literally rather than deleting the words — image-less labels keep such text verbatim (early return above),
				// so image-bearing ones must too.
				b.WriteString(span)
				hasText = true
				i = end
				continue
			}
		}
		if c := label[i]; c != ' ' && c != '\t' {
			hasText = true
		}
		b.WriteByte(label[i])
		i++
	}
	if !hasText && len(alts) > 0 {
		// Collapse like every other label path:
		// raw alt values may carry newlines/tabs (legal inside attribute values),
		// and the markdown link label must not contain them.
		return collapseInlineSpace(strings.Join(alts, " "))
	}
	return collapseInlineSpace(b.String())
}

// imageByPosition looks an image up by its [IMAGE:n] position.
// Positions are assigned sequentially (1, 2, …) during collection,
// so the common case is a direct index; the linear fallback keeps the lookup correct for any input,
// including hand-built slices the tests use.
//
// SECURITY: this linear fallback is O(images) per token — it must only be selected for
// slices that are NOT strictly ascending (hand-built/test shapes). Collector-produced
// slices always ascend, and imageLookupFor routes them to imageByPositionAscending so a
// page dense with out-of-range [IMAGE:n] tokens pays O(log n) per token instead of
// turning the formatting pass quadratic (the same shape links already guard with
// linksAscending/linkByPosition).

func imageByPosition(images []ImageInfo, pos int) (ImageInfo, bool) {
	if pos >= 1 && pos <= len(images) && images[pos-1].Position == pos {
		return images[pos-1], true
	}
	for i := range images {
		if images[i].Position == pos {
			return images[i], true
		}
	}
	return ImageInfo{}, false
}

// imageLookupFunc resolves an [IMAGE:n] token position against an image list.
// Mirrors the links-side lookup split: a fast implementation for collector-produced
// (strictly ascending) slices, a linear fallback for anything else.

type imageLookupFunc func(images []ImageInfo, pos int) (ImageInfo, bool)

// imagesAscending reports whether positions strictly ascend — the shape collector-produced
// image slices always have. Mirrors linksAscending.

func imagesAscending(images []ImageInfo) bool {
	for i := 1; i < len(images); i++ {
		if images[i-1].Position >= images[i].Position {
			return false
		}
	}
	return true
}

// imageByPositionAscending resolves a position in a slice known to carry strictly ascending
// positions (see imagesAscending): a binary search that answers out-of-range or missing
// positions in O(log n) — a page dense with hostile [IMAGE:999999999] tokens can no longer
// drive a full linear scan per token.

func imageByPositionAscending(images []ImageInfo, pos int) (ImageInfo, bool) {
	if pos <= 0 {
		return ImageInfo{}, false
	}
	// Direct index fast path: ascending positions from 1 make pos-1 the exact slot when populated.
	if pos <= len(images) && images[pos-1].Position == pos {
		return images[pos-1], true
	}
	lo, hi := 0, len(images)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if images[mid].Position < pos {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(images) && images[lo].Position == pos {
		return images[lo], true
	}
	return ImageInfo{}, false
}

// imageLookupFor picks the position-lookup implementation for a call: binary search over
// collector-produced ascending slices, the linear first-match fallback for non-ascending
// (hand-built) input. The choice is made once per formatting call — re-verifying per token
// is exactly the O(tokens × images) shape linksAscending's comment documents for links.

func imageLookupFor(images []ImageInfo) imageLookupFunc {
	if imagesAscending(images) {
		return imageByPositionAscending
	}
	return imageByPosition
}

// linksAscending reports whether positions strictly ascend — the shape collector-produced slices always have (invalid-href anchors consume a number without being appended, so positions may skip but never repeat).
// formatInlineLinks verifies it once per call:
// re-verifying per token made a link-heavy page pay O(tokens × links) integer comparisons before every binary search (≈25M at 5k links).

func linksAscending(links []LinkInfo) bool {
	for i := 1; i < len(links); i++ {
		if links[i-1].Position >= links[i].Position {
			return false
		}
	}
	return true
}

// linkByPosition looks a link up by its [LINK:n] position in a slice known to carry strictly ascending positions (see linksAscending): a binary search with no per-call map allocation.
// Position 0 was never inserted into the map this replaces and stays not-found.

func linkByPosition(links []LinkInfo, pos int) (LinkInfo, bool) {
	if pos <= 0 {
		return LinkInfo{}, false
	}
	lo, hi := 0, len(links)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if links[mid].Position < pos {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(links) && links[lo].Position == pos {
		return links[lo], true
	}
	return LinkInfo{}, false
}

// linkByPositionLinear is the last-wins linear fallback for a non-ascending (hand-built) slice,
// matching the map this replaces (a later duplicate overwrote the earlier entry).
// Well-formed lists have no duplicates.
// Position 0 was never inserted into the map this replaces and stays not-found.

func linkByPositionLinear(links []LinkInfo, pos int) (LinkInfo, bool) {
	if pos <= 0 {
		return LinkInfo{}, false
	}
	var found LinkInfo
	ok := false
	for i := range links {
		if links[i].Position == pos {
			found = links[i]
			ok = true
		}
	}
	return found, ok
}

// writeHTMLAttr writes a quoted HTML attribute,
// escaping the value so it cannot break out of the attribute.
// Both inline HTML formatters emit attributes this way.

func writeHTMLAttr(tb *table.TrackedBuilder, name, value string) {
	_ = tb.WriteByte(' ')
	_, _ = tb.WriteString(name)
	_, _ = tb.WriteString(`="`)
	_, _ = tb.WriteString(htmlstd.EscapeString(value))
	_ = tb.WriteByte('"')
}

// writeHTMLAnchor writes an inline HTML anchor around text.

func writeHTMLAnchor(tb *table.TrackedBuilder, href, title, text string) {
	_, _ = tb.WriteString("<a")
	writeHTMLAttr(tb, "href", href)
	if title != "" {
		writeHTMLAttr(tb, "title", title)
	}
	_, _ = tb.WriteString(">")
	_, _ = tb.WriteString(htmlstd.EscapeString(text))
	_, _ = tb.WriteString("</a>")
}

// writeHTMLImg writes the inline HTML <img> element for img:
// the src/alt pair plus the advisory title and the dimensional attributes when present.
// It is the single spelling of the HTML image form (previously inlined in formatInlineImages' replacement builder).

func writeHTMLImg(tb *table.TrackedBuilder, img ImageInfo) {
	_, _ = tb.WriteString("<img")
	writeHTMLAttr(tb, "src", img.URL)
	writeHTMLAttr(tb, "alt", img.Alt)
	// The advisory title is a native HTML attribute;
	// ImageInfo.Title was collected but never rendered in either inline format.
	if img.Title != "" {
		writeHTMLAttr(tb, "title", img.Title)
	}
	if img.Width != "" {
		writeHTMLAttr(tb, "width", img.Width)
	}
	if img.Height != "" {
		writeHTMLAttr(tb, "height", img.Height)
	}
	_, _ = tb.WriteString(">")
}

// formatInlineImages substitutes [IMAGE:n] placeholders in textWithPlaceholders with formatted images.
// It runs AFTER formatInlineLinks (whose output may still carry [IMAGE:n] tokens inside link labels — there they become nested image markdown).
// A linear scan replaces each token directly into a pooled TrackedBuilder — the same shape formatInlineLinks uses — instead of a strings.NewReplacer built per call: the Replacer constructs a replace trie from the replacement list on every extraction,
// which the profiler attributed to this path.
// A token whose position matches no collected image (page text that looks like a token) is written verbatim;
// an unrecognized format also leaves the text unchanged (every token falls to the verbatim branch).

func (p *Processor) formatInlineImages(textWithPlaceholders string, images []ImageInfo, format string) string {
	if len(images) == 0 || format == FormatPlaceholder || format == FormatNone {
		return textWithPlaceholders
	}

	// Fast check: any [IMAGE: present? (mirrors formatInlineLinks' gate)
	if !strings.Contains(textWithPlaceholders, "[IMAGE:") {
		return textWithPlaceholders
	}

	// One lookup choice per call (see imageLookupFor): hostile tokens with out-of-range
	// positions must hit the binary search, not the O(images) linear fallback, per token.
	imageLookup := imageLookupFor(images)

	tb := internal.GetTrackedBuilder()
	defer internal.PutTrackedBuilder(tb)
	tb.Grow(len(textWithPlaceholders))

	i := 0
	n := len(textWithPlaceholders)
	for i < n {
		// Bulk-copy the run up to the next '[': token-free spans dominate formatted text,
		// and one WriteString per run replaces the byte-at-a-time copy this pass used to make.
		if nb := strings.IndexByte(textWithPlaceholders[i:], '['); nb < 0 {
			_, _ = tb.WriteString(textWithPlaceholders[i:])
			break
		} else if nb > 0 {
			_, _ = tb.WriteString(textWithPlaceholders[i : i+nb])
			i += nb
		}
		// i now points at a '['. The token grammar is imageTokenEnd's alone (normalizeLinkLabelText uses the same encapsulation): extending the grammar changes one scanner, not two.
		if i+7 <= n && textWithPlaceholders[i:i+7] == "[IMAGE:" {
			end := imageTokenEnd(textWithPlaceholders, i)
			if end > 0 {
				span := textWithPlaceholders[i:end]
				position, err := strconv.Atoi(span[len("[IMAGE:") : len(span)-1])
				if err == nil {
					if img, ok := imageLookup(images, position); ok {
						switch format {
						case FormatMarkdown:
							// Collapse like link labels (see collapseInlineSpace): a multiline or space-padded alt breaks the inline markdown construct exactly as a newline-bearing label would.
							altText := collapseInlineSpace(img.Alt)
							if altText == "" {
								altText = "Image " + strconv.Itoa(img.Position)
							}
							writeMarkdownInline(tb, true, altText, img.URL)
						case FormatHTML:
							writeHTMLImg(tb, img)
						default:
							// Unknown format: keep the token (matches the Replacer form, which had no replacement pair for it).
							_, _ = tb.WriteString(span)
						}
						i = end
						continue
					}
				}
			}
		}
		// Not a well-formed, resolvable token:
		// write the '[' and resume scanning after it so the rest of the text is preserved.
		_ = tb.WriteByte(textWithPlaceholders[i])
		i++
	}
	return tb.String()
}

// formatInlineLinks substitutes [LINK:n]…[/LINK] placeholders.
// It runs BEFORE formatInlineImages (its output may still carry [IMAGE:n] tokens — inside link labels they become nested image markdown on the image pass), and images is the section's image list: labels holding only images take their alt texts (a logo link), and decorative (empty-alt) images are dropped from labels (a menu icon).
// imageFormat is the caller's inline image format, passed through so label
// normalization knows whether the image pass will substitute the placeholders
// it preserves (see normalizeLinkLabelText's substituteImages).
// See normalizeLinkLabelText.

func (p *Processor) formatInlineLinks(textWithPlaceholders string, links []LinkInfo, images []ImageInfo, format, imageFormat string) string {
	// No len(links) guard here: a document whose every anchor carries an invalid href still emits [LINK:n] tokens (each <a> consumes a position),
	// and returning early on the empty list would leak them into the output.
	// The contains-token fast check below covers the common no-token case,
	// and unknown positions render their label text.
	if format == FormatNone {
		return textWithPlaceholders
	}

	// Fast check: any [LINK: present?
	if !strings.Contains(textWithPlaceholders, "[LINK:") {
		return textWithPlaceholders
	}

	// Position lookups go through linkByPosition (binary search over the collector's strictly ascending positions) instead of the map this loop used to build per call — one fewer allocation per formatted section on the reader-mode/link-format path.
	// The ascending precondition is verified once per call (see linksAscending); a non-ascending,
	// hand-built slice switches every lookup in this call to the linear last-wins fallback.
	lookup := linkByPosition
	if !linksAscending(links) {
		lookup = linkByPositionLinear
	}
	// The image-side lookup choice is made once here too: label normalization below resolves
	// [IMAGE:n] tokens per label, and a per-label ascending re-verification over a large image
	// list would reintroduce the O(tokens × images) shape this split exists to prevent.
	imageLookup := imageLookupFor(images)
	//
	// Direct string scanning to avoid regex overhead.
	// The TrackedBuilder retains its backing array across pool round-trips,
	// unlike the *strings.Builder previously pooled here whose Reset() nils the buffer (see pool.go).
	tb := internal.GetTrackedBuilder()
	defer internal.PutTrackedBuilder(tb)
	tb.Grow(len(textWithPlaceholders))

	// One scanner per call owns the token grammar and the noEndTagFrom floor (see linkTokenScanner):
	// a failed closing scan proves the tail marker-free and every later opener is emitted
	// literally without rescanning, keeping the whole pass linear (measured 128ms at 8k tokens
	// on a 64KB document, ~31s of CPU at 1MB, while pinning the withTimeout goroutine slot).
	sc := newLinkTokenScanner(textWithPlaceholders)

	i := 0
	n := len(textWithPlaceholders)
	for i < n {
		// Bulk-copy the run up to the next '[': token-free spans dominate formatted text,
		// and one WriteString per run replaces the byte-at-a-time copy this pass used to make.
		if nb := strings.IndexByte(textWithPlaceholders[i:], '['); nb < 0 {
			_, _ = tb.WriteString(textWithPlaceholders[i:])
			break
		} else if nb > 0 {
			_, _ = tb.WriteString(textWithPlaceholders[i : i+nb])
			i += nb
		}
		// i now points at a '['.
		if position, labelStart, ok := sc.openerAt(i); ok {
			if closeIdx := sc.closeFrom(labelStart); closeIdx >= 0 {
				// Found the closing tag.
				// Reshape the label: collapse whitespace (block children inside the anchor put newlines here),
				// then apply the image rules — decorative icons dropped,
				// images-only labels become their alt texts.
				linkText := normalizeLinkLabelText(collapseInlineSpace(textWithPlaceholders[labelStart:closeIdx]), images, imageLookup,
					imageFormat != FormatNone)

				link, found := lookup(links, position)
				if !found {
					// Unknown position, output just the text
					_, _ = tb.WriteString(linkText)
				} else {
					if linkText == "" {
						linkText = "Link " + strconv.Itoa(position)
					}
					switch format {
					case FormatMarkdown:
						writeMarkdownInline(tb, false, linkText, link.URL)
					case FormatHTML:
						writeHTMLAnchor(tb, link.URL, link.Title, linkText)
					default:
						_, _ = tb.WriteString(linkText)
					}
				}
				i = closeIdx + len(linkCloseTag)
				continue
			}
			// No closing [/LINK] tag present: write the opening token literally and resume
			// scanning from labelStart so that trailing content is preserved rather than dropped.
			_, _ = tb.WriteString(textWithPlaceholders[i:labelStart])
			i = labelStart
			continue
		}
		// Failed to parse a token here: write the '[' and resume after it.
		_ = tb.WriteByte(textWithPlaceholders[i])
		i++
	}

	return tb.String()
}
