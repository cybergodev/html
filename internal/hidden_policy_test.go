package internal

import (
	"strings"
	"testing"
)

// TestContainsClassTokenFormFeedBoundary pins the class-token boundary set: HTML5
// class lists are split on the five-byte whitespace set (space, tab, LF, FF, CR),
// so a form-feed-separated token is a complete token to every browser. The former
// four-byte boundary set fused "d-none\ftoken" into one token and let a
// FF-separated hidden class escape detection.
func TestContainsClassTokenFormFeedBoundary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		lowerVal string
		token    string
		want     bool
	}{
		{"space separated", "row d-none", "d-none", true},
		{"tab separated", "row\td-none", "d-none", true},
		{"form feed separated", "row\fd-none", "d-none", true},
		{"CR separated", "row\rd-none", "d-none", true},
		{"exact", "d-none", "d-none", true},
		{"continuation word", "d-nonex", "d-none", false},
		{"prefix word", "xd-none", "d-none", false},
		{"form feed continuation", "d-none\fx", "d-none", true},
		{"absent", "row visible", "d-none", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := containsClassToken(tc.lowerVal, tc.token); got != tc.want {
				t.Errorf("containsClassToken(%q, %q) = %v, want %v", tc.lowerVal, tc.token, got, tc.want)
			}
		})
	}
}

// TestClassHidesInReaderModeFormFeed pins the reader-mode predicate end to end on a
// FF-separated always-hidden token, and the strict main-root variant on a
// FF-separated bare "hidden" token — both with and without a breakpoint display
// override in the adjacent FF-separated token.
func TestClassHidesInReaderModeFormFeed(t *testing.T) {
	t.Parallel()

	if !classHidesInReaderMode("row\fsr-only") {
		t.Error(`classHidesInReaderMode("row\fsr-only") = false, want true`)
	}
	if !classHidesInReaderMainRoot("panel\fhidden") {
		t.Error(`classHidesInReaderMainRoot("panel\fhidden") = false, want true`)
	}
	// The Tailwind breakpoint display override is honored across the FF boundary:
	// "hidden" and "md:block" are two class tokens, and the override wins.
	if classHidesInReaderMainRoot("hidden\fmd:block") {
		t.Error(`classHidesInReaderMainRoot("hidden\fmd:block") = true, want false (breakpoint display override)`)
	}
}

// TestMatchesHiddenClassTokenNonASCIIBoundary pins the trailing-boundary policy
// when the byte after a matched token is non-ASCII. Go's strings.ToLower applies
// simple mappings, which never expand a rune but CAN shrink one to a single
// ASCII byte (U+0130 -> 'i', U+212A KELVIN SIGN -> 'k'), so a raw
// "non-alphanumeric" boundary verdict can disagree with the lowered bytes the
// reference scan decides on. The fold path must never decide on raw bytes: it
// restarts the exact lowered scan instead.
func TestMatchesHiddenClassTokenNonASCIIBoundary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		val  string
		want bool
	}{
		// U+0130 lowers to 'i': "hiddenİ" is the longer word "hiddeni" — kept,
		// exactly like the pure-ASCII "hiddenize". The raw-byte boundary verdict
		// (non-alphanumeric) wrongly hid the element before the restart existed.
		{"İ extends the word", "hiddenİ", false},
		{"İ mid-value", "x hiddenİ y", false},
		{"uppercase İ mid-value", "HIDDENİ-nav", false},
		{"d-none İ extends", "d-noneİ", false},
		{"overflow- compound with İ", "overflow-hiddenİ", false},
		// U+212A KELVIN SIGN lowers to 'k': same longer-word shape.
		{"KELVIN extends the word", "hidden\u212A", false},
		// A responsive suffix followed by a non-ASCII byte that lowers to an
		// alphanumeric is a longer word ("-smi", "-smk…"), not a bounded
		// breakpoint — the bare hidden token fires.
		{"responsive suffix then İ", "hidden-smİ", true},
		{"responsive suffix then KELVIN", "hidden-sm\u212A", true},
		{"responsive suffix then KELVIN-word", "hidden-sm\u212Aaller", true},
		// Sanity rows: plain ASCII neighbors keep the documented semantics.
		{"plain longer word", "hiddenize", false},
		// "-smaller" is not a bounded breakpoint, so the responsive exemption
		// does not apply and the bare hidden token fires (documented semantics
		// of isResponsiveHiddenSuffix).
		{"plain responsive word", "hidden-smaller", true},
		{"plain bare hidden", "hidden", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := matchesHiddenClassToken(tc.val); got != tc.want {
				t.Errorf("matchesHiddenClassToken(%q) = %v, want %v", tc.val, got, tc.want)
			}
			// The fold path and the lowered reference must agree row by row.
			if got, want := matchesHiddenClassToken(tc.val), matchesHiddenClassTokenLowered(strings.ToLower(tc.val)); got != want {
				t.Errorf("fold/lowered disagree on %q: folded=%v lowered=%v", tc.val, got, want)
			}
		})
	}
}
