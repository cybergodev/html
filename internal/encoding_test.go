package internal

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// TestDeclaredCharsetCoverage pins declared-charset support for the legacy
// encodings real pages declare but x/text newcomers used to miss: a document
// that DECLARES koi8-r / windows-125x / gb18030 must decode through its
// declaration (previously "unsupported encoding" on basic-only paths or a
// statistical mis-pick). Statistical candidates are deliberately unchanged —
// only the declared path is covered.
func TestDeclaredCharsetCoverage(t *testing.T) {
	t.Parallel()

	russian := "Справка по кодировкам"
	greek := "Ελληνική σελίδα"
	turkish := "Türkçe sayfa"
	chinese := "汉字编码测试文档"

	encode := func(e encoding.Encoding, s string) []byte {
		b, err := e.NewEncoder().Bytes([]byte(s))
		if err != nil {
			t.Fatalf("encode fixture: %v", err)
		}
		return b
	}

	cases := []struct {
		charset string
		doc     []byte
		want    string
	}{
		{"koi8-r", encode(charmap.KOI8R, russian), russian},
		{"windows-1253", encode(charmap.Windows1253, greek), greek},
		{"windows-1254", encode(charmap.Windows1254, turkish), turkish},
		{"gb18030", encode(simplifiedchinese.GB18030, chinese), chinese},
	}
	for _, c := range cases {
		doc := append([]byte(`<html><head><meta charset="`+c.charset+`"></head><body><p>`),
			append(append([]byte{}, c.doc...), []byte(`</p></body></html>`)...)...)
		ed := &EncodingDetector{}
		charset := ed.DetectCharset(doc)
		if charset != c.charset {
			t.Errorf("DetectCharset(%s doc) = %q, want %q", c.charset, charset, c.charset)
			continue
		}
		decoded, err := ed.ToUTF8(doc, charset)
		if err != nil {
			t.Errorf("ToUTF8(%s) error: %v", c.charset, err)
			continue
		}
		if !strings.Contains(string(decoded), c.want) {
			t.Errorf("ToUTF8(%s) round-trip lost %q: %q", c.charset, c.want, string(decoded))
		}
	}
}

// TestDetectCharsetWhitespaceAroundValue pins the HTML5-whitespace handling of
// the byte-level <meta charset> extractor: a newline after the '=' (legal
// markup) must not leak into the value, a value that normalizes to
// nothing (whitespace-only) must not surface as an empty detected charset,
// and form feed — the fifth HTML5 whitespace byte — is accepted on the
// attribute-NAME side too (the name-side scan used to accept only four of
// the five bytes its comment claimed).
func TestDetectCharsetWhitespaceAroundValue(t *testing.T) {
	t.Parallel()

	ed := &EncodingDetector{}
	if got := ed.DetectCharsetBasic([]byte("<html><head><meta charset=\n\"iso-8859-7\"></head><body>")); got != "iso-8859-7" {
		t.Errorf("newline after '=' = %q, want iso-8859-7", got)
	}
	if got := ed.DetectCharsetBasic([]byte(`<html><head><meta charset=" "></head><body>`)); got != "utf-8" {
		t.Errorf("whitespace-only value = %q, want utf-8 fallback", got)
	}
	if got := ed.DetectCharsetBasic([]byte("<html><head><meta charset=\n\" \"></head><body>")); got != "utf-8" {
		t.Errorf("newline + whitespace-only value = %q, want utf-8 fallback", got)
	}
	// \f terminates the attribute name per the HTML5 tokenizer, so the parser
	// reads this as charset="gbk"; the byte scan must agree.
	if got := ed.DetectCharsetBasic([]byte("<html><head><meta charset\f=\"gbk\"></head><body>")); got != "gbk" {
		t.Errorf("form feed in attribute name = %q, want gbk", got)
	}
}

func TestDetectCharset(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		expected string
	}{
		{
			name:     "UTF-8 with BOM",
			data:     []byte{0xEF, 0xBB, 0xBF, '<', 'h', 't', 'm', 'l', '>'},
			expected: "utf-8",
		},
		{
			name:     "UTF-16 LE BOM",
			data:     []byte{0xFF, 0xFE, 0x3C, 0x00},
			expected: "utf-16le",
		},
		{
			name:     "UTF-16 BE BOM",
			data:     []byte{0xFE, 0xFF, 0x00, 0x3C},
			expected: "utf-16be",
		},
		{
			name:     "windows-1252 in meta tag",
			data:     []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=windows-1252"></head></html>`),
			expected: "windows-1252",
		},
		{
			name:     "windows-1252 in meta tag (uppercase)",
			data:     []byte(`<html><head><meta HTTP-EQUIV="Content-Type" CONTENT="text/html; CHARSET=Windows-1252"></head></html>`),
			expected: "windows-1252",
		},
		{
			name:     "iso-8859-1 in meta tag",
			data:     []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=iso-8859-1"></head></html>`),
			expected: "iso-8859-1",
		},
		{
			name:     "charset attribute",
			data:     []byte(`<html><head><meta charset="utf-8"></head></html>`),
			expected: "utf-8",
		},
		{
			name:     "shift_jis in meta tag",
			data:     []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=shift_jis"></head></html>`),
			expected: "shift_jis",
		},
		{
			name:     "Valid UTF-8 without charset declaration",
			data:     []byte("<html><head><title>Hello 世界</title></head></html>"),
			expected: "utf-8",
		},
		{
			// Realistic cp1252 body (smart quotes among ASCII): the statistical pass keeps
			// the windows-1252 default. An all-high-byte soup ({0x92,0x93,0x94}) is
			// deliberately NOT used here — every 8-bit candidate decodes such a degenerate
			// sample cleanly, so the arbitration that lifted the undeclared-CJK mojibake
			// is free to pick differently on input with no Western-text structure.
			name:     "Invalid UTF-8 without charset declaration - default to windows-1252",
			data:     []byte("caf\x92e r\xE9sum\xE9 \x93quoted\x94"), // cp1252 smart quotes
			expected: "windows-1252",
		},
		{
			name:     "Empty data defaults to utf-8",
			data:     []byte{},
			expected: "utf-8",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ed := NewEncodingDetector()
			result := ed.DetectCharset(tt.data)
			if result != tt.expected {
				t.Errorf("DetectCharset() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestNormalizeCharset(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		servable bool // assert getEncoding(expected) != nil (carried from the merged alias test; utf-8 is served by the no-op fast path, not getEncoding)
	}{
		{"UTF-8", "utf-8", false},
		{"utf8", "utf-8", false},
		{"UTF_8", "utf-8", false},
		{"WINDOWS-1252", "windows-1252", false},
		{"windows1252", "windows-1252", false},
		{"CP1252", "windows-1252", false},
		{"1252", "windows-1252", false},
		{"ISO-8859-1", "iso-8859-1", false},
		{"iso88591", "iso-8859-1", false},
		{"latin1", "iso-8859-1", false},
		// Latin-family rows merged from TestNormalizeCharsetLatinFamily.
		{"latin-1", "iso-8859-1", false},
		{"latin2", "iso-8859-2", false},
		{"latin-2", "iso-8859-2", false},
		{"latin9", "iso-8859-15", false},
		{"latin-9", "iso-8859-15", false},
		{"latin10", "iso-8859-16", false},
		{"latin-10", "iso-8859-16", false},
		// Regression for ISO-8859 family: canonical names must survive
		// normalization so getEncoding can recognize them. Previously the
		// "iso-" prefix was stripped, turning "iso-8859-2" into "8859-2".
		{"ISO-8859-2", "iso-8859-2", false},
		{"iso-8859-5", "iso-8859-5", false},
		{"iso-8859-7", "iso-8859-7", false},
		{"iso-8859-15", "iso-8859-15", false},
		{"iso_8859-1", "iso-8859-1", false},
		{"SHIFT_JIS", "shift_jis", false},
		{"shift-jis", "shift_jis", false},
		{"sjis", "shift_jis", false},
		{"EUC-JP", "euc-jp", false},
		{"EUC-KR", "euc-kr", false},
		{"GB2312", "gbk", false},
		{"BIG5", "big5", false},
		{"UTF-16LE", "utf-16le", false},
		{"utf16le", "utf-16le", false},
		// WHATWG label aliases merged from hardening_internal_test.go's
		// TestCharsetAliasWHATWGLabels: real-world labels the alias table
		// previously rejected. These rows also keep the merged test's
		// servable-encoding assertion.
		{"cp936", "gbk", true},
		{"ms936", "gbk", true},
		{"windows-936", "gbk", true},
		{"936", "gbk", true},
		{"gb_2312", "gbk", true},
		{"csiso58gb231280", "gbk", true},
		{"ms932", "shift_jis", true},
		{"windows-31j", "shift_jis", true},
		{"iso-8859-11", "windows-874", true},
		{"windows-874", "windows-874", true},
		{"ibm866", "ibm866", true},
		{"cp866", "ibm866", true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			t.Parallel()
			result := normalizeCharset(tt.input)
			if result != tt.expected {
				t.Errorf("normalizeCharset(%q) = %v, want %v", tt.input, result, tt.expected)
			}
			if tt.servable && getEncoding(result) == nil {
				t.Errorf("getEncoding(%q) = nil, want a servable encoding", result)
			}
		})
	}
}

// TestNormalizeCharsetSlowFallback covers normalizeCharsetSlow's fallback and
// edge branches that the cache-backed normalizeCharset path reaches only
// incidentally: the text/ and text- and codepage- and ibm- prefix strips, the
// latin-N family members not enumerated by the table-driven TestNormalizeCharset
// or TestNormalizeCharsetLatinFamily, alias entries those tests skip, and the
// unknown-charset passthrough.
func TestNormalizeCharsetSlowFallback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"text/ prefix stripped", "text/utf-8", "utf-8"},
		{"text- prefix stripped", "text-utf-8", "utf-8"},
		{"codepage- prefix stripped", "codepage-1252", "windows-1252"},
		{"ibm- prefix stripped", "ibm-1252", "windows-1252"},
		{"latin-3 family member", "latin-3", "iso-8859-3"},
		{"latin-4 family member", "latin4", "iso-8859-4"},
		{"latin-5 family member", "latin-5", "iso-8859-9"},
		{"latin-6 family member", "latin-6", "iso-8859-10"},
		{"latin-7 family member", "latin-7", "iso-8859-13"},
		{"latin-8 family member", "latin-8", "iso-8859-14"},
		{"windows-1255", "windows-1255", "windows-1255"},
		{"windows-1256", "WINDOWS-1256", "windows-1256"},
		{"windows-1258", "windows-1258", "windows-1258"},
		{"koi8-r", "koi8-r", "koi8-r"},
		{"utf_16 underscore alias", "utf_16", "utf-16le"},
		{"euc_jp underscore alias", "euc_jp", "euc-jp"},
		{"euckr alias", "euckr", "euc-kr"},
		{"unknown charset passes through", "x-unknown-charset", "x-unknown-charset"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := normalizeCharsetSlow(tt.in); got != tt.want {
				t.Errorf("normalizeCharsetSlow(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestNormalizeCharsetLongInputBypassesCache pins that a charset name longer
// than maxCachedCharsetLen skips the cache and still normalizes via the slow
// path (lowercased and prefix-stripped) without polluting the cache.
func TestNormalizeCharsetLongInputBypassesCache(t *testing.T) {
	t.Parallel()

	long := "Windows-" + strings.Repeat("x", 45)
	want := strings.Repeat("x", 45)
	if got := normalizeCharset(long); got != want {
		t.Errorf("normalizeCharset(long) = %q, want %q", got, want)
	}
}

// TestGetEncoding_ISO8859Family is a regression test for the bug where the
// "iso-" prefix was stripped during normalization, leaving canonical ISO-8859
// names unrecognized. Every member of the supported ISO-8859 family must resolve
// to a non-nil encoding through the public normalization + lookup path.
func TestGetEncoding_ISO8859Family(t *testing.T) {
	family := []string{
		"iso-8859-1", "iso-8859-2", "iso-8859-3", "iso-8859-4", "iso-8859-5",
		"iso-8859-6", "iso-8859-7", "iso-8859-8", "iso-8859-9", "iso-8859-10",
		"iso-8859-13", "iso-8859-14", "iso-8859-15", "iso-8859-16",
	}
	for _, charset := range family {
		normalized := normalizeCharset(charset)
		enc := getEncoding(normalized)
		if enc == nil {
			t.Errorf("getEncoding(normalizeCharset(%q) = %q) = nil, want non-nil encoding",
				charset, normalized)
		}
	}
}

// TestToUTF8Latin2Decodes verifies end-to-end decoding of ISO-8859-2 through
// both of its labels — the canonical name and the IANA "latin2" alias. The
// decoding was silently broken before the normalization fix (input was
// returned as raw bytes because getEncoding returned nil). Rows merged from
// the former TestToUTF8_ISO8859_2 and TestToUTF8Latin2Decodes.
func TestToUTF8Latin2Decodes(t *testing.T) {
	t.Parallel()

	ed := NewEncodingDetector()
	tests := []struct {
		name         string
		charsetLabel string
		input        []byte
		want         string
	}{
		{
			// 0xB3 in ISO-8859-2 is U+0142 ("ł"); in windows-1252 it is U+00B3 ("³").
			// This byte therefore distinguishes a genuine ISO-8859-2 decode from the
			// windows-1252 fallback and from the pre-fix raw-bytes no-op.
			name:         "canonical label distinguishes from windows-1252",
			charsetLabel: "iso-8859-2",
			input:        []byte{0x5A, 0xB3}, // 'Z' + ISO-8859-2 0xB3
			want:         "Zł",
		},
		{
			// "ěščř" in ISO-8859-2: ě=0xEC š=0xB9 č=0xE8 ř=0xF8.
			name:         "latin2 alias decodes Czech string",
			charsetLabel: "latin2",
			input:        []byte{0xEC, 0xB9, 0xE8, 0xF8},
			want:         "ěščř",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			converted, err := ed.ToUTF8(tt.input, tt.charsetLabel)
			if err != nil {
				t.Fatalf("ToUTF8(%s) error = %v", tt.charsetLabel, err)
			}
			if string(converted) != tt.want {
				t.Errorf("ToUTF8(%s) = %q, want %q", tt.charsetLabel, converted, tt.want)
			}
		})
	}
}

func TestToUTF8(t *testing.T) {
	ed := NewEncodingDetector()

	tests := []struct {
		name     string
		input    []byte
		charset  string
		expected string
	}{
		{
			name:    "windows-1252 smart quote",
			input:   []byte("Registrant\x92s telephone number, including area code"),
			charset: "windows-1252",
			// 0x92 in windows-1252 is U+2019 (RIGHT SINGLE QUOTATION MARK), not U+0027.
			expected: "Registrant\u2019s telephone number, including area code",
		},
		{
			name:     "iso-8859-1 accented letter",
			input:    []byte{0x43, 0x61, 0x66, 0xE9}, // "Caf\u00e9" in ISO-8859-1
			charset:  "iso-8859-1",
			expected: "Caf\u00e9", // "Caf\u00e9" in UTF-8
		},
		{
			name:     "utf-8 passthrough",
			input:    []byte("Hello \u4e16\u754c"),
			charset:  "utf-8",
			expected: "Hello \u4e16\u754c", // multibyte UTF-8 input is returned unchanged
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			converted, err := ed.ToUTF8(tt.input, tt.charset)
			if err != nil {
				t.Fatalf("ToUTF8(%q) error = %v", tt.charset, err)
			}
			if string(converted) != tt.expected {
				t.Errorf("ToUTF8(%q) = %q, want %q", tt.charset, string(converted), tt.expected)
			}
		})
	}
}

func TestToUTF8_CommonWindows1252Chars(t *testing.T) {
	ed := NewEncodingDetector()

	tests := []struct {
		name     string
		input    []byte
		expected string
	}{
		{
			name:     "Right single quote",
			input:    []byte{0x92},
			expected: "\u2019", // U+2019 RIGHT SINGLE QUOTATION MARK
		},
		{
			name:     "Left double quote",
			input:    []byte{0x93},
			expected: "\u201C", // Left double quotation mark
		},
		{
			name:     "Right double quote",
			input:    []byte{0x94},
			expected: "\u201D", // Right double quotation mark
		},
		{
			name:     "En dash",
			input:    []byte{0x96},
			expected: "–",
		},
		{
			name:     "Em dash",
			input:    []byte{0x97},
			expected: "—",
		},
		{
			name:     "Bullet",
			input:    []byte{0x95},
			expected: "•",
		},
		{
			name:     "Euro sign",
			input:    []byte{0x80},
			expected: "€",
		},
		{
			name:     "Trademark",
			input:    []byte{0x99},
			expected: "™",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			converted, err := ed.ToUTF8(tt.input, "windows-1252")
			if err != nil {
				t.Fatalf("ToUTF8() error = %v", err)
			}

			if string(converted) != tt.expected {
				t.Errorf("ToUTF8(windows-1252, byte 0x%02x) = %q (U+%04X), want %q (U+%04X)",
					tt.input[0],
					string(converted),
					[]rune(string(converted))[0],
					tt.expected,
					[]rune(tt.expected)[0])
			}
		})
	}
}

func TestDetectAndConvert(t *testing.T) {
	tests := []struct {
		name            string
		data            []byte
		expectedCharset string
		expectedText    string
	}{
		{
			name:            "UTF-8 HTML",
			data:            []byte(`<html><body>Hello World</body></html>`),
			expectedCharset: "utf-8",
			expectedText:    `<html><body>Hello World</body></html>`,
		},
		{
			name:            "windows-1252 HTML with smart quote",
			data:            []byte("<html><head><meta charset=\"windows-1252\"></head><body>Registrant\x92s test</body></html>"),
			expectedCharset: "windows-1252",
			expectedText:    "<html><head><meta charset=\"windows-1252\"></head><body>Registrant\u2019s test</body></html>",
		},
		{
			name:            "Valid UTF-8 without charset",
			data:            []byte(`<html><body>Hello 世界</body></html>`),
			expectedCharset: "utf-8",
			expectedText:    `<html><body>Hello 世界</body></html>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ed := NewEncodingDetector()
			converted, charset, err := ed.DetectAndConvert(tt.data)

			if err != nil {
				t.Fatalf("DetectAndConvert() error = %v", err)
			}

			if charset != tt.expectedCharset {
				t.Errorf("DetectAndConvert() charset = %v, want %v", charset, tt.expectedCharset)
			}

			if string(converted) != tt.expectedText {
				t.Errorf("DetectAndConvert() text = %q, want %q", string(converted), tt.expectedText)
			}
		})
	}
}

func TestForcedEncoding(t *testing.T) {
	ed := NewEncodingDetector()
	ed.ForcedEncoding = "windows-1252"

	// Even though this is valid UTF-8, forcing windows-1252 should interpret it as such
	input := []byte("Test\x92\x93\x94")
	converted, charset, err := ed.DetectAndConvert(input)

	if err != nil {
		t.Fatalf("DetectAndConvert() error = %v", err)
	}

	if charset != "windows-1252" {
		t.Errorf("Expected charset windows-1252, got %v", charset)
	}

	expected := "Test\u2019\u201C\u201D" // 0x92->', 0x93->", 0x94->"
	if string(converted) != expected {
		t.Errorf("Forced encoding conversion = %q, want %q", string(converted), expected)
	}
}

// TestForcedEncodingOverridesSmartDetection is a regression test for a bug
// where DetectAndConvert bypassed ForcedEncoding whenever smart detection was
// enabled (the default), silently ignoring Config.Encoding. The existing
// TestForcedEncoding used an input whose bytes smart detection coincidentally
// classified as windows-1252, so it passed even with the bypass. GBK bytes are
// not reliably identified as GBK by statistical detection, so this input
// decodes correctly only when the forced encoding actually wins.
func TestForcedEncodingOverridesSmartDetection(t *testing.T) {
	utf8 := []byte("<html><body>\u4F60\u597D\u4E16\u754C</body></html>")
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes(utf8)
	if err != nil {
		t.Fatalf("encode GBK: %v", err)
	}

	ed := NewEncodingDetector() // EnableSmartDetection defaults to true
	ed.ForcedEncoding = "gbk"

	converted, charset, err := ed.DetectAndConvert(gbk)
	if err != nil {
		t.Fatalf("DetectAndConvert() error = %v", err)
	}
	if charset != "gbk" {
		t.Errorf("charset = %q, want %q (forced encoding was bypassed)", charset, "gbk")
	}
	if want := string(utf8); string(converted) != want {
		t.Errorf("converted = %q, want %q", string(converted), want)
	}
}

func BenchmarkDetectCharset(b *testing.B) {
	data := []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=windows-1252"><title>Test</title></head><body>Content</body></html>`)

	ed := NewEncodingDetector()
	b.ResetTimer()
	for b.Loop() {
		_ = ed.DetectCharset(data)
	}
}

func BenchmarkToUTF8_Windows1252(b *testing.B) {
	// 1KB of data
	data := make([]byte, 1024)
	for i := range data {
		data[i] = byte(i % 256)
	}

	ed := NewEncodingDetector()
	b.ResetTimer()
	for b.Loop() {
		_, _ = ed.ToUTF8(data, "windows-1252")
	}
}

func BenchmarkDetectAndConvert(b *testing.B) {
	data := []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=windows-1252"></head><body>Test\x92\x93\x94\x95\x96\x97\x99\x80</body></html>`)

	ed := NewEncodingDetector()
	b.ResetTimer()
	for b.Loop() {
		_, _, _ = ed.DetectAndConvert(data)
	}
}

// TestSmartEncodingDetection tests the intelligent encoding detection system
func TestSmartEncodingDetection(t *testing.T) {
	tests := []struct {
		name            string
		data            []byte
		expectedCharset string
		minConfidence   int
		description     string
	}{
		{
			name:            "UTF-8 with Chinese",
			data:            []byte(`<html><head><meta charset="utf-8"></head><body>你好世界</body></html>`),
			expectedCharset: "utf-8",
			minConfidence:   80,
			description:     "UTF-8 with CJK characters",
		},
		{
			name:            "GBK meta tag but UTF-8 data (common bug)",
			data:            createGBKEncodedHTML(),
			expectedCharset: "utf-8", // Smart detection should detect actual UTF-8
			minConfidence:   70,
			description:     "Meta tag declares GBK but data is actually UTF-8",
		},
		{
			name:            "Windows-1252 with smart quotes",
			data:            createWindows1252HTML(),
			expectedCharset: "windows-1252",
			minConfidence:   60,
			description:     "Western text with Windows-1252 special chars",
		},
		{
			name:            "UTF-8 with Cyrillic",
			data:            []byte(`<html><head><meta charset="utf-8"></head><body>Привет мир</body></html>`),
			expectedCharset: "utf-8",
			minConfidence:   80,
			description:     "UTF-8 with Cyrillic characters",
		},
		{
			name:            "ASCII-only defaults to UTF-8",
			data:            []byte(`<html><body>Hello World</body></html>`),
			expectedCharset: "utf-8",
			minConfidence:   50,
			description:     "ASCII-only content defaults to UTF-8",
		},
		{
			name:            "UTF-8 with accented chars",
			data:            []byte(`<html><body>Café résumé naïve</body></html>`),
			expectedCharset: "utf-8",
			minConfidence:   80,
			description:     "UTF-8 with accented Latin characters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ed := NewEncodingDetector()
			ed.EnableSmartDetection = true

			// Test smart detection
			match := ed.DetectCharsetSmart(tt.data)

			t.Logf("Test: %s", tt.description)
			t.Logf("  Detected: %s (confidence: %d, score: %d)", match.Charset, match.Confidence, match.Score)

			if match.Charset != tt.expectedCharset {
				t.Errorf("Expected charset %s, got %s", tt.expectedCharset, match.Charset)
			}

			if match.Confidence < tt.minConfidence {
				t.Errorf("Confidence too low: %d (expected >= %d)", match.Confidence, tt.minConfidence)
			}

			// Verify conversion works
			converted, charset, err := ed.DetectAndConvert(tt.data)
			if err != nil {
				t.Errorf("DetectAndConvert failed: %v", err)
			}

			if charset != tt.expectedCharset {
				t.Errorf("DetectAndConvert charset mismatch: %s != %s", charset, tt.expectedCharset)
			}

			// Verify result is valid UTF-8
			if !utf8.Valid(converted) {
				t.Errorf("Converted data is not valid UTF-8")
			}
		})
	}
}

// TestSmartDetectionPerformance was removed: a wall-clock smoke (<1s for
// 100KB) that asserted nothing about the verdict — the timing is covered by
// BenchmarkDetectCharset / BenchmarkDetectAndConvert and the verdicts by
// TestSmartEncodingDetection.

// Helper functions to create test data

func createWindows1252HTML() []byte {
	base := []byte(`<html><head><meta charset="windows-1252"></head><body>`)
	// Add text with Windows-1252 special characters (byte 0x92 = ')
	text := []byte("Registrant\x92s telephone number")
	suffix := []byte(`</body></html>`)
	result := make([]byte, len(base)+len(text)+len(suffix))
	copy(result, base)
	copy(result[len(base):], text)
	copy(result[len(base)+len(text):], suffix)
	return result
}

func createGBKEncodedHTML() []byte {
	// Return a HTML with Chinese characters
	// In actual GBK encoding this would be different bytes,
	// but for testing we use UTF-8 which should be detected
	return []byte(`<html><head><meta charset="gbk"></head><body>你好世界</body></html>`)
}

// Test for the specific bug: UTF-8 file declaring Windows-1252 should be detected as UTF-8
func TestUTF8WithWrongCharsetMeta(t *testing.T) {
	tests := []struct {
		name            string
		data            []byte
		expectedCharset string
		shouldContain   string
	}{
		{
			name: "UTF-8 with accented chars and Windows-1252 meta",
			data: []byte(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=windows-1252"></head><body>Café résumé</body></html>`),
			// café has UTF-8 bytes: 63 61 66 C3 A9 20
			// This should be detected as UTF-8 because it has valid UTF-8 multi-byte sequences
			expectedCharset: "utf-8",
			shouldContain:   "Café",
		},
		{
			name:            "UTF-8 with Chinese chars and Windows-1252 meta",
			data:            []byte(`<html><head><meta charset="windows-1252"></head><body>Hello 世界</body></html>`),
			expectedCharset: "utf-8",
			shouldContain:   "世界",
		},
		// (A third row, "Proper Windows-1252 with 0x92 apostrophe", was
		// removed: it duplicated TestSmartEncodingDetection's
		// "Windows-1252 with smart quotes" row.)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ed := NewEncodingDetector()
			charset := ed.DetectCharset(tt.data)

			if charset != tt.expectedCharset {
				t.Errorf("DetectCharset() = %v, want %v", charset, tt.expectedCharset)
			}

			// Also verify conversion works
			converted, _, err := ed.DetectAndConvert(tt.data)
			if err != nil {
				t.Fatalf("DetectAndConvert() error = %v", err)
			}

			result := string(converted)
			if !bytes.Contains(converted, []byte(tt.shouldContain)) {
				t.Errorf("Expected output to contain %q, got: %s", tt.shouldContain, result)
			}
		})
	}
}

// ============================================================================
// SetMaxSampleSize Tests
// ============================================================================

// TestSetMaxSampleSize table-drives the setter's accept/default/cap branches
// (the former per-value subtests included a "chaining works" row that
// duplicated "valid sample size").
func TestSetMaxSampleSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input int
		want  int
	}{
		{"valid sample size", 2048, 2048},
		{"negative size uses default", -1, 10240},
		{"zero size uses default", 0, 10240},
		{"size above max is capped", 10 * 1024 * 1024, 1024 * 1024}, // 10MB in, 1MB cap
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ed := NewEncodingDetector()
			ed.SetMaxSampleSize(tt.input)
			if ed.MaxSampleSize != tt.want {
				t.Errorf("SetMaxSampleSize(%d): MaxSampleSize = %d, want %d", tt.input, ed.MaxSampleSize, tt.want)
			}
		})
	}
}

// TestScoreLanguagePatterns exercises every scoring arm of
// scoreLanguagePatterns: no special characters, CJK with a matching CJK charset
// (positive bonus), CJK with a Western charset (-10 penalty), Cyrillic with a
// matching Cyrillic charset (+10), and Cyrillic with a Western charset (neutral).
// The CJK-bonus value depends on int(cjkRatio*15) and is float-truncation
// sensitive, so that arm asserts only the sign (> 0); the other arms are exact
// integer constants.
func TestScoreLanguagePatterns(t *testing.T) {
	t.Parallel()

	ed := &EncodingDetector{}

	tests := []struct {
		name    string
		decoded string
		charset string
		check   func(int) bool
		desc    string
	}{
		{"empty input", "", "utf-8", func(s int) bool { return s == 0 }, "== 0"},
		{"ascii no special chars", "hello world", "gbk", func(s int) bool { return s == 0 }, "== 0"},
		{"cjk with matching cjk charset", "你好世界", "gbk", func(s int) bool { return s > 0 }, "> 0"},
		{"cjk with western charset penalty", "你好世界", "utf-8", func(s int) bool { return s == -10 }, "== -10"},
		{"cyrillic with matching cyrillic charset", "Привет мир", "windows-1251", func(s int) bool { return s == 10 }, "== 10"},
		{"cyrillic with western charset neutral", "Привет мир", "utf-8", func(s int) bool { return s == 0 }, "== 0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ed.scoreLanguagePatterns([]byte(tt.decoded), tt.charset)
			if !tt.check(got) {
				t.Errorf("scoreLanguagePatterns(%q, %q) = %d, want %s", tt.decoded, tt.charset, got, tt.desc)
			}
		})
	}
}

// TestIsPrintable exercises every branch of isPrintable: printable ASCII, the
// three whitelisted whitespace bytes, the non-ASCII passthrough, and the
// remaining control bytes that must report false.
func TestIsPrintable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		b    byte
		want bool
	}{
		{"space", ' ', true},
		{"digit", '0', true},
		{"upper", 'Z', true},
		{"lower tilde", '~', true}, // 126
		{"tab", '\t', true},
		{"lf", '\n', true},
		{"cr", '\r', true},
		{"high byte 0x80", 0x80, true},
		{"high byte 0xFF", 0xFF, true},
		{"nul", 0x00, false},
		{"soh", 0x01, false},
		{"vt", 0x0B, false},
		{"unit separator", 0x1F, false},
		{"del", 0x7F, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isPrintable(tt.b); got != tt.want {
				t.Errorf("isPrintable(0x%02X) = %v, want %v", tt.b, got, tt.want)
			}
		})
	}
}

// TestCalculateValidUTF8RatioFull covers the ASCII fast path, every multi-byte
// length (2/3/4), and the three malformed-sequence branches: invalid leading
// byte, truncated sequence, and bad continuation byte.
func TestCalculateValidUTF8RatioFull(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data []byte
		// ratio is valid/len; we assert the exact expected value per case.
		want float64
	}{
		{"empty", nil, 0},
		{"pure ascii", []byte("hello"), 1.0},                               // 5/5
		{"valid 2-byte", []byte{0xC3, 0xA9}, 0.5},                          // é: 1/2
		{"valid 3-byte", []byte{0xE4, 0xB8, 0xAD}, 1.0 / 3},                // 中: 1/3
		{"valid 4-byte", []byte{0xF0, 0x9F, 0x98, 0x80}, 0.25},             // 😀: 1/4
		{"ascii plus valid multibyte", []byte{'a', 0xC3, 0xA9}, 2.0 / 3.0}, // 2 valid / 3 bytes
		{"invalid leading byte 0x80", []byte{0x80}, 0},                     // continuation byte as lead
		{"invalid leading byte 0xFE", []byte{0xFE}, 0},                     // out of range
		{"truncated 2-byte", []byte{0xC3}, 0},                              // lead present, no continuation
		{"bad continuation", []byte{0xC3, 0x41}, 0},                        // 0x41 is not a continuation byte
		{"truncated 3-byte", []byte{0xE4, 0xB8}, 0},                        // needs 3, has 2
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := calculateValidUTF8RatioFull(tt.data)
			if got != tt.want {
				t.Errorf("calculateValidUTF8RatioFull(% x) = %v, want %v", tt.data, got, tt.want)
			}
		})
	}
}

// TestHasExcessiveControlChars covers the empty input, the >5% threshold
// (excluding tab/lf/cr), and the just-below-threshold boundary.
func TestHasExcessiveControlChars(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{"empty", nil, false},
		{"clean ascii", []byte("hello world"), false},
		{"whitespace not counted", []byte("a\tb\nc\rd"), false},
		{"one control in twenty is exactly 5 percent", []byte("\x01aaaaaaaaaaaaaaaaaaa"), false}, // 1/20 = 5%, not > 5%
		{"one control in nineteen exceeds 5 percent", []byte("\x01aaaaaaaaaaaaaaaaaa"), true},    // 1/19 ≈ 5.26%
		{"mostly control chars", []byte("\x00\x01\x02\x03\x04abc"), true},                        // 5/8
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := hasExcessiveControlChars(tt.data); got != tt.want {
				t.Errorf("hasExcessiveControlChars(% x) = %v, want %v", tt.data, got, tt.want)
			}
		})
	}
}

// TestScoreEncodingMatchOptimized covers the UTF-8 valid/invalid special cases,
// the unknown-charset (nil encoding) early return, and a successful non-UTF-8
// decode through scoreDecodedData.
func TestScoreEncodingMatchOptimized(t *testing.T) {
	t.Parallel()
	ed := NewEncodingDetector()

	tests := []struct {
		name        string
		data        []byte
		charset     string
		isUTF8Valid bool
		wantZero    bool // true asserts score == 0
	}{
		{"utf-8 valid scores positive", []byte("héllo 世界"), "utf-8", true, false},
		{"utf-8 flagged invalid scores zero", []byte{0xFF, 0xFE, 0xFD}, "utf-8", false, true},
		{"unknown charset scores zero", []byte("hello"), "no-such-charset-xyz", true, true},
		{"windows-1252 decodes successfully", []byte("caf\xe9"), "windows-1252", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ed.scoreEncodingMatchOptimized(tt.data, tt.charset, tt.isUTF8Valid)
			if tt.wantZero && got != 0 {
				t.Errorf("scoreEncodingMatchOptimized(%q, %q) = %d, want 0", tt.data, tt.charset, got)
			}
			if !tt.wantZero && got <= 0 {
				t.Errorf("scoreEncodingMatchOptimized(%q, %q) = %d, want > 0", tt.data, tt.charset, got)
			}
		})
	}
}

// ===========================================================================
// String convenience wrappers (merged from encoding_convenience_test.go).
// TestToUTF8 and TestDetectAndConvert above already pin the byte-slice
// conversion behavior exactly, so the former weak non-empty-only wrapper
// tests (TestConvertToUTF8, TestDetectAndConvertToUTF8) were dropped.
// ===========================================================================

// TestDetectAndConvertToUTF8String drives both the sharing (String) and the
// copying (StringSafe) wrapper through one table, pinning the exact output
// string and charset for each input shape.
func TestDetectAndConvertToUTF8String(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		data           []byte
		forcedEncoding string
		wantResult     string
		wantCharset    string
	}{
		{
			name:           "auto-detect UTF-8",
			data:           []byte("<html><head><meta charset=\"utf-8\"></head><body>Hello</body></html>"),
			forcedEncoding: "",
			wantResult:     "<html><head><meta charset=\"utf-8\"></head><body>Hello</body></html>",
			wantCharset:    "utf-8",
		},
		{
			name:           "forced UTF-8",
			data:           []byte("Hello World"),
			forcedEncoding: "utf-8",
			wantResult:     "Hello World",
			wantCharset:    "utf-8",
		},
		{
			name:           "forced Windows-1252",
			data:           []byte{0x48, 0x65, 0x6C, 0x6C, 0x6F}, // "Hello" (pure ASCII subset)
			forcedEncoding: "windows-1252",
			wantResult:     "Hello",
			wantCharset:    "windows-1252",
		},
		{
			// An unrecognized forced encoding is echoed back as the charset;
			// the data is still converted best-effort (ASCII passes through).
			name:           "invalid forced encoding",
			data:           []byte("Hello"),
			forcedEncoding: "invalid-xyz",
			wantResult:     "Hello",
			wantCharset:    "invalid-xyz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, charset, err := DetectAndConvertToUTF8String(tt.data, tt.forcedEncoding)
			if err != nil {
				t.Fatalf("DetectAndConvertToUTF8String() error = %v", err)
			}
			if result != tt.wantResult {
				t.Errorf("result = %q, want %q", result, tt.wantResult)
			}
			if charset != tt.wantCharset {
				t.Errorf("charset = %q, want %q", charset, tt.wantCharset)
			}

			safeResult, safeCharset, safeErr := DetectAndConvertToUTF8StringSafe(tt.data, tt.forcedEncoding)
			if safeErr != nil {
				t.Fatalf("DetectAndConvertToUTF8StringSafe() error = %v", safeErr)
			}
			if safeResult != tt.wantResult {
				t.Errorf("safe result = %q, want %q", safeResult, tt.wantResult)
			}
			if safeCharset != tt.wantCharset {
				t.Errorf("safe charset = %q, want %q", safeCharset, tt.wantCharset)
			}
		})
	}
}

// TestDetectAndConvertToUTF8StringMemoryIsolation verifies that the Safe version
// provides memory isolation while the regular version shares memory for ASCII input.
func TestDetectAndConvertToUTF8StringMemoryIsolation(t *testing.T) {
	t.Parallel()

	original := []byte("Hello World")

	// Test the regular function - note that modifying input after the call
	// is UNSAFE and only done here for testing purposes
	result, charset, err := DetectAndConvertToUTF8String(original, "")
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if charset != "utf-8" {
		t.Errorf("Expected utf-8 charset, got %s", charset)
	}
	if result != "Hello World" {
		t.Errorf("Expected 'Hello World', got '%s'", result)
	}

	// Test the safe version - it should always return a copy
	safeResult, safeCharset, safeErr := DetectAndConvertToUTF8StringSafe(original, "")
	if safeErr != nil {
		t.Fatalf("Unexpected error in safe version: %v", safeErr)
	}
	if safeCharset != "utf-8" {
		t.Errorf("Expected utf-8 charset in safe version, got %s", safeCharset)
	}
	if safeResult != "Hello World" {
		t.Errorf("Expected 'Hello World' in safe version, got '%s'", safeResult)
	}

	// Modify original - safeResult should be unaffected
	original[0] = 'X'
	if safeResult != "Hello World" {
		t.Errorf("Safe version should be isolated from input modifications, got '%s'", safeResult)
	}
}

// TestNormalizeCharsetConcurrentNoOvercount pins the counter discipline of the
// charset memoization cache: every goroutine simultaneously missing a key must
// race to LoadOrStore it, and only the goroutine whose call performs the
// insert counts. The previous Store+Add(1) sequence let every concurrent
// misser of the same key Add(1), inflating the counter and permanently capping
// the cache below maxCachedCharsetEntries.
//
// The counter is global and monotonic (entries are never evicted), so the
// assertion is on the delta across the hammering: with correct counting the
// delta is bounded by the number of DISTINCT keys regardless of interleaving —
// a deterministic invariant — while any single duplicated count anywhere in
// the concurrent miss storm exceeds it. (The absolute ≤ maxCachedCharsetEntries
// bound is separately pinned by TestCharsetNormCacheCardinalityBounded.)
func TestNormalizeCharsetConcurrentNoOvercount(t *testing.T) {
	// Deliberately NOT t.Parallel(): the assertion measures the delta of the
	// GLOBAL charsetNormCacheEntries counter across the hammering below, and
	// any parallel sibling test that inserts its own novel charset names into
	// the same process-wide cache during that window inflates the delta and
	// fails the test spuriously (observed as "grew by 176 for 64 distinct
	// keys" under -race). Running sequentially keeps the measured window free
	// of unrelated inserters; the concurrency under test is the 16-goroutine
	// hammer itself, which does not need t.Parallel to exercise the race.

	const distinctKeys = 64
	const goroutines = 16
	before := charsetNormCacheEntries.Load()

	start := make(chan struct{})
	var wg sync.WaitGroup
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for k := range distinctKeys {
				_ = normalizeCharset(fmt.Sprintf("x-concurrent-key-%d", k))
			}
		}()
	}
	close(start) // release every goroutine at once to maximize miss overlap
	wg.Wait()

	after := charsetNormCacheEntries.Load()
	if grew := after - before; grew > distinctKeys {
		t.Errorf("charsetNormCacheEntries grew by %d for %d distinct keys; concurrent duplicate misses must not overcount (before=%d, after=%d)", grew, distinctKeys, before, after)
	}
}

// TestBOMCharsetAuthoritative merges the former TestBOMCharsetAuthoritative
// and TestBOMCharsetAuthoritativeBE: a BOM is authoritative over content
// heuristics on both endiannesses (the LE payload carries a control byte that
// content sniffing must not override), and the LE row keeps the extra
// DetectCharset + DetectAndConvert end-to-end assertions.
func TestBOMCharsetAuthoritative(t *testing.T) {
	t.Parallel()

	build := func(bigEndian bool, text string) []byte {
		u16 := utf16.Encode([]rune(text))
		out := make([]byte, 2+2*len(u16))
		if bigEndian {
			out[0], out[1] = 0xFE, 0xFF
		} else {
			out[0], out[1] = 0xFF, 0xFE
		}
		for i, r := range u16 {
			if bigEndian {
				binary.BigEndian.PutUint16(out[2+2*i:], r)
			} else {
				binary.LittleEndian.PutUint16(out[2+2*i:], r)
			}
		}
		return out
	}

	tests := []struct {
		name         string
		charset      string
		text         string
		fullPipeline bool // LE keeps its extra DetectCharset + DetectAndConvert assertions
		bigEndian    bool
	}{
		{name: "little endian", charset: "utf-16le", text: "<html><body><p>hello \x0c world</p></body></html>", fullPipeline: true},
		{name: "big endian", charset: "utf-16be", text: "<html><body><p>hi there</p></body></html>", bigEndian: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data := build(tt.bigEndian, tt.text)

			ed := NewEncodingDetector()
			if match := ed.DetectCharsetSmart(data); match.Charset != tt.charset {
				t.Errorf("DetectCharsetSmart(BOM) = %q (confidence %d), want %s", match.Charset, match.Confidence, tt.charset)
			}
			if !tt.fullPipeline {
				return
			}
			if got := ed.DetectCharset(data); got != tt.charset {
				t.Errorf("DetectCharset(BOM+ctrl) = %q, want %s", got, tt.charset)
			}
			out, _, err := ed.DetectAndConvert(data)
			if err != nil {
				t.Fatalf("DetectAndConvert: %v", err)
			}
			if !strings.Contains(string(out), "hello") {
				t.Errorf("decoded output lost text: %q", string(out))
			}
		})
	}
}

// TestBOMCharsetHelper pins the shared helper's mapping for every BOM it
// recognizes, plus the no-BOM case.
func TestBOMCharsetHelper(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"utf-8 BOM", []byte{0xEF, 0xBB, 0xBF, 'x'}, "utf-8"},
		{"utf-16be BOM", []byte{0xFE, 0xFF, 0x00, 'x'}, "utf-16be"},
		{"utf-16le BOM", []byte{0xFF, 0xFE, 'x', 0x00}, "utf-16le"},
		{"no BOM", []byte("<html>"), ""},
		{"empty", nil, ""},
		{"too short", []byte{0xFF}, ""},
	}
	for _, c := range cases {
		if got := detectBOMCharset(c.data); got != c.want {
			t.Errorf("detectBOMCharset(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestUTF8BOMStrippedOnFastPath pins the fix for a UTF-8 BOM surviving the
// valid-UTF-8 fast path: BOM-prefixed input passes utf8.Valid (the BOM is a
// legal U+FEFF encoding), so detectAndConvertToUTF8StringCore used to convert
// it verbatim and U+FEFF flowed into the parsed document and the extracted
// text — while the slow path (ToUTF8) stripped it, so identical bytes came
// back different depending on which path handled them.
func TestUTF8BOMStrippedOnFastPath(t *testing.T) {
	t.Parallel()

	bom := []byte{0xEF, 0xBB, 0xBF}

	// BOM + ASCII body: not pure ASCII (the BOM bytes are >= 0x80) but valid
	// UTF-8, so it takes the fast path under review.
	ascii := append(append([]byte{}, bom...),
		[]byte("<html><body><p>hello world</p></body></html>")...)
	if got, _, err := DetectAndConvertToUTF8String(ascii, ""); err != nil {
		t.Fatalf("DetectAndConvertToUTF8String: %v", err)
	} else if strings.ContainsRune(got, rune(0xFEFF)) {
		t.Errorf("fast path leaked UTF-8 BOM into output: %q", got)
	}

	// BOM + CJK body: same fast path, exercising the zero-copy sharing
	// branch on non-ASCII content.
	cjk := append(append([]byte{}, bom...),
		[]byte("<html><body><p>你好世界</p></body></html>")...)
	if got, _, err := DetectAndConvertToUTF8String(cjk, ""); err != nil {
		t.Fatalf("DetectAndConvertToUTF8String(CJK): %v", err)
	} else if strings.ContainsRune(got, rune(0xFEFF)) {
		t.Errorf("fast path leaked UTF-8 BOM into CJK output: %q", got)
	}

	// The memory-safe (copying) variant shares the core and must strip too.
	if got, _, err := DetectAndConvertToUTF8StringSafe(ascii, ""); err != nil {
		t.Fatalf("DetectAndConvertToUTF8StringSafe: %v", err)
	} else if strings.ContainsRune(got, rune(0xFEFF)) {
		t.Errorf("safe variant leaked UTF-8 BOM: %q", got)
	}
}

// ---------------------------------------------------------------------------
// Forced-UTF-8 validation and the charset cache bound (from p2_regression_test.go)
// ---------------------------------------------------------------------------

// TestToUTF8Latin2Decodes moved up next to the canonical-label row it merged
// with (former TestToUTF8_ISO8859_2).

func TestToUTF8StripsUTF8BOM(t *testing.T) {
	t.Parallel()
	ed := NewEncodingDetector()
	out, err := ed.ToUTF8([]byte{0xEF, 0xBB, 0xBF, 'h', 'i'}, "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "hi" {
		t.Errorf("ToUTF8 with BOM = %q, want %q", out, "hi")
	}
}

func TestCharsetNormCacheCardinalityBounded(t *testing.T) {
	t.Parallel()
	count := func() int {
		n := 0
		charsetNormCache.Range(func(_, _ any) bool {
			n++
			return true
		})
		return n
	}
	before := count()
	for i := 0; i < maxCachedCharsetEntries+50; i++ {
		normalizeCharset("zz" + strings.Repeat("x", i%20+1) + string(rune('a'+i%26)) + strconv.Itoa(i))
	}
	after := count()
	if after > before+maxCachedCharsetEntries {
		t.Errorf("cache grew by %d entries, want <= %d", after-before, maxCachedCharsetEntries)
	}
}

// TestExtractCharsetFromBytes merges the former
// TestExtractCharsetFromBytesAllowsWhitespaceAroundEquals,
// TestExtractCharsetFromBytesRequiresMetaContext, and TestEncodingScanGuards'
// "extractCharsetFromBytes empty and declared" subtest: the byte-level
// extractor honors whitespace around '=', requires <meta> tag context (a
// literal "charset=" in body text is not a declaration), and answers empty
// for empty input.
func TestExtractCharsetFromBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input []byte
		want  string
	}{
		{"nil input", nil, ""},
		{"empty input", []byte{}, ""},
		{"charset with spaces around equals", []byte(`<meta charset = "gbk">`), "gbk"},
		{"charset without spaces", []byte(`<meta charset="gbk">`), "gbk"},
		{"declared utf-8", []byte(`<meta charset="utf-8">`), "utf-8"},
		{"body text charset= is not a declaration", []byte("<html><body><p>Use charset=shift_jis encoding</p></body></html>"), ""},
		{"http-equiv content form", []byte(`<meta http-equiv="Content-Type" content="text/html; charset=gbk">`), "gbk"},
		// WHATWG prescan content form: whitespace around '=' and a quoted label are
		// honored (steps 8-10 and the quoted-label branch); previously the spaced form
		// was missed entirely and the quoted form yielded the label "'gbk'", which the
		// servable-charset gate then rejected — the declaration was silently ignored.
		{"content form spaced equals", []byte(`<meta http-equiv="Content-Type" content="text/html; charset = gbk">`), "gbk"},
		{"content form quoted label", []byte(`<meta http-equiv="Content-Type" content="text/html; charset='gbk'">`), "gbk"},
		{"content form double-quoted label", []byte(`<meta http-equiv="Content-Type" content='text/html; charset="big5"'>`), "big5"},
		// The declaration-failure rule: after a bare label, whitespace followed by
		// anything but ';' fails the occurrence (the label is not truncated).
		{"content form bare label then junk", []byte(`<meta http-equiv="Content-Type" content="text/html; charset=utf 8">`), ""},
		{"content form bare label then semicolon", []byte(`<meta http-equiv="Content-Type" content="text/html; charset=utf-8 ; foo">`), "utf-8"},
		// A "charset"-shaped prefix inside a longer word is not a declaration, but a
		// real declaration later in the same value still resolves.
		{"content form word boundary", []byte(`<meta http-equiv="Content-Type" content="xcharset=not-a-charset; charset=euc-jp">`), "euc-jp"},
		// The uppercase "Charset" spelling folds like the standalone form does.
		{"content form uppercase marker", []byte(`<meta http-equiv="Content-Type" content="text/html; Charset=GBK">`), "GBK"},
		{"meta without charset", []byte(`<meta name="viewport" content="width=device-width">`), ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := extractCharsetFromBytes(tt.input); got != tt.want {
				t.Errorf("extractCharsetFromBytes(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Charset wrapper and sample-size defaults (from boundary_gaps_test.go)
// ---------------------------------------------------------------------------

// TestSampleSizeOrDefault pins both branches: an explicit positive sample size
// wins, and an unset (zero) value falls back to the documented 10240 default.
func TestSampleSizeOrDefault(t *testing.T) {
	t.Parallel()

	t.Run("explicit size honored", func(t *testing.T) {
		t.Parallel()
		ed := &EncodingDetector{MaxSampleSize: 512}
		if got := ed.sampleSizeOrDefault(); got != 512 {
			t.Errorf("sampleSizeOrDefault() = %d, want 512", got)
		}
	})

	t.Run("unset falls back to default", func(t *testing.T) {
		t.Parallel()
		ed := &EncodingDetector{}
		if got := ed.sampleSizeOrDefault(); got != 10240 {
			t.Errorf("sampleSizeOrDefault() = %d, want 10240", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Tolerant UTF-8 verdict and BOM-less UTF-16 prescan (AD-002 C1/C2 fixes)
// ---------------------------------------------------------------------------

// tolerantUTF8Fixture builds a valid-UTF-8 CJK document and truncates one
// multibyte character at or after byte offset at (the first non-ASCII byte
// from that offset is replaced with a space, orphaning its continuation
// bytes) — the shape byte-level slicing of scraped content produces.
func tolerantUTF8Fixture(at int) []byte {
	doc := []byte("<html><head><title>t</title></head><body>" + strings.Repeat("你好世界", 6000) + "</body></html>")
	for i := max(at, 0); i < len(doc); i++ {
		if doc[i] >= 0x80 {
			doc[i] = ' '
			return doc
		}
	}
	return doc
}

// TestTruncatedUTF8KeepsUTF8Verdict pins the tolerant verdict across the three
// byte positions whose outcomes used to diverge: before the 1KB fast-path
// window (wholesale windows-1252 mojibake, nil error), inside the 10KB scoring
// sample (same mojibake via the smart pass), and beyond it (the whole
// extraction failed on ToUTF8's full-document validation).
func TestTruncatedUTF8KeepsUTF8Verdict(t *testing.T) {
	t.Parallel()

	for _, at := range []int{500, 5000, 20000} {
		data := tolerantUTF8Fixture(at)
		if utf8.Valid(data) {
			t.Fatalf("fixture (truncation at %d) is valid UTF-8; damage was not applied", at)
		}
		if got := NewEncodingDetector().DetectCharsetBasic(data); got != "utf-8" {
			t.Errorf("DetectCharsetBasic (truncation at %d) = %q, want utf-8", at, got)
		}
		out, charset, err := DetectAndConvertToUTF8StringSafe(data, "")
		if err != nil {
			t.Fatalf("DetectAndConvertToUTF8StringSafe (truncation at %d): %v", at, err)
		}
		if charset != "utf-8" {
			t.Errorf("charset (truncation at %d) = %q, want utf-8", at, charset)
		}
		// The damaged character surfaces as substitution — one U+FFFD per run
		// of orphaned bytes (bytes.ToValidUTF8 semantics), 1-2 for a single
		// truncated 3-byte character.
		if n := strings.Count(out, "�"); n < 1 || n > 2 {
			t.Errorf("replacement chars (truncation at %d) = %d, want 1 or 2", at, n)
		}
		// Every undamaged character decodes intact: the 6000-char body loses
		// exactly its one truncated character.
		if n := strings.Count(out, "你好世界"); n != 5999 {
			t.Errorf("intact 你好世界 repeats (truncation at %d) = %d, want 5999", at, n)
		}
	}
}

// TestToUTF8DeclaredUTF8StrictContract pins that per-sequence substitution is
// an auto-detection behavior only: ToUTF8's declared-charset contract (invalid
// bytes under "utf-8" error instead of passing through) is unchanged.
func TestToUTF8DeclaredUTF8StrictContract(t *testing.T) {
	t.Parallel()

	ed := NewEncodingDetector()
	if _, err := ed.ToUTF8([]byte("<html><body>abc\x93\x94</body></html>"), "utf-8"); err == nil {
		t.Error("ToUTF8 declared utf-8 on invalid data: nil error, want error")
	}

	// Detected utf-8 with rare invalid sequences in substantial CJK content
	// substitutes per sequence instead of failing.
	valid := []byte("<html><body>" + strings.Repeat("你好世界", 100) + "\x93</body></html>")
	out, charset, err := DetectAndConvertToUTF8StringSafe(valid, "")
	if err != nil {
		t.Fatalf("DetectAndConvertToUTF8StringSafe: %v", err)
	}
	if charset != "utf-8" {
		t.Errorf("charset = %q, want utf-8", charset)
	}
	if !strings.Contains(out, "�") {
		t.Errorf("output %q has no U+FFFD substitution", out)
	}
}

// TestBOMlessUTF16Detection pins the WHATWG-shaped prescan: a BOM-less UTF-16
// document used to pass every pure-ASCII fast path (NUL is ASCII) and come
// back as NUL-interleaved garbage with a nil error and a utf-8 verdict.
func TestBOMlessUTF16Detection(t *testing.T) {
	t.Parallel()

	page := "<html><head><title>测试页</title></head><body><p>Hello</p></body></html>"
	encoded := utf16.Encode([]rune(page))
	encode := func(little bool) []byte {
		out := make([]byte, 0, len(encoded)*2)
		for _, r := range encoded {
			if little {
				out = binary.LittleEndian.AppendUint16(out, r)
			} else {
				out = binary.BigEndian.AppendUint16(out, r)
			}
		}
		return out
	}

	for _, tc := range []struct {
		name    string
		little  bool
		charset string
	}{
		{"utf-16le", true, "utf-16le"},
		{"utf-16be", false, "utf-16be"},
	} {
		data := encode(tc.little)
		if got := NewEncodingDetector().DetectCharsetBasic(data); got != tc.charset {
			t.Errorf("%s: DetectCharsetBasic = %q, want %q", tc.name, got, tc.charset)
		}
		// The smart pass agrees with full confidence (assertions merged from
		// TestEncodingDetectionFallbackPaths' former "BOM-less UTF-16 via
		// DetectCharsetSmart" subtest).
		if match := (&EncodingDetector{}).DetectCharsetSmart(data); match.Charset != tc.charset || match.Confidence != 100 || !match.Valid {
			t.Errorf("%s: DetectCharsetSmart verdict = %+v, want %s/100/valid", tc.name, match, tc.charset)
		}
		out, charset, err := DetectAndConvertToUTF8StringSafe(data, "")
		if err != nil {
			t.Fatalf("%s: DetectAndConvertToUTF8StringSafe: %v", tc.name, err)
		}
		if charset != tc.charset {
			t.Errorf("%s: charset = %q, want %q", tc.name, charset, tc.charset)
		}
		if out != page {
			t.Errorf("%s: decoded = %q, want %q", tc.name, out, page)
		}
	}

	// Signature guards: plain ASCII and all-NUL data are not UTF-16.
	if cs := detectBOMlessUTF16([]byte("<html><body>plain ascii</body></html>")); cs != "" {
		t.Errorf("plain ASCII detected as %q", cs)
	}
	if cs := detectBOMlessUTF16(make([]byte, 64)); cs != "" {
		t.Errorf("all-NUL data detected as %q", cs)
	}
}

// TestISO8859_1LabelDecodesAsWindows1252 pins the WHATWG label mapping: the
// iso-8859-1/latin1 labels decode through the windows-1252 table, so the
// cp1252-only range 0x80–0x9F yields real characters instead of invisible C1
// control characters (which are invalid XML 1.0 and silently lost in text).
func TestISO8859_1LabelDecodesAsWindows1252(t *testing.T) {
	t.Parallel()

	ed := NewEncodingDetector()
	data := []byte("caf\xe9 \x93quoted\x94 \x80")
	want := "café “quoted” €"
	out, err := ed.ToUTF8(data, "iso-8859-1")
	if err != nil {
		t.Fatalf("ToUTF8 iso-8859-1: %v", err)
	}
	if string(out) != want {
		t.Errorf("ToUTF8 iso-8859-1 = %q, want %q", out, want)
	}
	latin1, err := ed.ToUTF8(data, "latin1")
	if err != nil {
		t.Fatalf("ToUTF8 latin1: %v", err)
	}
	if !bytes.Equal(out, latin1) {
		t.Errorf("latin1 decode differs from iso-8859-1: %q vs %q", latin1, out)
	}
}

// TestExtractCharsetFromBytesRequiresMetaContext was removed: its rows were
// merged into TestExtractCharsetFromBytes.

// TestIsTolerableUTF8 pins both sides of the tolerant-verdict gate: substantial
// valid multi-byte content with rare invalid sequences tolerates, while
// mostly-ASCII legacy documents (cp1252 smart quotes) stay on their correct
// legacy decoders.
func TestIsTolerableUTF8(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{"empty", nil, false},
		{"ascii with few legacy bytes and no multibyte content", []byte("hello \x93world\x94"), false},
		{"cjk with single truncated char", tolerantUTF8Fixture(500), true},
		{"heavy legacy byte soup", bytes.Repeat([]byte{0x93, 0x94}, 500), false},
		// A legitimately encoded U+FFFD (EF BF BD, 3 bytes) is valid multi-byte
		// content, not corruption: utf8.DecodeRune returns (RuneError, 3) for it
		// and only size==1 counts as invalid.
		{"valid encoded replacement chars count as content", append(bytes.Repeat([]byte("你好世界"), 100), bytes.Repeat([]byte("�"), 10)...), true},
	}
	for _, tt := range tests {
		if got := isTolerableUTF8(tt.data); got != tt.want {
			t.Errorf("%s: isTolerableUTF8 = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestDeclaredLegacyCharsetBeatsTolerantUTF8 pins the detection priority on
// the basic pass's non-ASCII-head path: an explicit legacy <meta> declaration
// wins over the tolerant-UTF8 gate, because a mostly-ASCII document with a
// small legacy section can pass the tolerance thresholds by accident and
// would lose its legacy section to a utf-8 verdict. Priority: declaration >
// statistical tolerance > legacy default. The same priority is enforced
// through the smart pass end-to-end by
// TestDeclaredLegacyCharsetHonoredEndToEnd.
func TestDeclaredLegacyCharsetBeatsTolerantUTF8(t *testing.T) {
	t.Parallel()

	// Valid-UTF-8-shaped CJK content (>= 32 bytes of valid multi-byte
	// sequences) with one truncated character, under a gbk declaration — and
	// a non-ASCII byte inside the first 1KB so the pure-ASCII fast path does
	// not shortcut the comparison.
	body := strings.Repeat("你好世界", 500)
	damage := []byte(body)
	for i := 1000; i < len(damage); i++ {
		if damage[i] >= 0x80 {
			damage[i] = ' '
			break
		}
	}
	doc := append([]byte("<html><head><title>标 题</title><meta charset=\"gbk\"></head><body>"), damage...)
	doc = append(doc, []byte("</body></html>")...)
	if utf8.Valid(doc) {
		t.Fatal("fixture is valid UTF-8; damage was not applied")
	}

	if got := NewEncodingDetector().DetectCharsetBasic(doc); got != "gbk" {
		t.Errorf("DetectCharsetBasic = %q, want gbk (declaration must beat the tolerant gate)", got)
	}

	// The same document without a declaration keeps the utf-8 verdict.
	bare := append([]byte("<html><head><title>标 题</title></head><body>"), damage...)
	bare = append(bare, []byte("</body></html>")...)
	if got := NewEncodingDetector().DetectCharsetBasic(bare); got != "utf-8" {
		t.Errorf("DetectCharsetBasic (no declaration) = %q, want utf-8", got)
	}
}

// TestDeclaredLegacyCharsetHonoredEndToEnd pins the priority through the
// PUBLIC API (DetectAndConvertToUTF8StringSafe runs the smart pass, not just
// the basic one): a document declaring a legacy charset whose body is shaped
// like tolerable UTF-8 (pairs legal in both encodings plus two stray invalid
// bytes) must decode by its declaration, because browsers honor <meta>
// declarations over statistical verdicts. The basic-pass-only test
// (TestDeclaredLegacyCharsetBeatsTolerantUTF8) does not cover this path.
func TestDeclaredLegacyCharsetHonoredEndToEnd(t *testing.T) {
	t.Parallel()

	// GBK pairs (lead 0xC2-0xDF, trail 0xA1-0xBF) are simultaneously valid
	// 2-byte UTF-8 sequences; the trailing B0-A1 pair is a valid GBK hanzi
	// but invalid UTF-8, so the whole document reads as "overwhelmingly valid
	// UTF-8 with 2 bad bytes" to the tolerant gate.
	body := make([]byte, 0, 1002)
	for i := 0; i < 500; i++ {
		body = append(body, byte(0xC2+i%30), byte(0xA1+i%31))
	}
	body = append(body, 0x80, 'x', 0x80) // 0x80: unmappable in GBK (FFFD under the declaration, -15), orphan continuation byte under UTF-8 (feeds the tolerant gate)
	doc := append([]byte(`<html><head><meta charset="gbk"><title>标题</title></head><body>`), body...)
	doc = append(doc, []byte("</body></html>")...)
	if utf8.Valid(doc) {
		t.Fatal("fixture is valid UTF-8; the stray pair was not applied")
	}

	out, charset, err := DetectAndConvertToUTF8StringSafe(doc, "")
	if err != nil {
		t.Fatalf("DetectAndConvertToUTF8StringSafe: %v", err)
	}
	if charset != "gbk" {
		t.Errorf("charset = %q, want gbk (declaration must win end-to-end)", charset)
	}
	// The body pairs decode as hanzi under the declaration. (The UTF-8 title
	// bytes mojibake under GBK — that is inherent to the fixture's mixed
	// encoding, not the verdict under test; the contract pinned here is the
	// charset decision itself. The utf-8 mis-verdict this test guards against
	// produced Latin-Extended mojibake of the BODY with a nil error.)
	_ = out
}

// ---- Boundary guards: byte-level scanners, detection fallbacks, scoring ----

// TestEncodingScanGuards drives the byte-level charset scanners across the
// empty and boundary inputs the public detection paths only reach
// incidentally: empty data, whitespace-only and quote-less attribute values,
// and the case-fold search edges.
func TestEncodingScanGuards(t *testing.T) {
	t.Parallel()

	// ("extractCharsetFromBytes empty and declared" was removed: its rows were
	// merged into TestExtractCharsetFromBytes.)

	t.Run("asciiIndexIgnoreCaseBytes", func(t *testing.T) {
		t.Parallel()
		if got := asciiIndexIgnoreCaseBytes([]byte("charset=x"), nil); got != 0 {
			t.Errorf("empty pattern = %d, want 0", got)
		}
		if got := asciiIndexIgnoreCaseBytes([]byte("Hello CHARSET=utf-8"), []byte("charset=")); got != 6 {
			t.Errorf("case-folded hit = %d, want 6", got)
		}
		if got := asciiIndexIgnoreCaseBytes([]byte("ABC"), []byte("Z")); got != -1 {
			t.Errorf("absent = %d, want -1", got)
		}
		if got := asciiIndexIgnoreCaseBytes([]byte("AB"), []byte("ABC")); got != -1 {
			t.Errorf("pattern longer than data = %d, want -1", got)
		}
	})
}

// TestEncodingDetectionFallbackPaths covers the detection fallbacks the happy
// paths skip: forced short-circuit, BOM-less UTF-16 verdicts, the
// low-confidence basic-charset fallback, the windows-1252 prior confidence
// clamp, the non-smart DetectAndConvert branch, sample-bounded scoring, and
// the pure-ASCII tail loop.
func TestEncodingDetectionFallbackPaths(t *testing.T) {
	t.Parallel()

	t.Run("forced encoding short-circuits DetectCharset", func(t *testing.T) {
		t.Parallel()
		ed := &EncodingDetector{ForcedEncoding: "SHIFT_JIS"}
		if got := ed.DetectCharset([]byte("<html></html>")); got != "shift_jis" {
			t.Errorf("forced DetectCharset = %q, want lowercased passthrough shift_jis", got)
		}
	})

	// ("BOM-less UTF-16 via DetectCharsetSmart" was removed: its Confidence==100
	// and Valid assertions moved into TestBOMlessUTF16Detection.)

	t.Run("control-byte soup floors at utf-8 confidence 60", func(t *testing.T) {
		t.Parallel()
		// Pure control bytes with no declaration or BOM: basic detection
		// answers utf-8 and every statistical candidate scores its floor —
		// x/text decoders emit replacement-valid output, so no candidate can
		// drop below ~60 and the sub-50 basic fallback stays unreachable.
		// GBK-style byte soup would NOT do — the CJK double-byte charsets
		// decode almost anything into printable glyphs and win at ~97.
		garbage := bytes.Repeat([]byte{0x01, 0x02, 0x03}, 40)
		match := (&EncodingDetector{}).DetectCharsetSmart(garbage)
		if match.Confidence != 60 {
			t.Errorf("control-soup confidence = %d, want floor 60 (verdict %+v)", match.Confidence, match)
		}
		if !match.Valid {
			t.Errorf("garbage marked valid = false, want true (ASCII control bytes are valid UTF-8) (verdict %+v)", match)
		}
		if match.Charset != "utf-8" {
			t.Errorf("garbage charset = %q, want utf-8 (verdict %+v)", match.Charset, match)
		}
	})

	t.Run("windows-1252 prior confidence clamped at 100", func(t *testing.T) {
		t.Parallel()
		// Latin-1 text that is invalid UTF-8: basic detection defaults to
		// windows-1252 and decodes it cleanly, so the prior boost pushes the
		// confidence past the documented ceiling and must clamp.
		latin1 := []byte("caf\xe9 cr\xe8me br\xfbl\xe9e r\xe9sum\xe9 na\xefve, caf\xe9, cr\xe8me, br\xfbl\xe9e.")
		match := (&EncodingDetector{}).DetectCharsetSmart(latin1)
		if match.Confidence > 100 {
			t.Errorf("windows-1252 confidence = %d, want clamped to 100", match.Confidence)
		}
		if match.Charset != "windows-1252" {
			t.Errorf("latin-1 verdict = %q, want windows-1252", match.Charset)
		}
	})

	t.Run("DetectAndConvert honors smart-detection toggle", func(t *testing.T) {
		t.Parallel()
		doc := []byte(`<html><head><meta charset="iso-8859-2"></head><body><p>Łódź</p></body></html>`)
		smart := &EncodingDetector{}
		plain := &EncodingDetector{}
		plain.EnableSmartDetection = false
		for _, ed := range []*EncodingDetector{smart, plain} {
			converted, charset, err := ed.DetectAndConvert(doc)
			if err != nil {
				t.Fatalf("smart=%v: DetectAndConvert: %v", ed.EnableSmartDetection, err)
			}
			if !utf8.Valid(converted) || !strings.Contains(string(converted), "Łódź") {
				t.Errorf("smart=%v: decoded %q / %q", ed.EnableSmartDetection, charset, converted)
			}
		}
	})

	t.Run("sample cap bounds statistical scoring", func(t *testing.T) {
		t.Parallel()
		ed := &EncodingDetector{}
		ed.SetMaxSampleSize(64)
		doc := bytes.Repeat([]byte("abcdefgh"), 64) // 512 bytes, ASCII tail
		if got := ed.DetectCharset(doc); got != "utf-8" {
			t.Errorf("sampled ASCII verdict = %q, want utf-8", got)
		}
	})

	t.Run("scoreDecodedData penalizes invalid UTF-8 output", func(t *testing.T) {
		t.Parallel()
		ed := &EncodingDetector{}
		base := ed.scoreDecodedData([]byte("plain ascii prose text"), "utf-8")
		penalized := ed.scoreDecodedData([]byte{0xff, 0xfe, 0x00, 0xd8}, "utf-8")
		if penalized >= base {
			t.Errorf("invalid-UTF-8 score %d not below valid score %d", penalized, base)
		}
	})

	t.Run("calculateConfidence clamps and priority bonuses", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name        string
			score, prio int
			want        int
		}{
			{"clamped high", 98, 95, 100},
			{"clamped low", -5, 10, 0},
			{"priority >= 90 bonus", 90, 90, 95},
			{"priority >= 70 bonus", 90, 70, 92},
			{"low priority unchanged", 42, 10, 42},
		}
		for _, tt := range tests {
			if got := calculateConfidence(tt.score, tt.prio); got != tt.want {
				t.Errorf("%s: calculateConfidence(%d, %d) = %d, want %d", tt.name, tt.score, tt.prio, got, tt.want)
			}
		}
	})

	t.Run("isPureASCII byte-tail loop", func(t *testing.T) {
		t.Parallel()
		// 33 bytes: the vectorized 32-byte chunk passes, the tail byte holds
		// the high bit, forcing the per-byte remainder loop to answer.
		withTail := append(bytes.Repeat([]byte{0x01}, 32), 0x80)
		if isPureASCII(withTail) {
			t.Error("high byte in SIMD tail reported as pure ASCII")
		}
		if !isPureASCII(append(bytes.Repeat([]byte{0x01}, 32), 0x7f)) {
			t.Error("printable tail byte misclassified as non-ASCII")
		}
	})
}

// TestDeclaredUTF16WithoutSignatureFallsBackToUTF8 pins the WHATWG prescan
// switch in adoptDeclaredCharset: a <meta charset="utf-16le"> declaration on
// data with no BOM and no NUL-interleave signature must decode as utf-8 —
// honoring the declaration decoded plain ASCII markup into CJK mojibake with
// a nil error (browsers switch utf-16 labels to utf-8 in this exact case).
func TestDeclaredUTF16WithoutSignatureFallsBackToUTF8(t *testing.T) {
	t.Parallel()

	doc := []byte(`<html><head><meta charset="utf-16le"></head><body><p>plain ascii page</p></body></html>`)

	ed := &EncodingDetector{}
	if got := ed.DetectCharset(doc); got != "utf-8" {
		t.Fatalf("basic DetectCharset(declared utf-16le, ASCII data) = %q, want utf-8", got)
	}

	// The production entry point (pooled detector, smart detection on) agrees.
	converted, cs, err := DetectAndConvertToUTF8String(doc, "")
	if err != nil {
		t.Fatalf("DetectAndConvertToUTF8String: %v", err)
	}
	if cs != "utf-8" {
		t.Errorf("production charset = %q, want utf-8", cs)
	}
	if !strings.Contains(converted, "plain ascii page") {
		t.Errorf("decoded text = %q, want the plain ASCII page (no mojibake)", converted)
	}

	// The guard must not overreach: data that DOES carry the NUL-interleave
	// signature still detects as utf-16le.
	var utf16doc []byte
	for _, r := range `<html><head><meta charset="utf-16le"></head><body>plain ascii page</body></html>` {
		utf16doc = append(utf16doc, byte(r), 0x00)
	}
	if got := (&EncodingDetector{}).DetectCharset(utf16doc); got != "utf-16le" {
		t.Errorf("DetectCharset(real UTF-16LE data) = %q, want utf-16le", got)
	}
}
