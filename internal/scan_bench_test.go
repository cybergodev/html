package internal

// scan_bench_test.go — A/B benchmarks for the class/id attribute scan paths.
// The scorer keeps both the current (densified single-pass) implementations and
// their legacy reference scans (calculatePatternScoreLegacy, the *Lowered
// variants); these benchmarks run the pair on identical inputs so the
// function-level speedup of the scan rewrite is measurable in one binary,
// isolated from pipeline-level noise (parse, GC, scheduling).

import (
	"fmt"
	"strings"
	"testing"
)

// benchClassValues are representative lowercased class/id values: CMS-content,
// navigation-chrome, and ad/promo shapes that exercise positive scoring buckets,
// removal buckets, and the hidden-token set.
var benchClassValues = []string{
	"post-content entry-content story",
	"content-area main-content article-body",
	"section-block content-section-12",
	"text-wrapper prose paragraph text-body",
	"main-navigation nav-menu menu-list",
	"menu-item item-7 nav-link",
	"related-posts sidebar-widget widget-box",
	"promo-box banner-ad site-header header-wrapper",
	"site-footer footer-bottom footer-widgets widget-area",
	"breadcrumb-trail cookie-consent gdpr-banner",
}

func benchScanPairs(b *testing.B, bench func(b *testing.B, name string, fn func(string) int)) {
	s := NewDefaultScorer()
	// Both paths receive the SAME lowercased values: the legacy scans are defined
	// over lowerVal, so this is the apples-to-apples shape.
	for _, v := range benchClassValues {
		lower := strings.ToLower(v)
		newScore := s.calculatePatternScore(lower)
		oldScore := s.calculatePatternScoreLegacy(lower)
		if newScore != oldScore {
			b.Fatalf("scan pair disagree on %q: new=%d old=%d", lower, newScore, oldScore)
		}
	}
	bench(b, "New", func(v string) int { return s.calculatePatternScore(v) })
	bench(b, "Old", func(v string) int { return s.calculatePatternScoreLegacy(v) })
}

func BenchmarkScorerCalculatePatternScore(b *testing.B) {
	benchScanPairs(b, func(b *testing.B, name string, fn func(string) int) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, v := range benchClassValues {
					_ = fn(v)
				}
			}
		})
	})
}

func BenchmarkScorerMatchesRemovalPatterns(b *testing.B) {
	s := NewDefaultScorer()
	for _, v := range benchClassValues {
		if s.matchesRemovalPatterns(v) != s.matchesRemovalPatternsLowered(strings.ToLower(v)) {
			b.Fatalf("removal pair disagree on %q", v)
		}
	}
	// Production-exact pair: the legacy caller paid ToLower per attribute before
	// its scan; the fold path scans the raw value directly.
	b.Run("New", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, v := range benchClassValues {
				_ = s.matchesRemovalPatterns(v)
			}
		}
	})
	b.Run("Old", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, v := range benchClassValues {
				_ = s.matchesRemovalPatternsLowered(strings.ToLower(v))
			}
		}
	})
}

func BenchmarkScorerMatchesHiddenClassToken(b *testing.B) {
	values := []string{
		"post-content entry-content story",
		"sr-only visually-hidden d-none",
		"overflow-hidden card-wrapper",
		"hidden md:block xl:hidden",
		"main-navigation nav-menu menu-list",
	}
	for _, v := range values {
		if matchesHiddenClassToken(v) != matchesHiddenClassTokenLowered(strings.ToLower(v)) {
			b.Fatalf("hidden pair disagree on %q", v)
		}
	}
	b.Run("New", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, v := range values {
				_ = matchesHiddenClassToken(v)
			}
		}
	})
	b.Run("Old", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, v := range values {
				_ = matchesHiddenClassTokenLowered(strings.ToLower(v))
			}
		}
	})
}

// ---------------------------------------------------------------------------
// Plain-test equivalents of the benchmark pairs (run on every `go test`)
// ---------------------------------------------------------------------------

// TestScanLayerEquivalence pins the fold-vs-lower equivalence contract on the
// benchmark corpus plus adversarial values: for every value the fold-during-
// scan path must return exactly what lowering first would — hidden tokens,
// removal patterns, and pattern scores alike. Mixed-case ASCII exercises the
// fold dispatch; non-ASCII and İ (U+0130, whose simple lowercase 'i' occupies
// ONE byte where the raw rune took two) exercise the mandatory restart on the
// lowered string. Go's strings.ToLower applies simple mappings only, which
// never expand a rune — byte counts can only shrink — but shrinking already
// invalidates raw-byte positions past the first non-ASCII byte.
func TestScanLayerEquivalence(t *testing.T) {
	s := NewDefaultScorer()

	values := append([]string{}, benchClassValues...)
	values = append(values,
		// ASCII mixed case: the fold path must equal lowering first.
		"MAIN-Content", "hidden-XL", "overflow-HIDDEN", "xl:HIDDEN", "hidden-SMALLER",
		// Pure non-ASCII: both sides must take the exact lowered scan.
		"ＭＡＩＮ-ＣＯＮＴＥＮＴ", "Навигация-content",
		// Mixed ASCII + non-ASCII: U+0130 simple-lowers to the single byte 'i'
		// (byte count shrinks), so every raw-byte position past it shifts —
		// the restart on the lowered string is what keeps the scan correct.
		"main-Содержимое", "İstanbul-nav",
		// Non-ASCII at a token's TRAILING boundary: the lowered byte can be
		// alphanumeric where the raw rune was not ("hidden"+U+0130 lowers to
		// "hiddeni", a longer word to keep; U+212A KELVIN SIGN lowers to 'k'),
		// so the boundary decision must never be made from raw bytes.
		"hiddenİ", "HIDDENİ-nav", "d-noneİ", "x hiddenİ y", "hidden\u212A",
		"hidden-smİ", "hidden-sm\u212A", "hidden-sm\u212Aaller", "overflow-hiddenİ",
	)

	for _, v := range values {
		lower := strings.ToLower(v)
		if got, want := matchesHiddenClassToken(v), matchesHiddenClassTokenLowered(lower); got != want {
			t.Errorf("hidden token mismatch on %q: folded=%v lowered=%v", v, got, want)
		}
		if got, want := s.matchesRemovalPatterns(v), s.matchesRemovalPatternsLowered(lower); got != want {
			t.Errorf("removal mismatch on %q: folded=%v lowered=%v", v, got, want)
		}
		if got, want := s.calculatePatternScoreFolded(v), s.calculatePatternScore(lower); got != want {
			t.Errorf("pattern score mismatch on %q: folded=%d lowered=%d", v, got, want)
		}
	}
}

// oversizedPatternScorer builds a scorer whose pattern table exceeds the
// densified scan's dedup bitset (maxPatternScanSlots = 256), routing
// calculatePatternScore and calculatePatternScoreFolded to their legacy
// per-pattern paths. Every pattern starts with an ASCII alphanumeric byte —
// the reachability constraint densifyPatternIndex enforces.
func oversizedPatternScorer() *DefaultScorer {
	patterns := make(map[string]int, 300)
	for i := 0; i < 300; i++ {
		patterns[fmt.Sprintf("wpattern%03d", i)] = 1
	}
	return NewDefaultScorerWithConfig(&ScoringConfig{
		PositiveStrongPatterns: patterns,
	})
}

// TestCalculatePatternScoreLegacyFallback covers calculatePatternScoreLegacy
// (0% via tests before this): with patternSlotCount above maxPatternScanSlots
// both entry points must route to — and agree with — the legacy scan, and the
// legacy scan itself must score word-bounded custom patterns correctly.
func TestCalculatePatternScoreLegacyFallback(t *testing.T) {
	s := oversizedPatternScorer()

	// Fixture sanity: the custom pattern must actually be reachable and
	// scored by the legacy scan (a vacuous table would make the pairs below
	// meaningless).
	if got := s.calculatePatternScoreLegacy("wpattern007"); got != 1 {
		t.Fatalf("legacy score of the custom pattern = %d, want 1 (fixture not reachable)", got)
	}

	for _, v := range []string{
		"",
		"plain text value",
		"wpattern007 wpattern123",
		"WPATTERN042-entry",
		"x-wpattern299-y wpattern000 wpattern123",
	} {
		if got, want := s.calculatePatternScore(v), s.calculatePatternScoreLegacy(v); got != want {
			t.Errorf("calculatePatternScore(%q) = %d, legacy = %d", v, got, want)
		}
	}

	// Non-ASCII value: the folded entry point must agree with the legacy scan
	// over the Unicode-lowered string.
	nonASCII := "ＷＰＡＴＴＥＲＮ００７ wpattern042"
	if got, want := s.calculatePatternScoreFolded(nonASCII), s.calculatePatternScoreLegacy(strings.ToLower(nonASCII)); got != want {
		t.Errorf("calculatePatternScoreFolded(%q) = %d, legacy(lowered) = %d", nonASCII, got, want)
	}
}

// TestFoldscanPrimitives pins the foldscan.go byte-scan primitives at their
// boundary branches: word-boundary rejections on both sides, exact folded
// hits, short inputs, and the empty/oversized sub guards of
// containsASCIIFolded.
func TestFoldscanPrimitives(t *testing.T) {
	t.Run("matchesFoldedAt", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			text    string
			i       int
			pattern string
			want    bool
		}{
			{"main", 0, "main", true},         // exact hit at start
			{"Main-x", 0, "main", true},       // folded hit at start
			{"a-MAIN b", 2, "main", true},     // folded hit mid-string, both bounds ok
			{"main-content", 0, "main", true}, // hyphen is a right boundary
			{"xmain", 1, "main", false},       // left boundary rejects mid-word
			{"mainx", 0, "main", false},       // right boundary rejects longer word
			{"mai", 0, "main", false},         // short text
			{"abc", 3, "a", false},            // i at end of text
			{"abc", 0, "", false},             // empty pattern
		}
		for _, tt := range tests {
			if got := matchesFoldedAt(tt.text, tt.i, tt.pattern); got != tt.want {
				t.Errorf("matchesFoldedAt(%q, %d, %q) = %v, want %v", tt.text, tt.i, tt.pattern, got, tt.want)
			}
		}
	})

	t.Run("hasASCIIFoldedPrefix", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			s      string
			prefix string
			want   bool
		}{
			{"MAIN-x", "main-", true}, // case-folded prefix
			{"main", "main", true},    // exact
			{"ab", "abc", false},      // short input
			{"rain", "main", false},   // exact mismatch
			{"", "m", false},          // empty input
		}
		for _, tt := range tests {
			if got := hasASCIIFoldedPrefix(tt.s, tt.prefix); got != tt.want {
				t.Errorf("hasASCIIFoldedPrefix(%q, %q) = %v, want %v", tt.s, tt.prefix, got, tt.want)
			}
		}
	})

	t.Run("hasASCIIFoldedSuffix", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			s      string
			suffix string
			want   bool
		}{
			{"box-HIDDEN", "hidden", true}, // case-folded suffix
			{"hidden", "hidden", true},     // exact
			{"hid", "hidden", false},       // short input
			{"hoddn", "hidden", false},     // exact mismatch
			{"", "h", false},               // empty input
		}
		for _, tt := range tests {
			if got := hasASCIIFoldedSuffix(tt.s, tt.suffix); got != tt.want {
				t.Errorf("hasASCIIFoldedSuffix(%q, %q) = %v, want %v", tt.s, tt.suffix, got, tt.want)
			}
		}
	})

	t.Run("containsASCIIFolded", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			s    string
			sub  string
			want bool
		}{
			{"anything", "", true},            // empty sub is vacuously contained
			{"ab", "abc", false},              // sub longer than s
			{"an HIDDEN box", "hidden", true}, // folded hit
			{"hidden", "hidden", true},        // exact hit
			{"nothing here", "hidden", false}, // miss
			{"", "h", false},                  // empty s
		}
		for _, tt := range tests {
			if got := containsASCIIFolded(tt.s, tt.sub); got != tt.want {
				t.Errorf("containsASCIIFolded(%q, %q) = %v, want %v", tt.s, tt.sub, got, tt.want)
			}
		}
	})
}
