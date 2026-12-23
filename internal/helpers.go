package internal

import (
	"bytes"
	"context"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// hasWordBoundary checks if a pattern appears with proper word boundaries.
// It scans ALL occurrences of pattern in text,
// returning true if any occurrence has valid boundary characters (or string edges) on both sides.
// The previous implementation checked only the first occurrence,
// which missed valid matches when an earlier non-bounded occurrence existed — e.g.
// "submenu level-3-menu" never matched "menu" because strings.Index found "menu" inside "submenu" (no boundary before it) and stopped, ignoring the valid "menu" in "level-3-menu".
func hasWordBoundary(text, pattern string) bool {
	textLen := len(text)
	patLen := len(pattern)
	if patLen == 0 || patLen > textLen {
		return false
	}

	searchStart := 0
	for searchStart <= textLen-patLen {
		idx := strings.Index(text[searchStart:], pattern)
		if idx == -1 {
			return false
		}
		idx += searchStart

		// Check character before the match
		beforeOK := idx == 0
		if !beforeOK {
			beforeOK = isBoundaryChar(text[idx-1])
		}

		// Check character after the match
		endIdx := idx + patLen
		afterOK := endIdx >= textLen
		if !afterOK {
			afterOK = isBoundaryChar(text[endIdx])
		}

		if beforeOK && afterOK {
			return true
		}

		// Move past this occurrence to check the next one
		searchStart = idx + 1
	}
	return false
}

// hasWordBoundaryAt reports whether pattern occurs at exactly text[i:] with a valid boundary character (or string edge) on both sides of that occurrence.
// It is the positional building block for the single-pass pattern scans:
// a caller iterating over every position i tests the same (position,
// pattern) pairs that hasWordBoundary locates via repeated substring search,
// so a boolean "any occurrence is bounded" computed with this helper is identical to hasWordBoundary's result.
func hasWordBoundaryAt(text string, i int, pattern string) bool {
	patLen := len(pattern)
	if patLen == 0 || len(text)-i < patLen {
		return false
	}
	// Boundary checks first: most candidate positions sit mid-word and reject on
	// the left boundary without the byte compare below.
	if i > 0 && !isBoundaryChar(text[i-1]) {
		return false
	}
	if end := i + patLen; end < len(text) && !isBoundaryChar(text[end]) {
		return false
	}
	return text[i:i+patLen] == pattern
}

// isBoundaryChar checks if a character is a valid boundary character:
// -, _, space, tab, LF, CR, and FF, plus digits (0-9).
// CSS class/id naming conventions frequently append numeric suffixes to semantic tokens (menu3, nav2,
// sidebar2, content1), and these should still match their base patterns.
// Without digits as boundaries,
// "nv-menu3-container" escapes the "menu" removal pattern even though it is unmistakably a navigation menu element.
// LF/CR/FF are HTML5 class-token separators alongside space and tab (the spec's whitespace
// definition): a class attribute pretty-printed across lines ("ad\nbanner") is two tokens to
// every browser, and without these bytes the word-boundary scans see one token and miss both.
// boundaryCharTable marks the bytes isBoundaryChar accepts, so the word-boundary
// scans pay one table load per byte instead of the seven-way comparison chain
// (the scans test a boundary on both sides of every candidate match).
var boundaryCharTable = func() [256]bool {
	var t [256]bool
	for _, c := range []byte{'-', '_', ' ', '\t', '\n', '\r', '\f'} {
		t[c] = true
	}
	for c := '0'; c <= '9'; c++ {
		t[c] = true
	}
	return t
}()

func isBoundaryChar(c byte) bool {
	return boundaryCharTable[c]
}

// asciiSpaceAndNBSPBounds returns the [start,
// end) bounds of s with leading and trailing ASCII whitespace (' ', '\t', '\n',
// '\r') and NBSP (UTF-8 0xC2 0xA0) removed — the exact trim class of GetTextContent's general path.
// The three trim sites (trimASCIISpaceAndNBSP, textContentImpl,
// TextContentLength) share one definition so their bounds cannot drift;
// the earlier inline copies spelled the backward NBSP guard two ways (end-1 > start vs end > start)
// — unreachable in practice, because the forward scan never leaves a complete NBSP pair at start,
// but a drift hazard nonetheless.
func asciiSpaceAndNBSPBounds(s string) (start, end int) {
	start = 0
	for start < len(s) {
		c := s[start]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			start++
		} else if c == 0xC2 && start+1 < len(s) && s[start+1] == 0xA0 {
			start += 2
		} else {
			break
		}
	}
	end = len(s)
	for end > start {
		c := s[end-1]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			end--
		} else if c == 0xA0 && end-1 > start && s[end-2] == 0xC2 {
			end -= 2
		} else {
			break
		}
	}
	return start, end
}

// trimASCIISpaceAndNBSP trims leading/trailing ASCII whitespace (' ', '\t',
// '\n', '\r') and NBSP (UTF-8 0xC2 0xA0) from s — the exact trim class of GetTextContent's general path. The fast path previously used strings.TrimSpace, whose wider Unicode White_Space set (\v, \f, U+2028, …) made single-child subtrees trim differently than the same text reached through the general path.
func trimASCIISpaceAndNBSP(s string) string {
	start, end := asciiSpaceAndNBSPBounds(s)
	return s[start:end]
}

// textNeedsNormalization reports whether s contains any byte sequence that GetTextContent's normalization pass would rewrite: a newline/CR or an NBSP (UTF-8 0xC2 0xA0). '&' is not a trigger: the parser already decoded entities once, so the normalization pass never rewrites them. When it returns false, the text passes through unchanged apart from edge trimming,
// so GetTextContent can skip its pooled buffer and tree walk entirely.
func textNeedsNormalization(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n', '\r':
			return true
		case 0xC2:
			if i+1 < len(s) && s[i+1] == 0xA0 {
				return true
			}
		}
	}
	return false
}

// normalizeText performs text normalization in a single pass.
// It handles NBSP replacement and line break normalization.
// HTML entity decoding is deliberately NOT performed:
// every caller feeds text that golang.org/x/net/html already decoded once during tokenization,
// so a remaining "&name;" sequence is visible page content (a page showing "&amp;lt;"),
// not an escape to unwrap — decoding here stripped a second escape level the source never had.
// This is more efficient than calling the individual functions sequentially.
// '\r' is DROPPED here, while GetTextContent/textContentImpl maps it to a space — different passes, different policies; normalizedLength and TextContentLength mirror the GetTextContent side.
func normalizeText(s string) string {
	if len(s) == 0 {
		return s
	}

	// First-modification scan via vectorized stdlib searches:
	// firstMod is the earliest position of any trigger — a newline/CR or an NBSP pair (whose trigger position is the start of its 2-byte UTF-8 sequence). The former byte-at-a-time loop was a profiled cost on text-heavy documents. '&' is not a trigger (see the doc comment).
	n := len(s)
	nlIdx := strings.IndexByte(s, '\n')
	crIdx := strings.IndexByte(s, '\r')
	nbspIdx := strings.Index(s, nbspString)
	firstMod := -1
	for _, idx := range [...]int{nlIdx, crIdx, nbspIdx} {
		if idx >= 0 && (firstMod == -1 || idx < firstMod) {
			firstMod = idx
		}
	}

	// Fast path: no processing needed
	if firstMod == -1 {
		return s
	}

	// Single-pass processing for NBSP and newlines.
	// Use a capacity-retaining pooled []byte instead of BuilderPool:
	// a pooled []byte keeps its backing array across calls (reset with [:0]),
	// whereas strings.Builder.Reset() drops the buffer, forcing re-growth on every call.
	bp := GetByteBuf()
	defer PutByteBuf(bp)

	// Copy unchanged prefix
	if firstMod > 0 {
		*bp = append(*bp, s[:firstMod]...)
	}

	// Process from first modification point
	i := firstMod
	for i < n {
		c := s[i]
		switch {
		case c == '\n':
			*bp = append(*bp, ' ')
			i++
		case c == '\r':
			// Skip carriage returns
			i++
		case c == 0xC2 && i+1 < n && s[i+1] == 0xA0:
			// UTF-8 encoding of NBSP (U+00A0) - replace with space
			*bp = append(*bp, ' ')
			i += 2
		default:
			*bp = append(*bp, c)
			i++
		}
	}

	return string(*bp)
}

var unwantedCharReplacer = strings.NewReplacer(
	"☒", "[X]",
	"☐", "[ ]",
	"☑", "[X]",
)

// nbspString and nbspBytes are the UTF-8 encoding of NBSP (U+00A0)
// — the bytes 0xC2 0xA0 — spelled with the \u00a0 escape because a raw U+00A0 in source is visually indistinguishable from a plain space. (An ASCII "00a0" literal in the scorer shipped exactly that class of bug.) nbspString backs the string scans (normalizeText); nbspBytes backs the []byte scans in CleanTextBytes.
const nbspString = "\u00a0"

var nbspBytes = []byte(nbspString)

// CleanTextBytes cleans extracted text and returns it as a new string.
// It never modifies b and never aliases it in the returned string — the result is always a fresh allocation — so callers may hand in a buffer (e.g. a pooled TrackedBuilder's Bytes) that is recycled immediately after the call. The byte signature is what lets builder-backed callers skip an intermediate String() copy: that copy was ~4% of total allocation bytes on a profiled realistic document.
func CleanTextBytes(text []byte) string {
	if len(text) == 0 {
		return ""
	}

	// Classification scan: each flag is a whole-text property expressible as a vectorized stdlib search, so the former byte-at-a-time loop is replaced by a handful of SIMD-backed scans (the loop was a profiled hotspot at document scale). hasMultipleSpaces matches the loop it replaces exactly: a tab anywhere, or two adjacent spaces — the loop's prevSpace tracked only the immediately preceding space, so "a  b" and "x\ty" are precisely the shapes that set it.
	hasNewlines := bytes.IndexByte(text, '\n') >= 0
	hasTabs := bytes.IndexByte(text, '\t') >= 0
	hasMultipleSpaces := hasTabs || bytes.Contains(text, []byte("  "))
	hasNBSP := bytes.Contains(text, nbspBytes)
	hasUnwanted := bytes.Contains(text, []byte("☒")) ||
		bytes.Contains(text, []byte("☐")) ||
		bytes.Contains(text, []byte("☑"))
	n := len(text)

	if !hasNewlines && !hasMultipleSpaces && !hasNBSP && !hasUnwanted {
		// Single-line text with no compression triggers (a newline would be one).
		// The slow path trims each line's trailing spaces/tabs;
		// do the same here so trailing-space behavior does not depend on the presence of unrelated triggers like double spaces.
		return string(bytes.TrimRight(text, " \t"))
	}

	// When the classification pass found no tab and no adjacent spaces,
	// no line below can need compression either — the per-line scans are skipped.
	anyCompressible := hasMultipleSpaces

	// Normalize NBSP (U+00A0, UTF-8 0xC2 0xA0) to a regular space,
	// matching normalizeText and GetTextContent. hasNBSP routed us here,
	// but the body below only matches ' ' and '\t',
	// so without this the NBSP bytes passed through verbatim — inconsistent with the other normalizers.
	if hasNBSP {
		text = bytes.ReplaceAll(text, nbspBytes, []byte(" "))
		n = len(text)
		// The NBSP→space rewrite can create new adjacent-space pairs (NBSP followed by space becomes two spaces), so re-evaluate anyCompressible on the rewritten text.
		anyCompressible = anyCompressible || bytes.Contains(text, []byte("  "))
	}

	// Use a capacity-retaining pooled []byte instead of BuilderPool:
	// a pooled []byte keeps its backing array across calls (reset with [:0]),
	// whereas strings.Builder.Reset() drops the buffer, forcing re-growth on every call.
	bp := GetByteBuf()
	defer PutByteBuf(bp)

	start := 0
	previousWasEmpty := false

	for i := 0; i <= n; i++ {
		if i == n || text[i] == '\n' {
			rawLine := text[start:i]
			isEmpty := true

			if len(rawLine) != 0 {
				firstNonSpace := 0
				lineLen := len(rawLine)
				for firstNonSpace < lineLen && rawLine[firstNonSpace] == ' ' {
					firstNonSpace++
				}

				var indent, contentPart []byte
				if firstNonSpace < lineLen {
					indent = rawLine[:firstNonSpace]
					contentPart = rawLine[firstNonSpace:]
				} else {
					contentPart = rawLine
				}

				contentLen := len(contentPart)
				if contentLen > 0 {
					// Scan for compression need.
					// Skipped entirely when the classification pass proved no tab or space pair exists anywhere in the text (anyCompressible).
					needsCompress := false
					if anyCompressible {
						prevSp := false
						for j := range contentLen {
							c := contentPart[j]
							if c == '\t' {
								needsCompress = true
								break
							}
							if c == ' ' && prevSp {
								needsCompress = true
								break
							}
							prevSp = c == ' '
						}
					}

					// Trim trailing spaces/tabs
					contentEnd := contentLen
					for contentEnd > 0 && (contentPart[contentEnd-1] == ' ' || contentPart[contentEnd-1] == '\t') {
						contentEnd--
					}

					if contentEnd > 0 {
						if len(*bp) > 0 {
							if previousWasEmpty {
								*bp = append(*bp, '\n')
							}
							*bp = append(*bp, '\n')
						}
						*bp = append(*bp, indent...)
						if needsCompress {
							inSpace := false
							for j := 0; j < contentEnd; j++ {
								c := contentPart[j]
								if c == ' ' || c == '\t' {
									if !inSpace {
										*bp = append(*bp, ' ')
										inSpace = true
									}
								} else {
									*bp = append(*bp, c)
									inSpace = false
								}
							}
						} else {
							*bp = append(*bp, contentPart[:contentEnd]...)
						}
						isEmpty = false
					}
				}
			}

			previousWasEmpty = isEmpty
			start = i + 1
		}
	}

	result := string(*bp)

	if hasUnwanted {
		result = unwantedCharReplacer.Replace(result)
	}
	// Entity decoding is intentionally not performed:
	// both production callers feed text the HTML parser already decoded once,
	// and a second decode would strip an escape level that is visible page content (see normalizeText).
	return result
}

// WalkNodes traverses the HTML node tree iteratively using an explicit stack to avoid potential stack overflow on deeply nested documents.
// The fn callback is called for each node. If fn returns false,
// traversal stops for that branch (node's children are not visited).
// The stack is a pooled slice to reduce allocations.
//
// The walk is uncapped. A former 50,000-node stop silently truncated large documents: media, links,
// <base>, the h1/h2 title fallback, link text, table rows, and the placeholder counters were all dropped past that point,
// while other passes over the same document (the text pass, sanitization, CleanContentNode) run uncapped, so the results disagreed with each other.
// The cap also contradicted Config.MaxInputSize: a legal 50MB document can contain far more than 50,000 nodes.
//
// What bounds the work instead: MaxInputSize bounds the parse and therefore the node count,
// and MaxDepth bounds the stack's depth. The stack holds one pointer per pending sibling,
// so its worst case is a flat document with millions of children directly under one parent.
// Bounding this by dropping nodes would reintroduce the silent truncation; documents that large are better handled by lowering MaxInputSize.
// (Measured on a 7MB, 1M-node document: 22MB of stack growth, against 61MB for the parsed DOM itself.)
func WalkNodes(node *html.Node, fn func(*html.Node) bool) {
	// Background ctx disables cancellation: Err() is always nil, so the per-node
	// check behaves exactly as before the ctx-aware variant existed.
	_ = WalkNodesCtx(context.Background(), node, fn)
}

// WalkNodesCtx is WalkNodes with cooperative cancellation: a non-blocking ctx check on every
// node abandons the whole traversal and returns ctx.Err() once the context is done.
// fn's contract is unchanged (false prunes the subtree); the error return is the only
// cancellation signal. A nil ctx behaves like WalkNodes (no cancellation).
func WalkNodesCtx(ctx context.Context, node *html.Node, fn func(*html.Node) bool) error {
	if node == nil || fn == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// Use pooled stack to avoid allocation
	stackPtr := GetNodeSlice()
	defer PutNodeSlice(stackPtr)
	stack := *stackPtr

	stack = append(stack, node)

	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			// Update the pointer for pool return, then abandon the traversal.
			*stackPtr = stack
			return err
		}
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if !fn(n) {
			continue
		}

		// Push children right-to-left (LastChild -> PrevSibling) so the first child pops next:
		// document order falls out of the stack without the in-place segment reversal a left-to-right push required.
		for child := n.LastChild; child != nil; child = child.PrevSibling {
			stack = append(stack, child)
		}
	}

	// Update the pointer for pool return
	*stackPtr = stack
	return nil
}

// FindElementByTag returns the first element node with the given tag name found in a pre-order traversal of doc, or nil if none exists.
//
// Callers look for document-level landmarks — <body> (extractArticleNode's fallback) or <base> (link base-URL detection) — and the article-title fallback looks for the first <h1> inside the selected article node, where several may exist. The walk stops descending once a match is found: fn returning false prunes the subtree, and the result!=nil guard prunes every later branch, so no later match can overwrite the first (the previous implementation overwrote result on every match and returned the LAST occurrence — invisible while every caller searched for page-unique tags).
func FindElementByTag(doc *html.Node, tagName string) *html.Node {
	var result *html.Node
	WalkNodes(doc, func(n *html.Node) bool {
		if result != nil {
			return false
		}
		if n.Type == html.ElementNode && n.Data == tagName {
			result = n
			return false
		}
		return true
	})
	return result
}

// rawTextSkipTag reports whether the element's subtree is raw text (script/ style/noscript) whose contents are code, not visible text. It is the skip GetTextContent and TextContentLength apply on BOTH the fast and the general path — the fast path must check it too, or <script>alert(1)</script> would return its body on one shape and "" on another (the divergence the general path's skip exists to prevent after the "evil()click" link-title leak).
func rawTextSkipTag(tag string) bool {
	switch tag {
	case "script", "style", "noscript":
		return true
	}
	return false
}

// GetTextContent returns the concatenated text of node and its descendants with surrounding whitespace trimmed. It returns "" for a nil node.
func GetTextContent(node *html.Node) string {
	return textContentImpl(node, false)
}

// GetVisibleTextContent is GetTextContent with the full ExtractionSkipTag policy applied:
// template/svg/math/head/title subtrees are skipped in addition to script/style/noscript.
// It is the text source for plain-path table cells and captions:
// the token path skips those subtrees in writeTokenText and the content collector prunes them,
// so the plain path (inline formats "none") must skip them too — otherwise inert template markup leaks into a rendered cell while its anchors vanish from Result.Links (text without a matching URL, exactly what the lockstep design prevents). Title extraction keeps plain GetTextContent (<title> text is wanted there).
func GetVisibleTextContent(node *html.Node) string {
	return textContentImpl(node, true)
}

// textContentImpl is the shared collector behind GetTextContent (skipVisible false:
// raw text only) and GetVisibleTextContent (skipVisible true: raw text plus ExtractionSkipTag).
// Every skip point — root guard, fast path, walk — must consult the same predicate,
// or the two paths disagree (the divergence the raw-text root guard exists to prevent).
func textContentImpl(node *html.Node, skipVisible bool) string {
	if node == nil {
		return ""
	}

	// Skipped roots return "" on every path;
	// the check must precede the fast path below or a bare <script>alert(1)</script> root would return its body here and "" through the general path.
	if node.Type == html.ElementNode {
		if raw := rawTextSkipTag(node.Data); raw || (skipVisible && ExtractionSkipTag(node.Data)) {
			return ""
		}
	}

	// Fast path: an element whose only child is a single text node that needs no normalization (no newline or NBSP) yields just the trimmed text — no tree walk, pooled buffer, or closure. GetTextContent is the hottest allocator in extraction (invoked once per <a>, table cell, and title candidate), and the common <a>link</a> / <td>cell</td> shape hits this path,
	// skipping a closure heap-escape and two pool round-trips per call with zero allocations.
	// Output is identical to the general path for this subtree shape.
	if node.Type == html.ElementNode {
		if c := node.FirstChild; c != nil && c.NextSibling == nil && c.Type == html.TextNode {
			if data := c.Data; !textNeedsNormalization(data) {
				return trimASCIISpaceAndNBSP(data)
			}
		}
	}

	// Use a capacity-retaining pooled []byte rather than BuilderPool:
	// a pooled []byte keeps its backing array across calls (reset with [:0]),
	// whereas strings.Builder.Reset() drops the buffer, forcing a fresh allocation on every call.
	// GetTextContent is invoked once per <a>/table cell, so this is a hot allocation point.
	bp := GetByteBuf()
	defer PutByteBuf(bp)

	prevEndedWithSpace := false

	WalkNodes(node, func(n *html.Node) bool {
		// Skip raw-text subtrees: their contents are code, not visible text.
		// The main extraction pass skips these via IsNonContentElement;
		// a link title built from GetTextContent used to concatenate script bodies into the title ("evil()click") on the unsanitized ExtractAllLinks path.
		if n.Type == html.ElementNode {
			if raw := rawTextSkipTag(n.Data); raw || (skipVisible && ExtractionSkipTag(n.Data)) {
				return false
			}
		}
		if n.Type == html.TextNode {
			data := n.Data
			dataLen := len(data)
			if dataLen == 0 {
				return true
			}

			// Single-pass: trim, normalize NBSP+newlines (entities are left alone — the HTML parser already decoded them once). The trim bounds come from the shared scan (see asciiSpaceAndNBSPBounds).
			start, endEx := asciiSpaceAndNBSPBounds(data)
			if start >= endEx {
				prevEndedWithSpace = true
				return true
			}

			// Track leading/trailing spaces for inter-node spacing
			startedWithSpace := start > 0
			endedWithSpace := endEx < dataLen

			// Extract trimmed content and apply normalizations in one pass
			trimmed := data[start:endEx]

			// textNeedsNormalization checks exactly the two triggers the per-byte loop it replaced tests for (newline/CR, NBSP); a false result proves the normalization pass below is an identity.
			var text string
			if !textNeedsNormalization(trimmed) {
				text = trimmed
			} else {
				// Build normalized text in a pooled scratch buffer.
				nb := GetByteBuf()
				for i := 0; i < len(trimmed); i++ {
					c := trimmed[i]
					switch {
					case c == '\n' || c == '\r':
						*nb = append(*nb, ' ')
					case c == 0xC2 && i+1 < len(trimmed) && trimmed[i+1] == 0xA0:
						*nb = append(*nb, ' ')
						i++
					default:
						*nb = append(*nb, c)
					}
				}
				text = string(*nb)
				PutByteBuf(nb)
			}

			if text != "" {
				needsSpace := prevEndedWithSpace
				if !needsSpace && len(*bp) > 0 {
					needsSpace = startedWithSpace
				}
				if len(*bp) > 0 && needsSpace {
					*bp = append(*bp, ' ')
				}
				*bp = append(*bp, text...)
			}
			prevEndedWithSpace = endedWithSpace
		}
		return true
	})
	return string(*bp)
}

// TextContentLength returns the byte length GetTextContent(node) would produce,
// without materializing the concatenated string.
// Callers that only compare text lengths (article-vs-parent dominance, listing dominance,
// the confidence body ratio) previously allocated a whole-subtree string per call via GetTextContent and used nothing but its len(); this twin computes the same length with zero allocations.
//
// Equivalence contract: for every node, TextContentLength(n) == len(GetTextContent(n)).
// The traversal mirrors GetTextContent's general path exactly — same subtree skips,
// same edge trims, same inter-node space rules — with the buffer replaced by a running total and each text node's normalized length computed by scan (normalizedLength) instead of by building the normalized string. TestTextContentLengthMatchesGetTextContent pins the two together; any behavior change to GetTextContent must be mirrored here.
func TextContentLength(node *html.Node) int {
	if node == nil {
		return 0
	}

	// Raw-text roots return 0 on every path,
	// mirroring GetTextContent's guard before its fast path (same divergence, same fix).
	if node.Type == html.ElementNode && rawTextSkipTag(node.Data) {
		return 0
	}

	// Fast path: mirror GetTextContent's single-text-child fast path.
	if node.Type == html.ElementNode {
		if c := node.FirstChild; c != nil && c.NextSibling == nil && c.Type == html.TextNode {
			if data := c.Data; !textNeedsNormalization(data) {
				return len(trimASCIISpaceAndNBSP(data))
			}
		}
	}

	total := 0
	prevEndedWithSpace := false

	WalkNodes(node, func(n *html.Node) bool {
		if n.Type == html.ElementNode && rawTextSkipTag(n.Data) {
			return false
		}
		if n.Type == html.TextNode {
			data := n.Data
			dataLen := len(data)
			if dataLen == 0 {
				return true
			}

			start, endEx := asciiSpaceAndNBSPBounds(data)
			if start >= endEx {
				prevEndedWithSpace = true
				return true
			}

			startedWithSpace := start > 0
			endedWithSpace := endEx < dataLen

			// trimmed is nonempty and starts/ends with non-whitespace bytes (the shared scan stopped there),
			// so its normalized form is never empty — mirroring GetTextContent's `if text != ""` guard,
			// which is therefore always true here, kept as a defensive mirror.
			textLen := normalizedLength(data[start:endEx])
			if textLen > 0 {
				needsSpace := prevEndedWithSpace
				if !needsSpace && total > 0 {
					needsSpace = startedWithSpace
				}
				if total > 0 && needsSpace {
					total++
				}
				total += textLen
			}
			prevEndedWithSpace = endedWithSpace
		}
		return true
	})
	return total
}

// normalizedLength returns the length GetTextContent would produce for the same text,
// computed by byte scan: GetTextContent maps '\n' AND '\r' to a space (1→1 — normalizeText DROPS '\r', the divergence documented on normalizeText) and folds the NBSP pair (2→1); every other byte passes through unchanged. textNeedsNormalization tests the newline and NBSP triggers only, so for trigger-free input this equals len(s).
func normalizedLength(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			n++ // becomes a space in GetTextContent; normalizeText drops it
		case 0xC2:
			if i+1 < len(s) && s[i+1] == 0xA0 {
				n++ // NBSP pair folds to one space
				i++
			} else {
				n++
			}
		default:
			n++
		}
	}
	return n
}

// HasControlByte reports whether s contains a C0 control byte (< 0x20) or DEL (0x7F) —
// the byte class IsValidURL rejects on every collected URL. Base-composition gates run it
// so a detected or caller-supplied base must pass the same byte class as the URLs it steers:
// HTML attribute values preserve embedded LF/CR/tab, those bytes survive both TrimSpace and
// the scheme test (which strips them only for its own comparison), and they flow raw into
// every URL resolved against the base — a raw LF inside a Markdown destination terminates
// it, breaking the link for every conforming renderer.
func HasControlByte(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7F {
			return true
		}
	}
	return false
}

// IsValidURL checks if a URL is valid and safe for processing.
// This is a centralized URL validation function with size limits for security.
func IsValidURL(url string) bool {
	urlLen := len(url)
	if urlLen == 0 {
		return false
	}
	// data: URLs are exempt from the maxURLLength gate: they carry their own,
	// much larger ceiling (maxDataURILength) inside the data: branch below,
	// and legitimate base64 images routinely exceed maxURLLength.
	// This mirrors isSafeURIWithAudit's exemption (sanitize.go); before it,
	// this gate made the maxDataURILength check unreachable and every real inline base64 image was silently dropped at collection while the sanitizer kept it.
	isDataURL := urlLen >= 5 && strings.EqualFold(url[:5], "data:")
	if urlLen > maxURLLength && !isDataURL {
		return false
	}

	// SECURITY: Reject dangerous schemes (javascript:, vbscript:,
	// file:) and their protocol-relative forms before the format checks below.
	// IsValidURL is a format validator reached by paths that deliberately bypass the DOM sanitizer:
	// ExtractAllLinks skips sanitization,
	// and the raw-HTML video/audio scan reads pre-sanitization HTML.
	// Without this gate a URL such as "javascript:alert(1).mp4" passed because its first byte 'j' is alphanumeric and the char scan below only blocks control bytes and <>"'. containsDangerousScheme applies the same Unicode/C0/whitespace normalization as the DOM sanitizer, so disguised schemes (leading C0 controls, embedded tab/LF/CR, fullwidth) are blocked identically here.
	if containsDangerousScheme(url) {
		return false
	}

	// Special handling for data URLs - stricter validation with size limit.
	//
	// SECURITY: the media-type policy must match the DOM sanitizer exactly.
	// IsValidURL gates paths that deliberately bypass sanitization (ExtractAllLinks,
	// the raw-HTML video/audio scan),
	// so without the safeMediaTypes whitelist a percent-encoded data URL declaring a script-executing type — "data:image/svg+xml,%3Csvg onload=…%3E" contains no raw <>"' and passed the charset scan below — would reach results as a clickable link. dataURLMediaType is shared with isValidDataURLWithAudit so the two gates enforce one policy (see isSafeURIWithAudit).
	// isDataURL (see its definition above) folds case on the scheme prefix:
	// schemes are case-insensitive (RFC 3986 §3.1) and isValidDataURLWithAudit folds the same test,
	// so the two gates share one policy.
	// A case-sensitive test let "DATA:text/html,…" skip the whitelist while "DATA:image/png" images were rejected.
	if isDataURL {
		if urlLen > maxDataURILength {
			return false
		}
		// commaIdx <= 5 covers a missing comma and "data:,…" (empty media part).
		commaIdx := strings.IndexByte(url, ',')
		if commaIdx <= 5 {
			return false
		}
		mediaType, ok := dataURLMediaType(url[5:commaIdx])
		if !ok || !isValidMediaType(mediaType) || !isSafeMediaType(mediaType) {
			return false
		}
		// The data-part scan is deliberately STRICTER than isValidDataURLWithAudit's (see the counterpart comment there):
		// that gate decides whether the attribute may stay in the sanitized DOM (browsers strip \r\n while decoding folded base64), while this one decides whether the URL may enter output text — and a raw newline breaks a Markdown link destination while non-ASCII bytes are never percent-encoded on output. A data: URL can pass the sanitizer and still be declined here, never the reverse for these byte classes.
		for i := commaIdx + 1; i < urlLen; i++ {
			b := url[i]
			if b < 32 || b > 126 || b == '<' || b == '>' || b == '"' || b == '\'' || b == '\\' {
				return false
			}
		}
		return true
	}

	// Validate non-data URLs: check for dangerous characters
	for i := range urlLen {
		b := url[i]
		if b < 32 || b == 127 || b == '<' || b == '>' || b == '"' || b == '\'' {
			return false
		}
	}

	// Protocol-relative URLs ("//host/path") need no dedicated branch here:
	// their dangerous-scheme disguises ("//javascript:…",
	// "// javascript:…") were already rejected above by containsDangerousScheme,
	// whose protocolRelativeBlockedPrefixes table is a superset of the literal prefix list a former block used to re-check (an unconsolidated copy of the scheme policy that could drift from the tables); benign ones fall through to the '/' branch below, which accepts them exactly as the block's early return did.

	// Accept absolute URLs (scheme is case-insensitive per RFC 3986 §3.1).
	if hasHTTPScheme(url) {
		return true
	}

	// At this point, urlLen > 0 (verified by the urlLen == 0 check at function start)
	// Accept relative URLs and paths (starting with / or .)
	// But reject path traversal patterns
	firstChar := url[0]
	if firstChar == '/' {
		// Block path traversal attempts like /\/, /../
		if urlLen > 1 && (url[1] == '\\' || (url[1] == '.' && (urlLen == 2 || url[2] == '.' || url[2] == '/'))) {
			return false
		}
		return true
	}
	if firstChar == '.' {
		// Block directory traversal in both separator spellings:
		// the '/' branch above rejects ".."- and backslash-led forms,
		// so this branch blocks their counterparts ("../", "..\",
		// and the ".\..\" spelling of the same parent walk) for the same traversal intent.
		if strings.HasPrefix(url, "./.") || strings.HasPrefix(url, "../") ||
			strings.HasPrefix(url, "..\\") || strings.HasPrefix(url, ".\\..\\") {
			return false
		}
		return true
	}

	// Accept alphanumeric paths (legitimate filenames like img1.jpg,
	// video.mp4) but reject paths starting with special characters that might be used in injection attacks
	if (firstChar >= 'a' && firstChar <= 'z') ||
		(firstChar >= 'A' && firstChar <= 'Z') ||
		(firstChar >= '0' && firstChar <= '9') {
		return true
	}

	return false
}

// imgHasValidSrc reports whether an <img> node carries a src attribute whose value is a valid URL.
// It mirrors the src validation in parseImageNode (extract.go):
// any src whose value fails IsValidURL yields false, and a node with no src at all yields false.
// The text-extraction pass uses this to decide whether to emit an [IMAGE:n] placeholder,
// keeping its count in lockstep with extractImagesAndLinks (which assigns positions only to imgs that parseImageNode accepts) so unmatched placeholders cannot leak into output.
func imgHasValidSrc(n *html.Node) bool {
	if n == nil {
		return false
	}
	hasSrc := false
	for _, attr := range n.Attr {
		if attr.Key == "src" {
			if !IsValidURL(attr.Val) {
				return false
			}
			hasSrc = true
		}
	}
	return hasSrc
}

// extractPaddingLeft extracts the padding-left value from an HTML element's style attribute.
// It parses the CSS style attribute and returns the padding-left value in points (pt).
// Returns 0 if padding-left is not found or cannot be parsed.
//
// Examples:
//   - "padding-left:18pt" → 18
//   - "padding-left:63pt;" → 63
//   - "PADDING-LEFT: 30pt" → 30 (the shared declaration matcher folds case)
//   - "padding-left: 1.5em" → 0 (only pt is supported)
//   - "" → 0
func extractPaddingLeft(node *html.Node) int {
	if node == nil || node.Type != html.ElementNode {
		return 0
	}

	// Get the style attribute
	var styleAttr string
	for _, attr := range node.Attr {
		if attr.Key == "style" {
			styleAttr = attr.Val
			break
		}
	}

	if styleAttr == "" {
		return 0
	}

	// The shared declaration matcher (cssDeclarationValue) replaces the former case-sensitive regex,
	// which silently dropped the indentation of "PADDING-LEFT:
	// 30pt" while text-align's matcher accepted the uppercase form — one inline style, two normalization rules.
	value, ok := cssDeclarationValue(styleAttr, "padding-left")
	if !ok {
		return 0
	}
	// Only the pt unit feeds the indentation levels;
	// TrimSuffix keeps the regex's accepted set (a bare number was already rejected).
	number, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(value), "pt"), 64)
	if err != nil {
		return 0
	}
	return int(number)
}

// getIndentLevel returns the indentation level (0-3) based on padding-left value.
func getIndentLevel(paddingLeft int) int {
	switch {
	case paddingLeft <= 18:
		return 0
	case paddingLeft <= 40:
		return 1
	case paddingLeft <= 80:
		return 2
	default:
		return 3
	}
}

// getListPrefix returns the Markdown list prefix based on padding-left value.
// This converts CSS padding-left to Markdown list nesting format.
// Example:
//   - 0-18pt   → "" (no prefix, root level)
//   - 19-40pt  → "  - " (level 1, 2 spaces indent)
//   - 41-80pt  → "    - " (level 2, 4 spaces indent)
//   - >80pt    → "      - " (level 3, 6 spaces indent)
func getListPrefix(paddingLeft int) string {
	level := getIndentLevel(paddingLeft)
	switch level {
	case 0:
		return "" // Root level, no bullet
	case 1:
		return "  - " // Level 1: 2 spaces + "- "
	case 2:
		return "    - " // Level 2: 4 spaces + "- "
	case 3:
		return "      - " // Level 3: 6 spaces + "- "
	default:
		return ""
	}
}

// listOrdinalCache memoizes each <li>'s 1-based ordinal within its <ol> ancestor for the
// lifetime of one text-extraction walk. The former per-item forward scan from the list's
// first child made a k-item list cost k(k-1)/2 element visits — ~10-25s of CPU for the
// ~100k items a 1MB hostile <ol> produces, hours at the 50MB input cap — because
// extractTextWithStructure asks for the prefix of EVERY block element. ordinalOf walks a
// list's subtree once and caches every <li> it contains, so each list pays one O(k) scan
// and later items read the map.
type listOrdinalCache struct {
	ordinals map[*html.Node]int
}

func newListOrdinalCache() *listOrdinalCache {
	return &listOrdinalCache{ordinals: make(map[*html.Node]int)}
}

// ordinalOf returns node's 1-based ordinal within its <ol> ancestor: the count of <li>
// elements in that list's subtree that precede node in document order, plus one — the
// number a browser's list-item counter shows (a <li> inside a wrapper element still
// occupies its place in the list's sequence, which the former parent-local scan ignored).
// A nil cache falls back to the uncached scan (standalone/test use).
func (c *listOrdinalCache) ordinalOf(node, listParent *html.Node) int {
	if c == nil {
		return scanListOrdinal(node, listParent)
	}
	if ord, ok := c.ordinals[node]; ok {
		return ord
	}
	if listParent == nil {
		return 1
	}
	ord := 1
	// Pre-order walk over the list's ENTIRE subtree — NO abort at node. An earlier
	// revision aborted the walk once node was reached, which kept only the prefix cached
	// and made every later request re-walk that prefix: k² map-lookup visits overall —
	// the very quadratic this cache exists to remove (measured at 2-6× the pre-cache
	// sibling scan, timing a 100k-item <ol> out past the default processing timeout).
	// Walking the whole list once warms every ordinal in one O(k) pass; all later
	// requests are map reads. NESTED lists are skipped entirely — a nested list's items
	// belong to the nested list's own counter (the browser's "1. a / 1. b / 2. c"
	// rendering); counting them into the outer sequence both inflated outer ordinals and
	// cached the inner lis with foreign numbers.
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n != listParent && n.Type == html.ElementNode && (n.Data == "ul" || n.Data == "ol") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "li" {
			if _, done := c.ordinals[n]; !done {
				c.ordinals[n] = ord
			}
			ord++
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(listParent)
	if ord, ok := c.ordinals[node]; ok {
		return ord
	}
	// Defensive: node was not reached under listParent (mismatched arguments —
	// unreachable in production, where listParent is node's own nearest list ancestor).
	return scanListOrdinal(node, listParent)
}

// scanListOrdinal is the uncached ordinal scan: node's 1-based prefix ordinal within
// listParent's subtree (see ordinalOf for the semantics).
func scanListOrdinal(node, listParent *html.Node) int {
	if listParent == nil {
		return 1
	}
	ord := 1
	found := false
	var walk func(n *html.Node) bool
	walk = func(n *html.Node) bool {
		if n != listParent && n.Type == html.ElementNode && (n.Data == "ul" || n.Data == "ol") {
			return true // nested list: its items belong to its own counter (see ordinalOf)
		}
		if n.Type == html.ElementNode && n.Data == "li" && n != node {
			ord++
		}
		if n == node {
			found = true
			return false
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if !walk(child) {
				return false
			}
		}
		return true
	}
	walk(listParent)
	if !found {
		return 1 // node not reached under listParent — defensive, mirrors the no-ancestor case
	}
	return ord
}

// listItemPrefixCached returns the Markdown marker for a <li> node derived from its DOM context rather than CSS padding: "- " for items inside <ul> and "N. " (1-based) for items inside <ol>, indented two spaces per enclosing list for nesting. Returns "" if node is not a <li> or has no list ancestor.
//
// HTML lists typically rely on the browser's default <ul>/<ol> styling and carry no inline padding-left, so getListPrefix alone emitted no marker and consecutive items collapsed into a single Markdown paragraph. Using the list structure fixes that.
//
// cache is an optional walk-scoped ordinal cache; nil falls back to per-item sibling counting.
//
// SECURITY: the <ol> ordinal is O(preceding siblings) per item; a walk calling this for
// every <li> of a long list is quadratic without a cache. Production callers must thread
// a walk-scoped *listOrdinalCache through blockListPrefix.
func listItemPrefixCached(node *html.Node, cache *listOrdinalCache) string {
	if node == nil || node.Type != html.ElementNode || node.Data != "li" {
		return ""
	}

	// Count enclosing lists; the nearest one determines the marker kind.
	depth := 0
	var listParent *html.Node
	for p := node.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && (p.Data == "ul" || p.Data == "ol") {
			depth++
			if listParent == nil {
				listParent = p
			}
		}
	}
	if depth == 0 {
		return "" // malformed <li> with no list ancestor
	}

	indent := strings.Repeat("  ", depth-1)
	if listParent.Data == "ol" {
		// 1-based prefix ordinal within the list (cached per walk).
		return indent + strconv.Itoa(cache.ordinalOf(node, listParent)) + ". "
	}
	return indent + "- "
}

// definitionPrefix returns the Markdown definition marker for a <dd> node:
// ": " indented two spaces per enclosing <dl> for nesting.
// Returns "" if node is not a <dd> or has no <dl> ancestor.
//
// HTML definition lists rely on browser default styling and carry no inline padding,
// so each <dd> is marked explicitly to keep terms and definitions visually distinct and prevent them from collapsing into one paragraph.
func definitionPrefix(node *html.Node) string {
	if node == nil || node.Type != html.ElementNode || node.Data != "dd" {
		return ""
	}
	depth := 0
	for p := node.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == "dl" {
			depth++
		}
	}
	if depth == 0 {
		return "" // malformed <dd> with no <dl> ancestor
	}
	return strings.Repeat("  ", depth-1) + ": "
}

// blockListPrefix returns the Markdown prefix (marker + indentation) to emit before a block element's content. <li> nodes use DOM-based list markers,
// <dd> nodes use the definition marker,
// h1–h6 use their ATX heading marker (headings are structural content: without the marker,
// heading levels silently collapse into plain paragraphs in the structured text output,
// which already carries Markdown list markers and table syntax);
// other indented blocks fall back to the padding-left heuristic. Returns "" when no prefix applies.
// ordinals is the walk-scoped <li> ordinal cache (see listOrdinalCache): the extraction walk
// calls this for every block element, so an uncached <ol> ordinal scan is quadratic on long lists.
// A nil cache falls back to the uncached scan (standalone/test use).
func blockListPrefix(node *html.Node, ordinals *listOrdinalCache) string {
	if node == nil || node.Type != html.ElementNode {
		return ""
	}
	switch node.Data {
	case "li":
		return listItemPrefixCached(node, ordinals)
	case "dd":
		return definitionPrefix(node)
	}
	if marker := headingMarker(node.Data); marker != "" {
		return marker
	}
	paddingLeft := extractPaddingLeft(node)
	if paddingLeft > 0 {
		return getListPrefix(paddingLeft)
	}
	return ""
}

// headingMarker returns the Markdown ATX prefix for a heading tag ("# " for h1 through "###### " for h6), or "" for other tags.
func headingMarker(tag string) string {
	switch tag {
	case "h1":
		return "# "
	case "h2":
		return "## "
	case "h3":
		return "### "
	case "h4":
		return "#### "
	case "h5":
		return "##### "
	case "h6":
		return "###### "
	}
	return ""
}
