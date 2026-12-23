package internal

// testhelpers_test.go — test-only entry points, shared parse/fixture helpers
// and the shared audit-recorder stub. The entry points used to live in
// production files.
//
// These functions had zero production callers: they existed so tests could
// exercise an unexported stage in isolation. Keeping them in the shipped
// package meant the module carried scaffolding (and its godoc) as if it were
// API. They are defined here instead, so the test coverage they support stays
// identical while production code carries only what it calls.
//
// Every entry-point helper is a thin wrapper over the real production path;
// none adds behavior, so a test that passes here passes against the
// production code.

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// CleanText is CleanTextBytes over a string. Production reaches CleanTextBytes
// directly with the builder's byte buffer, so the string form is test-only.
func CleanText(text string) string {
	return CleanTextBytes([]byte(text))
}

// ScoreContentNode exposes DefaultScorer.Score through the shared default
// scorer.
func ScoreContentNode(node *html.Node) int {
	return getDefaultScorer().Score(node)
}

// ScoreAttributes exposes DefaultScorer.scoreAttributes through the shared
// default scorer.
func ScoreAttributes(n *html.Node) int {
	return getDefaultScorer().scoreAttributes(n)
}

// MatchesPattern reports whether value contains any pattern with word
// boundaries.
func MatchesPattern(value string, patterns map[string]bool) bool {
	for pattern := range patterns {
		if hasWordBoundary(value, pattern) {
			return true
		}
	}
	return false
}

// CalculateContentDensity returns the text-to-tag ratio of a subtree.
func CalculateContentDensity(n *html.Node) float64 {
	if n == nil {
		return 0
	}
	return calculateDensityFromMetrics(collectContentMetrics(n))
}

// CountTags counts all element nodes in the subtree.
func CountTags(n *html.Node) int {
	count := 0
	WalkNodes(n, func(node *html.Node) bool {
		if node.Type == html.ElementNode {
			count++
		}
		return true
	})
	return count
}

// CountDescendantElements counts DESCENDANT elements of the given tag at any
// depth below n (n itself excluded).
func CountDescendantElements(n *html.Node, tag string) int {
	count := 0
	WalkNodes(n, func(node *html.Node) bool {
		if node != n && node.Type == html.ElementNode && node.Data == tag {
			count++
		}
		return true
	})
	return count
}

// SanitizeHTML sanitizes an HTML string and returns the rendered body content.
func SanitizeHTML(htmlContent string) string {
	return SanitizeHTMLWithAudit(htmlContent, NoOpAuditRecorder{})
}

// SanitizeHTMLWithAudit sanitizes an HTML string and records security events.
//
// Production sanitizes the already-parsed tree in place (SanitizeDOM), so the
// render/re-parse round trip here is test-only: it lets a test assert on the
// sanitized markup as a string. The sanitize pass runs with the Extract-path
// semantics (no button unwrap) via sanitizeNodeWithAuditMode; production goes
// through SanitizeDOM / SanitizeDOMReader.
func SanitizeHTMLWithAudit(htmlContent string, audit AuditRecorder) string {
	if htmlContent == "" {
		return ""
	}

	doc, err := html.Parse(strings.NewReader(htmlContent))
	if err != nil {
		return ""
	}

	sanitizeNodeWithAuditMode(doc, audit, false)

	body := findBodyElement(doc)
	if body == nil {
		return ""
	}

	var buf bytes.Buffer

	for child := body.FirstChild; child != nil; child = child.NextSibling {
		if err := html.Render(&buf, child); err != nil {
			continue
		}
	}

	return buf.String()
}

// findBodyElement locates the body element in a parsed HTML document.
// html.Parse nests <body> under <html>, so it is a grandchild of the document
// node; FindElementByTag descends to find it. Non-document input yields nil.
func findBodyElement(doc *html.Node) *html.Node {
	if doc.Type != html.DocumentNode {
		return nil
	}
	return FindElementByTag(doc, "body")
}

// ---------------------------------------------------------------------------
// Shared parse helpers
// ---------------------------------------------------------------------------

// parseHTML parses an HTML string into a DOM tree, returning the parse error
// to callers that handle it themselves.
func parseHTML(htmlStr string) (*html.Node, error) {
	return html.Parse(strings.NewReader(htmlStr))
}

// mustParseHTML parses an HTML string into a DOM tree and fails the test on a
// parse error.
func mustParseHTML(t *testing.T, content string) *html.Node {
	t.Helper()
	doc, err := parseHTML(content)
	if err != nil {
		t.Fatalf("failed to parse HTML: %v", err)
	}
	return doc
}

// ---------------------------------------------------------------------------
// Shared fixtures
// ---------------------------------------------------------------------------

// secDocumentFixture is a minimal SEC-form document: uppercase custom tags
// (SEC-DOCUMENT/SEC-HEADER/DOCUMENT/TYPE/…) around a lowercase XML payload.
// Shared by the structure test and the extraction benchmark so the two always
// exercise the same input.
const secDocumentFixture = `<SEC-DOCUMENT>0002022111-26-000002.txt : 20260130
<SEC-HEADER>0002022111-26-000002.hdr.sgml : 20260130
<ACCEPTANCE-DATETIME>20260130180232
ACCESSION NUMBER:		0002022111-26-000002
CONFORMED SUBMISSION TYPE:	4
PUBLIC DOCUMENT COUNT:		1
</SEC-HEADER>
<DOCUMENT>
<TYPE>4
<SEQUENCE>1
<FILENAME>wk-form4_1769814146.xml
<DESCRIPTION>FORM 4
<TEXT>
<ownershipDocument>
    <schemaVersion>X0508</schemaVersion>
    <documentType>4</documentType>
    <periodOfReport>2026-01-29</periodOfReport>
    <issuer>
        <issuerCik>0001463101</issuerCik>
        <issuerName>Enphase Energy, Inc.</issuerName>
        <issuerTradingSymbol>ENPH</issuerTradingSymbol>
    </issuer>
</ownershipDocument>
</TEXT>
</DOCUMENT>
</SEC-DOCUMENT>`

// ---------------------------------------------------------------------------
// Shared audit-recorder stub
// ---------------------------------------------------------------------------

// auditCapture is a configurable AuditRecorder stub for sanitizer tests: it
// counts every hook and records the tag/attr/URL payloads, so a test can
// assert both that a block happened and exactly what was reported.
type auditCapture struct {
	blockedTags    []string
	blockedAttrs   []string
	blockedURLs    []string
	blockedReasons []string
}

// Compile-time check that auditCapture satisfies the recorder interface.
var _ AuditRecorder = (*auditCapture)(nil)

func (a *auditCapture) RecordBlockedTag(tag string) { a.blockedTags = append(a.blockedTags, tag) }
func (a *auditCapture) RecordBlockedAttr(key, value string) {
	a.blockedAttrs = append(a.blockedAttrs, key+"="+value)
}
func (a *auditCapture) RecordBlockedURL(url, reason string) {
	a.blockedURLs = append(a.blockedURLs, url)
	a.blockedReasons = append(a.blockedReasons, reason)
}
