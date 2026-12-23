// encoding.go provides character encoding detection and conversion functionality.
// It supports 15+ encodings including Unicode variants, Western European,
// and East Asian character sets, with intelligent auto-detection capabilities.

package internal

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

var (
	// charsetNormCache caches normalized charset names to avoid repeated string operations.
	// This provides 5-10% faster charset normalization for repeated lookups.
	charsetNormCache sync.Map
)

// charsetAliases maps charset aliases to their canonical names.
// This map is used for fast O(1) lookup during charset normalization.
var charsetAliases = map[string]string{
	// Windows code pages
	"1252":        "windows-1252",
	"cp1252":      "windows-1252",
	"windows1252": "windows-1252",
	"1251":        "windows-1251",
	"cp1251":      "windows-1251",
	"windows1251": "windows-1251",
	"1250":        "windows-1250",
	"cp1250":      "windows-1250",
	"windows1250": "windows-1250",
	"1253":        "windows-1253",
	"cp1253":      "windows-1253",
	"windows1253": "windows-1253",
	"1254":        "windows-1254",
	"cp1254":      "windows-1254",
	"windows1254": "windows-1254",
	"1255":        "windows-1255",
	"cp1255":      "windows-1255",
	"windows1255": "windows-1255",
	"1256":        "windows-1256",
	"cp1256":      "windows-1256",
	"windows1256": "windows-1256",
	"1258":        "windows-1258",
	"cp1258":      "windows-1258",
	"windows1258": "windows-1258",
	// ISO-8859 variants
	"8859-1":      "iso-8859-1",
	"88591":       "iso-8859-1",
	"iso88591":    "iso-8859-1",
	"iso_8859-1":  "iso-8859-1",
	"iso_8859_1":  "iso-8859-1",
	"latin1":      "iso-8859-1",
	"latin-1":     "iso-8859-1",
	"8859-15":     "iso-8859-15",
	"885915":      "iso-8859-15",
	"iso885915":   "iso-8859-15",
	"iso_8859-15": "iso-8859-15",
	"iso_8859_15": "iso-8859-15",
	// UTF variants
	"utf8":     "utf-8",
	"utf-8":    "utf-8",
	"utf_8":    "utf-8",
	"utf16":    "utf-16le",
	"utf-16":   "utf-16le",
	"utf_16":   "utf-16le",
	"utf16le":  "utf-16le",
	"utf-16le": "utf-16le",
	"utf16be":  "utf-16be",
	"utf-16be": "utf-16be",
	// Japanese
	"shift_jis": "shift_jis",
	"shift-jis": "shift_jis",
	"shiftjis":  "shift_jis",
	"sjis":      "shift_jis",
	"x-sjis":    "shift_jis",
	"euc-jp":    "euc-jp",
	"euc_jp":    "euc-jp",
	"eucjp":     "euc-jp",
	// Korean
	"euc-kr": "euc-kr",
	"euc_kr": "euc-kr",
	"euckr":  "euc-kr",
	// Cyrillic
	"koi8-r": "koi8-r",
	"koi8r":  "koi8-r",
	"koi8":   "koi8-r",
	// Chinese
	"gb2312":    "gbk",
	"gb2312-80": "gbk",
	"gb2312_80": "gbk",
	// WHATWG GBK-family labels. normalizeCharsetSlow strips the "cp"/"windows-" prefixes
	// BEFORE the alias lookup, so the post-strip form ("936") is the entry that matters;
	// the full spellings are listed too for robustness against normalization changes.
	"cp936":           "gbk",
	"936":             "gbk",
	"ms936":           "gbk",
	"gb_2312":         "gbk",
	"csiso58gb231280": "gbk",
	"gbk":             "gbk",
	// WHATWG Shift_JIS labels (the encoding the spec names windows-31j).
	"ms932":        "shift_jis",
	"31j":          "shift_jis",
	"cswindows31j": "shift_jis",
	// Thai: WHATWG maps the ISO-8859-11 label to the windows-874 table.
	"iso-8859-11": "windows-874",
	"874":         "windows-874",
	// Cyrillic DOS code page (normalizeCharsetSlow strips "ibm-", so the bare form is the one seen).
	"ibm866":     "ibm866",
	"866":        "ibm866",
	"gb18030":    "gb18030",
	"gb-18030":   "gb18030",
	"big5":       "big5",
	"big-5":      "big5",
	"big5-hkscs": "big5",
}

// extractCharsetFromBytes scans raw bytes (the first 1KB) for a charset declaration inside a <meta> element. It is byte-based to avoid materializing a string for the ASCII fast path in DetectCharsetBasic; callers routinely pass non-ASCII data (the scan simply looks for ASCII patterns in it), and the extracted value is allocated as a string on a hit.
func extractCharsetFromBytes(data []byte) string {
	dataLen := len(data)
	if dataLen == 0 {
		return ""
	}

	// Limit search area to first 1024 bytes
	window := data[:min(dataLen, 1024)]

	// Honor charset declarations only inside <meta ...> tag spans — the same scoping browsers' prescan uses: the earlier context-free "charset=" byte scan also matched the literal text in early title/body content and forced a wrong legacy decode. Unlike the full WHATWG prescan, comments are not skipped here. Both declared forms pass through one in-tag scan — the charset attribute (<meta charset="x">) and the http-equiv Content-Type form (<meta http-equiv="Content-Type" content="text/html; charset=x">) put "charset=" inside the tag span.
	for pos := 0; pos < len(window); {
		idx := asciiIndexIgnoreCaseBytes(window[pos:], []byte("<meta"))
		if idx < 0 {
			break
		}
		tagStart := pos + idx
		tagEnd := tagStart + 5
		for tagEnd < len(window) && window[tagEnd] != '>' {
			tagEnd++
		}
		if charset := extractCharsetFromMetaTag(window[tagStart:min(tagEnd+1, len(window))]); charset != "" {
			return charset
		}
		// Advance past this tag's span;
		// an unterminated tag at the window end sets pos beyond the window and ends the loop.
		pos = tagEnd + 1
	}
	return ""
}

// metaAttr is one attribute of a <meta> tag span: the ASCII-lowercased name and the raw value ("" when valueless).
type metaAttr struct {
	name  string
	value string
}

// tokenizeMetaAttrs splits a <meta> tag span (from "<meta" through '>' or the window end)
// into quote-aware attributes: whitespace-separated, '='-joined name/value pairs with
// quoted values kept verbatim. Replaces the substring scans, which matched "charset" and
// attribute values anywhere inside the tag — including inside ANOTHER attribute's quoted
// value or an attribute name — letting a page steer the declared charset with
// <meta name="description" content="charset=big5 test"> or <meta data-charset="big5">
// (charset-confusion: the extraction decodes differently from what a browser renders).
func tokenizeMetaAttrs(tag []byte) []metaAttr {
	attrs := make([]metaAttr, 0, 4)
	i := len("<meta") // the span always starts with the matched "<meta"
	n := len(tag)
	for i < n {
		for i < n && (IsHTML5ASCIIWhitespace(tag[i]) || tag[i] == '/') {
			i++
		}
		if i >= n || tag[i] == '>' {
			break
		}
		nameStart := i
		for i < n && !IsHTML5ASCIIWhitespace(tag[i]) && tag[i] != '=' && tag[i] != '>' && tag[i] != '/' {
			i++
		}
		name := strings.ToLower(string(tag[nameStart:i]))
		// HTML5 allows whitespace around '=' — including a form feed INSIDE what the
		// source spells as one word ("charset\f=…"), where \f terminates the attribute
		// name and the parser reads charset="gbk". Skip whitespace before requiring '='.
		for i < n && IsHTML5ASCIIWhitespace(tag[i]) {
			i++
		}
		var value string
		if i < n && tag[i] == '=' {
			i++
			// HTML5 allows whitespace between '=' and the value.
			for i < n && IsHTML5ASCIIWhitespace(tag[i]) {
				i++
			}
			if i < n && (tag[i] == '"' || tag[i] == '\'') {
				quote := tag[i]
				i++
				valueStart := i
				for i < n && tag[i] != quote {
					i++
				}
				value = string(tag[valueStart:min(i, n)])
				if i < n {
					i++ // closing quote
				}
			} else {
				valueStart := i
				for i < n && !IsHTML5ASCIIWhitespace(tag[i]) && tag[i] != '>' {
					i++
				}
				value = string(tag[valueStart:i])
			}
		}
		attrs = append(attrs, metaAttr{name: name, value: value})
	}
	return attrs
}

// extractCharsetFromMetaTag extracts a charset value from one <meta> tag span (everything from "<meta" through the closing '>' or the end of the search window). Returns "" when the tag declares no charset.
//
// WHATWG prescan fidelity: "charset" is honored only as (a) a standalone attribute, or
// (b) inside the content= value of http-equiv=Content-Type — two passes because the
// attributes may appear in either order. Both forms tolerate ASCII whitespace around
// the '=' (the prescan's steps 8-10), and the content form strips a surrounding quote
// pair ("charset='gbk'") the way the prescan's quoted-label branch does. The case
// search runs on the raw value bytes (ASCII-fold only, like asciiIndexIgnoreCaseBytes)
// so byte positions stay valid for non-ASCII values — strings.ToLower can shrink bytes
// and shift indices.
func extractCharsetFromMetaTag(tag []byte) string {
	attrs := tokenizeMetaAttrs(tag)

	httpEquivContentType := false
	for _, attr := range attrs {
		if attr.name == "http-equiv" && strings.EqualFold(attr.value, "content-type") {
			httpEquivContentType = true
		}
	}

	for _, attr := range attrs {
		switch attr.name {
		case "charset":
			if attr.value == "" {
				return ""
			}
			return attr.value
		case "content":
			if !httpEquivContentType {
				continue
			}
			if v := charsetFromContentValue(attr.value); v != "" {
				return v
			}
		}
	}
	return ""
}

// charsetFromContentValue extracts the encoding label from a content= value per the
// WHATWG prescan's content form: find "charset" (case-insensitive, with a
// non-word-character left boundary so "xcharset=" does not match), optional
// whitespace, '=', optional whitespace, then a quoted or bare label ended by a
// quote, ';', whitespace, or end of value. A failed occurrence resumes the search
// after it, so "a=1; charset=utf-8" after a false "charset"-shaped prefix still
// resolves. Returns "" when the value declares no encoding.
func charsetFromContentValue(value string) string {
	const marker = "charset"
	for idx := 0; idx < len(value); {
		j := asciiIndexIgnoreCaseBytes([]byte(value[idx:]), []byte(marker))
		if j < 0 {
			return ""
		}
		abs := idx + j
		i := abs + len(marker)
		// Left name boundary: a preceding alphanumeric continues a longer word.
		if abs > 0 && isAlphaNumericByte(value[abs-1]) {
			idx = i
			continue
		}
		for i < len(value) && IsHTML5ASCIIWhitespace(value[i]) {
			i++
		}
		if i >= len(value) || value[i] != '=' {
			idx = i
			continue
		}
		i++
		for i < len(value) && IsHTML5ASCIIWhitespace(value[i]) {
			i++
		}
		var label string
		if i < len(value) && (value[i] == '"' || value[i] == '\'') {
			quote := value[i]
			end := strings.IndexByte(value[i+1:], quote)
			if end < 0 {
				label = value[i+1:] // unterminated quote consumes the rest, like the prescan
				i = len(value)
			} else {
				label = value[i+1 : i+1+end]
				i = i + 1 + end + 1
			}
		} else {
			start := i
			for i < len(value) && value[i] != ';' && !IsHTML5ASCIIWhitespace(value[i]) {
				i++
			}
			label = value[start:i]
			// Prescan: after a bare label, whitespace must be followed by ';' or the
			// end of the value — anything else ("charset=utf 8") fails the
			// declaration instead of truncating to a wrong label.
			if i < len(value) && value[i] != ';' {
				j2 := i
				for j2 < len(value) && IsHTML5ASCIIWhitespace(value[j2]) {
					j2++
				}
				if j2 < len(value) && value[j2] != ';' {
					idx = j2
					continue
				}
			}
		}
		if v := strings.TrimSpace(label); v != "" {
			return v
		}
		idx = i
	}
	return ""
}

// asciiIndexIgnoreCaseBytes performs case-insensitive search on byte slices.
func asciiIndexIgnoreCaseBytes(data, pattern []byte) int {
	patternLen := len(pattern)
	if patternLen == 0 {
		return 0
	}
	dataLen := len(data)
	if dataLen < patternLen {
		return -1
	}

	// Simple search for byte slices
	for i := 0; i <= dataLen-patternLen; i++ {
		match := true
		for j := range patternLen {
			dc := data[i+j]
			pc := pattern[j]
			// Fast ASCII lowercase conversion
			if dc >= 'A' && dc <= 'Z' {
				dc += 32
			}
			if pc >= 'A' && pc <= 'Z' {
				pc += 32
			}
			if dc != pc {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// IsHTML5ASCIIWhitespace reports whether c is one of the five ASCII whitespace bytes HTML5 allows between markup tokens: space, tab, line feed, form feed, carriage return. Exported because the root package's raw attribute scanners (media.go) must accept the same byte set as this file's meta-charset scan — one definition, no per-site copies.
func IsHTML5ASCIIWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

// EncodingDetector handles charset detection and conversion.
//
// IMPORTANT: The data slice passed to detection methods must not be modified during the detection process.
// For concurrent access, pass a copy of the data.
type EncodingDetector struct {
	// ForcedEncoding is the user-specified encoding override (optional).
	ForcedEncoding string

	// EnableSmartDetection enables intelligent (statistical) encoding detection.
	EnableSmartDetection bool
	// MaxSampleSize is the number of leading bytes analyzed for statistical detection (default: 10KB, max: 1MB).
	MaxSampleSize int
}

// NewEncodingDetector creates a new encoding detector with smart detection enabled.
// The default MaxSampleSize is 10KB which is sufficient for most HTML documents.
func NewEncodingDetector() *EncodingDetector {
	return &EncodingDetector{
		EnableSmartDetection: true,
		MaxSampleSize:        10240, // Analyze first 10KB
	}
}

// SetMaxSampleSize sets the maximum sample size for statistical detection.
// Values <= 0 use the default (10KB). Values > 1MB are capped at 1MB to prevent memory exhaustion.
// Test surface: production scoring reads the bound through sampleSizeOrDefault, which clamps a hand-set field to the same 1MB cap.
func (ed *EncodingDetector) SetMaxSampleSize(size int) {
	const (
		defaultSize = 10240
		maxSize     = 1024 * 1024 // 1MB
	)
	switch {
	case size <= 0:
		ed.MaxSampleSize = defaultSize
	case size > maxSize:
		ed.MaxSampleSize = maxSize
	default:
		ed.MaxSampleSize = size
	}
}

// EncodingMatch represents a detected encoding with confidence score
type EncodingMatch struct {
	// Charset is the detected encoding name (e.g. "utf-8", "gbk").
	Charset string
	// Confidence is the overall detection confidence, 0-100.
	Confidence int
	// Score is the detailed detection score.
	Score int
	// Valid is a heuristic quality flag derived from a score threshold by the statistical pass — it does NOT literally mean "decoding produced valid UTF-8", and no production code branches on it.
	Valid bool
	// Declared reports whether the charset came from an explicit in-document declaration
	// (<meta charset>) rather than auto-detection. DetectAndConvert uses it to decide
	// whether a utf-8 verdict may fall back to the legacy default on full-validation
	// failure: an AUTO-detected utf-8 came from a pure-ASCII sample that could not see
	// the document tail, so falling back matches browser behavior; a DECLARED utf-8 that
	// fails validation is a lying declaration and keeps the strict error.
	Declared bool
}

// DetectCharset attempts to detect the character encoding from HTML content.
// Test/calibration surface: production decoding enters through DetectAndConvertToUTF8String[Safe] (see detectAndConvertToUTF8StringCore); with smart detection disabled that path calls this method.
func (ed *EncodingDetector) DetectCharset(data []byte) string {
	// If user forced a specific encoding, use it
	if ed.ForcedEncoding != "" {
		return normalizeCharset(ed.ForcedEncoding)
	}

	// Run the basic pass ONCE and share it with the smart pass:
	// the fallback below needs the basic answer when smart confidence lands under 80,
	// and DetectCharsetSmart used to recompute it — full-document UTF-8 validation plus the BOM/meta scan — a second time on exactly that path.
	basicCharset, declared := ed.detectCharsetBasicFull(data)

	// Use smart detection if enabled
	if ed.EnableSmartDetection {
		if match := ed.detectCharsetSmart(data, basicCharset, declared); match.Confidence >= 80 {
			return match.Charset
		}
	}

	return basicCharset
}

// detectBOMCharset returns the charset declared by a byte-order mark at the start of data ("utf-8",
// "utf-16be", or "utf-16le"), or "" when no BOM is present.
// A BOM is a deterministic encoding declaration embedded in the data itself,
// so callers treat it as authoritative rather than as one heuristic vote among many.
func detectBOMCharset(data []byte) string {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return "utf-8"
	}
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		return "utf-16be"
	}
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		return "utf-16le"
	}
	return ""
}

// DetectCharsetBasic performs basic charset detection (BOM, meta tags, UTF-8 validation)
// Optimized with fast path for pure ASCII/UTF-8 content to avoid string allocation.
// DetectCharsetBasic performs basic charset detection: BOM, BOM-less UTF-16 signature,
// <meta> declaration, full-document UTF-8 validity, tolerant UTF-8, then the windows-1252 default.
// See detectCharsetBasicFull for verdict provenance.
// Test surface: no production caller — production detection goes through detectCharsetBasicFull.
func (ed *EncodingDetector) DetectCharsetBasic(data []byte) string {
	cs, _ := ed.detectCharsetBasicFull(data)
	return cs
}

// detectCharsetBasicFull is DetectCharsetBasic with verdict provenance:
// declared reports whether the verdict came from an explicit <meta> declaration.
// The smart pass needs that signal to honor the declaration the way browsers honor <meta> — a declared charset must not be overridden by a statistical verdict unless its own decode is bad enough to fail even the relaxed declared-charset gate.
func (ed *EncodingDetector) detectCharsetBasicFull(data []byte) (charset string, declared bool) {
	dataLen := len(data)
	if dataLen == 0 {
		return "utf-8", false
	}

	// Check for a byte-order mark.
	// detectBOMCharset is shared with DetectCharsetSmart so the two paths cannot disagree on what a BOM declares.
	if bom := detectBOMCharset(data); bom != "" {
		return bom, false
	}

	// BOM-less UTF-16 prescan: for ASCII content the bytes are all < 0x80,
	// so without this the pure-ASCII fast path below passes NUL-interleaved markup through as "utf-8" — complete garbage with a nil error.
	if cs := detectBOMlessUTF16(data); cs != "" {
		return cs, false
	}

	// Pre-compute sample size once
	sampleSize := min(dataLen, 1024)
	sample := data[:sampleSize]

	// Fast path: a pure-ASCII sample (no high bytes) is valid UTF-8 and needs no charset conversion.
	// isPureASCII is the same helper scoreUTF8 uses — its 64-bit word-at-a-time scan replaced a byte loop that had drifted from the optimized twin defined in this file.
	if isPureASCII(sample) {
		// For pure ASCII, we still need to check meta tags for declared encoding Use byte-based extraction to avoid string allocation
		if declaredCharset := extractCharsetFromBytes(sample); declaredCharset != "" {
			// A value that normalizes to nothing (whitespace-only) is not a usable declaration,
			// and an UNSERVABLE declaration (a name no getEncoding entry can decode) is ignored
			// the way browsers continue their prescan past an unknown label — both are adoptDeclaredCharset's job.
			if c := adoptDeclaredCharset(declaredCharset, data); c != "" {
				return c, true
			}
		}
		// Pure ASCII with no usable charset declaration defaults to UTF-8
		return "utf-8", false
	}

	// Data has non-ASCII bytes - need full UTF-8 validation
	isValidUTF8 := utf8.Valid(data)

	if isValidUTF8 {
		// Non-ASCII valid UTF-8: trust the data over any meta declaration,
		// which is likely wrong for such files (many documents declare a legacy charset while actually being UTF-8). Pure ASCII never reaches here — it returned above — so the !isPureASCII guard this block used to carry was a tautology, and the meta scan inside it had no observable effect: both its early return and this one produced "utf-8". Returning here also skips the sample string copy below on the hottest path.
		return "utf-8", false
	}

	// Try to detect from meta tags using fast byte-based extraction.
	// The non-empty guard keeps a whitespace-only declared value (e.g.
	// <meta charset=" ">) from returning "" as the detected charset.
	// (This used to go through a string copy and a string-typed wrapper — plus two regex fallbacks whose only reachable case was a quoted value truncated by the 1KB sampling window, where they returned a half value like "shi" that getEncoding rejected outright — worse than this fallback.)
	//
	// The declaration is consulted BEFORE the tolerant-UTF8 gate below so an explicit legacy declaration always wins: a mostly-ASCII document with a small GBK/Shift_JIS section can pass the tolerant gate's thresholds by accident, and flipping it to utf-8 would garble the legacy section the declaration exists to decode. Priority: declaration > statistical tolerance > legacy default — matching browsers, which honor <meta> declarations and only fall back to detection without one. (The fully valid UTF-8 branch above keeps its data-over-declaration policy, a deliberate, separately motivated choice.)
	if declaredCharset := extractCharsetFromBytes(sample); declaredCharset != "" {
		// Servability gate as above: an unknown declared name is ignored rather than
		// returned as a verdict that the convert step cannot serve.
		if c := adoptDeclaredCharset(declaredCharset, data); c != "" {
			return c, true
		}
	}

	// Overwhelmingly valid UTF-8 keeps the utf-8 verdict even with a few invalid sequences (truncated multibyte characters from byte-level slicing are routine in scraped content): the convert step substitutes U+FFFD per bad sequence, matching browser degradation, while the old binary verdict re-decoded the entire document as a legacy charset — wholesale mojibake with a nil error — or failed the extraction outright.
	// The tolerant gate needs substantial valid multi-byte content,
	// so mostly-ASCII legacy documents (cp1252 smart quotes) still fall through to the windows-1252 default below and keep their correct characters.
	if isTolerableUTF8(data) {
		return "utf-8", false
	}

	// Default to windows-1252 for HTML (most common fallback for Western content).
	// (isValidUTF8 need not be re-tested here: when it held,
	// the valid-UTF-8 block above already returned,
	// because non-ASCII bytes are guaranteed at this point.)
	return "windows-1252", false
}

// sampleSizeOrDefault returns the configured statistical-analysis sample size,
// falling back to the default documented on MaxSampleSize when unset (<=0).
// It centralizes the bound shared by DetectCharsetSmart and tryAllEncodings so the two sampling paths cannot drift.
//
// The 1MB cap mirrors SetMaxSampleSize's documented maximum:
// MaxSampleSize is an exported field a caller can set directly,
// so clamping only in the setter left the documented bound unenforced for a hand-built EncodingDetector.
func (ed *EncodingDetector) sampleSizeOrDefault() int {
	const maxSize = 1024 * 1024 // 1MB, matches SetMaxSampleSize
	if ed.MaxSampleSize > 0 {
		return min(ed.MaxSampleSize, maxSize)
	}
	return 10240
}

// DetectCharsetSmart performs intelligent charset detection using statistical analysis
func (ed *EncodingDetector) DetectCharsetSmart(data []byte) EncodingMatch {
	cs, declared := ed.detectCharsetBasicFull(data)
	return ed.detectCharsetSmart(data, cs, declared)
}

// detectCharsetSmart is DetectCharsetSmart with the caller-supplied basic-pass result and its provenance, so DetectCharset can run basic ONCE and share it: its low-confidence fallback needs the basic answer, and re-running the whole basic pass — full-document UTF-8 validation plus the BOM/meta scan — doubled the work on exactly that path. declared reports whether the basic verdict came from an explicit <meta> declaration (see detectCharsetBasicFull).
func (ed *EncodingDetector) detectCharsetSmart(data []byte, basicCharset string, declared bool) EncodingMatch {
	// Honor an explicit override first, mirroring DetectCharset.
	// Without this a direct caller of DetectCharsetSmart with ForcedEncoding set got auto-detection instead; DetectAndConvert used to short-circuit this externally, but the method's contract is self-consistent only if it honors the override itself.
	if ed.ForcedEncoding != "" {
		c := normalizeCharset(ed.ForcedEncoding)
		return EncodingMatch{
			Charset:    c,
			Confidence: 100,
			Score:      100,
			Valid:      utf8.Valid(data),
		}
	}

	// A byte-order mark is a deterministic encoding declaration embedded in the data itself,
	// not a heuristic; treat it as authoritative.
	// Previously the BOM-derived charset still had to survive the statistical gate below (score >= 90), and a single stray control byte in a UTF-16 document's sample dropped it to 89 — at which point step 2, whose candidate list has no UTF-16 entry, let an 8-bit charset win (its decode of the NUL-interleaved bytes scored as printable text) and the document came back as complete mojibake with a nil error.
	if bomCharset := detectBOMCharset(data); bomCharset != "" {
		return EncodingMatch{
			Charset:    bomCharset,
			Confidence: 100,
			Score:      100,
			Valid:      true,
		}
	}

	// BOM-less UTF-16 is as deterministic as a BOM at the prescan level and is equally barred from the statistical gate below: no candidate encoding decodes NUL-interleaved markup into anything meaningful, and an 8-bit charset decoding of it can score as printable text (the trap documented on the BOM branch above).
	if cs := detectBOMlessUTF16(data); cs != "" {
		return EncodingMatch{
			Charset:    cs,
			Confidence: 100,
			Score:      100,
			Valid:      true,
		}
	}

	// The basic pass result arrives as a parameter (see detectCharsetSmart),
	// along with its provenance.

	// Step 1: Quick validation of basic detection.
	//
	// Bound the statistical scoring to MaxSampleSize bytes, exactly as tryAllEncodings does below:
	// scoring is statistical (printable/CJK/control ratios) and the leading sample is representative.
	// Without this bound a large non-UTF-8 document is fully decoded here (scoreEncodingMatch's io.ReadAll) on top of the ~13-candidate pass in tryAllEncodings,
	// amplifying a big non-ASCII input's memory cost before that pass even runs.
	scoringSample := data
	if maxSample := ed.sampleSizeOrDefault(); len(scoringSample) > maxSample {
		scoringSample = scoringSample[:maxSample]
	}
	score := ed.scoreEncodingMatch(scoringSample, basicCharset)

	// defaulted marks the verdict as the basic pass's LEGACY DEFAULT — the
	// "windows-1252" returned for any undeclared, invalid-UTF-8, non-tolerable document —
	// not a signal the data itself produced. The windows-1252 decode scores ≥ 90 on ANY
	// byte soup (every byte maps to printable text, 40 base + 30 valid + 20 printable), so
	// honoring the score>=90 shortcut for it short-circuited the entire CJK-aware
	// machinery: undeclared GBK/Shift_JIS/EUC-KR pages came back as windows-1252 (or, with
	// a cp1252-undefined byte, windows-1251) mojibake with a nil error. A defaulted verdict
	// must go through the Step-2 arbitration like any other candidate, kept competitive
	// only by the mild basic-charset boost below.
	defaulted := !declared && basicCharset == "windows-1252"

	// An explicit declaration is honored the way browsers honor <meta>:
	// at a lower bar than a heuristic verdict needs,
	// because its own decode may carry a rare unmappable byte (a U+FFFD substitution in real legacy pages) without being wrong. Without this branch the tolerant-utf8 scoring in tryAllEncodings scored ~100 and overrode a correctly-decoding declaration end-to-end — the basic pass honored it,
	// then this pass threw it away.
	// Fully valid UTF-8 data still overrides declarations upstream (see detectCharsetBasicFull);
	// a declaration whose decode is genuinely bad (score < 70) still falls through to statistics.
	if declared && score >= 70 {
		return EncodingMatch{
			Charset:    basicCharset,
			Confidence: 95,
			Score:      score,
			Valid:      true,
			Declared:   true,
		}
	}

	if score >= 90 && !defaulted {
		return EncodingMatch{
			Charset:    basicCharset,
			Confidence: 95,
			Score:      score,
			Valid:      true,
			Declared:   declared,
		}
	}

	// A utf-8 basicCharset with a good score is trusted here regardless of whether it came from a meta declaration or the valid-UTF-8 auto-detection (see Step 1). Evaluated after the score >= 90 branch so the confidence scale is uniform: this branch reports 90 while any charset at 90+ reports 95.
	if basicCharset == "utf-8" && score >= 70 {
		// utf-8 with a good score - trust it
		return EncodingMatch{
			Charset:    basicCharset,
			Confidence: 90,
			Score:      score,
			Valid:      true,
			Declared:   declared,
		}
	}

	// Step 2: Try multiple encodings and pick the best match
	matches := ed.tryAllEncodings(data)

	// Boost the basic-detection charset: it may come from a meta declaration,
	// a BOM, or the windows-1252 default fallback,
	// so this is a mild prior in favor of the cheap pass's answer rather than a provenance-specific boost (basicCharset does not track where it came from).
	for i := range matches {
		if matches[i].Charset == basicCharset {
			matches[i].Score += 10
			matches[i].Confidence += 5
			matches[i].Declared = declared
			// Confidence is documented as 0-100;
			// clamp after the boost so a match already at 100 cannot surface as 105 to callers that treat it as a percentage.
			if matches[i].Confidence > 100 {
				matches[i].Confidence = 100
			}
			break
		}
	}

	// Step 3: Validate and score each encoding
	var bestMatch EncodingMatch
	for _, match := range matches {
		if match.Score > bestMatch.Score || (match.Score == bestMatch.Score && match.Confidence > bestMatch.Confidence) {
			bestMatch = match
		}
	}

	// If all matches have low scores, fall back to basic detection
	if bestMatch.Confidence < 50 {
		bestMatch = EncodingMatch{
			Charset:    basicCharset,
			Confidence: 50,
			Score:      score,
			Valid:      utf8.Valid(data),
			Declared:   declared,
		}
	}

	return bestMatch
}

// stripUTF8BOM removes a leading UTF-8 byte-order mark (0xEF 0xBB 0xBF,
// the U+FEFF encoding) from data. Browsers strip it during decoding;
// leaving it in lets U+FEFF survive into the parsed document as a stray text node and from there into extracted text. Shared by ToUTF8 (declared/forced utf-8 branch) and the valid-UTF-8 fast path of detectAndConvertToUTF8StringCore,
// which previously only the former reached — the same bytes came back different depending on which path handled them.
func stripUTF8BOM(data []byte) []byte {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	return data
}

// Tolerance thresholds for near-valid UTF-8 documents.
// Both must hold for a document to keep the utf-8 verdict despite invalid sequences:
// the ratio bounds corrosion (truncated multibyte characters from byte-level slicing),
// while the multi-byte floor keeps mostly-ASCII legacy documents (cp1252 smart quotes) on their correct legacy decoders instead of turning their few special characters into U+FFFD.
const (
	// tolerantUTF8MaxInvalidRatio bounds corrupt bytes as a fraction of the document.
	// Legacy encodings produce 25%+ invalid UTF-8 bytes on real content,
	// so the gate separates cleanly from genuine legacy documents.
	tolerantUTF8MaxInvalidRatio = 0.01
	// tolerantUTF8MinValidMulti is the minimum number of bytes that must sit in valid multi-byte UTF-8 sequences for the verdict to be tolerable.
	tolerantUTF8MinValidMulti = 32
)

// isTolerableUTF8 reports whether data, though not fully valid UTF-8, is overwhelmingly valid:
// its invalid bytes are within the tolerated ratio and it carries substantial valid multi-byte content. Such documents keep the utf-8 verdict with U+FFFD substituted per bad sequence (browser degradation); the old binary verdict re-decoded the whole document as a legacy charset — wholesale mojibake with a nil error — or failed the extraction outright, depending on where the single bad byte sat relative to the detection sample.
func isTolerableUTF8(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	invalid, validMulti := 0, 0
	for i := 0; i < len(data); {
		b := data[i]
		if b < 0x80 {
			i++
			continue
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			invalid++
		} else {
			validMulti += size
		}
		i += size
	}
	return validMulti >= tolerantUTF8MinValidMulti &&
		float64(invalid) <= tolerantUTF8MaxInvalidRatio*float64(len(data))
}

// detectBOMlessUTF16 reports the charset for BOM-less UTF-16 data by checking the leading bytes for the NUL/ASCII alternation signature, the way Blink/WebKit-style decoder heuristics detect it (the WHATWG encoding prescan itself only honors BOMs). Returns "utf-16le" or "utf-16be", or "" when the signature is absent. All-NUL data matches neither signature and returns "". The 24-byte floor matches the effective minimum of the match rules (12 hits over min(len/2, 32) pairs), so no dead zone exists below it.
func detectBOMlessUTF16(data []byte) string {
	if len(data) < 24 {
		return ""
	}
	pairs := min(len(data)/2, 32)
	le, be := 0, 0
	for i := range pairs {
		lo, hi := data[2*i], data[2*i+1]
		if hi == 0x00 && lo != 0x00 {
			le++
		}
		if lo == 0x00 && hi != 0x00 && hi < 0x80 {
			be++
		}
	}
	switch {
	case le >= 12 && le*4 >= pairs*3:
		return "utf-16le"
	case be >= 12 && be*4 >= pairs*3:
		return "utf-16be"
	}
	return ""
}

// ToUTF8 converts the given data from the detected charset to UTF-8
func (ed *EncodingDetector) ToUTF8(data []byte, charset string) ([]byte, error) {
	charset = normalizeCharset(charset)

	// If already UTF-8, return as-is. ("utf8", "utf_8",
	// and other aliases are normalized to "utf-8" by normalizeCharset above,
	// so only the canonical form can reach this point.)
	if charset == "utf-8" {
		// A declared or forced "utf-8" must not silently pass invalid bytes through:
		// a lying <meta charset="utf-8"> or ForcedEncoding on non-UTF-8 data used to return undecodable bytes with a nil error,
		// violating this function's contract. Mirror the unknown-encoding branch's honesty below.
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("declared charset %q but data is not valid UTF-8", charset)
		}
		// Browsers strip a UTF-8 BOM during decoding;
		// do the same so it does not survive into the parsed document as a stray U+FEFF text node.
		return stripUTF8BOM(data), nil
	}

	// Get the appropriate encoding
	enc := getEncoding(charset)
	if enc == nil {
		// Unknown encoding. If the bytes are already valid UTF-8, return them (BOM stripped,
		// like the utf-8 branch above — a surviving U+FEFF would surface as a stray text node in the parsed document);
		// otherwise the data cannot be decoded safely.
		// Surface an error rather than silently returning undecodable bytes that would masquerade as successfully converted content downstream.
		if utf8.Valid(data) {
			return stripUTF8BOM(data), nil
		}
		return nil, fmt.Errorf("unsupported encoding %q", charset)
	}

	// Create a transformer
	transformer := enc.NewDecoder()

	// Convert the data
	reader := transform.NewReader(bytes.NewReader(data), transformer)
	converted, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}

	return converted, nil
}

// DetectAndConvert detects charset and converts to UTF-8 in one step
func (ed *EncodingDetector) DetectAndConvert(data []byte) ([]byte, string, error) {
	// Both detection branches honor ForcedEncoding (DetectCharsetSmart does so directly,
	// as DetectCharset always has),
	// so an explicit override is respected regardless of whether smart detection is enabled.
	var charset string
	var declared bool
	if ed.EnableSmartDetection {
		match := ed.DetectCharsetSmart(data)
		charset = match.Charset
		declared = match.Declared
	} else if ed.ForcedEncoding != "" {
		// With smart detection disabled, DetectCharset resolves to the forced name;
		// assign it directly instead of paying DetectCharset's full basic pass.
		// declared stays false: it is only read inside the utf-8 fallback below,
		// which is gated on ForcedEncoding == "" and can never observe it here.
		charset = normalizeCharset(ed.ForcedEncoding)
	} else {
		// One basic pass yields both the verdict and its declaration provenance.
		// The previous shape ran DetectCharset (one full detectCharsetBasicFull pass)
		// and then a second detectCharsetBasicFull call just for `declared` —
		// duplicating the full-document UTF-8 validation, the 1KB meta scan,
		// and the tolerant-UTF8 scan on every non-smart conversion.
		charset, declared = ed.detectCharsetBasicFull(data)
	}
	// A detection verdict of utf-8 on data with rare invalid sequences substitutes U+FFFD per bad sequence (browser degradation) instead of letting ToUTF8 fail the whole extraction. ToUTF8's declared/forced strictness is preserved: substitution is gated on auto-detection (no ForcedEncoding) and on the tolerant ratio, so a heavily corrupt document — the "lying <meta charset=utf-8>" case — still surfaces the error.
	if ed.ForcedEncoding == "" && normalizeCharset(charset) == "utf-8" && !utf8.Valid(data) {
		if isTolerableUTF8(data) {
			data = bytes.ToValidUTF8(data, []byte("�"))
		} else if !declared {
			// The auto-detected utf-8 verdict on a document whose SAMPLE is pure ASCII
			// (the fast path validates only the first 1KB) cannot see a legacy-encoded
			// tail: a ~20KB ASCII head followed by cp1252 text then failed the strict
			// convert with "declared charset \"utf-8\" but data is not valid UTF-8",
			// while the same document with one high byte in the first 1KB decoded
			// correctly. No declaration exists here, so the browser behavior is exactly
			// the legacy-default decode — fall back to windows-1252 instead of failing
			// the extraction. A DECLARED utf-8 keeps the strict error (lying <meta>).
			charset = "windows-1252"
		}
	}
	converted, err := ed.ToUTF8(data, charset)
	return converted, charset, err
}

// maxCachedCharsetLen bounds which charset names may enter charsetNormCache.
// Cache keys can originate from an untrusted <meta charset> declaration in the first 1KB of arbitrary input, and an unbounded sync.Map keyed by attacker-controlled strings grows without limit under sustained hostile traffic. Real charset names are far shorter than this bound; longer inputs bypass the cache and pay only the cheap slow-path normalization.
const maxCachedCharsetLen = 40

// maxCachedCharsetEntries bounds the number of DISTINCT keys the cache may hold.
// The length bound alone does not stop growth: keys come from untrusted <meta charset> values,
// and an attacker sending unique ≤40-character names inserted a new entry per request — exactly the unbounded growth the length bound's comment claims to prevent. Real charset names number ~50, so 256 is ample headroom while capping retention; uncached names pay only the cheap slow-path normalization.
const maxCachedCharsetEntries = 256

// charsetNormCacheEntries counts entries inserted into charsetNormCache so the cardinality bound above can be enforced without locking.
var charsetNormCacheEntries atomic.Int64

// normalizeCharset normalizes charset names to a standard form.
// Uses a sync.Map cache to avoid repeated string operations for common charset names.
func normalizeCharset(charset string) string {
	if len(charset) > maxCachedCharsetLen {
		return normalizeCharsetSlow(charset)
	}
	// Check cache first
	if v, ok := charsetNormCache.Load(charset); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}

	// Cache miss - compute and store (bounded; see maxCachedCharsetEntries).
	normalized := normalizeCharsetSlow(charset)
	if charsetNormCacheEntries.Load() < maxCachedCharsetEntries {
		// LoadOrStore is atomic per key,
		// so exactly one of the goroutines simultaneously missing a given key performs the insert,
		// and only that goroutine counts.
		// A plain Store let every concurrent misser Add(1) for the same key,
		// inflating the counter and permanently capping the cache below its advertised cardinality.
		// The cardinality check itself stays a soft bound:
		// simultaneous misses of distinct keys may briefly overshoot it by a few entries, never unboundedly.
		if _, loaded := charsetNormCache.LoadOrStore(charset, normalized); !loaded {
			charsetNormCacheEntries.Add(1)
		}
	}
	return normalized
}

// normalizeCharsetSlow performs the actual charset normalization.
// This is the slow path called when the charset is not in the cache.
func normalizeCharsetSlow(charset string) string {
	charset = strings.ToLower(strings.TrimSpace(charset))

	// Remove common prefixes.
	// NOTE: "iso-" and "iso_" are intentionally NOT stripped.
	// The canonical ISO-8859 names ("iso-8859-2", "iso-8859-7", etc.) must reach getEncoding intact;
	// stripping "iso-" would turn "iso-8859-2" into "8859-2",
	// which has no alias entry and no getEncoding case,
	// silently disabling decoding for ISO-8859-2..10/13/14/16.
	// ISO-8859-1/-15 keep working because their variant forms ("iso88591", "iso_8859-1",
	// ...) are listed in charsetAliases.
	for _, prefix := range []string{"text/", "text-", "windows-", "cp", "codepage-", "ibm-"} {
		charset = strings.TrimPrefix(charset, prefix)
	}

	// The latin-N family maps each member to its own ISO-8859 set (IANA registered names).
	// Collapsing the whole family to iso-8859-1 decoded every Central-European, Turkish,
	// and Nordic page with the wrong table (latin2 text came out with mojibake accents).
	// latin1/latin-1 are also covered by charsetAliases below; the family stays in one switch here.
	switch charset {
	case "latin1", "latin-1":
		return "iso-8859-1"
	case "latin2", "latin-2":
		return "iso-8859-2"
	case "latin3", "latin-3":
		return "iso-8859-3"
	case "latin4", "latin-4":
		return "iso-8859-4"
	case "latin5", "latin-5":
		return "iso-8859-9"
	case "latin6", "latin-6":
		return "iso-8859-10"
	case "latin7", "latin-7":
		return "iso-8859-13"
	case "latin8", "latin-8":
		return "iso-8859-14"
	case "latin9", "latin-9":
		return "iso-8859-15"
	case "latin10", "latin-10":
		return "iso-8859-16"
	}

	// Look up canonical name in alias map
	if canonical, ok := charsetAliases[charset]; ok {
		return canonical
	}

	return charset
}

// getEncoding returns the encoding for the given charset name
func getEncoding(charset string) encoding.Encoding {
	switch charset {
	case "utf-8":
		// ToUTF8 handles utf-8 natively (validity check + BOM strip); there is no
		// x/text encoding object for it. The servability gate below must therefore
		// treat utf-8 as servable without an entry here — hence isServableCharset.
		return nil
	case "windows-1252":
		return charmap.Windows1252
	case "windows-1251":
		return charmap.Windows1251 // Cyrillic
	case "windows-1250":
		return charmap.Windows1250 // Central European
	case "windows-1253":
		return charmap.Windows1253 // Greek
	case "windows-1254":
		return charmap.Windows1254 // Turkish
	case "windows-1255":
		return charmap.Windows1255 // Hebrew
	case "windows-1256":
		return charmap.Windows1256 // Arabic
	case "windows-1258":
		return charmap.Windows1258 // Vietnamese
	case "windows-874":
		return charmap.Windows874 // Thai
	case "ibm866":
		return charmap.CodePage866 // Cyrillic DOS
	case "koi8-r":
		return charmap.KOI8R // Cyrillic
	case "iso-8859-1":
		// WHATWG maps the iso-8859-1/latin1 labels to the windows-1252 decoder;
		// the strict ISO-8859-1 table turned the cp1252 range 0x80–0x9F (curly quotes, €,
		// –) into invisible C1 control characters. The A0–FF range both tables share decodes identically.
		return charmap.Windows1252
	case "iso-8859-15":
		return charmap.ISO8859_15 // Western European with Euro
	case "iso-8859-2":
		return charmap.ISO8859_2 // Central European
	case "iso-8859-3":
		return charmap.ISO8859_3 // South European
	case "iso-8859-4":
		return charmap.ISO8859_4 // Baltic
	case "iso-8859-5":
		return charmap.ISO8859_5 // Cyrillic
	case "iso-8859-6":
		return charmap.ISO8859_6 // Arabic
	case "iso-8859-7":
		return charmap.ISO8859_7 // Greek
	case "iso-8859-8":
		return charmap.ISO8859_8 // Hebrew
	case "iso-8859-9":
		return charmap.ISO8859_9 // Turkish
	case "iso-8859-10":
		return charmap.ISO8859_10 // Nordic
	case "iso-8859-13":
		return charmap.ISO8859_13 // Baltic
	case "iso-8859-14":
		return charmap.ISO8859_14 // Celtic
	case "iso-8859-16":
		return charmap.ISO8859_16 // Southeast European
	case "utf-16le":
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)
	case "utf-16be":
		return unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	case "shift_jis":
		return japanese.ShiftJIS
	case "euc-jp":
		return japanese.EUCJP
	case "iso-2022-jp":
		return japanese.ISO2022JP
	case "euc-kr":
		return korean.EUCKR
	case "gbk":
		return simplifiedchinese.GBK
	case "gb18030":
		return simplifiedchinese.GB18030
	case "big5":
		return traditionalchinese.Big5
	default:
		return nil
	}
}

// isServableCharset reports whether a normalized charset name can be decoded: utf-8 is
// handled natively by ToUTF8 (getEncoding has no object for it), everything else must
// have a getEncoding entry. detectCharsetBasicFull's declaration gates use this so an
// unservable declared name is ignored rather than returned as a verdict that the
// convert step cannot serve.
func isServableCharset(charset string) bool {
	return charset == "utf-8" || getEncoding(charset) != nil
}

// adoptDeclaredCharset validates a <meta>-declared charset for adoption as the detection
// verdict and returns the charset to use, or "" when the declaration is not usable:
// the name must normalize to something servable, and a UTF-16 label without a BOM
// (already excluded upstream) or NUL-interleave signature would decode plain markup
// into CJK mojibake with a nil error — WHATWG's prescan switches such declarations to
// utf-8 (§ prescan a byte stream: "change the encoding to utf-8"), and so does this gate.
func adoptDeclaredCharset(declared string, data []byte) string {
	c := normalizeCharset(declared)
	if c == "" || !isServableCharset(c) {
		return ""
	}
	if (c == "utf-16le" || c == "utf-16be") && detectBOMlessUTF16(data) == "" {
		return "utf-8"
	}
	return c
}

// encodingDetectorPool pools EncodingDetector instances to reduce allocation in the encoding detection hot path for non-ASCII content.
var encodingDetectorPool = sync.Pool{
	New: func() any {
		return NewEncodingDetector()
	},
}

// detectAndConvertToUTF8StringCore is the shared implementation for UTF-8 string conversion.
// When safeCopy is true, it always creates a copy of the data for memory isolation.
// When safeCopy is false, it may use zero-copy for ASCII input for performance.
func detectAndConvertToUTF8StringCore(data []byte, forcedEncoding string, safeCopy bool) (string, string, error) {
	var result string
	var charset string

	// Fast path: if no forced encoding, try quick ASCII/UTF-8 detection
	if forcedEncoding == "" {
		// BOM-less UTF-16 prescan must run before the pure-ASCII check below:
		// for ASCII content UTF-16 bytes are all < 0x80 (0x00 is ASCII),
		// so the fast path would pass NUL-interleaved markup through as "utf-8" — complete garbage with a nil error. The NUL/ASCII alternation check is the same Blink/WebKit-style heuristic detectBOMlessUTF16 documents.
		if cs := detectBOMlessUTF16(data); cs != "" {
			// ToUTF8 uses no detector state;
			// a zero value is enough on this rare path without touching the detector pool the hot paths skip.
			var ed EncodingDetector
			if converted, err := ed.ToUTF8(data, cs); err == nil {
				// NFC-normalized like the detector path below;
				// pure-ASCII is the only path allowed to skip normalization.
				return norm.NFC.String(string(converted)), cs, nil
			}
			// Decode failure falls through to the standard detection paths.
		}
		if isPureASCII(data) {
			// ASCII needs no NFC pass: it contains no combining characters or multi-codepoint composites,
			// so it is trivially in Normalization Form C.
			// Returning here skips the norm.NFC quickSpan scan of the whole document that would otherwise run (and allocate nothing but still cost a full pass) on this hottest of paths.
			if safeCopy {
				return string(data), "utf-8", nil
			}
			// Zero-copy: ASCII bytes are identical to UTF-8 bytes
			return BytesToString(data), "utf-8", nil
		}
		if utf8.Valid(data) {
			// BOM-prefixed input is valid UTF-8 (the BOM is a legal U+FEFF encoding),
			// so without this strip the fast path would hand the BOM straight to the parser as a stray text node. ToUTF8 — the slow path — already strips it; mirror it here so both paths agree on the same input.
			data = stripUTF8BOM(data)
			if safeCopy {
				result = string(data)
			} else {
				// Zero-copy: the bytes are valid UTF-8, so they are directly usable as a string.
				// This extends the pure-ASCII sharing below to every valid-UTF-8 input,
				// removing one full-document copy per extraction of non-ASCII (e.g. CJK) content.
				// The NFC pass that follows returns the string unchanged when no rune needs normalization (norm.Form.String's quickSpan), so the aliasing survives to the caller — permitted by this (unsafe) variant's documented contract. The Safe variant keeps string(data).
				result = BytesToString(data)
			}
			charset = "utf-8"
		}
	}

	// If not already processed as valid UTF-8, try encoding detection.
	// The bare assertion is safe here — unlike the root package's pools, this one is unexported,
	// its only Put site stores *EncodingDetector values from New,
	// and no test exercises corruption by foreign types (see internal/pool.go's checked Gets for the pattern a reachable-corruption pool must use).
	if result == "" {
		ed := encodingDetectorPool.Get().(*EncodingDetector)
		ed.ForcedEncoding = forcedEncoding

		convertedBytes, detectedCharset, err := ed.DetectAndConvert(data)

		ed.ForcedEncoding = ""
		encodingDetectorPool.Put(ed)

		if err != nil {
			return "", "", err
		}

		result = string(convertedBytes)
		charset = detectedCharset
	}

	// SECURITY: Apply NFC normalization to prevent Unicode-based bypass attacks.
	normalized := norm.NFC.String(result)

	return normalized, charset, nil
}

// DetectAndConvertToUTF8String detects encoding and converts to UTF-8 string.
// If forcedEncoding is not empty, it will use that encoding instead of auto-detection.
// Returns a UTF-8 string and the detected/used encoding.
//
// SECURITY WARNING: When the input is pure ASCII or valid UTF-8 and forcedEncoding is empty,
// the returned string shares memory with the input []byte slice.
// The caller MUST NOT modify the input slice after calling this function if the returned string will be used. For memory-isolated usage, use DetectAndConvertToUTF8StringSafe.
func DetectAndConvertToUTF8String(data []byte, forcedEncoding string) (string, string, error) {
	return detectAndConvertToUTF8StringCore(data, forcedEncoding, false)
}

// DetectAndConvertToUTF8StringSafe is a memory-safe version of DetectAndConvertToUTF8String that always returns a copy of the data, even for pure ASCII input.
// Use this when the input []byte slice may be modified after the call.
func DetectAndConvertToUTF8StringSafe(data []byte, forcedEncoding string) (string, string, error) {
	return detectAndConvertToUTF8StringCore(data, forcedEncoding, true)
}

// isPureASCII checks if data contains only ASCII bytes (0x00-0x7F)
// Optimized with 64-bit word reads and batch processing for maximum throughput.
// Processes 64 bytes per iteration using 8 x 64-bit loads.
//
// SECURITY: This function uses unsafe pointer operations for performance.
// It includes defensive bounds checking to prevent out-of-bounds reads.
// The 64-bit loads are NOT aligned (a slice can start at any byte offset):
// on amd64/arm64/386 — the supported targets — unaligned loads are legal;
// a port to an alignment-strict architecture (e.g. linux/mips) must switch to the byte loop.
func isPureASCII(data []byte) bool {
	n := len(data)
	if n == 0 {
		return true
	}

	// High bit mask for detecting non-ASCII bytes
	const highBitMask uint64 = 0x8080808080808080

	// SECURITY: Validate slice has sufficient capacity for unsafe reads.
	// This defensive check ensures we don't read beyond allocated memory.
	// For small slices, fall back to safe byte-by-byte checking.
	if n < 8 {
		for i := range n {
			if data[i] >= 0x80 {
				return false
			}
		}
		return true
	}

	// Use unsafe for direct memory reads on sufficiently large slices
	basePtr := unsafe.Pointer(unsafe.SliceData(data))
	i := 0

	// Process 64 bytes at a time (8 x 64-bit words) for maximum throughput
	for i+64 <= n {
		// Load 8 words and OR them together
		w0 := *(*uint64)(unsafe.Add(basePtr, i))
		w1 := *(*uint64)(unsafe.Add(basePtr, i+8))
		w2 := *(*uint64)(unsafe.Add(basePtr, i+16))
		w3 := *(*uint64)(unsafe.Add(basePtr, i+24))
		w4 := *(*uint64)(unsafe.Add(basePtr, i+32))
		w5 := *(*uint64)(unsafe.Add(basePtr, i+40))
		w6 := *(*uint64)(unsafe.Add(basePtr, i+48))
		w7 := *(*uint64)(unsafe.Add(basePtr, i+56))

		// Single branch: check if any word has high bit set
		if (w0|w1|w2|w3|w4|w5|w6|w7)&highBitMask != 0 {
			return false
		}
		i += 64
	}

	// Process remaining 32-byte chunks
	for i+32 <= n {
		w0 := *(*uint64)(unsafe.Add(basePtr, i))
		w1 := *(*uint64)(unsafe.Add(basePtr, i+8))
		w2 := *(*uint64)(unsafe.Add(basePtr, i+16))
		w3 := *(*uint64)(unsafe.Add(basePtr, i+24))

		if (w0|w1|w2|w3)&highBitMask != 0 {
			return false
		}
		i += 32
	}

	// Process remaining 8-byte chunks
	for i+8 <= n {
		w := *(*uint64)(unsafe.Add(basePtr, i))
		if w&highBitMask != 0 {
			return false
		}
		i += 8
	}

	// Handle remaining bytes using safe indexing
	for i < n {
		if data[i] >= 0x80 {
			return false
		}
		i++
	}

	return true
}

// tryAllEncodings attempts to decode the data with multiple encodings and scores each result.
// Optimized to avoid redundant UTF-8 validation and conversions.
func (ed *EncodingDetector) tryAllEncodings(data []byte) []EncodingMatch {
	// Bound the statistical analysis to MaxSampleSize bytes.
	// Scoring is statistical (printable/CJK/control-char ratios),
	// so the leading sample is representative; without this,
	// each of ~13 candidate encodings decodes and full-scans the entire document,
	// amplifying a large non-ASCII input ~13×.
	// This also makes the previously write-only MaxSampleSize field effective.
	if maxSample := ed.sampleSizeOrDefault(); len(data) > maxSample {
		data = data[:maxSample]
	}

	// Common encodings to try, ordered by likelihood.
	// The list covers every getEncoding-servable family a real page declares:
	// the earlier list omitted KOI8-R, GB18030, Greek/Hebrew/Arabic/Thai/Turkish tables
	// entirely, so pages in those encodings could never be detected even after the
	// windows-1252-default shortcut was lifted.
	candidateEncodings := []struct {
		name string
		prio int // Priority (higher = more likely)
	}{
		{"utf-8", 100},
		{"windows-1252", 90},
		{"gbk", 80},          // Simplified Chinese
		{"gb18030", 79},      // Simplified Chinese (GBK superset)
		{"shift_jis", 75},    // Japanese
		{"euc-jp", 70},       // Japanese
		{"euc-kr", 65},       // Korean
		{"big5", 60},         // Traditional Chinese
		{"koi8-r", 55},       // Cyrillic
		{"iso-8859-1", 50},   // Western European
		{"iso-8859-2", 45},   // Central European
		{"windows-1250", 43}, // Central European
		{"windows-1253", 42}, // Greek
		{"iso-8859-7", 41},   // Greek
		{"windows-1254", 41}, // Turkish
		{"windows-1251", 40}, // Cyrillic
		{"iso-8859-9", 40},   // Turkish
		{"windows-1255", 39}, // Hebrew
		{"iso-8859-5", 38},   // Cyrillic
		{"iso-8859-8", 38},   // Hebrew
		{"windows-1256", 37}, // Arabic
		{"windows-874", 36},  // Thai
		{"iso-2022-jp", 35},  // Japanese (ISO-2022-JP)
	}

	// Pre-check UTF-8 validity once (avoids redundant checks in scoreEncodingMatch)
	isUTF8Valid := utf8.Valid(data)

	matches := make([]EncodingMatch, 0, len(candidateEncodings))

	for _, candidate := range candidateEncodings {
		score := ed.scoreEncodingMatchOptimized(data, candidate.name, isUTF8Valid)
		if score > 0 {
			confidence := calculateConfidence(score, candidate.prio)
			matches = append(matches, EncodingMatch{
				Charset:    candidate.name,
				Confidence: confidence,
				Score:      score,
				Valid:      score >= 40, // Threshold for considering it valid
			})
			// Early exit for high-confidence match to avoid unnecessary encoding checks
			if confidence >= 95 && score >= 90 {
				return matches
			}
		}
	}

	return matches
}

// scoreEncodingMatchOptimized scores how well a charset matches the data.
// Optimized version that accepts pre-computed UTF-8 validity to avoid redundant checks.
func (ed *EncodingDetector) scoreEncodingMatchOptimized(data []byte, charset string, isUTF8Valid bool) int {
	normalizedCharset := normalizeCharset(charset)

	// UTF-8 special case: use pre-computed validity.
	// A sample with rare invalid sequences (truncated multibyte characters) still scores:
	// the old binary gate scored valid UTF-8 as 0 while every legacy candidate decodes any bytes cleanly, so windows-1252 won and the whole document came back as mojibake with a nil error.
	if normalizedCharset == "utf-8" {
		if !isUTF8Valid && !isTolerableUTF8(data) {
			return 0
		}
		return ed.scoreUTF8(data)
	}

	// Get the encoding
	enc := getEncoding(normalizedCharset)
	if enc == nil {
		return 0
	}

	// Attempt decoding
	transformer := enc.NewDecoder()
	reader := transform.NewReader(bytes.NewReader(data), transformer)
	decoded, err := io.ReadAll(reader)
	if err != nil {
		return 0
	}

	score := ed.scoreDecodedData(decoded, normalizedCharset)

	// Western-single-byte cap on dense high-byte input: cp1252/latin tables map EVERY byte
	// to printable text, so on double-byte content their decode degenerately earns the full
	// printable bonus (40+30+20 = 90+) and — before the default-verdict shortcut was gated
	// — short-circuited the CJK candidates entirely, returning mojibake with a nil error.
	// Real Western text is >90% ASCII (smart quotes and accented letters are rare); GBK/
	// Big5/Shift_JIS/EUC bodies run 30-60% high bytes. At that density the Latin decode is
	// not signal, so its printable bonus is withdrawn: the script-pattern bonus in
	// scoreLanguagePatterns then decides between the candidates that can actually produce
	// the document's script. Cyrillic/Greek/etc. single-byte tables are deliberately NOT
	// capped — their content is legitimately high-byte-dense.
	if isWesternLatinCharset(normalizedCharset) && rawHighByteRatio(data) >= 0.3 {
		score -= 25
	}

	return score
}

// isWesternLatinCharset reports whether charset is a Western European single-byte table
// whose high-byte range maps to Latin letters and punctuation — the family whose decode of
// dense double-byte input degenerately scores as printable Latin soup (see the cap in
// scoreEncodingMatchOptimized).
func isWesternLatinCharset(charset string) bool {
	switch charset {
	case "windows-1252", "iso-8859-1", "iso-8859-15":
		return true
	}
	return false
}

// rawHighByteRatio returns the fraction of bytes ≥ 0x80 in data (0 for empty input).
func rawHighByteRatio(data []byte) float64 {
	if len(data) == 0 {
		return 0
	}
	high := 0
	for _, b := range data {
		if b >= 0x80 {
			high++
		}
	}
	return float64(high) / float64(len(data))
}

// scoreEncodingMatch scores how well a charset matches the data
func (ed *EncodingDetector) scoreEncodingMatch(data []byte, charset string) int {
	return ed.scoreEncodingMatchOptimized(data, charset, utf8.Valid(data))
}

// scoreUTF8 scores UTF-8 data.
// Callers pass either fully valid data or tolerance-gated data (see isTolerableUTF8):
// the validity component of the score comes from calculateValidUTF8Ratio below, which handles both.
func (ed *EncodingDetector) scoreUTF8(data []byte) int {
	score := 40 // Base score for valid (or tolerance-gated) UTF-8

	// Bonus for non-ASCII content (real UTF-8, not just ASCII)
	if !isPureASCII(data) {
		score += 30
	}

	// Calculate printable character ratio
	printableRatio := calculatePrintableRatio(data)
	score += int(printableRatio * 20)

	// Check for proper UTF-8 structure
	validUTF8Ratio := calculateValidUTF8Ratio(data)
	score += int(validUTF8Ratio * 10)

	return score
}

// scoreDecodedData scores decoded data from non-UTF-8 encodings.
func (ed *EncodingDetector) scoreDecodedData(decoded []byte, charset string) int {
	score := 0

	// Base score for successful decoding
	score += 40

	// Check if result is valid UTF-8
	if !utf8.Valid(decoded) {
		return score - 50 // Heavy penalty for invalid UTF-8 output
	}
	score += 30

	// Calculate printable character ratio
	printableRatio := calculatePrintableRatio(decoded)
	if printableRatio < 0.5 {
		return score - 30 // Heavy penalty for low printable ratio
	}
	score += int(printableRatio * 20)

	// Check for replacement characters (U+FFFD)
	if bytes.Contains(decoded, []byte{0xEF, 0xBF, 0xBD}) {
		score -= 15 // Penalty for replacement characters
	}

	// Bonus for language-specific patterns
	score += ed.scoreLanguagePatterns(decoded, charset)

	// Penalty for excessive control characters
	if hasExcessiveControlChars(decoded) {
		score -= 10
	}

	return score
}

// scoreLanguagePatterns scores based on language-specific character patterns
func (ed *EncodingDetector) scoreLanguagePatterns(decoded []byte, charset string) int {
	bonus := 0

	// Count CJK characters (Chinese, Japanese, Korean)
	cjkCount := countCJKCharacters(decoded)
	if cjkCount > 0 {
		// Expected CJK for certain charsets
		switch charset {
		case "gbk", "gb18030", "big5", "shift_jis", "euc-jp", "euc-kr", "iso-2022-jp":
			// These charsets should have CJK characters
			cjkRatio := float64(cjkCount) / float64(len(decoded))
			bonus += int(cjkRatio * 15)
		default:
			// Western charsets with CJK: penalty
			bonus -= 10
		}
	}

	// Check for Cyrillic characters
	if hasCyrillicCharacters(decoded) {
		if charset == "windows-1251" || charset == "iso-8859-5" || charset == "koi8-r" {
			bonus += 10
		}
	}

	return bonus
}

// calculateConfidence calculates the final confidence score based on match score and priority
func calculateConfidence(score, priority int) int {
	// Base confidence from score
	confidence := score

	// Adjust by priority
	if priority >= 90 {
		confidence += 5
	} else if priority >= 70 {
		confidence += 2
	}

	// Ensure confidence is in range [0, 100]
	if confidence > 100 {
		confidence = 100
	}
	if confidence < 0 {
		confidence = 0
	}

	return confidence
}

// Helper functions for character analysis

// calculatePrintableRatio calculates the ratio of printable characters Optimized version with early termination for obvious cases
func calculatePrintableRatio(data []byte) float64 {
	dataLen := len(data)
	if dataLen == 0 {
		return 0
	}

	// Sample-based analysis for large data to avoid full scan
	sampleSize := min(dataLen, 4096)

	printable := 0
	for i := range sampleSize {
		if isPrintable(data[i]) {
			printable++
		}
	}
	return float64(printable) / float64(sampleSize)
}

// isPrintable checks if a byte is a printable character
func isPrintable(b byte) bool {
	// ASCII printable range
	if b >= 32 && b <= 126 {
		return true
	}
	// Common whitespace
	if b == '\t' || b == '\n' || b == '\r' {
		return true
	}
	// Non-ASCII UTF-8 continuation bytes are likely valid
	if b >= 0x80 {
		return true
	}
	return false
}

// calculateValidUTF8Ratio calculates the ratio of valid UTF-8 sequences Optimized version with sample-based analysis for large inputs
func calculateValidUTF8Ratio(data []byte) float64 {
	dataLen := len(data)
	if dataLen == 0 {
		return 0
	}

	// For small data, do full validation
	if dataLen <= 4096 {
		return calculateValidUTF8RatioFull(data)
	}

	// For large data, sample the beginning
	return calculateValidUTF8RatioFull(data[:4096])
}

// calculateValidUTF8RatioFull performs full UTF-8 validation Optimized:
// manually decode UTF-8 sequences to avoid function call overhead
func calculateValidUTF8RatioFull(data []byte) float64 {
	dataLen := len(data)
	if dataLen == 0 {
		return 0
	}

	valid := 0
	i := 0
	for i < dataLen {
		b := data[i]

		// Fast path: ASCII (0x00-0x7F)
		if b < 0x80 {
			valid++
			i++
			continue
		}

		// Multi-byte sequence handling
		var seqLen int
		if b >= 0xC0 && b < 0xE0 {
			seqLen = 2
		} else if b >= 0xE0 && b < 0xF0 {
			seqLen = 3
		} else if b >= 0xF0 && b < 0xF8 {
			seqLen = 4
		} else {
			// Invalid leading byte
			i++
			continue
		}

		// Check if we have enough bytes
		if i+seqLen > dataLen {
			i++
			continue
		}

		// Validate continuation bytes
		validSeq := true
		for j := 1; j < seqLen; j++ {
			if data[i+j]&0xC0 != 0x80 {
				validSeq = false
				break
			}
		}

		if validSeq {
			valid++
		}
		i += seqLen
	}
	return float64(valid) / float64(dataLen)
}

// IsCJKRune reports whether r is a CJK ideograph (all unified-ideograph planes
// through Extension I, plus compatibility ideographs), kana, or a Hangul
// syllable — the scripts written without inter-word spaces. It is the single
// definition shared by the encoding scorer's character census
// (countCJKCharacters) and the root package's word counter, which previously
// carried two divergent tables: the word counter missed the supplementary
// ideograph planes, so Extension-B-and-beyond text collapsed each run into a
// single word against WordCount's documented per-ideograph contract.
func IsCJKRune(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || // CJK Unified Ideographs
		(r >= 0x3400 && r <= 0x4DBF) || // CJK Extension A
		(r >= 0x20000 && r <= 0x2A6DF) || // CJK Extension B
		(r >= 0x2A700 && r <= 0x2B73F) || // CJK Extension C
		(r >= 0x2B740 && r <= 0x2B81F) || // CJK Extension D
		(r >= 0x2B820 && r <= 0x2CEAF) || // CJK Extension E
		(r >= 0x2CEB0 && r <= 0x2EBEF) || // CJK Extensions F+G
		(r >= 0x3040 && r <= 0x30FF) || // Hiragana / Katakana
		(r >= 0xAC00 && r <= 0xD7AF) || // Hangul Syllables
		(r >= 0xF900 && r <= 0xFAFF) || // CJK Compatibility Ideographs
		(r >= 0x2F800 && r <= 0x2FA1F) // CJK Compatibility Ideographs Supplement
}

// countCJKCharacters counts CJK (Chinese, Japanese, Korean) characters.
// Decode in place: the caller (scoreDecodedData) guarantees valid UTF-8,
// so utf8.DecodeRune steps the same rune sequence `range string(data)` did without the full-buffer copy per scoring candidate.
func countCJKCharacters(data []byte) int {
	count := 0
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		i += size
		if IsCJKRune(r) {
			count++
		}
	}
	return count
}

// hasCyrillicCharacters checks for Cyrillic alphabet characters.
// Decodes in place for the same reason countCJKCharacters does.
func hasCyrillicCharacters(data []byte) bool {
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		i += size
		if (r >= 0x0400 && r <= 0x04FF) || // Cyrillic
			(r >= 0x0500 && r <= 0x052F) || // Cyrillic Supplement
			(r >= 0x2DE0 && r <= 0x2DFF) || // Cyrillic Extended-A
			(r >= 0xA640 && r <= 0xA69F) { // Cyrillic Extended-B
			return true
		}
	}
	return false
}

// hasExcessiveControlChars checks if data has too many control characters
func hasExcessiveControlChars(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	controlCount := 0
	for _, b := range data {
		// Count control characters (excluding common whitespace)
		if b < 32 && b != '\t' && b != '\n' && b != '\r' {
			controlCount++
		}
	}
	// More than 5% control characters is excessive
	return float64(controlCount)/float64(len(data)) > 0.05
}
