// foldscan.go holds the ASCII-case-folding byte-scan primitives shared by the
// scorer's class/id attribute scans. Strings.ToLower is the semantic reference
// for these scans: for a pure-ASCII value, ASCII folding (A-Z → a-z) is
// byte-for-byte what ToLower produces, so a fold-during-scan over the raw
// value is equivalent to lowering first and matching exactly — without the
// materialized copy. Values containing any non-ASCII byte MUST NOT take the
// fold path: ToLower applies simple Unicode mappings that can CHANGE byte
// counts (they never expand a rune, but they shrink some — U+0130 lowers to
// the single byte 'i', U+212A to 'k' — shifting every later position), so
// callers restart the exact scan on the lowered string when a non-ASCII byte
// appears. A scan that must DECIDE from a byte at or past the value's first
// non-ASCII byte (a trailing word boundary, for instance) must restart rather
// than read the raw byte — see matchesHiddenClassToken.

package internal

// asciiFoldTable maps each byte to its ASCII-lowercase form; every other byte is identity.
var asciiFoldTable = func() [256]byte {
	var t [256]byte
	for i := range t {
		if i >= 'A' && i <= 'Z' {
			t[i] = byte(i) + ('a' - 'A')
		} else {
			t[i] = byte(i)
		}
	}
	return t
}()

// matchesFoldedAt reports whether pattern (lowercase ASCII) occurs at exactly text[i:]
// under ASCII case folding, with valid word-boundary characters on both sides —
// the fold-aware counterpart of hasWordBoundaryAt.
// The boundary checks run before the byte compare: most candidate positions sit
// mid-word and reject on the left boundary without touching the pattern bytes.
func matchesFoldedAt(text string, i int, pattern string) bool {
	patLen := len(pattern)
	if patLen == 0 || len(text)-i < patLen {
		return false
	}
	if i > 0 && !isBoundaryChar(text[i-1]) {
		return false
	}
	if end := i + patLen; end < len(text) && !isBoundaryChar(text[end]) {
		return false
	}
	for j := 0; j < patLen; j++ {
		if asciiFoldTable[text[i+j]] != pattern[j] {
			return false
		}
	}
	return true
}

// hasASCIIFoldedPrefix reports whether s begins with prefix (lowercase ASCII) under ASCII case folding.
func hasASCIIFoldedPrefix(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if asciiFoldTable[s[i]] != prefix[i] {
			return false
		}
	}
	return true
}

// hasASCIIFoldedSuffix reports whether s ends with suffix (lowercase ASCII) under ASCII case folding.
func hasASCIIFoldedSuffix(s, suffix string) bool {
	n, m := len(s), len(suffix)
	if n < m {
		return false
	}
	for i := 0; i < m; i++ {
		if asciiFoldTable[s[n-m+i]] != suffix[i] {
			return false
		}
	}
	return true
}

// containsASCIIFolded reports whether sub (lowercase ASCII) occurs anywhere in s under ASCII case folding.
func containsASCIIFolded(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	if len(s) < len(sub) {
		return false
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if asciiFoldTable[s[i]] == sub[0] && hasASCIIFoldedPrefix(s[i:], sub) {
			return true
		}
	}
	return false
}
