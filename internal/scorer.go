// scorer.go contains the Scorer interface and default implementation for content scoring.

package internal

import (
	"context"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Scorer defines the interface for content scoring algorithms.
// Implementations can provide custom scoring logic for content extraction.
type Scorer interface {
	// Score calculates a relevance score for a content node.
	// Higher scores indicate more likely main content.
	Score(node *html.Node) int
	// ShouldRemove determines if a node should be removed from the content tree.
	ShouldRemove(node *html.Node) bool
}

// ScoringConfig holds the configuration for the default scorer.
type ScoringConfig struct {
	// PositiveStrongPatterns maps pattern strings to their strong positive scores.
	PositiveStrongPatterns map[string]int
	// PositiveMediumPatterns maps pattern strings to their medium positive scores.
	PositiveMediumPatterns map[string]int
	// NegativeStrongPatterns maps pattern strings to their strong negative scores.
	NegativeStrongPatterns map[string]int
	// NegativeMediumPatterns maps pattern strings to their medium negative scores.
	NegativeMediumPatterns map[string]int
	// NegativeWeakPatterns maps pattern strings to their weak negative scores.
	NegativeWeakPatterns map[string]int
	// RemovePatterns maps pattern strings to a boolean indicating removal.
	RemovePatterns map[string]bool
	// SubstringRemovePatterns maps patterns matched as plain substrings (no word boundary) for removal. Reserve this for unambiguous navigation markers whose real-world class/id forms defeat word-boundary matching — e.g.
	// "sitemap" appears in ids like "divSiteMap" and "sitemap2",
	// where the surrounding letters/digits prevent RemovePatterns from matching.
	// Keep this set small and high-confidence: substring matching is broader than RemovePatterns,
	// so a carelessly chosen token (e.g. "ad", "nav") would cause widespread false positives.
	SubstringRemovePatterns map[string]bool
	// TagScores maps tag names to their base scores.
	TagScores map[string]int
}

// DefaultScoringConfig returns the default scoring configuration.
func DefaultScoringConfig() *ScoringConfig {
	return &ScoringConfig{
		PositiveStrongPatterns: map[string]int{
			"content": strongPositiveScore, "article": strongPositiveScore, "main": strongPositiveScore,
			"post": strongPositiveScore, "entry": strongPositiveScore, "text": strongPositiveScore,
			"body": strongPositiveScore, "story": strongPositiveScore,
		},
		PositiveMediumPatterns: map[string]int{
			"blog": mediumPositiveScore, "news": mediumPositiveScore,
			"detail": mediumPositiveScore, "page": mediumPositiveScore,
		},
		NegativeStrongPatterns: map[string]int{
			"comment": strongNegativeScore, "sidebar": strongNegativeScore, "nav": strongNegativeScore,
			"navigation": strongNegativeScore, "footer": strongNegativeScore, "header": strongNegativeScore,
			"menu": strongNegativeScore, "ad": strongNegativeScore, "advertisement": strongNegativeScore,
		},
		NegativeMediumPatterns: map[string]int{
			// "widget" is deliberately absent:
			// the token is ambiguous — it names real ad/recirculation widgets,
			// but also CMS content containers such as Drupal/NIR "nir-widget" / "block--…__widget",
			// which wrap the primary content.
			// Removing those stripped the entire page body (see Enphase investor events page).
			// "ad"/"advertisement"/"social" carry the same signal for genuine widgets without the false positives.
			"related": mediumNegativeScore, "share": mediumNegativeScore,
			"social": mediumNegativeScore, "meta": mediumNegativeScore, "tag": mediumNegativeScore,
			"category": mediumNegativeScore,
		},
		NegativeWeakPatterns: map[string]int{
			"promo": weakNegativeScore, "banner": weakNegativeScore, "sponsor": weakNegativeScore,
		},
		RemovePatterns: map[string]bool{
			"nav": true, "navigation": true, "menu": true,
			"sidebar": true, "side-bar": true,
			"footer": true, "header": true,
			"comment": true, "comments": true,
			"ad": true, "ads": true, "advertisement": true,
			"social": true, "share": true, "sharing": true,
			"related": true, "recommend": true,
			// "widget" is deliberately absent for the same reason as in NegativeMediumPatterns above:
			// CMS content blocks (nir-widget,
			// block--…__widget) are primary content, not removable chrome.
			"plugin": true,
			"promo":  true, "promotion": true,
			"banner": true, "sponsor": true,
			// Sitemap/site-map/site_map match standard delimited class/id values.
			// Prefixed/suffixed forms (divSiteMap, sitemap2) are caught by SubstringRemovePatterns below,
			// since word boundaries fail there.
			"sitemap": true, "site-map": true, "site_map": true,

			// Navigation trails and consent/subscription/promo chrome.
			// Each token is word-bounded and names page furniture that never holds article prose;
			// the riskier candidates ("premium",
			// "skip") are deliberately absent until eval evidence justifies them.
			"breadcrumb": true, "breadcrumbs": true,
			"cookie": true, "gdpr": true, "consent": true,
			"newsletter": true, "subscribe": true, "signup": true,
			"modal": true, "overlay": true, "popup": true, "toast": true,
			"trending": true, "popular": true, "recirc": true,
			"outbrain": true, "taboola": true, "disqus": true,
		},
		// Substring matches for navigation markers that reliably indicate non-primary content regardless of surrounding characters. "sitemap" blocks are large link directories (e.g. 9k+ chars, 100+ links) that are never main article content.
		SubstringRemovePatterns: map[string]bool{
			"sitemap": true,
		},
		TagScores: map[string]int{
			"article": 1000,
			"main":    900,
			"section": 300,
			"body":    100,
			"div":     50,
			// "p" is intentionally absent:
			// Score() short-circuits to 0 for <p> via the node.Data == "p" early return,
			// so a base score here would be unreachable. getTagScore also defaults unknown tags to 0.
		},
	}
}

// DefaultScorer is the default implementation of the Scorer interface.
type DefaultScorer struct {
	config *ScoringConfig
	// patternIndex buckets every scoring pattern by its (case-folded) first byte for fast pattern matching. An array rather than a map: the scorer consults it per present character of every class/id attribute, and the profiler showed the map lookups (hashing plus bucket search) as a major cost on class-heavy pages.
	patternIndex [256][]patternScore
	// removeScanClass maps each byte to a dense bucket id (1+) for the RemovePatterns buckets (built by buildRemoveWordIndex at construction),
	// or 0 when no removal pattern begins with that byte.
	// matchesRemovalPatterns consults this one-byte table per input byte so the whole pattern set is evaluated in a single pass over the value — the same idiom as mediaScanClass in media.go — instead of one strings.Index scan per pattern plus a 256-bucket loop per attribute.
	// removeSubstrPatterns lists SubstringRemovePatterns flat.
	// Both replace per-attribute map iteration in ShouldRemove with deterministic,
	// prefix-filtered scans.
	removeScanClass      [256]uint16
	removeScanBuckets    [][]string
	removeSubstrPatterns []string
	// patternScanClass/patternScanBuckets are the scoring-pattern counterpart of
	// removeScanClass/removeScanBuckets: densified from patternIndex and restricted
	// to ASCII-alphanumeric first bytes (the reachability constraint documented on
	// calculatePatternScore). patternSlotCount is the total pattern count across
	// those buckets; a count above maxPatternScanSlots exceeds the dedup bitset and
	// routes calculatePatternScore to its legacy path.
	patternScanClass   [256]uint8
	patternScanBuckets [][]patternScore
	patternSlotCount   int
}

// maxPatternScanSlots bounds the pattern slots addressable by calculatePatternScore's
// fixed-size dedup bitset ([4]uint64 = 256 patterns). The built-in configuration
// registers far fewer; a custom ScoringConfig beyond this count falls back to the
// legacy per-pattern scan.
const maxPatternScanSlots = 256

// patternScore holds a pattern and its score for prefix-based filtering.
// slot is the pattern's index within the densified scan tables (patternScanBuckets):
// calculatePatternScore's dedup bitset addresses patterns by it, so a pattern
// occurring several times in one value still adds its score only once.
type patternScore struct {
	pattern string
	score   int
	slot    int
}

// NewDefaultScorer creates a new DefaultScorer with the default configuration.
// For repeated use, prefer SharedDefaultScorer() to avoid repeated allocation.
func NewDefaultScorer() *DefaultScorer {
	config := DefaultScoringConfig()
	return newDefaultScorerWithConfig(config)
}

// SharedDefaultScorer returns a shared singleton DefaultScorer.
// Use this instead of NewDefaultScorer() when the default configuration is acceptable to avoid repeated allocation of scoring maps and pattern indexes.
// The returned scorer is read-only and safe for concurrent use.
func SharedDefaultScorer() *DefaultScorer {
	return getDefaultScorer()
}

// buildPatternPrefixIndex creates a prefix-based index for fast pattern matching.
// Patterns are grouped by their (case-folded) first character to enable early filtering.
// The five scoring categories are merged into one index:
// a pattern appearing in several categories of a custom config would have been matched once per category by the old per-category passes, each adding its own score,
// so the merged entry carries the categories' pre-summed score and a single match adds the same total.
func buildPatternPrefixIndex(config *ScoringConfig) [256][]patternScore {
	// Sum scores across the categories first, folding each pattern to its
	// lowercase form at the same time: lookups run against lowercased attribute
	// values, so two case-variant spellings of one pattern ("Content" and
	// "content") must merge into a single bucket entry with the pre-summed
	// score — as separate entries they would both fire on the same occurrences,
	// doubling the per-position pattern checks in the densified scan for the
	// same total score.
	sums := make(map[string]int, 64)
	for _, patterns := range []map[string]int{
		config.PositiveStrongPatterns,
		config.PositiveMediumPatterns,
		config.NegativeStrongPatterns,
		config.NegativeMediumPatterns,
		config.NegativeWeakPatterns,
	} {
		for pattern, score := range patterns {
			if len(pattern) > 0 {
				sums[strings.ToLower(pattern)] += score
			}
		}
	}

	var index [256][]patternScore
	for pattern, score := range sums {
		// Keys are already lowercase (folded at the summing loop above), so the
		// lowercased pattern matches the lowercased attribute values hasWordBoundary
		// compares against. DefaultScoringConfig is all-lowercase, so this only
		// affects calibration configs.
		index[pattern[0]] = append(index[pattern[0]], patternScore{
			pattern: pattern,
			score:   score,
		})
	}
	return index
}

// buildRemoveWordIndex buckets RemovePatterns by their (case-folded) first character so ShouldRemove checks only the patterns that could possibly occur in the attribute value (a pattern whose first byte is absent from the value can never be found by hasWordBoundary).
func buildRemoveWordIndex(config *ScoringConfig) [256][]string {
	var index [256][]string
	for pattern := range config.RemovePatterns {
		if len(pattern) == 0 {
			continue
		}
		// Stored lowercased to match the lowercased attribute values lookups compare against (see buildPatternPrefixIndex).
		pattern = strings.ToLower(pattern)
		index[pattern[0]] = append(index[pattern[0]], pattern)
	}
	return index
}

// buildRemoveSubstrPatterns flattens SubstringRemovePatterns into a slice for deterministic iteration without map overhead (the set is tiny by contract).
// Patterns are stored lowercased: both consumers match against case-folded or
// Unicode-lowered values (containsASCIIFolded in the folded scan,
// strings.Contains in the lowered one), so an uppercase custom entry could
// otherwise never match in EITHER path — the same treatment buildRemoveWordIndex
// and buildPatternPrefixIndex give their patterns.
func buildRemoveSubstrPatterns(config *ScoringConfig) []string {
	patterns := make([]string, 0, len(config.SubstringRemovePatterns))
	for pattern := range config.SubstringRemovePatterns {
		if len(pattern) > 0 {
			patterns = append(patterns, strings.ToLower(pattern))
		}
	}
	return patterns
}

// NewDefaultScorerWithConfig creates a new DefaultScorer with custom configuration.
// If config is nil, the default configuration is used.
//
// Test/calibration surface: production code always builds the default configuration;
// this constructor is exercised by scoring_test.go to tune ScoringConfig against the fixture corpus.
func NewDefaultScorerWithConfig(config *ScoringConfig) *DefaultScorer {
	if config == nil {
		config = DefaultScoringConfig()
	}
	return newDefaultScorerWithConfig(config)
}

// newDefaultScorerWithConfig assembles a DefaultScorer from a non-nil config,
// including the derived scan tables, so every construction path produces the same indexed state.
func newDefaultScorerWithConfig(config *ScoringConfig) *DefaultScorer {
	removeWordIndex := buildRemoveWordIndex(config)
	removeScanClass, removeScanBuckets := densifyFirstByteIndex(removeWordIndex)
	patternIndex := buildPatternPrefixIndex(config)
	patternScanClass, patternScanBuckets, patternSlotCount := densifyPatternIndex(patternIndex)
	return &DefaultScorer{
		config:               config,
		patternIndex:         patternIndex,
		removeScanClass:      removeScanClass,
		removeScanBuckets:    removeScanBuckets,
		removeSubstrPatterns: buildRemoveSubstrPatterns(config),
		patternScanClass:     patternScanClass,
		patternScanBuckets:   patternScanBuckets,
		patternSlotCount:     patternSlotCount,
	}
}

// densifyFirstByteIndex converts a sparse [256][]string first-byte index into a
// two-byte class table plus a dense bucket slice, mirroring mediaScanClass /
// mediaScanBuckets in media.go: the scanning hot path pays one table load per
// input byte instead of iterating all 256 (mostly empty) buckets per call.
// The class values are uint16 so every non-empty bucket is representable — a
// uint8 table silently wrapped at the 256th distinct first byte, demoting that
// bucket's patterns to class 0 (never matched) for a custom ScoringConfig with
// that many distinct pattern initials. 256 buckets is the structural maximum of
// the [256] input, so uint16 cannot overflow.
func densifyFirstByteIndex(index [256][]string) (cls [256]uint16, buckets [][]string) {
	for b, bucket := range &index {
		if len(bucket) > 0 {
			// At most 256 buckets exist (one per first byte), so the class id is
			// <= 257 — far below uint16's range; gosec cannot see the input bound.
			cls[b] = uint16(len(buckets) + 1) //nolint:gosec // G115: structural bound above
			buckets = append(buckets, bucket)
		}
	}
	return cls, buckets
}

// densifyPatternIndex converts the sparse [256][]patternScore first-byte index into
// the dense dispatch tables calculatePatternScore scans with, assigning each pattern
// a unique slot for the dedup bitset. Buckets whose first byte is not an ASCII
// letter or digit are dropped: calculatePatternScore only ever reached patterns
// whose first byte was alphanumeric (its present-character collection only
// accepted [a-z0-9]), and dropping the rest preserves that reachability constraint
// byte-for-byte (see the constraint note on calculatePatternScore).
// The returned count can exceed maxPatternScanSlots only for a custom ScoringConfig
// with an enormous pattern table; the caller routes that case to the legacy scan.
func densifyPatternIndex(index [256][]patternScore) (cls [256]uint8, buckets [][]patternScore, count int) {
	slot := 0
	for b, bucket := range &index {
		if len(bucket) == 0 || !isAlphaNumericByte(byte(b)) {
			continue
		}
		// Overflow needs >254 distinct alphanumeric first bytes; only [a-z0-9] exist (36), so uint8 is always safe here.
		cls[b] = uint8(len(buckets) + 1) //nolint:gosec // G115: bound documented above
		for k := range bucket {
			bucket[k].slot = slot
			slot++
		}
		buckets = append(buckets, bucket)
	}
	return cls, buckets, slot
}

// Score calculates a relevance score for a content node.
func (s *DefaultScorer) Score(node *html.Node) int {
	if node == nil || node.Type != html.ElementNode || IsNonContentElement(node.Data) || node.Data == "p" {
		return 0
	}
	// Collect all metrics in a single traversal
	return s.scoreWithMetrics(node, collectContentMetrics(node))
}

// scoreWithMetrics applies the DefaultScorer scoring rules to node using precomputed subtree metrics. It holds the full post-guard body that Score used to inline; the guards are re-checked so it is safe to call directly.
// ScoreArticleCandidates calls this with metrics folded by a single bottom-up pass (foldAndScore),
// avoiding the O(N²) per-candidate subtree re-walk that collectContentMetrics would otherwise repeat for every candidate.
func (s *DefaultScorer) scoreWithMetrics(node *html.Node, metrics contentMetrics) int {
	if node == nil || node.Type != html.ElementNode || IsNonContentElement(node.Data) || node.Data == "p" {
		return 0
	}

	// Nodes that CleanContentNode would remove (class/id matching nav, menu,
	// sidebar, ad, etc., or hidden via style/attribute) must never be selected as the article root.
	// Without this guard, a text-rich mega-menu navigation container can outscore the real article body — but when CleanContentNode then strips the nav children (which also carry nav/menu classes), the extraction yields empty output. Returning 0 here excludes such nodes from the candidate set so a non-removable ancestor or sibling is chosen instead. ShouldRemove also honors the contentAreaSignal and IsPrimaryContentContainer overrides, so layout wrappers like content-sidebar and semantic <article>/<main> are still eligible.
	if s.ShouldRemove(node) {
		return 0
	}

	return s.applyScoringRules(node, metrics)
}

// applyScoringRules is scoreWithMetrics without the ShouldRemove guard.
// Both call sites have already excluded removed nodes by the time they get here — scoreWithMetrics checks it directly, and foldAndScore folds it into isSkip — so skipping the (pattern-matching, per-attribute) removal pass here avoids evaluating ShouldRemove twice per element on the article-scoring walk. The remaining guards are cheap string comparisons and are kept so a direct call cannot score an ineligible node.
func (s *DefaultScorer) applyScoringRules(node *html.Node, metrics contentMetrics) int {
	if node == nil || node.Type != html.ElementNode || IsNonContentElement(node.Data) || node.Data == "p" {
		return 0
	}

	score := s.getTagScore(node.Data) + s.scoreAttributes(node)

	// Score based on paragraph count.
	// The bonus is capped at maxCountedParagraphs: an uncapped additive reward let a hollow
	// wrapper stuffed with millions of auto-closed <p> elements outscore any real article
	// and hijack node selection (see the constant's comment).
	if metrics.paragraphCount >= minParagraphsForBonus {
		score += min(metrics.paragraphCount, maxCountedParagraphs) * manyParagraphsMultiplier
	} else if metrics.paragraphCount > 0 {
		score += metrics.paragraphCount * fewParagraphsMultiplier
	}

	// Score based on heading count
	if metrics.headingCount > 0 {
		score += metrics.headingCount * headingMultiplier
	}

	// Score based on text length
	textLength := metrics.textLength
	switch {
	case textLength > veryLongTextThreshold:
		score += veryLongTextThreshold + (textLength-veryLongTextThreshold)/veryLongTextBonusMultiplier
	case textLength > longTextThreshold:
		score += textLength / longTextBonusDivider
	case textLength > mediumTextThreshold:
		score += textLength / mediumTextBonusDivider
	case textLength < shortTextThreshold:
		score += shortTextPenalty
	}

	// Apply content density multiplier
	contentDensity := calculateDensityFromMetrics(metrics)
	if contentDensity > highContentDensityThreshold {
		score = int(float64(score) * highDensityMultiplier)
	} else if contentDensity < lowContentDensityThreshold {
		score = int(float64(score) * lowDensityMultiplier)
	}

	// Penalize high link density when the links are navigation-like: many short links.
	// The old gate on absolute text length (textLength < 500) both crushed link-wrapped card grids whose card text stayed under 500 chars and let through long tag clouds. Gating on average link-text length instead — nav bars and tag clouds are many short links ("Home", "About"),
	// card grids wrap long prose — preserves the card-grid fix without the absolute-length blind spot.
	// The penalty applies when the node has any links and is either nav-like or textually sparse:
	// a long article body whose links are not nav-like escapes it,
	// while a long page dominated by short nav links (a full-sitemap footer) does not.
	linkDensity := calculateLinkDensityFromMetrics(metrics)
	if metrics.linkCount > 0 && linkDensity > lowLinkDensityThreshold {
		navLike := metrics.linkTextLength/metrics.linkCount < navLinkTextThreshold
		if navLike || metrics.textLength < linkDensityPenaltyTextThreshold {
			if linkDensity > highLinkDensityThreshold {
				score = int(float64(score) * highLinkDensityPenalty)
			} else if linkDensity > mediumLinkDensityThreshold {
				score = int(float64(score) * mediumLinkDensityPenalty)
			} else {
				// The outer gate already established linkDensity > lowLinkDensityThreshold;
				// a third comparison here was always true when reached.
				score = int(float64(score) * lowLinkDensityPenalty)
			}
		}
	}

	// Text-quality features (P2). Both are gated on substantial text so short fragments (a heading,
	// a caption, a table cell row) are never penalized.
	if textLength >= longTextThreshold {
		// Data-grid penalty: text that is mostly digits is tabular or numeric chrome (price grids,
		// stat cards, screener tables), not prose. Real prose rarely exceeds 20% digits;
		// the threshold leaves headroom for finance or data journalism.
		if float64(metrics.digitCount)/float64(textLength) > highDigitRatioThreshold {
			score = int(float64(score) * dataGridPenalty)
		}
		// Label-soup penalty: 200+ characters with (nearly) no sentence punctuation or commas is a run of labels and titles — tag clouds,
		// keyword lists, link-card titles — rather than running prose.
		// CJK prose is covered too: 。！？ feed sentenceCount.
		if punct := metrics.commaCount + metrics.sentenceCount; punct == 0 ||
			float64(punct)/float64(textLength) < minProsePunctDensity {
			score = int(float64(score) * labelSoupPenalty)
		}
	}

	// Bonus for comma-rich content (likely prose)
	if metrics.commaCount > commaBonusThreshold {
		score += metrics.commaCount * commaBonusMultiplier
	}

	// Bonus for sentence-dense content (prose with real sentence structure).
	// This strengthens the weak comma-count prose signal, especially for CJK text,
	// which carries no ASCII commas but terminates sentences with fullwidth full stops (。！？).
	if metrics.sentenceCount > sentenceBonusThreshold {
		score += metrics.sentenceCount * sentenceBonusMultiplier
	}

	return score
}

// candidateCollector receives scored candidates from foldAndScore. When the map field is non-nil,
// every scored node is recorded into it (the ScoreArticleCandidates path). When it is nil,
// only the single highest-scoring node is tracked (the FindBestArticleNode path),
// eliminating the map allocation entirely — a make(map[*html.Node]int,
// 32) was the sole allocation on the scoring hot path,
// attributed ~2.2% of total bytes by the profiler.
type candidateCollector struct {
	candidates map[*html.Node]int
	bestNode   *html.Node
	bestScore  int
}

// record stores (or tracks) a scored candidate. Ties prefer the existing node (first-wins),
// so this path picks a candidate deterministically.
func (c *candidateCollector) record(node *html.Node, score int) {
	if c.candidates != nil {
		c.candidates[node] = score
		return
	}
	if score > c.bestScore {
		c.bestNode = node
		c.bestScore = score
	}
}

// ScoreArticleCandidates scores every plausible article-root element under root,
// returning the candidate→score map (score > 0 only).
// It is the O(N) replacement for the previous extractArticleNode pattern of calling Score(n) per non-inline element,
// where each Score re-walked n's entire subtree via collectContentMetrics:
// the traversal folds each element's subtree metrics once (post-order) and scores from those metrics,
// so no subtree is walked more than once and only the returned candidate map is allocated.
//
// Selection behavior is identical to scoring each non-inline element with Score:
// scoreWithMetrics applies the same guards (IsNonContentElement, "p") and rules,
// and the folded metrics match collectContentMetrics(n).
// Equivalence is locked by TestScoreArticleCandidatesMatchesNaiveLoop.
//
// Test/calibration surface: production extraction goes through FindBestArticleNode (the map-free single pass);
// this method survives as the equivalence anchor for that test and for scorer tuning.
func (s *DefaultScorer) ScoreArticleCandidates(ctx context.Context, root *html.Node) map[*html.Node]int {
	if ctx == nil {
		ctx = context.Background()
	}
	candidates := make(map[*html.Node]int, 32)
	s.foldAndScore(ctx, root, false, &candidateCollector{candidates: candidates})
	return candidates
}

// FindBestArticleNode scores every plausible article-root element under root,
// returning the one with the highest score (or nil if none scores above 0).
// It folds best-candidate tracking directly into the bottom-up scoring pass,
// so the map allocation that ScoreArticleCandidates requires is never made;
// the caller (extractArticleNode) only needs the winning node, never the full candidate set.
//
// The raw winner is then widened by climbToContentWrapper:
// a winning block whose parent scores at least as well, is not chrome,
// and whose text the block dominates is almost always one fragment of an article split across siblings;
// the wrapper is the article. This generalizes the single-level expandToArticleCluster patch to any depth.
func (s *DefaultScorer) FindBestArticleNode(ctx context.Context, root *html.Node) *html.Node {
	if ctx == nil {
		ctx = context.Background()
	}
	cc := &candidateCollector{bestScore: -1}
	// On cancellation the fold aborts mid-tree and bestNode is nil or partial;
	// the caller's next phase-boundary checkpoint reports the ctx error.
	s.foldAndScore(ctx, root, false, cc)
	if cc.bestNode == nil {
		return nil
	}
	return s.climbToContentWrapper(cc.bestNode, cc.bestScore)
}

// climbToContentWrapper widens best upward while every step is safe.
// A step to the parent requires ALL of:
//
//   - the parent is an element other than <body>/<html> (the body fallback is
//     the caller's decision, never a scored selection) and is not itself
//     removal-marked chrome;
//   - dominance: best already holds at least half the parent's text — the
//     parent adds at most a sibling fragment of the same article, not a
//     competing section (this also bounds the chain logarithmically: each
//     step can at most double the text, so the hard step cap is a backstop);
//   - the parent does not score below the current node: wrappers dragged
//     down by their extra chrome (link density, label-soup penalties) stop
//     the climb, and equal scores climb — ties prefer the wider ancestor,
//     whose chrome CleanContentNode strips afterwards.
//
// Ancestor scores are computed lazily (collectContentMetrics + scoreWithMetrics per step) rather than via a candidates map, keeping the scoring fold allocation-free; nested ancestor subtrees shrink, so the whole climb costs a small multiple of the final subtree.
func (s *DefaultScorer) climbToContentWrapper(best *html.Node, bestScore int) *html.Node {
	for range maxScoreClimbSteps {
		parent := best.Parent
		if parent == nil || parent.Type != html.ElementNode {
			break
		}
		switch parent.Data {
		case "body", "html":
			return best
		}
		if s.ShouldRemove(parent) {
			break
		}
		// Length-only dominance test:
		// TextContentLength is the allocation-free twin of len(GetTextContent(...)) (see helpers.go),
		// and each climb step previously materialized two whole-subtree strings just to compare them.
		if TextContentLength(best)*2 < TextContentLength(parent) {
			break
		}
		parentScore := s.scoreWithMetrics(parent, collectContentMetrics(parent))
		if parentScore <= 0 || parentScore < bestScore {
			break
		}
		best, bestScore = parent, parentScore
	}
	return best
}

// foldAndScore computes node's subtree metrics bottom-up and records a score for each non-inline element candidate using its just-folded metrics, then returns node's subtree metrics so the parent can fold them in. insideLink indicates node sits within an <a> ancestor, so its text counts toward linkTextLength.
//
// The pass always descends into every subtree so each element is scored against the metrics collectContentMetrics would produce for it (which starts fresh at that node, regardless of whether an ancestor is a skip tag). Contributions are folded into a parent only when the parent is not itself a skip tag, so a skip tag's own metrics are zero — matching collectContentMetrics returning false before incrementing — while its non-skip descendants are still scored correctly.
//
// ctx is checked at every node: once it is done the fold aborts with zero metrics,
// which unwinds the recursion without touching the collector further — the caller discards the partial result.
func (s *DefaultScorer) foldAndScore(ctx context.Context, node *html.Node, insideLink bool, cc *candidateCollector) contentMetrics {
	if node == nil {
		return contentMetrics{}
	}
	if err := ctx.Err(); err != nil {
		return contentMetrics{}
	}

	isSkip := node.Type == html.ElementNode && (isSkipElement(node) || metricsSkipTags(node.Data) || s.ShouldRemove(node))

	var m contentMetrics
	isParagraph := false
	// An anchor marks its subtree inside-link regardless of whether the anchor
	// itself is skip-marked (class-matched nav, hidden, …): the Score() reference
	// (collectContentMetrics) derives initialInsideLink from the ancestor chain, so
	// a non-skip descendant under a removal-marked <a> must still count its text as
	// link text. Skip nodes contribute no metrics of their own, so only the flag
	// inherited by scored descendants changes (TestScoreArticleCandidatesMatchesNaiveLoop).
	if node.Type == html.ElementNode && node.Data == "a" {
		insideLink = true
	}
	if node.Type == html.ElementNode && !isSkip {
		if isBlockElementForScoring(node.Data) {
			m.blockCount++
		}
		switch node.Data {
		case "p":
			isParagraph = true
		case "h1", "h2", "h3", "h4", "h5", "h6":
			m.headingCount++
		case "a":
			m.linkCount++
		}
	}

	for child := node.FirstChild; child != nil; child = child.NextSibling {
		cm := s.foldAndScore(ctx, child, insideLink, cc)
		if !isSkip {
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
	}

	if node.Type == html.TextNode {
		// Mirrors collectContentMetrics' text-node handling verbatim so the two paths cannot diverge (guarded by TestScoreArticleCandidatesMatchesNaiveLoop).
		// The NBSP literal is spelled with the \u00a0 escape:
		// a raw U+00A0 byte in source is visually indistinguishable from a plain space,
		// and an earlier version of this block used the ASCII string "00a0" — which rewrote ordinary text such as "#00a0ff" and made the folded metrics disagree with collectContentMetrics on any document containing it.
		data := node.Data
		if strings.Contains(data, "\u00a0") {
			data = strings.ReplaceAll(data, "\u00a0", " ")
		}
		if text := strings.TrimSpace(data); text != "" {
			textLen := len(text)
			m.textLength += textLen
			comma, sentence, digit := countTextSignals(text)
			m.commaCount += comma
			m.sentenceCount += sentence
			m.digitCount += digit
			if insideLink {
				m.linkTextLength += textLen
			}
		}
	}

	// Paragraph gate: an <p> counts toward the paragraph bonus only when its subtree
	// carries text. The HTML parser auto-closes <p> elements, so ~4 input bytes buy one;
	// counting empty ones let millions of them drive the bonus past 10⁹ and hijack node
	// selection (the gate pairs with the maxCountedParagraphs cap in applyScoringRules).
	// Both the fold here and collectContentMetrics apply it identically (the consistency
	// test pins the two paths together).
	if isParagraph && m.textLength > 0 {
		m.paragraphCount++
	}

	// m now holds node's complete subtree metrics; score it if it is a candidate.
	// The "p" guard mirrors scoreWithMetrics' (a <p> always scores 0);
	// calling applyScoringRules instead skips the redundant ShouldRemove pass that isSkip has already evaluated for this node.
	if node.Type == html.ElementNode && !isSkip && !IsInlineElement(node.Data) && node.Data != "p" {
		if score := s.applyScoringRules(node, m); score > 0 {
			cc.record(node, score)
		}
	}

	return m
}

// contentAreaSignalList lists class/id tokens that,
// when present alongside a removal pattern in the same attribute value,
// indicate a CSS layout wrapper (e.g. foolcom-grid-content-sidebar,
// article-with-sidebar) rather than the non-content region itself.
// Only patterns that unambiguously denote a primary-content area are included;
// patterns such as "main", "post",
// and "text" are excluded because they also appear in non-content class names (main-nav, post-nav,
// nav-text) where an override would be harmful.
// A fixed slice rather than a map: ShouldRemove consults it per class/id attribute,
// and map iteration carries hashing and random-order overhead the deterministic scan does not.
var contentAreaSignalList = [...]string{
	"content",
	"article",
}

// hasContentAreaSignal reports whether value (a class or id attribute; case-insensitive) contains any contentAreaSignalList pattern as a word-bounded match. ShouldRemove uses this to exempt layout wrappers from the class/id-based removal heuristic so the main content nested inside them is not discarded. The scan folds ASCII case during the pass (foldscan.go); a non-ASCII byte met along the way restarts on the Unicode-lowered string.
func hasContentAreaSignal(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			lowerVal := strings.ToLower(value)
			for _, pattern := range &contentAreaSignalList {
				if hasWordBoundary(lowerVal, pattern) {
					return true
				}
			}
			return false
		}
		for _, pattern := range &contentAreaSignalList {
			if asciiFoldTable[value[i]] == pattern[0] && matchesFoldedAt(value, i, pattern) {
				return true
			}
		}
	}
	return false
}

// matchesRemovalPatterns reports whether val matches any configured removal pattern: word-bounded RemovePatterns via the first-byte scan tables, and SubstringRemovePatterns via plain substring scans. val need not be lowercase: the scan applies ASCII case folding at dispatch (foldscan.go — the byte-for-byte equivalent of lowering first), and a non-ASCII byte met along the way restarts the whole check on the Unicode-lowered string, because Unicode ToLower can change byte counts and only the lowered string's own positions are trustworthy there.
//
// The word-bounded check is a single forward pass over the value: at each byte,
// the class table dispatches to the (few) patterns whose first byte matches,
// and matchesFoldedAt checks whether one occurs at exactly that position with valid boundary characters. An occurrence can only start where the pattern's first byte equals the value's folded byte, so this visits the same (position,
// pattern) occurrence pairs the previous implementation — one strings.Index scan per pattern across the whole value, plus a 256-bucket presence loop per attribute — tested, and returns the same boolean. The profiler attributed ~10% of class-heavy-document CPU to those per-pattern scans.
func (s *DefaultScorer) matchesRemovalPatterns(val string) bool {
	for i := 0; i < len(val); i++ {
		b := val[i]
		if b >= utf8.RuneSelf {
			// Only the Unicode-lowered string's own byte positions are trustworthy
			// when ToLower can change byte counts; restart the exact scan on it.
			return s.matchesRemovalPatternsLowered(strings.ToLower(val))
		}
		class := s.removeScanClass[asciiFoldTable[b]]
		if class == 0 {
			continue
		}
		for _, pattern := range s.removeScanBuckets[class-1] {
			if matchesFoldedAt(val, i, pattern) {
				return true
			}
		}
	}
	for _, pattern := range s.removeSubstrPatterns {
		if containsASCIIFolded(val, pattern) {
			return true
		}
	}
	return false
}

// matchesRemovalPatternsLowered is the exact Unicode-lowered scan behind matchesRemovalPatterns' non-ASCII fallback: one exact pass over the lowered value, byte-for-byte the scan matchesRemovalPatterns performed before the fold path existed.
func (s *DefaultScorer) matchesRemovalPatternsLowered(lowerVal string) bool {
	for i := 0; i < len(lowerVal); i++ {
		class := s.removeScanClass[lowerVal[i]]
		if class == 0 {
			continue
		}
		for _, pattern := range s.removeScanBuckets[class-1] {
			if hasWordBoundaryAt(lowerVal, i, pattern) {
				return true
			}
		}
	}
	for _, pattern := range s.removeSubstrPatterns {
		if strings.Contains(lowerVal, pattern) {
			return true
		}
	}
	return false
}

// ShouldRemove determines if a node should be removed from the content tree.
//
// The attribute scan runs in a single pass: hidden-element detection (matchesHiddenClassToken,
// style, hidden, aria-hidden — formerly a separate IsHiddenElement call) and the class/id removal patterns both fold and scan the same attribute values, and on class-heavy pages ShouldRemove runs once per element per scoring/cleaning walk, so the duplicated folding showed in the profiler. The content-area signal check is deferred until a removal pattern actually matches (its only role is to veto that match), so removal-free class/id values skip the two signal scans. The result is the same disjunction the signal-first form produced: any hidden signal on any attribute, or a removal pattern on a class/id that is neither primary-content nor content-area-signaled, removes the node.
func (s *DefaultScorer) ShouldRemove(node *html.Node) bool {
	if node == nil || node.Type != html.ElementNode {
		return false
	}

	if s == nil || s.config == nil {
		return false
	}

	if hardNonContent(node.Data) {
		return true
	}
	// A soft landmark (header/footer/aside) outside a primary-content container is page chrome and must be stripped; inside <article>/<main> it is article furniture (byline, author footer, pull-quote) and is kept. This mirrors isSkipElement, which the extraction and scoring walks use for the same distinction, so ShouldRemove cannot strip a node that extraction keeps.
	if isSoftLandmark(node.Data) && !insidePrimaryContent(node) {
		return true
	}

	// Semantic main-content containers (<article>, <main>,
	// or an explicit ARIA role of main/article) unambiguously denote primary content.
	// They must NOT be stripped by the class/id substring heuristic:
	// a class such as "post-with-sidebar" denotes an article rendered in a sidebar layout,
	// not a sidebar itself, yet the "-" delimiter made it match the "sidebar" removal pattern and discard the entire article body. Hidden/style signals below are still honored because they are unambiguous.
	primaryContent := IsPrimaryContentContainer(node)

	for _, attr := range node.Attr {
		switch attr.Key {
		case "class", "id":
			if primaryContent {
				continue
			}
			// The raw attribute value feeds all three scans: each one folds ASCII
			// case during its pass and falls back to the Unicode-lowered path for
			// non-ASCII values, so no lowercased copy is materialized per attribute
			// (the former ToLower here ran once per class/id per element per walk).
			// The removal check runs before the content-area signal check:
			// the signal's only role is to exempt an attribute that removal would otherwise strike (see the comment below), so on the many class/id values with no removal match the two signal scans never run. Boolean-algebra equivalent to the previous signal-first order: the outcome is hidden || (removal && !signal) either way.
			if matchesHiddenClassToken(attr.Val) {
				return true
			}
			if !s.matchesRemovalPatterns(attr.Val) {
				continue
			}
			// A non-semantic element (div, section,
			// ...) whose class/id contains both a content-area signal ("content",
			// "article") and a removal pattern ("sidebar", "nav",
			// ...) describes a CSS layout wrapper that encloses the main content AND a non-content region — e.g. foolcom-grid-content-sidebar on The Motley Fool wraps #article-body and a sidebar column. Removing it would discard the article body along with the sidebar, yielding empty output. Skip removal-pattern matching for this attribute so the content subtree survives. The heuristic for truly non-content elements still applies via their own class/id (e.g. a child <div class="sidebar"> is still stripped).
			if hasContentAreaSignal(attr.Val) {
				continue
			}
			return true
		default:
			// style/hidden/aria-hidden hide the node in every context;
			// the class/id branch of attrHidesElement is unreachable here (those keys took the case above),
			// so the shared spelling covers exactly the non-class attributes.
			if attrHidesElement(attr, primaryContent, matchesHiddenClassToken) {
				return true
			}
		}
	}
	return false
}

// isPrimaryContentRole reports whether an ARIA role attribute value denotes main/article content:
// ASCII-case-insensitive, with surrounding whitespace tolerated.
// ARIA reads role as a whitespace-split token list,
// so " main " names the same role as "main" — trimming here is the one normalization for every consumer (this container check, semanticSectionKind, and the article cluster expansion), which previously disagreed on stray whitespace.
func isPrimaryContentRole(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "main", "article":
		return true
	}
	return false
}

// IsPrimaryContentContainer reports whether node names primary/main content via its semantic tag or ARIA role.
// Such nodes are excluded from the class/id-based removal heuristic;
// this prevents false positives such as <article class="post-with-sidebar"> matching the "sidebar" pattern.
// Exported because extract_article.go's cluster expansion shares the exact predicate instead of an inline copy that could drift.
// Note: this only governs the heuristic; a genuinely hidden node (hidden attribute or display:none) is still removed.
func IsPrimaryContentContainer(node *html.Node) bool {
	if node == nil || node.Type != html.ElementNode {
		return false
	}
	switch node.Data {
	case "article", "main":
		return true
	}
	for _, attr := range node.Attr {
		if attr.Key == "role" && isPrimaryContentRole(attr.Val) {
			return true
		}
	}
	return false
}

// getTagScore returns the base score for a tag name.
func (s *DefaultScorer) getTagScore(tag string) int {
	if s == nil || s.config == nil {
		return 0
	}
	if score, ok := s.config.TagScores[tag]; ok {
		return score
	}
	return 0
}

// scoreAttributes calculates a score based on element attributes.
func (s *DefaultScorer) scoreAttributes(n *html.Node) int {
	if n == nil || s == nil || s.config == nil {
		return 0
	}

	score := 0
	for _, attr := range n.Attr {
		switch attr.Key {
		case "class", "id":
			// calculatePatternScoreFolded folds the raw value during its scan — the
			// former ToLower + calculatePatternScore pair without the lowered copy
			// (identical score either way).
			attributeScore := s.calculatePatternScoreFolded(attr.Val)
			if attr.Key == "id" {
				// An id is page-unique and names the element's role;
				// a class is one of many styling hooks on the element.
				// Weight id matches double (the Readability convention):
				// id="content" says more about the node than class="content-utility-text".
				attributeScore *= 2
			}
			score += attributeScore
		case "role":
			lowerVal := strings.ToLower(attr.Val)
			switch lowerVal {
			case "main", "article":
				score += rolePrimaryContentScore
			case "navigation", "complementary":
				score += roleChromeScore
			}
		}
	}
	return score
}

// calculatePatternScore calculates score based on pattern matching against the merged,
// densified pattern scan tables. One forward pass over the value dispatches on every
// byte to the (few) patterns whose first byte matches there, testing each with the
// word-bounded hasWordBoundaryAt — the same (position, pattern) occurrence pairs the
// former per-present-character loop reached via one strings.Index scan per pattern
// (Rabin-Karp setup for multi-byte patterns), so the summed score is identical
// without the per-pattern scans. Matching stays case-sensitive byte matching, and
// matched slots are deduplicated so a pattern adds its score once per value no
// matter how many of its occurrences are word-bounded (hasWordBoundary counted a
// pattern once; hasWordBoundaryAt fires per occurrence).
//
// CONSTRAINT: only patterns whose first byte is an ASCII letter or digit are
// reachable — densifyPatternIndex drops every other bucket, exactly mirroring the
// former present-character collection. Scoring patterns in a custom ScoringConfig
// must therefore start with an ASCII alphanumeric byte (the default configuration's
// all do); a pattern starting with any other byte — "-", "…",
// or a CJK lead byte such as the "导" of "导航" — is silently never matched.
// The removal-pattern path (matchesRemovalPatterns) dispatches on every byte and has no such limit.
func (s *DefaultScorer) calculatePatternScore(value string) int {
	if len(value) == 0 {
		return 0
	}
	if s.patternSlotCount > maxPatternScanSlots {
		return s.calculatePatternScoreLegacy(value)
	}
	score, _ := s.accumulatePatternScore(value, false)
	return score
}

// calculatePatternScoreFolded is scoreAttributes' class/id entry point. It returns
// exactly calculatePatternScore(strings.ToLower(value)) without materializing the
// lowered copy: the scan folds ASCII case at dispatch, and a non-ASCII byte met
// along the way restarts the exact scan on the Unicode-lowered string — only the
// lowered string's own byte positions are trustworthy when ToLower can change byte
// counts.
func (s *DefaultScorer) calculatePatternScoreFolded(value string) int {
	if len(value) == 0 {
		return 0
	}
	if s.patternSlotCount > maxPatternScanSlots {
		return s.calculatePatternScoreLegacy(strings.ToLower(value))
	}
	score, ascii := s.accumulatePatternScore(value, true)
	if !ascii {
		score, _ = s.accumulatePatternScore(strings.ToLower(value), false)
	}
	return score
}

// accumulatePatternScore is the shared single-pass scan core behind
// calculatePatternScore (folded=false: case-sensitive byte matching) and
// calculatePatternScoreFolded (folded=true: ASCII case folding at dispatch). With
// folding, meeting a non-ASCII byte aborts the scan with ascii=false — Unicode
// ToLower can change byte counts, so only the lowered string's own byte positions
// are trustworthy, and the caller restarts the exact scan on it.
func (s *DefaultScorer) accumulatePatternScore(value string, folded bool) (score int, ascii bool) {
	// Matched slots dedup per-pattern contribution: the legacy scan counted a
	// pattern once regardless of how many of its occurrences were word-bounded,
	// so a token repeated in one value ("menu menu-item") still adds its score once.
	var matched [maxPatternScanSlots / 64]uint64

	for i := 0; i < len(value); i++ {
		b := value[i]
		if folded {
			if b >= utf8.RuneSelf {
				return 0, false
			}
			b = asciiFoldTable[b]
		}
		bucketID := s.patternScanClass[b]
		if bucketID == 0 {
			continue
		}
		for _, ps := range s.patternScanBuckets[bucketID-1] {
			// Branch before matching: the folded path (class/id hot path) must not
			// compute hasWordBoundaryAt first only to discard it.
			var hit bool
			if folded {
				hit = matchesFoldedAt(value, i, ps.pattern)
			} else {
				hit = hasWordBoundaryAt(value, i, ps.pattern)
			}
			if hit {
				bit := uint64(1) << uint(ps.slot&63)
				if matched[ps.slot>>6]&bit == 0 {
					matched[ps.slot>>6] |= bit
					score += ps.score
				}
			}
		}
	}
	return score, true
}

// calculatePatternScoreLegacy is the per-present-character scan calculatePatternScore
// replaced. It remains the exact-semantics path for custom ScoringConfigs whose
// pattern table exceeds the densified scan's dedup-bitset capacity (see
// maxPatternScanSlots); production configurations never route here.
func (s *DefaultScorer) calculatePatternScoreLegacy(value string) int {
	if len(value) == 0 {
		return 0
	}

	score := 0

	// Use fixed-size arrays on stack to avoid heap allocation.
	// presentChars covers all possible first characters of scoring patterns:
	// 26 lowercase letters + 10 digits = 36 possible values.
	var valueChars [128]bool
	var presentChars [36]byte
	charCount := 0

	for i := 0; i < len(value); i++ {
		c := value[i]
		// Convert to lowercase for case-insensitive matching
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		// Only consider alphanumeric characters as potential pattern starts
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			if !valueChars[c] {
				valueChars[c] = true
				if charCount < 36 {
					presentChars[charCount] = c
					charCount++
				}
			}
		}
	}

	// Only check patterns whose first character appears in value Iterate only through present characters, not all 128
	for i := 0; i < charCount; i++ {
		for _, ps := range s.patternIndex[presentChars[i]] {
			if hasWordBoundary(value, ps.pattern) {
				score += ps.score
			}
		}
	}

	return score
}

// getDefaultScorer returns a shared DefaultScorer instance,
// lazily initialized on first call via sync.OnceValue.
// This is an optimization for cases where multiple processors use the default scorer,
// reducing memory allocation by sharing a single read-only instance.
var getDefaultScorer = sync.OnceValue(func() *DefaultScorer {
	return NewDefaultScorer()
})
