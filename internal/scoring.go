package internal

import (
	"context"
	"strings"

	"golang.org/x/net/html"
)

// ShouldRemoveElement determines if a node should be removed from the content tree,
// delegating to the shared default Scorer. CleanContentNode calls it for every element,
// so it is production surface rather than a test entry point.
func ShouldRemoveElement(n *html.Node) bool {
	return getDefaultScorer().ShouldRemove(n)
}

// contentMetrics holds all metrics collected during a single DOM traversal.
type contentMetrics struct {
	paragraphCount int
	headingCount   int
	textLength     int
	linkTextLength int
	blockCount     int
	linkCount      int
	commaCount     int
	sentenceCount  int
	digitCount     int
}

// metricsSkipTags lists tags whose subtrees are excluded from content scoring,
// in addition to IsNonContentElement (script/style/noscript/nav/aside/footer/ header).
// It delegates to ExtractionSkipTag:
// template/svg/math/head/title are skipped by the extraction passes too (text pass, collector,
// table token emitter), so their internal text never appears in extracted output and the score is consistent with extraction regardless of whether SanitizeDOM has removed the tags.
//
// Switch-based for the same hot-path reason as the element classifications in elements.go:
// this test runs per element on every scoring walk.
func metricsSkipTags(tag string) bool {
	return ExtractionSkipTag(tag)
}

// collectContentMetrics collects all scoring metrics in a single DOM traversal.
// This is more efficient than calling separate functions for each metric.
// Optimized with inline NBSP handling to avoid function call overhead.
//
// The subtree skip set (including ShouldRemoveElement) always reflects the SHARED default scorer's policy, even when a custom ScoringConfig is in play: that config's RemovePatterns affects only the node-level guard in scoreWithMetrics. NewDefaultScorerWithConfig is a test/calibration surface,
// so the mixed granularity is documented here rather than unified.
func collectContentMetrics(node *html.Node) contentMetrics {
	return collectContentMetricsMemo(node, nil)
}

// collectContentMetricsMemo is collectContentMetrics with an optional walk-scoped memo of
// article-element subtree metrics. metrics(n) is a pure function of the tree — the
// inside-link flag at n is fixed by n's ancestor chain and the skip rules are node-local —
// so an entry is reusable by every later measurement of the same subtree, and a memo hit at
// an article node returns WITHOUT descending, collapsing the nested-card-spine cost (each
// level of an <article> spine measures the same deep text) from text × depth re-folds to
// one fold plus per-level lookups. Entries exist only for article elements — the only
// nodes the listing ratio loop measures directly — bounding the map by the document's
// <article> count (≤ node count ≤ MaxInputSize/10). memo may be nil (plain measurement).
func collectContentMetricsMemo(node *html.Node, memo map[*html.Node]contentMetrics) contentMetrics {
	// A bottom-up fold mirroring foldAndScore's shape (minus candidate recording), for two
	// security-relevant reasons the former shared-accumulator pre-order walk could not offer:
	//
	//  1. Link-nesting tracking instead of a per-text-node parent-chain scan: resolving
	//     "is this text inside a link?" by walking n.Parent per text node cost
	//     O(textNodes × depth) — a 500-deep wrapper chain over millions of tiny text leaves
	//     (feasible at the 50MB input cap) burned ~2.5×10⁹ pointer hops per call, and the
	//     climb loop invokes this once per ancestor step, multiplying it again. Carrying an
	//     insideLink flag down the traversal keeps the whole pass O(N) at any depth.
	//  2. The paragraph gate (count a <p> only when its subtree carries text) needs each
	//     <p>'s own folded text, which only a per-node return value can provide.
	//
	// The initial insideLink comes from the ROOT's own ancestors, not a hardcoded false:
	// the old per-text-node parent walk counted an <a> ancestor ABOVE the fold root (an
	// anchor-wrapped <article> card is valid HTML5), and isListingContainer/classifyResiduals
	// consume that ratio. One O(depth) ancestor walk per call restores the old accounting
	// while the per-text-node cost stays gone; the root's own <a>-ness (if node IS an <a>)
	// flips the flag inside the fold exactly as the old parent walk saw it from the text side.
	if node == nil {
		return contentMetrics{}
	}
	initialInsideLink := false
	for p := node.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == "a" {
			initialInsideLink = true
			break
		}
	}
	var fold func(n *html.Node, insideLink bool) contentMetrics
	fold = func(n *html.Node, insideLink bool) contentMetrics {
		if n == nil {
			return contentMetrics{}
		}
		if m, ok := memo[n]; ok {
			return m
		}
		if n.Type == html.ElementNode {
			// Skip subtrees that carry no extractable main-content text.
			// This mirrors ExtractTextWithStructureAndImages (which skips IsNonContentElement) and prevents script/style/svg/nav/header text from inflating a candidate's content metrics. Without it,
			// pages that inline large script payloads (e.g.
			// VitePress SSR data) score wildly differently depending on whether SanitizeDOM has removed those tags, and the article extractor can pick the wrong node.
			//
			// ShouldRemoveElement is also checked so that class/id-based removal targets (nav containers,
			// ad slots, widgets, etc.) do not inflate ancestor scores. Without this,
			// an anonymous wrapper div around a mega-menu can outscore the real article body;
			// when CleanContentNode then strips the wrapper's children, the extraction yields empty output.
			// Pruning (not merely not-contributing) matches WalkNodes' false return: a skip
			// subtree is excluded entirely.
			if isSkipElement(n) || metricsSkipTags(n.Data) || ShouldRemoveElement(n) {
				// An article-marked removal target is deterministic empty; store it so later
				// measurements of the same subtree hit instead of re-walking.
				if memo != nil && n.Data == "article" {
					memo[n] = contentMetrics{}
				}
				return contentMetrics{}
			}
			var m contentMetrics
			if isBlockElementForScoring(n.Data) {
				m.blockCount++
			}
			isParagraph := n.Data == "p"
			switch n.Data {
			case "h1", "h2", "h3", "h4", "h5", "h6":
				m.headingCount++
			case "a":
				m.linkCount++
			}
			childInsideLink := insideLink || n.Data == "a"
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				cm := fold(child, childInsideLink)
				m.blockCount += cm.blockCount
				m.paragraphCount += cm.paragraphCount
				m.headingCount += cm.headingCount
				m.linkCount += cm.linkCount
				m.textLength += cm.textLength
				m.linkTextLength += cm.linkTextLength
				m.commaCount += cm.commaCount
				m.sentenceCount += cm.sentenceCount
				m.digitCount += cm.digitCount
			}
			// Paragraph gate, applied identically to foldAndScore (the consistency test pins
			// the two paths together): an empty <p> — ~4 input bytes, auto-closed by the
			// parser — must not count toward the bonus.
			if isParagraph && m.textLength > 0 {
				m.paragraphCount++
			}
			if memo != nil && n.Data == "article" {
				memo[n] = m
			}
			return m
		}
		if n.Type == html.TextNode {
			var m contentMetrics
			// Inline NBSP normalization:
			// Contains is the vectorized equivalent of the byte-pair scan it replaces,
			// and the conditional ReplaceAll avoids the copy bytes.Replace would make on NBSP-free text.
			var textData string
			if data := n.Data; strings.Contains(data, "\u00a0") {
				textData = strings.ReplaceAll(data, "\u00a0", " ")
			} else {
				textData = data
			}

			text := strings.TrimSpace(textData)
			if text != "" {
				m.textLength += len(text)
				comma, sentence, digit := countTextSignals(text)
				m.commaCount += comma
				m.sentenceCount += sentence
				m.digitCount += digit

				// Text inside a link feeds the link-density metric (insideLink carried down
				// from the enclosing <a>, no parent walk).
				if insideLink {
					m.linkTextLength += len(text)
				}
			}
			return m
		}
		// Document/doctype/comment nodes: walk children with the flag unchanged,
		// mirroring WalkNodes' descent through non-content node types.
		var m contentMetrics
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			cm := fold(child, insideLink)
			m.blockCount += cm.blockCount
			m.paragraphCount += cm.paragraphCount
			m.headingCount += cm.headingCount
			m.linkCount += cm.linkCount
			m.textLength += cm.textLength
			m.linkTextLength += cm.linkTextLength
			m.commaCount += cm.commaCount
			m.sentenceCount += cm.sentenceCount
			m.digitCount += cm.digitCount
		}
		return m
	}
	return fold(node, initialInsideLink)
}

// calculateDensityFromMetrics calculates content density from collected metrics.
// Density is the average text length per block element,
// scaled so that charsPerBlockForFullDensity characters per block maps to 1.0 and clamped to [0,1].
// Only block-level elements are counted (not inline formatting tags),
// so prose with heavy <span>/<em> markup is not misread as low density the way a total-tag count did.
func calculateDensityFromMetrics(m contentMetrics) float64 {
	if m.textLength == 0 {
		return 0
	}
	if m.blockCount == 0 {
		return 1.0
	}
	density := float64(m.textLength) / float64(m.blockCount) / charsPerBlockForFullDensity
	if density > 1.0 {
		return 1.0
	}
	return density
}

// countTextSignals counts, in a single byte pass, the prose signals the scorer reads per text node:
// ASCII and fullwidth commas, sentence terminators (ASCII .
// ! ? plus the CJK ideographic full stop and the fullwidth ！？), and ASCII digit bytes.
// The comma and digit streams visit every byte (strings.Count / countDigitBytes semantics — no blind spots), while the sentence stream mirrors the countSentenceTerminators reference oracle (scoring_test.go) byte-for-byte, including its 2-byte blind spot after an E3/EF lead on invalid UTF-8. The fullwidth-comma check therefore runs BEFORE the sentence skip gate: inside the blind spot the sentence counter must ignore a swallowed EF BC sequence, but the comma counter must still count a "，" there. The equivalence is locked by TestCountTextSignalsMatchesReference.
func countTextSignals(text string) (comma, sentence, digit int) {
	sentenceSkip := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == ',' {
			comma++
		} else if c >= '0' && c <= '9' {
			digit++
		}
		// ， U+FF0C = EF BC 8C — comma-stream counting is skip-independent.
		if c == 0xEF && i+2 < len(text) && text[i+1] == 0xBC && text[i+2] == 0x8C {
			comma++
		}
		if sentenceSkip > 0 {
			sentenceSkip--
			continue
		}
		switch c {
		case '.', '!', '?':
			sentence++
		case 0xE3:
			// 。 U+3002 = E3 80 82.
			if i+2 < len(text) && text[i+1] == 0x80 && text[i+2] == 0x82 {
				sentence++
			}
			sentenceSkip = 2
		case 0xEF:
			// ！ U+FF01 = EF BC 81, ？ U+FF1F = EF BC 9F.
			if i+2 < len(text) && text[i+1] == 0xBC {
				switch text[i+2] {
				case 0x81, 0x9F:
					sentence++
				}
			}
			sentenceSkip = 2
		}
	}
	return comma, sentence, digit
}

// FindListingContainer returns the outermost element that is a listing/index page's card container:
// at least minListingArticles direct-child <article> elements whose combined link density exceeds listingArticleLinkDensity, in a container that is not itself removal-marked chrome (a .related wrapper of article cards is chrome, not the page's listing). Nil when no such container exists — the common case on article pages.
//
// Card listings mark each card up as its own <article> (blog indexes, news feeds, search results),
// so every card carries the +1000 article tag score and plain candidate selection picks a single card. Recognizing the shape lets the caller extract the whole list and report it as a listing instead.
func FindListingContainer(ctx context.Context, root *html.Node) *html.Node {
	// Walk-scoped metrics memo consumed by collectContentMetricsMemo (see its comment):
	// every <article> node folded during any container's measurement is stored, so the
	// shared deep text of a nested card spine (<article> wrapping <article> wrapping …)
	// is folded exactly once and every deeper level's measurement is a hit that skips the
	// subtree entirely — the pre-fix shape re-folded the full chain-child subtree per
	// container (O(text·depth): a 400-deep spine over 8MB of text measured ~3.9s, linear
	// in BOTH text and depth, ~57 input bytes per level to reach the MaxDepth ceiling
	// against the default watchdog). Entries are article elements only, bounding the map
	// by the document's <article> count (≤ node count ≤ MaxInputSize/10); metrics(n) is
	// deterministic per node, so the memo cannot change any verdict (pinned by
	// TestFindListingContainerMemoEquivalence).
	memo := make(map[*html.Node]contentMetrics)
	var found *html.Node
	// On cancellation the walk abandons early and found stays nil — the caller's next
	// phase-boundary checkpoint reports the ctx error, so no error plumbing is needed here.
	_ = WalkNodesCtx(ctx, root, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if n.Type != html.ElementNode || !isListingContainerCached(n, memo) {
			return true
		}
		found = n
		return false
	})
	return found
}

// isListingContainerCached is isListingContainer with the walk-scoped metrics memo
// FindListingContainer carries (see its comment and collectContentMetricsMemo's for why
// the memo exists).
func isListingContainerCached(node *html.Node, memo map[*html.Node]contentMetrics) bool {
	articles := 0
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "article" {
			articles++
		}
	}
	if articles < minListingArticles {
		return false
	}
	// Chrome wrappers (related/recirc sections) also wrap article cards;
	// they are removed later and must not be selected as the listing.
	if ShouldRemoveElement(node) {
		return false
	}

	linkText, totalText := 0, 0
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "article" {
			continue
		}
		// collectContentMetricsMemo consults the walk memo itself (an article child
		// measured by an outer container's fold is already an entry), so this loop
		// neither reads nor writes it directly.
		m := collectContentMetricsMemo(c, memo)
		linkText += m.linkTextLength
		totalText += m.textLength
	}
	return totalText > 0 && float64(linkText)/float64(totalText) > listingArticleLinkDensity
}

// calculateLinkDensityFromMetrics returns the share of a node's text that sits inside links:
// linkTextLength / textLength. Zero when there is no text.
func calculateLinkDensityFromMetrics(m contentMetrics) float64 {
	if m.textLength == 0 {
		return 0.0
	}
	return float64(m.linkTextLength) / float64(m.textLength)
}
