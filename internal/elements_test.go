package internal

// elements_test.go — unit tests for the element-classification helpers in
// elements.go (hasPresentationalRole, hasPrimaryContentClassToken,
// insidePrimaryContent). These back the P0-2 landmark rule ("header/footer/
// aside are page chrome only outside a primary-content container"); the
// end-to-end behavior is pinned by the root package's article_test.go, and
// these direct tests keep every token/role branch observable on its own.

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// parseElement parses markup and returns the first element carrying the given
// class, so each case can address the node it is about.
func parseElement(t *testing.T, markup, class string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil || n == nil {
			return
		}
		if n.Type == html.ElementNode {
			for _, attr := range n.Attr {
				if attr.Key == "class" && attr.Val == class {
					found = n
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if found == nil {
		t.Fatalf("no element with class %q in markup", class)
	}
	return found
}

func TestHasPresentationalRole(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		markup string
		want   bool
	}{
		{"role presentation", `<table role="presentation"><tr><td>x</td></tr></table>`, true},
		{"role none", `<table role="none"><tr><td>x</td></tr></table>`, true},
		{"role case and spaces normalized", `<table role=" Presentation "><tr><td>x</td></tr></table>`, true},
		{"role uppercase", `<table role="PRESENTATION"><tr><td>x</td></tr></table>`, true},
		{"role padded none", `<table role="  None  "><tr><td>x</td></tr></table>`, true},
		{"role among other attributes", `<table id="t" class="w" role="presentation"><tr><td>x</td></tr></table>`, true},
		{"other role", `<table role="grid"><tr><td>x</td></tr></table>`, false},
		{"no role attribute", `<table><tr><td>x</td></tr></table>`, false},
		{"other attributes but no role", `<table id="t" class="w"><tr><td>x</td></tr></table>`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc, err := html.Parse(strings.NewReader(tt.markup))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			var table *html.Node
			WalkNodes(doc, func(n *html.Node) bool {
				if table == nil && n.Type == html.ElementNode && n.Data == "table" {
					table = n
				}
				return true
			})
			if table == nil {
				t.Fatal("no <table> in markup")
			}
			if got := hasPresentationalRole(table); got != tt.want {
				t.Errorf("hasPresentationalRole(%s) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestHasPrimaryContentClassToken(t *testing.T) {
	t.Parallel()

	t.Run("positive tokens match word-bounded", func(t *testing.T) {
		t.Parallel()
		for _, class := range []string{"article", "post-body", "story", "entry-content", "body", "main-view"} {
			n := parseElement(t, `<div class="`+class+`"><p>x</p></div>`, class)
			if !hasPrimaryContentClassToken(n) {
				t.Errorf("class %q should be a primary-content token", class)
			}
		}
	})

	t.Run("non-tokens rejected", func(t *testing.T) {
		t.Parallel()
		for _, class := range []string{"page-content", "articleX", " Xarticle", "blog-nav", "layout"} {
			n := parseElement(t, `<div class="`+class+`"><p>x</p></div>`, class)
			if hasPrimaryContentClassToken(n) {
				t.Errorf("class %q must not be a primary-content token", class)
			}
		}
	})

	t.Run("ASCII case variants fold at dispatch", func(t *testing.T) {
		t.Parallel()
		for _, class := range []string{"ARTICLE", "Post-Body", "MAIN", "Story", "Entry", "BODY"} {
			n := parseElement(t, `<div class="`+class+`"><p>x</p></div>`, class)
			if !hasPrimaryContentClassToken(n) {
				t.Errorf("class %q should fold to a primary-content token", class)
			}
		}
	})

	t.Run("non-ASCII values restart on the lowered scan", func(t *testing.T) {
		t.Parallel()
		// Any non-ASCII byte aborts the fold dispatch and restarts the exact
		// word-bounded scan on strings.ToLower(val) — ToLower can change byte
		// counts (İstanbul lowers to two runes), so only the lowered string's
		// positions are trustworthy there.
		for _, class := range []string{"статья-article", "main-Содержимое", "İstanbul-main", "post-日本語"} {
			n := parseElement(t, `<div class="`+class+`"><p>x</p></div>`, class)
			if !hasPrimaryContentClassToken(n) {
				t.Errorf("non-ASCII class %q should still match its primary-content token after lowering", class)
			}
		}
		for _, class := range []string{"ＭＡＩＮ-ＬＯＯＫＡＬＩＫＥ", "Навигация"} {
			n := parseElement(t, `<div class="`+class+`"><p>x</p></div>`, class)
			if hasPrimaryContentClassToken(n) {
				t.Errorf("non-ASCII class %q must not count as a primary-content token", class)
			}
		}
	})

	t.Run("id attribute counts too", func(t *testing.T) {
		t.Parallel()
		doc, err := html.Parse(strings.NewReader(`<div id="main-post"><p>x</p></div>`))
		if err != nil {
			t.Fatal(err)
		}
		var div *html.Node
		WalkNodes(doc, func(n *html.Node) bool {
			if n.Type == html.ElementNode && n.Data == "div" {
				div = n
			}
			return true
		})
		if !hasPrimaryContentClassToken(div) {
			t.Error("id with a primary-content token must count as a content wrapper")
		}
	})

	t.Run("nil and non-element nodes", func(t *testing.T) {
		t.Parallel()
		if hasPrimaryContentClassToken(nil) {
			t.Error("nil node must be false")
		}
		text := &html.Node{Type: html.TextNode, Data: "article"}
		if hasPrimaryContentClassToken(text) {
			t.Error("text node must be false")
		}
	})
}

func TestInsidePrimaryContent(t *testing.T) {
	t.Parallel()

	t.Run("footer inside positive-token wrapper", func(t *testing.T) {
		t.Parallel()
		n := parseElement(t, `<div class="entry"><p>a</p><footer class="foot"><p>b</p></footer></div>`, "foot")
		if !insidePrimaryContent(n) {
			t.Error("footer inside a primary-content wrapper must be inside primary content")
		}
	})

	t.Run("footer inside semantic article", func(t *testing.T) {
		t.Parallel()
		n := parseElement(t, `<article><p>a</p><footer class="foot"><p>b</p></footer></article>`, "foot")
		if !insidePrimaryContent(n) {
			t.Error("footer inside <article> must be inside primary content")
		}
	})

	t.Run("bare footer at page level", func(t *testing.T) {
		t.Parallel()
		n := parseElement(t, `<body><p>a</p><footer class="foot"><p>b</p></footer></body>`, "foot")
		if insidePrimaryContent(n) {
			t.Error("page-level footer must not be inside primary content")
		}
	})

	t.Run("landmark between node and wrapper stops the walk", func(t *testing.T) {
		t.Parallel()
		// The soft landmark (<header>) sits BETWEEN the footer and the
		// positive-token wrapper, so the upward walk hits the landmark first
		// and must stop: the wrapper above it is page chrome territory.
		n := parseElement(t, `<div class="entry"><header class="page-head"><footer class="foot"><p>b</p></footer></header></div>`, "foot")
		if insidePrimaryContent(n) {
			t.Error("walk continued past a soft landmark to the wrapper above it")
		}
	})
}

// ---- Direct guards: namespace/block predicates and hidden-policy edges ----

// TestElementPredicateDirectGuards drives the element-classification
// predicates' nil guards and the branch edges the parsed-document paths
// cannot produce: custom-tag namespace handling, multi-line block rules,
// structured-data tags, and the responsive-suffix/hidden-element boundaries.
// Each fixture element carries a class="t" marker so the shared parseElement
// helper addresses the node under test directly.
func TestElementPredicateDirectGuards(t *testing.T) {
	t.Parallel()

	t.Run("ShouldTreatNamespaceTagAsInline content rules", func(t *testing.T) {
		t.Parallel()
		if ShouldTreatNamespaceTagAsInline(nil) {
			t.Error("nil node reported inline")
		}

		tests := []struct {
			name   string
			markup string
			want   bool
		}{
			// Rule 1: element children are never inline (highest priority).
			{"element children block inline", `<zz:wrap class="t"><b>x</b></zz:wrap>`, false},
			// Rule: multi-line content is never inline.
			{"multi-line content not inline", "<zz:custom class=\"t\">line1\nline2</zz:custom>", false},
			// Rule: multiple text nodes are never inline (comment nodes split
			// the text without becoming element children).
			{"multiple text nodes not inline", `<zz:custom class="t">a<!--c-->b</zz:custom>`, false},
			// Rule: content over 50 bytes is never inline (known prefix, too).
			{"long content not inline", `<ix:nonNumeric class="t">` + strings.Repeat("A", 51) + `</ix:nonNumeric>`, false},
			// Rule 2: an inline parent makes even an unknown-prefix tag inline.
			{"inline parent forces inline", `<span><zz:custom class="t">x</zz:custom></span>`, true},
			// Rule 3: a known inline namespace prefix is inline by default.
			{"known inline prefix inline", `<ix:fact class="t">42</ix:fact>`, true},
			// Unknown prefix, single short text node, no inline parent.
			{"unknown prefix with short text not inline", `<zz:custom class="t">x</zz:custom>`, false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				n := parseElement(t, tt.markup, "t")
				if got := ShouldTreatNamespaceTagAsInline(n); got != tt.want {
					t.Errorf("ShouldTreatNamespaceTagAsInline = %v, want %v (%s)", got, tt.want, tt.markup)
				}
			})
		}
	})

	t.Run("ShouldTreatAsBlockElement guards and rules", func(t *testing.T) {
		t.Parallel()
		if ShouldTreatAsBlockElement(nil) {
			t.Error("nil node reported block")
		}

		tests := []struct {
			name   string
			markup string
			want   bool
		}{
			// Known inline elements are never block, whatever their content.
			{"inline element with long text not block", `<font class="t">` + strings.Repeat("A", 60) + `</font>`, false},
			// Namespace tags delegate to ShouldTreatNamespaceTagAsInline.
			{"known-inline namespace short text not block", `<ix:nonNumeric class="t">42</ix:nonNumeric>`, false},
			{"namespace long content is block", `<ix:nonNumeric class="t">` + strings.Repeat("A", 51) + `</ix:nonNumeric>`, true},
			{"namespace multi-line content is block", "<ix:header class=\"t\">\nline1\nline2\n</ix:header>", true},
			// Rule 1: element children make a container block-level.
			{"element children are block", `<custom class="t"><b>x</b></custom>`, true},
			// Rule 2: substantial text in a non-inline unknown tag is block.
			{"long text in unknown tag is block", `<customfield class="t">` + strings.Repeat("A", 60) + `</customfield>`, true},
			// Rule 3: newlines inside meaningful text make it block.
			{"multi-line text in unknown tag is block", "<customfield class=\"t\">line1\nline2</customfield>", true},
			// Rule 4: structured-data-shaped tag names are block.
			{"structured data tag name is block", `<acceptance-datetime class="t">x</acceptance-datetime>`, true},
			// Rule 5: children of structured data tags are block.
			{"child of structured data tag is block", `<sec-document><custom class="t">x</custom></sec-document>`, true},
			// Nothing fires: short single-line unknown tag outside structured context.
			{"plain short unknown tag not block", `<custom class="t">x</custom>`, false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				n := parseElement(t, tt.markup, "t")
				if got := ShouldTreatAsBlockElement(n); got != tt.want {
					t.Errorf("ShouldTreatAsBlockElement = %v, want %v (%s)", got, tt.want, tt.markup)
				}
			})
		}
	})

	t.Run("isStructuredDataTag boundaries", func(t *testing.T) {
		t.Parallel()
		// Heuristic: hyphen/underscore or a name longer than 8 bytes reads as
		// a structured-data field; short plain tags do not.
		for _, tag := range []string{"", "p", "div", "script"} {
			if isStructuredDataTag(tag) {
				t.Errorf("isStructuredDataTag(%q) = true, want false", tag)
			}
		}
		for _, tag := range []string{"ix:non-numeric", "data_table", "longtagname"} {
			if !isStructuredDataTag(tag) {
				t.Errorf("isStructuredDataTag(%q) = false, want true", tag)
			}
		}
	})

	t.Run("responsive-hidden suffix boundary", func(t *testing.T) {
		t.Parallel()
		// "hidden" with no responsive suffix left to match is the boundary
		// the suffix scanner must decline.
		if isResponsiveHiddenSuffix("hidden", len("hidden")) {
			t.Error("bare hidden token treated as responsive-suffixed")
		}
		if hasBreakpointDisplayClass("xl:hidden") != hasBreakpointDisplayClass("hidden") {
			t.Error("breakpoint-prefixed and bare hidden disagree unexpectedly")
		}
	})

	t.Run("isHiddenElement nil guard", func(t *testing.T) {
		t.Parallel()
		if isHiddenElement(nil, func(string) bool { return true }) {
			t.Error("nil node reported hidden")
		}
	})

}
