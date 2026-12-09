package internal

import (
	"context"
	"strings"
	"testing"

	"github.com/cybergodev/html/internal/table"
	stdxhtml "golang.org/x/net/html"
)

func TestGetCellAlign(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		html      string
		wantAlign table.CellAlignment
	}{
		{
			name:      "align attribute left",
			html:      `<table><tr><td align="left">Text</td></tr></table>`,
			wantAlign: table.AlignLeft,
		},
		{
			name:      "align attribute center",
			html:      `<table><tr><td align="center">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			name:      "align attribute right",
			html:      `<table><tr><td align="right">Text</td></tr></table>`,
			wantAlign: table.AlignRight,
		},
		{
			name:      "align attribute justify",
			html:      `<table><tr><td align="justify">Text</td></tr></table>`,
			wantAlign: table.AlignJustify,
		},
		{
			name:      "style attribute text-align",
			html:      `<table><tr><td style="text-align:center">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			name:      "style with colon space",
			html:      `<table><tr><td style="text-align: center">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			// "!important" is a priority marker, not part of the value; both
			// spellings must keep the alignment (the spaceless form used to
			// miss because '!' is not a CSS boundary character).
			name:      "style with !important",
			html:      `<table><tr><td style="text-align:center !important">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			name:      "style with spaceless !important",
			html:      `<table><tr><td style="text-align:center!important">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			name:      "align takes precedence over style",
			html:      `<table><tr><td align="left" style="text-align:center">Text</td></tr></table>`,
			wantAlign: table.AlignLeft,
		},
		{
			name:      "no alignment specified",
			html:      `<table><tr><td>Text</td></tr></table>`,
			wantAlign: table.AlignDefault,
		},
		{
			name:      "uppercase style",
			html:      `<table><tr><td style="TEXT-ALIGN:CENTER">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			// CSS cascade: the last text-align declaration wins.
			name:      "duplicate declaration last wins",
			html:      `<table><tr><td style="text-align:left; text-align:center">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			// An unrecognized last value ("inherit") must not shadow an
			// earlier recognized alignment — the first-match form of the
			// matcher returned AlignDefault here.
			name:      "unrecognized last value skipped",
			html:      `<table><tr><td style="text-align:inherit; text-align:center">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
		{
			// ...but a recognized value followed only by unrecognized ones
			// resolves to that recognized value.
			name:      "recognized before unrecognized",
			html:      `<table><tr><td style="text-align:center; text-align:inherit">Text</td></tr></table>`,
			wantAlign: table.AlignCenter,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := stdxhtml.Parse(strings.NewReader(tt.html))
			var td *stdxhtml.Node
			WalkNodes(doc, func(n *stdxhtml.Node) bool {
				if n.Type == stdxhtml.ElementNode && n.Data == "td" {
					td = n
					return false
				}
				return true
			})

			if td == nil {
				t.Fatal("Could not find td element")
			}

			result := getCellAlign(td)
			if result != tt.wantAlign {
				t.Errorf("getCellAlign() = %v, want %v", result, tt.wantAlign)
			}
		})
	}
}

func TestGetColSpan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		html     string
		wantSpan int
	}{
		{
			name:     "default colspan",
			html:     `<table><tr><td>Text</td></tr></table>`,
			wantSpan: 1,
		},
		{
			name:     "colspan 2",
			html:     `<table><tr><td colspan="2">Text</td></tr></table>`,
			wantSpan: 2,
		},
		{
			name:     "colspan 5",
			html:     `<table><tr><td colspan="5">Text</td></tr></table>`,
			wantSpan: 5,
		},
		{
			name:     "invalid colspan defaults to 1",
			html:     `<table><tr><td colspan="0">Text</td></tr></table>`,
			wantSpan: 1,
		},
		{
			name:     "negative colspan defaults to 1",
			html:     `<table><tr><td colspan="-1">Text</td></tr></table>`,
			wantSpan: 1,
		},
		{
			name:     "non-numeric colspan defaults to 1",
			html:     `<table><tr><td colspan="abc">Text</td></tr></table>`,
			wantSpan: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := stdxhtml.Parse(strings.NewReader(tt.html))
			var td *stdxhtml.Node
			WalkNodes(doc, func(n *stdxhtml.Node) bool {
				if n.Type == stdxhtml.ElementNode && n.Data == "td" {
					td = n
					return false
				}
				return true
			})

			if td == nil {
				t.Fatal("Could not find td element")
			}

			result := getColSpan(td)
			if result != tt.wantSpan {
				t.Errorf("getColSpan() = %d, want %d", result, tt.wantSpan)
			}
		})
	}
}

func TestGetRowSpan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		html     string
		wantSpan int
	}{
		{
			name:     "default rowspan",
			html:     `<table><tr><td>Text</td></tr></table>`,
			wantSpan: 1,
		},
		{
			name:     "rowspan 2",
			html:     `<table><tr><td rowspan="2">Text</td></tr></table>`,
			wantSpan: 2,
		},
		{
			name:     "rowspan 3",
			html:     `<table><tr><td rowspan="3">Text</td></tr></table>`,
			wantSpan: 3,
		},
		{
			name:     "invalid rowspan defaults to 1",
			html:     `<table><tr><td rowspan="0">Text</td></tr></table>`,
			wantSpan: 1,
		},
		{
			name:     "non-numeric rowspan defaults to 1",
			html:     `<table><tr><td rowspan="abc">Text</td></tr></table>`,
			wantSpan: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := stdxhtml.Parse(strings.NewReader(tt.html))
			var td *stdxhtml.Node
			WalkNodes(doc, func(n *stdxhtml.Node) bool {
				if n.Type == stdxhtml.ElementNode && n.Data == "td" {
					td = n
					return false
				}
				return true
			})

			if td == nil {
				t.Fatal("Could not find td element")
			}

			result := getRowSpan(td)
			if result != tt.wantSpan {
				t.Errorf("getRowSpan() = %d, want %d", result, tt.wantSpan)
			}
		})
	}
}

// TestGetCellSpan covers getCellSpan's nil-node, clamp, and absent-attribute
// branches directly. getColSpan and getRowSpan share it, and the ordinary
// attribute-value branches are covered by their table-driven tests above.
func TestGetCellSpan(t *testing.T) {
	t.Parallel()

	if got := getCellSpan(nil, "colspan"); got != 1 {
		t.Errorf("getCellSpan(nil) = %d, want 1", got)
	}

	doc, _ := stdxhtml.Parse(strings.NewReader(`<table><tr><td colspan="2000" rowspan="1500">x</td></tr></table>`))
	var td *stdxhtml.Node
	WalkNodes(doc, func(n *stdxhtml.Node) bool {
		if n.Type == stdxhtml.ElementNode && n.Data == "td" {
			td = n
			return false
		}
		return true
	})
	if td == nil {
		t.Fatal("td not found")
	}
	if got := getCellSpan(td, "colspan"); got != maxCellSpan {
		t.Errorf("getCellSpan(colspan=2000) = %d, want clamp %d", got, maxCellSpan)
	}
	if got := getCellSpan(td, "rowspan"); got != maxCellSpan {
		t.Errorf("getCellSpan(rowspan=1500) = %d, want clamp %d", got, maxCellSpan)
	}
	if got := getCellSpan(td, "data-x"); got != 1 {
		t.Errorf("getCellSpan(absent attr) = %d, want 1", got)
	}
}

// TestCSSDeclarationValue pins the shared style-attribute matcher behind
// getCellAlign, getCellWidth, extractPaddingLeft, and the sanitizer's
// dangerous-property check: ASCII-case-insensitive property name at a name
// boundary, CSS whitespace before the colon, "!important" stripped from the
// value.
func TestCSSDeclarationValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		style string
		prop  string
		want  string
		ok    bool
	}{
		{"plain match", "width:100px", "width", "100px", true},
		{"case-folded name", "WIDTH:100px", "width", "100px", true},
		{"whitespace around colon", "width : 100px", "width", "100px", true},
		{"whitespace after colon", "width:\n\t100px", "width", "100px", true},
		{"important stripped with space", "width:100px !important", "width", "100px", true},
		{"important stripped without space", "width:100px!important", "width", "100px", true},
		{"value cut at semicolon", "color:red;width:100px;height:2px", "width", "100px", true},
		{"rejected inside border-width", "border-width:3px", "width", "", false},
		{"rejected inside max-width", "max-width:3px", "width", "", false},
		{"value preserved as written", "text-align:Center", "text-align", "Center", true},
		{"empty value", "width:;", "width", "", false},
		{"absent property", "height:50px", "width", "", false},
		{"prop longer than style", "w", "width", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := cssDeclarationValue(tt.style, tt.prop)
			if got != tt.want || ok != tt.ok {
				t.Errorf("cssDeclarationValue(%q, %q) = (%q, %v), want (%q, %v)",
					tt.style, tt.prop, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestGetCellWidth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		html    string
		want    string
		wantNil bool
	}{
		{
			name:    "width attribute pixels",
			html:    `<table><tr><td width="100">Text</td></tr></table>`,
			want:    "100",
			wantNil: false,
		},
		{
			name:    "width attribute percent",
			html:    `<table><tr><td width="50%">Text</td></tr></table>`,
			want:    "50%",
			wantNil: false,
		},
		{
			name:    "style width pixels",
			html:    `<table><tr><td style="width:200px">Text</td></tr></table>`,
			want:    "200px",
			wantNil: false,
		},
		{
			name:    "style width percent",
			html:    `<table><tr><td style="width:25%">Text</td></tr></table>`,
			want:    "25%",
			wantNil: false,
		},
		{
			name:    "width attribute zero returns empty",
			html:    `<table><tr><td width="0">Text</td></tr></table>`,
			want:    "",
			wantNil: true,
		},
		{
			name:    "no width specified",
			html:    `<table><tr><td>Text</td></tr></table>`,
			want:    "",
			wantNil: true,
		},
		{
			name:    "width attribute takes precedence",
			html:    `<table><tr><td width="100" style="width:200px">Text</td></tr></table>`,
			want:    "100",
			wantNil: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, _ := stdxhtml.Parse(strings.NewReader(tt.html))
			var td *stdxhtml.Node
			WalkNodes(doc, func(n *stdxhtml.Node) bool {
				if n.Type == stdxhtml.ElementNode && n.Data == "td" {
					td = n
					return false
				}
				return true
			})

			if td == nil {
				t.Fatal("Could not find td element")
			}

			result := getCellWidth(td)
			if result != tt.want {
				t.Errorf("getCellWidth() = %q, want %q", result, tt.want)
			}
		})
	}
}

func TestCellAlignmentConstantsUnique(t *testing.T) {
	t.Parallel()

	// All exported CellAlignment constants must be distinct so table renderers
	// can dispatch on the value unambiguously.
	aligns := []table.CellAlignment{
		table.AlignLeft,
		table.AlignCenter,
		table.AlignRight,
		table.AlignJustify,
		table.AlignDefault,
	}
	seen := make(map[table.CellAlignment]bool, len(aligns))
	for _, a := range aligns {
		if seen[a] {
			t.Errorf("CellAlignment value %d is not unique among constants", a)
		}
		seen[a] = true
	}
}

// ============================================================================
// TABLE COLUMN WIDTH TESTS
// ============================================================================

func TestTableStructureRowDetection(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name         string
		html         string
		expectedRows int
		description  string
	}{
		{
			name: "normal data rows",
			html: `
				<table>
					<tr><td>Data 1</td><td>Data 2</td></tr>
					<tr><td>Data 3</td><td>Data 4</td></tr>
				</table>
			`,
			expectedRows: 2,
			description:  "All rows are data rows",
		},
		{
			name: "structure row with widths",
			html: `
				<table>
					<tr><td width="100px"></td><td width="200px"></td></tr>
					<tr><td>Data 1</td><td>Data 2</td></tr>
				</table>
			`,
			expectedRows: 1, // Only data row (structure row excluded)
			description:  "Structure row excluded from Markdown output",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := stdxhtml.Parse(strings.NewReader(tc.html))
			if err != nil {
				t.Fatalf("Failed to parse HTML: %v", err)
			}

			tableNode := FindElementByTag(doc, "table")
			if tableNode == nil {
				t.Fatal("Table not found")
			}

			// Use the public API to extract table content
			tb := table.NewTrackedBuilder()
			ExtractTextWithStructureAndImages(context.Background(), tableNode, tb, nil, nil, "markdown")

			// Count rows by counting lines with | characters
			result := tb.String()
			lines := strings.Split(strings.TrimSpace(result), "\n")
			// isBlankPipeRow detects a row whose cells are all empty (only pipes
			// and whitespace), e.g. the synthesized header row emitted for
			// headerless tables. Such rows are not data rows and must not be
			// counted as such.
			isBlankPipeRow := func(line string) bool {
				if !strings.Contains(line, "|") {
					return false
				}
				return strings.Trim(line, "| \t") == ""
			}
			dataRowCount := 0
			for _, line := range lines {
				if isBlankPipeRow(line) {
					continue
				}
				if strings.Contains(line, "|") && !strings.Contains(line, "| ---") && !strings.Contains(line, "|:--") && !strings.Contains(line, "|---:") {
					dataRowCount++
				}
			}

			if dataRowCount != tc.expectedRows {
				t.Errorf("%s: extracted %d data rows, want %d", tc.description, dataRowCount, tc.expectedRows)
			}
		})
	}
}

func TestTableCellWidthParsing(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name          string
		html          string
		expectedWidth string
	}{
		{
			name:          "pixel width",
			html:          `<table><tr><td width="100px">Cell</td></tr></table>`,
			expectedWidth: "100px",
		},
		{
			name:          "percentage width",
			html:          `<table><tr><td width="50%">Cell</td></tr></table>`,
			expectedWidth: "50%",
		},
		{
			name:          "width in style attribute",
			html:          `<table><tr><td style="width: 200px">Cell</td></tr></table>`,
			expectedWidth: "200px",
		},
		{
			name:          "no width",
			html:          `<table><tr><td>Cell</td></tr></table>`,
			expectedWidth: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := stdxhtml.Parse(strings.NewReader(tc.html))
			if err != nil {
				t.Fatalf("Failed to parse HTML: %v", err)
			}

			// Find the td element
			var td *stdxhtml.Node
			WalkNodes(doc, func(n *stdxhtml.Node) bool {
				if n.Type == stdxhtml.ElementNode && n.Data == "td" {
					td = n
					return false // Stop after finding first TD
				}
				return true
			})

			if td == nil {
				t.Fatal("TD element not found")
			}

			width := getCellWidth(td)
			if width != tc.expectedWidth {
				t.Errorf("getCellWidth() = %q, want %q", width, tc.expectedWidth)
			}
		})
	}
}

func TestTableColspanExpansion(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name            string
		html            string
		expectedContent string
		description     string
	}{
		{
			name: "single colspan",
			html: `
				<table>
					<tr><td colspan="2">Spans 2</td><td>Normal</td></tr>
				</table>
			`,
			expectedContent: "Spans 2",
			description:     "Colspan content is preserved",
		},
		{
			name: "multiple colspan",
			html: `
				<table>
					<tr><td colspan="3">Spans 3</td></tr>
				</table>
			`,
			expectedContent: "Spans 3",
			description:     "Multiple colspan content is preserved",
		},
		{
			name: "no colspan",
			html: `
				<table>
					<tr><td>A</td><td>B</td><td>C</td></tr>
				</table>
			`,
			expectedContent: "A",
			description:     "All cells are normal",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := stdxhtml.Parse(strings.NewReader(tc.html))
			if err != nil {
				t.Fatalf("Failed to parse HTML: %v", err)
			}

			tableNode := FindElementByTag(doc, "table")
			if tableNode == nil {
				t.Fatal("Table not found")
			}

			// Use the public API to extract table content
			tb := table.NewTrackedBuilder()
			ExtractTextWithStructureAndImages(context.Background(), tableNode, tb, nil, nil, "markdown")

			// Verify the expected content is in the output
			result := tb.String()
			if !strings.Contains(result, tc.expectedContent) {
				t.Errorf("%s: expected content %q not found in output %q", tc.description, tc.expectedContent, result)
			}
		})
	}
}

// TestHTMLCellAccessorNilGuards pins the nil-node branches of every
// htmlCellAccessor method (internal/table.go).
func TestHTMLCellAccessorNilGuards(t *testing.T) {
	t.Parallel()

	a := &htmlCellAccessor{}
	if got := a.GetAlignment(nil); got != table.AlignDefault {
		t.Errorf("GetAlignment(nil) = %v, want AlignDefault", got)
	}
	if got := a.GetColSpan(nil); got != 1 {
		t.Errorf("GetColSpan(nil) = %d, want 1", got)
	}
	if got := a.GetRowSpan(nil); got != 1 {
		t.Errorf("GetRowSpan(nil) = %d, want 1", got)
	}
	if got := a.GetWidth(nil); got != "" {
		t.Errorf("GetWidth(nil) = %q, want empty", got)
	}
	if got := a.GetTextContent(nil); got != "" {
		t.Errorf("GetTextContent(nil) = %q, want empty", got)
	}
}

// TestCSSDeclarationValueMalformedDecl pins the name-boundary matcher's
// malformed-declaration handling: a property name followed by whitespace or
// end-of-string instead of ':' must not yield a value, and the lookup must
// not treat a longer property's suffix as a match.
func TestCSSDeclarationValueMalformedDecl(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		style string
		prop  string
		want  bool
	}{
		{"space instead of colon", "width 100px", "width", false},
		{"property at end without colon", "width", "width", false},
		{"prefix of longer name rejected", "border-width: 2px", "width", false},
		{"suffix match with own colon", "border-width: 2px; width: 5px", "width", true},
	}
	for _, tt := range tests {
		_, ok := cssDeclarationValue(tt.style, tt.prop)
		if ok != tt.want {
			t.Errorf("%s: cssDeclarationValue(%q, %q) ok = %v, want %v", tt.name, tt.style, tt.prop, ok, tt.want)
		}
	}
}
