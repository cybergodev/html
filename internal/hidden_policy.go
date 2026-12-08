// hidden_policy.go holds the hidden-element policy shared by article scoring
// and reader-mode extraction: which class/id tokens, responsive suffixes,
// attributes and inline styles mark an element as hidden, in both the plain
// and the reader-strict reading. Split from scorer.go, which previously
// carried four concerns (scoring config, candidate selection, this hidden
// policy, and the CSS declaration scanner below); extraction.go consumes the
// reader-side predicates independently of scoring.

package internal

import (
	"strings"

	"golang.org/x/net/html"
)

var hiddenClassTokens = [...]string{
	"hidden",
	"hide",
	"is-hidden",
	"sr-only",
	"visually-hidden",
	"d-none",
	"invisible",
}

// hiddenResponsiveSuffixes are the Bootstrap 3 responsive visibility breakpoint
// suffixes: class="hidden-sm" means "hidden only on small screens" and is VISIBLE
// on larger ones, so stripping it would drop legitimately visible content. The
// "-up"/"-down" forms ("hidden-md-up" = hidden on medium and up) are the same
// family and are included alongside the plain breakpoint. When the token
// "hidden" (or "hide") is immediately followed by one of these as a bounded
// token, it is a responsive class, not an always-hidden class.
var hiddenResponsiveSuffixes = [...]string{
	"xs", "sm", "md", "lg", "xl", "print",
	"xs-up", "sm-up", "md-up", "lg-up", "xl-up",
	"xs-down", "sm-down", "md-down", "lg-down", "xl-down",
}

// isResponsiveHiddenSuffix reports whether lowerVal, at the position just past a
// matched "hidden"/"hide" token, continues with a responsive-visibility suffix
// ("-sm", "-md", ...). The suffix must itself be bounded so "-small" (a real word
// that merely starts with "sm") is not confused with the breakpoint "sm".
func isResponsiveHiddenSuffix(lowerVal string, end int) bool {
	if end+2 > len(lowerVal) || lowerVal[end] != '-' {
		return false
	}
	rest := lowerVal[end+1:]
	for _, suffix := range hiddenResponsiveSuffixes {
		if len(rest) < len(suffix) {
			continue
		}
		if rest[:len(suffix)] != suffix {
			continue
		}
		// The suffix must be bounded: end of string, or a non-alphanumeric
		// boundary ("hidden-sm ", "hidden-md-up"). A following letter/digit would
		// mean a longer word ("hidden-smaller") that is not a breakpoint.
		after := len(suffix)
		if after >= len(rest) {
			return true
		}
		c := rest[after]
		if !isAlphaNumericByte(c) {
			return true
		}
	}
	return false
}

// hiddenClassScanClass maps each byte to a dense bucket id (1+) for the
// hiddenClassTokens buckets, or 0 when no token begins with that byte. It is the
// same one-byte dispatch idiom as removeScanClass (and mediaScanClass in
// media.go): ShouldRemove consults it per byte of a class/id value so the whole
// hidden-token set is evaluated in one pass, without a strings.Index scan per
// token per attribute.
var hiddenClassScanClass, hiddenClassScanBuckets = func() ([256]uint8, [][]string) {
	var index [256][]string
	for _, token := range hiddenClassTokens {
		if token == "" {
			continue
		}
		index[token[0]] = append(index[token[0]], token)
	}
	return densifyFirstByteIndex(index)
}()

// matchesHiddenClassToken reports whether lowerVal (a lowercased class or id
// attribute value) contains a class token that reliably denotes a hidden
// element. Unlike matchesRemovalPatterns, no leading word boundary is required:
// tokens such as "d-none" (Bootstrap) and "sr-only" are complete class names.
// A trailing boundary IS required (end-of-string or a non-alphanumeric byte), so
// a token cannot fire inside a longer word ("hiddenize" is not "hidden"). The
// "hidden"/"hide" tokens are additionally exempted when they carry a Bootstrap 3
// responsive-visibility suffix (hidden-sm, ...), which means "hidden only on
// that breakpoint" — visible elsewhere. They are likewise exempted behind a
// visible-compound prefix (overflow-, scrollbar-, any Tailwind variant
// prefix such as "xl:" or "hover:") — those compounds clip or style the
// element without hiding it, or hide it only under a state or viewport a
// text extractor cannot resolve (see hasVisibleCompoundPrefix). A standalone
// "hidden" token keeps its documented Extract-path semantics and still hides.
func matchesHiddenClassToken(lowerVal string) bool {
	for i := 0; i < len(lowerVal); i++ {
		class := hiddenClassScanClass[lowerVal[i]]
		if class == 0 {
			continue
		}
		for _, token := range hiddenClassScanBuckets[class-1] {
			if !strings.HasPrefix(lowerVal[i:], token) {
				continue
			}
			end := i + len(token)
			if end < len(lowerVal) && isAlphaNumericByte(lowerVal[end]) {
				continue // token continues into a longer word ("hiddenize")
			}
			if (token == "hidden" || token == "hide") && isResponsiveHiddenSuffix(lowerVal, end) {
				continue
			}
			if (token == "hidden" || token == "hide") && hasVisibleCompoundPrefix(lowerVal, i) {
				continue
			}
			return true
		}
	}
	return false
}

// visibleCompoundPrefixes lists the hyphenated utility prefixes under which a
// trailing "hidden"/"hide" token describes clipping or scroll behavior rather
// than visibility: Tailwind's overflow-hidden / overflow-x-hidden /
// overflow-y-hidden crop the element's paint area while it stays fully visible
// (the standard card-wrapper class on Tailwind sites), overscroll-hidden locks
// scroll chaining, and scrollbar-hide only hides the scrollbar. See
// hasVisibleCompoundPrefix.
var visibleCompoundPrefixes = [...]string{
	"overflow-", "overflow-x-", "overflow-y-",
	"overscroll-", "overscroll-x-", "overscroll-y-",
	"scrollbar-",
}

// hasVisibleCompoundPrefix reports whether the "hidden"/"hide" token starting
// at i is preceded by a compound prefix that makes it a clipping/scroll
// utility, or by a Tailwind variant prefix. Every variant prefix ends with
// ':' ("sm:", "xl:", "hover:", "group-hover:", "dark:", "print:", ...) and
// marks the utility as conditional on a state or viewport a viewport-less,
// pointer-less extractor cannot resolve — so variant-marked content is kept,
// the same rule the reader path applies via classHidesInReaderMode. This
// exemption is narrow: a standalone "hidden" token ("hidden md:block") is not
// exempt, and an unknown hyphen compound ("x-hidden") still hides.
func hasVisibleCompoundPrefix(lowerVal string, i int) bool {
	if i > 0 && lowerVal[i-1] == ':' {
		return true
	}
	for _, p := range visibleCompoundPrefixes {
		if strings.HasSuffix(lowerVal[:i], p) {
			return true
		}
	}
	return false
}

// isAlphaNumericByte reports whether c is an ASCII letter or digit.
func isAlphaNumericByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// IsHiddenElementReader is the reader-mode (ReadPage family) hidden test:
// the hidden attribute, aria-hidden, inline display:none/visibility:hidden,
// and the primary-content-container class exemption, with the always-hidden
// utility classes as its class-token predicate. The reader view has no
// viewport and no pointer, so class-based visibility hints that mean
// "revealed on some breakpoint or on interaction" (Tailwind's
// "hidden md:block", a bare-"hidden" dropdown or drawer panel) keep their
// element: those menus and footer link columns are precisely the content
// ReadPage exists to preserve. Only the always-hidden utility classes hide
// (see classHidesInReaderMode).
func IsHiddenElementReader(node *html.Node) bool {
	return isHiddenElement(node, classHidesInReaderMode)
}

// isHiddenElement applies the shared hidden test to node: the hidden
// attribute, aria-hidden="true", a display:none/visibility:hidden inline
// style, or a hidden class token. classHidden selects the class/id predicate:
// the reader path passes classHidesInReaderMode (always-hidden utility tokens
// only — there the bare "hidden"/"hide" token marks an interaction-revealed
// panel and does not hide); the Extract path passes matchesHiddenClassToken
// via DefaultScorer.ShouldRemove's single-pass loop. Primary-content
// containers are exempt from the class-token test in every mode, so a classed
// <main>/<article> is never dropped for a class token; an explicit hidden
// attribute or inline style still hides it.
func isHiddenElement(node *html.Node, classHidden func(string) bool) bool {
	if node == nil || node.Type != html.ElementNode {
		return false
	}
	primary := IsPrimaryContentContainer(node)
	for _, attr := range node.Attr {
		if attrHidesElement(attr, primary, classHidden) {
			return true
		}
	}
	return false
}

// alwaysHiddenClassTokens are the only class tokens that hide an element in
// reader mode: visibility utilities with no responsive or interactive reading,
// meaning "visually absent" at every breakpoint (screen-reader-only filler,
// Bootstrap's d-none, invisible, ...). The bare "hidden"/"hide" token is
// deliberately absent — on Tailwind-era component sites it is the standard
// hover/click disclosure idiom (dropdown menus, drawers, tab panels), so in
// reader mode it is an interaction hook, not a hiding signal.
var alwaysHiddenClassTokens = [...]string{
	"is-hidden", "sr-only", "visually-hidden", "d-none", "invisible",
}

// attrHidesElement reports whether a single attribute hides its element:
// a hidden class/id token (skipped for primary-content containers, which the
// caller has already computed), a display:none/visibility:hidden style, the
// hidden attribute, or aria-hidden="true". It is the ONE spelling of the
// per-attribute hidden rules, consulted by both isHiddenElement (reader-mode
// predicates) and DefaultScorer.ShouldRemove's single-pass attribute loop, so
// a rule change here reaches every mode instead of drifting between two
// copies.
func attrHidesElement(attr html.Attribute, primary bool, classHidden func(string) bool) bool {
	switch attr.Key {
	case "class", "id":
		if primary {
			return false
		}
		return classHidden(strings.ToLower(attr.Val))
	case "style":
		return isHiddenByStyle(attr.Val)
	case "hidden":
		return true
	case "aria-hidden":
		return strings.EqualFold(strings.TrimSpace(attr.Val), "true")
	}
	return false
}

// classHidesInReaderMode reports whether lowerVal (a lowercased class or id
// attribute value) hides its element under reader-mode semantics. It is the
// reader-only counterpart of matchesHiddenClassToken, and strictly narrower:
// only the always-hidden utility tokens hide. The bare "hidden"/"hide" token
// never does — the reader view has no pointer, so a class-revealed disclosure
// panel (Tailwind's "hidden" until hover/click, with or without a breakpoint
// display override like "md:block", plus the legacy "hidden-sm" family) is
// kept exactly like <details> content; pruning it would discard the nav link
// data ReadPage exists to preserve. The hidden attribute, aria-hidden="true",
// and inline display:none/visibility:hidden styles still hide — see
// isHiddenElement, which applies them before this predicate.
func classHidesInReaderMode(lowerVal string) bool {
	for _, token := range alwaysHiddenClassTokens {
		if containsClassToken(lowerVal, token) {
			return true
		}
	}
	return false
}

// classHidesInReaderMainRoot is the main-region-root variant of
// classHidesInReaderMode: identical to it (always-hidden utilities hide) except
// the bare "hidden"/"hide" token hides too, unless a Tailwind breakpoint
// display class ("md:flex", "lg:block", ...) overrides it. It governs the main
// section roots that are not semantic containers — token-classed wrappers
// (<div class="article hidden">, an SPA shell or inactive view) and promoted
// residuals — where reader mode keeps article-grade hidden semantics; a
// responsively hidden wrapper ("hidden lg:block", "xl:hidden": the
// mobile/desktop main swap) survives exactly as it does for chrome roots.
// Semantic <main>/<article> roots never reach the class test at all (the
// primary-container exemption in isHiddenElement), so for them this predicate
// and classHidesInReaderMode are equivalent.
func classHidesInReaderMainRoot(lowerVal string) bool {
	if classHidesInReaderMode(lowerVal) {
		return true
	}
	if containsClassToken(lowerVal, "hidden") || containsClassToken(lowerVal, "hide") {
		return !hasBreakpointDisplayClass(lowerVal)
	}
	return false
}

// IsHiddenElementReaderStrict is the strict variant of IsHiddenElementReader
// for main-region section roots: like IsHiddenElementReader (hidden attribute,
// aria-hidden, inline display:none/visibility:hidden, the primary-content
// exemption, and the always-hidden utility classes) except that the bare
// "hidden"/"hide" class token additionally hides, unless a breakpoint display
// class overrides it ("hidden md:block"). It applies to main roots that are
// not semantic containers — token-classed wrappers (<div class="article
// hidden">, an SPA shell) and promoted residuals — where reader mode keeps
// article-grade hidden semantics. Semantic <main>/<article> roots are
// class-exempt in every variant (the primary-container rule), so only the
// unambiguous signals — the hidden attribute, aria-hidden, an inline hiding
// style — ever hide them. The Extract path keeps matchesHiddenClassToken
// (via DefaultScorer.ShouldRemove).
func IsHiddenElementReaderStrict(node *html.Node) bool {
	return isHiddenElement(node, classHidesInReaderMainRoot)
}

// containsClassToken reports whether lowerVal contains token as a complete
// class token: preceded by whitespace (or start of string) and followed by
// whitespace (or end of string). The reader path scans tokens linearly because
// it runs once per chrome node, not on the scoring hot path that
// matchesHiddenClassToken's byte-bucketed index serves.
func containsClassToken(lowerVal, token string) bool {
	for i := 0; i+len(token) <= len(lowerVal); i++ {
		if lowerVal[i] != token[0] || !strings.HasPrefix(lowerVal[i:], token) {
			continue
		}
		if i > 0 && !isClassBoundaryByte(lowerVal[i-1]) {
			continue
		}
		end := i + len(token)
		if end < len(lowerVal) && !isClassBoundaryByte(lowerVal[end]) {
			continue
		}
		return true
	}
	return false
}

// isClassBoundaryByte reports whether c separates CSS class tokens (whitespace).
func isClassBoundaryByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// responsiveBreakpoints are the Tailwind responsive breakpoint prefixes, matched
// as bounded tokens by hasBreakpointDisplayClass.
var responsiveBreakpoints = [...]string{"sm", "md", "lg", "xl", "2xl"}

// responsiveDisplayTokens are the Tailwind display-utility class stems, matched
// with a bounded right edge (the stem must not continue into a longer word).
// They identify a breakpoint display override ("md:flex", "lg:block", ...) that
// turns a "hidden md:block" pair from "always hidden" into "visible from md up".
var responsiveDisplayTokens = [...]string{
	"flex", "block", "grid", "inline-block", "inline-flex", "inline", "table",
}

// hasBreakpointDisplayClass reports whether lowerVal contains a
// "{breakpoint}:{display}" class token (e.g. "md:flex"), where the breakpoint
// is bounded on the left by whitespace or start-of-string and the display stem
// is bounded on the right by whitespace or end-of-string. It backs the
// responsive exemptions in classHidesInReaderMainRoot: without the override a
// bare "hidden" token means display:none at every breakpoint.
func hasBreakpointDisplayClass(lowerVal string) bool {
	for _, brk := range responsiveBreakpoints {
		prefix := brk + ":"
		for i := 0; i+len(prefix) <= len(lowerVal); i++ {
			if !strings.HasPrefix(lowerVal[i:], prefix) {
				continue
			}
			if i > 0 && !isClassBoundaryByte(lowerVal[i-1]) {
				continue
			}
			after := i + len(prefix)
			for _, disp := range responsiveDisplayTokens {
				if !strings.HasPrefix(lowerVal[after:], disp) {
					continue
				}
				end := after + len(disp)
				if end == len(lowerVal) || isClassBoundaryByte(lowerVal[end]) {
					return true
				}
			}
		}
	}
	return false
}

// isHiddenByStyle reports whether a style attribute hides its element
// (display:none or visibility:hidden). It scans the declaration list inline
// (without allocating a []string from strings.Split) and compares complete
// property names so that:
//   - CSS custom properties (--my-display:none) are not confused with display.
//     The previous substring test ("contains display:none") stripped any element
//     whose custom-property name merely ended in "display".
//   - CSS escape sequences in the property name (di\splay:none, the valid CSS
//     spelling of display:none) are decoded before comparison, so a hidden
//     element can no longer evade removal.
//
// Note: hex CSS escapes (\64...) in property names are not decoded; they are
// vanishingly rare in real style attributes and out of scope for this
// content-extraction heuristic.
func isHiddenByStyle(style string) bool {
	pos := 0
	n := len(style)
	for pos < n {
		// Find the next ';' or end of string to delimit a declaration.
		declStart := pos
		for pos < n && style[pos] != ';' {
			pos++
		}
		raw := style[declStart:pos]
		pos++ // skip ';'

		colon := strings.IndexByte(raw, ':')
		if colon <= 0 {
			continue // empty declaration or no property name before the colon
		}
		prop := decodeCSSEscapeInline(raw[:colon])
		val := asciiTrimSpaceLower(raw[colon+1:])
		// "!important" is a CSS priority marker, not part of the value, and
		// "display:none !important" is the most common spelling in SPA/CMS
		// markup for hidden elements. Strip it so the exact comparisons below
		// still recognize the declaration as hiding the element.
		val = strings.TrimSpace(strings.TrimSuffix(val, "!important"))
		switch {
		case prop == "display" && val == "none":
			return true
		case prop == "visibility" && val == "hidden":
			return true
		}
	}
	return false
}

// asciiTrimSpaceLower trims leading/trailing ASCII whitespace and lowercases
// ASCII letters in a single pass, returning a substring of s (no allocation)
// when possible. For values containing non-ASCII bytes it falls back to
// strings.ToLower + strings.TrimSpace.
func asciiTrimSpaceLower(s string) string {
	// Trim leading whitespace
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	// Trim trailing whitespace
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	if start >= end {
		return ""
	}
	// Check if already lowercase ASCII (common case — no allocation)
	for i := start; i < end; i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return strings.ToLower(s[start:end])
		}
	}
	return s[start:end]
}

// decodeCSSEscapeInline decodes CSS backslash escapes and lowercases ASCII in a
// single pass. For property names without backslashes or uppercase (the common
// case), it returns a substring of the input with no allocation.
func decodeCSSEscapeInline(s string) string {
	// Trim leading/trailing whitespace first, with all four ASCII whitespace
	// bytes matching asciiTrimSpaceLower: a declaration following ";\n" hands
	// this function a property name with a leading newline, which the
	// space/tab-only trim let through ("\ndisplay" never equaled "display",
	// so a hidden element survived the style check).
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	if start >= end {
		return ""
	}
	s = s[start:end]

	hasBackslash := false
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			hasBackslash = true
		}
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
		}
	}
	if !hasBackslash && !hasUpper {
		return s
	}
	return decodeCSSEscape(strings.ToLower(s))
}

// decodeCSSEscape decodes CSS backslash escapes in a style property name: a
// backslash followed by a single character yields that character (covering
// escapes like \s in di\splay → display). This prevents hiding a property name
// behind escapes. It does not decode hex escapes (see isHiddenByStyle note).
func decodeCSSEscape(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			i++
			continue
		}
		// backslash + next literal char
		b.WriteByte(s[i+1])
		i += 2
	}
	return b.String()
}
