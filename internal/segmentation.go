// segmentation.go partitions a sanitized document into labeled page regions (header / navigation / main / aside / footer) for the reader-mode API. It is the structural inverse of article extraction: instead of selecting one main content node and discarding chrome, it labels every region so the caller can keep or drop each by kind.

package internal

import (
	"strings"

	"golang.org/x/net/html"
)

// Section kind values. These are the strings behind the root package's SectionKind constants;
// they appear in ReadResult JSON as-is.
const (
	// SectionHeader is the kind of a page-header region.
	SectionHeader = "header"
	// SectionNavigation is the kind of a navigation region.
	SectionNavigation = "navigation"
	// SectionMain is the kind of the primary-content region.
	SectionMain = "main"
	// SectionAside is the kind of an aside region.
	SectionAside = "aside"
	// SectionFooter is the kind of a page-footer region.
	SectionFooter = "footer"
)

// Residual-classification thresholds.
// A residual block whose text is mostly link text is navigation furniture (menus, tag clouds),
// not prose; the link count floor keeps a paragraph with two inline links out of the navigation bucket. Values mirror the spirit of navLinkTextThreshold in the scorer: nav bars are many short links.
const (
	residualNavMinLinks    = 3
	residualNavLinkDensity = 0.5
)

// PageSectionSpec is one discovered region of the page.
// Chrome regions are extracted with the raw-text-only skip policy (ExtractChromeTextWithStructure);
// main regions with the full content policy (CleanContentNode + ExtractTextWithStructureAndImages).
type PageSectionSpec struct {
	// Node is the DOM element covering the region.
	// For bare-text runs under the sectioning root (see collectSections) Node is a
	// detached synthetic container holding clones of the text nodes — not part of the document.
	Node *html.Node
	// Kind is the Section* kind, or "" while the region is an unclassified residual.
	Kind string
	// Chrome is true for page chrome (header/navigation/aside/footer),
	// false for primary content (main).
	Chrome bool
}

// SegmentPage partitions doc's <body> into ordered section specs covering the whole body:
// every body element AND every non-whitespace bare text run ends up inside exactly one spec's subtree (spec subtrees are disjoint by construction). findArticle, which may be nil,
// locates the article node when no region is recognizable as main content (the div-soup fallback);
// the root package passes its extractArticleNode adapter so custom scorers keep working.
// Returns nil for a nil document or a body with no element children and no non-whitespace text.
func SegmentPage(doc *html.Node, findArticle func(*html.Node) *html.Node) []PageSectionSpec {
	if doc == nil {
		return nil
	}
	root := FindElementByTag(doc, "body")
	if root == nil {
		root = doc
	}

	var specs []PageSectionSpec
	idx := newLandmarkIndex()
	collectSections(root, &specs, idx)
	if len(specs) == 0 {
		return nil
	}
	specs = classifyResiduals(root, specs, findArticle)
	if len(specs) == 0 {
		return nil
	}
	return specs
}

// collectSections walks container's element children in document order.
// A child that is itself a landmark becomes a spec and is not descended into (a page-level <header>'s nested <nav> belongs to the header section, and an <article> inside <main> is part of the main region). A child whose subtree contains no landmark is a residual spec covering the whole subtree (a token-classed such child is a landmark spec — the empty subtree is exactly the no-wrapper guard). Anything else is a layout wrapper and is descended into. Each non-semantic child pays one or two containsLandmark queries (its own, plus possibly one as a probe inside its parent's); the index memoizes proven results so the wrapper-chain re-queries stay O(1).
//
// Non-whitespace bare text nodes between element children are grouped into text runs
// and wrapped by textRunSpec, in document order: without them, "<body>Hello</body>"
// and text flanking block elements would be covered by no spec and silently dropped
// from the reading view (the Extract path's body fallback extracts them; ReadPage must too).
func collectSections(container *html.Node, specs *[]PageSectionSpec, idx *landmarkIndex) {
	// textRun accumulates the current run of bare text nodes; flushTextRun emits it as a
	// synthetic residual spec at element boundaries and at the end, preserving document order.
	var textRun []*html.Node
	flushTextRun := func() {
		if len(textRun) == 0 {
			return
		}
		*specs = append(*specs, *textRunSpec(textRun))
		textRun = textRun[:0]
	}
	for child := container.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			if child.Type == html.TextNode && strings.TrimSpace(child.Data) != "" {
				textRun = append(textRun, child)
			}
			continue
		}
		flushTextRun()
		if kind, chrome, ok := semanticSectionKind(child); ok {
			*specs = append(*specs, PageSectionSpec{Node: child, Kind: kind, Chrome: chrome})
			continue
		}
		if !idx.containsLandmark(child) {
			if kind, chrome, ok := tokenSectionKind(child); ok {
				*specs = append(*specs, PageSectionSpec{Node: child, Kind: kind, Chrome: chrome})
				continue
			}
			*specs = append(*specs, PageSectionSpec{Node: child})
			continue
		}
		// Either a plain wrapper or a token-classed layout shell (a wrapper such as div.main-content around a whole page layout carries the token but is not the main region): descend either way.
		collectSections(child, specs, idx)
	}
	flushTextRun()
}

// textRunSpec wraps a run of bare text nodes into a detached synthetic container
// element so the section extractors can process them like any residual region.
// The text nodes are CLONED (a cheap header copy — string data is immutable) rather
// than detached, leaving the original tree untouched: article scoring (findArticle),
// title resolution, and metadata collection all walk the real document and must not
// observe the sectioning pass mutating it. The wrapper carries no attributes, so
// ShouldRemoveElement, the hidden tests, and token classification all return false —
// it flows through residual classification like any anonymous div.
func textRunSpec(run []*html.Node) *PageSectionSpec {
	wrapper := &html.Node{Type: html.ElementNode, Data: "div"}
	for _, t := range run {
		wrapper.AppendChild(&html.Node{Type: html.TextNode, Data: t.Data})
	}
	return &PageSectionSpec{Node: wrapper}
}

// semanticSectionKind classifies node by semantic tag name or ARIA role.
func semanticSectionKind(node *html.Node) (kind string, chrome bool, ok bool) {
	switch node.Data {
	case "nav":
		return SectionNavigation, true, true
	case "header":
		return SectionHeader, true, true
	case "footer":
		return SectionFooter, true, true
	case "aside":
		return SectionAside, true, true
	case "main", "article":
		return SectionMain, false, true
	}
	for _, attr := range node.Attr {
		if attr.Key != "role" {
			continue
		}
		// Primary-content roles first, via the shared predicate:
		// one normalization (case/whitespace) with the scorer's container check and the article cluster expansion.
		if isPrimaryContentRole(attr.Val) {
			return SectionMain, false, true
		}
		switch strings.ToLower(strings.TrimSpace(attr.Val)) {
		case "navigation":
			return SectionNavigation, true, true
		case "banner":
			return SectionHeader, true, true
		case "contentinfo":
			return SectionFooter, true, true
		case "complementary":
			return SectionAside, true, true
		}
	}
	return "", false, false
}

// chromeTokenKinds maps word-bounded class/id tokens to page-chrome kinds.
// Chrome tokens are consulted before main tokens:
// in a compound name such as "main-nav" both tokens match word-bounded,
// and the navigation reading is the right one.
// The vocabulary deliberately overlaps the DefaultScorer's RemovePatterns,
// which the same tokens already strip on the article path.
var chromeTokenKinds = [...]struct{ token, kind string }{
	{"nav", SectionNavigation},
	{"navigation", SectionNavigation},
	{"menu", SectionNavigation},
	{"breadcrumb", SectionNavigation},
	{"breadcrumbs", SectionNavigation},
	{"header", SectionHeader},
	{"masthead", SectionHeader},
	{"footer", SectionFooter},
	{"colophon", SectionFooter},
	{"sidebar", SectionAside},
	{"side-bar", SectionAside},
	{"aside", SectionAside},
}

// tokenSectionKind classifies node by word-bounded class/id tokens.
// The main tokens are primaryContentClassTokens (elements.go)
// — segmentation and article-mode primary-content detection deliberately share ONE list so the two modes cannot drift apart when a token is tuned for one of them; broad tokens such as "content" and "page" are excluded from that list precisely because they also name page-level chrome wrappers ("page-content",
// "content-header"). collectSections's containsLandmark check is the second line of defense — a token match whose subtree holds another landmark is a layout shell, not a region.
func tokenSectionKind(node *html.Node) (kind string, chrome bool, ok bool) {
	for _, attr := range node.Attr {
		if attr.Key != "class" && attr.Key != "id" {
			continue
		}
		lowerVal := strings.ToLower(attr.Val)
		for _, tk := range &chromeTokenKinds {
			if hasWordBoundary(lowerVal, tk.token) {
				return tk.kind, true, true
			}
		}
		for _, token := range &primaryContentClassTokens {
			if hasWordBoundary(lowerVal, token) {
				return SectionMain, false, true
			}
		}
	}
	return "", false, false
}

// landmarkIndex memoizes proven landmark containment for one SegmentPage run.
//
// collectSections queries wrapper-chain nodes level by level,
// and each level's subtree walk used to re-descend the entire remaining chain:
// a D-deep wrapper chain over an N-node document cost O(N·D) element visits (D ≤ MaxDepth,
// so ~N·500 worst case — minutes of CPU on a 50MB input,
// with only the cooperative timeout as a brake). The index turns that into O(N) total:
// the first query pays one walk until it finds a landmark,
// whose ancestor chain up to the query node is then marked proven,
// so every later query on the chain is a map hit.
// Negative results are never cached — but a node with no landmark below becomes a residual spec that is never descended into, so its walk cannot repeat either.
type landmarkIndex struct {
	below map[*html.Node]bool // node has a proven landmark strictly below it
}

func newLandmarkIndex() *landmarkIndex {
	return &landmarkIndex{below: make(map[*html.Node]bool)}
}

// containsLandmark reports whether any element in node's subtree, excluding node itself,
// is a landmark. A token match anywhere suffices:
// a token node that would itself be rejected as a wrapper only exists as a wrapper because a deeper landmark sits under it, and this same walk finds that one.
func (idx *landmarkIndex) containsLandmark(node *html.Node) bool {
	if node == nil {
		return false
	}
	if idx.below[node] {
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		if found := idx.subtreeLandmark(child); found != nil {
			idx.markAncestors(found, node)
			return true
		}
	}
	return false
}

// subtreeLandmark walks root's subtree and returns the first landmark element,
// or nil. The traversal stack is borrowed from the shared node-slice pool;
// a nil return leaves nothing to memoize.
func (idx *landmarkIndex) subtreeLandmark(root *html.Node) *html.Node {
	stack := GetNodeSlice()
	defer PutNodeSlice(stack)
	*stack = append((*stack)[:0], root)
	for len(*stack) > 0 {
		n := (*stack)[len(*stack)-1]
		*stack = (*stack)[:len(*stack)-1]
		if n.Type == html.ElementNode {
			if _, _, ok := semanticSectionKind(n); ok {
				return n
			}
			if _, _, ok := tokenSectionKind(n); ok {
				return n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			*stack = append(*stack, c)
		}
	}
	return nil
}

// markAncestors records the proven chain from landmark's parent up to and including bound (the node the query ran on). An already-marked ancestor stops the climb: marking a node always marks its full chain, so everything above it is proven too.
func (idx *landmarkIndex) markAncestors(landmark, bound *html.Node) {
	for p := landmark.Parent; p != nil; p = p.Parent {
		if idx.below[p] {
			return
		}
		idx.below[p] = true
		if p == bound {
			return
		}
	}
}

// containsNode reports whether node is ancestor itself or one of its descendants, by walking the parent chain.
func containsNode(ancestor, node *html.Node) bool {
	for n := node; n != nil; n = n.Parent {
		if n == ancestor {
			return true
		}
	}
	return false
}

// classifyResiduals finalizes specs in place and returns the filtered slice:
//
//   - Residual roots the article-mode scorer would remove outright (ads,
//     social/related blocks, comments, cookie bars, hidden duplicates) are
//     dropped — reader mode wants them gone, exactly as article mode does.
//   - Remaining residuals get a kind: link-dense blocks (many links whose
//     text dominates the block) are navigation; blocks before the first main
//     region are header, after the last are footer, between two mains they
//     are content continuation; with no main anywhere, findArticle's node
//     (when its residual can be found) or failing that the largest residual
//     is promoted to main and the rest classified positionally around it.
func classifyResiduals(root *html.Node, specs []PageSectionSpec, findArticle func(*html.Node) *html.Node) []PageSectionSpec {
	kept := specs[:0]
	for _, sp := range specs {
		if sp.Kind == "" && ShouldRemoveElement(sp.Node) {
			continue
		}
		kept = append(kept, sp)
	}
	specs = kept

	hasMain := false
	for _, sp := range specs {
		if sp.Kind == SectionMain {
			hasMain = true
			break
		}
	}
	if !hasMain && findArticle != nil {
		if best := findArticle(root); best != nil {
			// Direction 1: the article node sits inside a residual — that residual is the main region.
			for i := range specs {
				if specs[i].Kind == "" && containsNode(specs[i].Node, best) {
					specs[i].Kind = SectionMain
					hasMain = true
					break
				}
			}
			// Direction 2: the scorer widened the winner UPWARD (climbToContentWrapper) or scored a wrapper element directly,
			// so best is an ANCESTOR spanning several residuals.
			// Every residual inside best is a fragment of the article: promote them all. Without this,
			// only the largest residual would be promoted below,
			// and the remaining fragments would be classified positionally — typically as footer chrome,
			// which then gets chrome cleaning instead of content cleaning.
			if !hasMain {
				for i := range specs {
					if specs[i].Kind == "" && containsNode(best, specs[i].Node) {
						specs[i].Kind = SectionMain
						hasMain = true
					}
				}
			}
		}
	}
	if !hasMain {
		bestIdx, bestLen := -1, -1
		for i := range specs {
			if specs[i].Kind != "" {
				continue
			}
			if l := TextContentLength(specs[i].Node); l > bestLen {
				bestLen, bestIdx = l, i
			}
		}
		if bestIdx >= 0 && bestLen > 0 {
			specs[bestIdx].Kind = SectionMain
			hasMain = true
		}
	}

	firstMain, lastMain := -1, -1
	for i := range specs {
		if specs[i].Kind == SectionMain {
			if firstMain < 0 {
				firstMain = i
			}
			lastMain = i
		}
	}

	for i := range specs {
		if specs[i].Kind != "" {
			continue
		}
		sp := &specs[i]
		m := collectContentMetrics(sp.Node)
		if m.linkCount >= residualNavMinLinks && m.textLength > 0 &&
			float64(m.linkTextLength)/float64(m.textLength) > residualNavLinkDensity {
			sp.Kind, sp.Chrome = SectionNavigation, true
			continue
		}
		switch {
		case !hasMain || (firstMain >= 0 && i > firstMain && i < lastMain):
			// Either no main exists anywhere (this residual is the page's only content) or the block sits between two main regions: content continuation, not page furniture.
			sp.Kind = SectionMain
		case i < firstMain:
			sp.Kind, sp.Chrome = SectionHeader, true
		default:
			sp.Kind, sp.Chrome = SectionFooter, true
		}
	}
	return specs
}
