package internal

import (
	"strconv"
	"strings"

	"github.com/cybergodev/html/internal/table"
	"golang.org/x/net/html"
)

// htmlCellAccessor implements table.CellAccessor using the existing helper functions.
// The nil-node contract (defaults for every method) lives in the delegated helpers themselves — getCellAlign, getColSpan/getRowSpan (via getCellSpan),
// getCellWidth, and GetTextContent each nil-guard with the same default — so the adapter adds no guard layer of its own; a nil node flows through to the helper that owns the behavior.
type htmlCellAccessor struct{}

// GetAlignment implements table.CellAccessor.
func (a *htmlCellAccessor) GetAlignment(node *html.Node) table.CellAlignment {
	return getCellAlign(node)
}

// GetColSpan implements table.CellAccessor.
func (a *htmlCellAccessor) GetColSpan(node *html.Node) int {
	return getColSpan(node)
}

// GetRowSpan implements table.CellAccessor.
func (a *htmlCellAccessor) GetRowSpan(node *html.Node) int {
	return getRowSpan(node)
}

// GetWidth implements table.CellAccessor.
func (a *htmlCellAccessor) GetWidth(node *html.Node) string {
	return getCellWidth(node)
}

// GetTextContent implements table.CellAccessor.
func (a *htmlCellAccessor) GetTextContent(node *html.Node) string {
	// The visible-text variant applies the full ExtractionSkipTag policy:
	// the plain table path (inline formats "none") must skip template/svg subtrees exactly as the token path's writeTokenText and the content collector do,
	// or inert template markup renders into the cell while its anchors are absent from Result.Links.
	return GetVisibleTextContent(node)
}

// htmlNodeWalker implements table.NodeWalker using the existing WalkNodes function.
type htmlNodeWalker struct{}

// Walk implements table.NodeWalker.
func (w *htmlNodeWalker) Walk(node *html.Node, callback func(*html.Node) bool) {
	WalkNodes(node, callback)
}

// defaultTableAccessor is the default accessor instance for table extraction.
var defaultTableAccessor = &htmlCellAccessor{}

// defaultTableWalker is the default walker instance for table extraction.
var defaultTableWalker = &htmlNodeWalker{}

// defaultTableProcessor is the singleton table processor with default accessor and walker.
// Processor holds only immutable references (the accessor and walker are stateless singletons),
// so a single shared instance is safe for concurrent use.
// Extracting a table previously allocated a new *table.Processor on every <table> element encountered; on table-heavy documents (financial reports,
// data pages) this is hundreds of tiny allocations per document.
var defaultTableProcessor = table.NewProcessor(defaultTableAccessor, defaultTableWalker)

// TableProcessor returns the table processor with default accessor and walker.
func TableProcessor() *table.Processor {
	return defaultTableProcessor
}

// isCSSSpace reports whether c is CSS whitespace (the five bytes CSS allows around tokens inside a style attribute).
func isCSSSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// isCSSNameByte reports whether c can appear inside a CSS property name (letters, digits, '-',
// '_' — sufficient for the identifier vocabulary this library matches, all ASCII).
func isCSSNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// cssDeclarationValue finds the value of the named property in a style attribute — the one matcher every style-attribute consumer shares (getCellAlign, getCellWidth, extractPaddingLeft, the sanitizer's dangerous property check). It matches prop ASCII-case-insensitively ("PADDING-LEFT:" matches padding-left), at a name boundary (so "width" is not found inside "border-width" and "behavior" not inside "scroll-behavior"), tolerates CSS whitespace between the name and its colon ("width : 100px"), skips whitespace after the colon, and cuts the value at the next ';', '}', or quote. A trailing "!important" — with or without the preceding space — is stripped: it is a priority marker, not part of the value. An empty-value declaration ("name:;" or one whose value strips to nothing) is skipped in favor of a later declaration of the same property — the cascade policy getCellAlign documents. ok is false when the property is absent or every declaration of it has an empty value.
func cssDeclarationValue(style, prop string) (string, bool) {
	value, _, ok := cssDeclarationValueFrom(style, prop, 0)
	return value, ok
}

// cssDeclarationValueFrom is cssDeclarationValue starting at byte offset from,
// additionally returning the offset just past the matched property NAME so getCellAlign can keep scanning for later duplicate declarations (its CSS-cascade policy: the last recognized declaration wins).
func cssDeclarationValueFrom(style, prop string, from int) (value string, next int, ok bool) {
	n := len(prop)
	for i := from; i+n <= len(style); i++ {
		if !strings.EqualFold(style[i:i+n], prop) {
			continue
		}
		// Left name boundary: the byte before the match must not continue a longer property name.
		if i > 0 && isCSSNameByte(style[i-1]) {
			continue
		}
		j := i + n
		for j < len(style) && isCSSSpace(style[j]) {
			j++
		}
		if j >= len(style) || style[j] != ':' {
			continue
		}
		j++
		for j < len(style) && isCSSSpace(style[j]) {
			j++
		}
		end := j
		for end < len(style) {
			c := style[end]
			if c == ';' || c == '}' || c == '"' || c == '\'' {
				break
			}
			end++
		}
		value := strings.TrimSpace(style[j:end])
		if len(value) >= len("!important") && strings.EqualFold(value[len(value)-len("!important"):], "!important") {
			value = strings.TrimSpace(value[:len(value)-len("!important")])
		}
		if value == "" {
			// A matched-but-empty declaration ("behavior:;", "behavior:!important" stripped
			// to nothing) is not the answer: keep scanning for a later real declaration of
			// the same property. Returning ok=false here made the single-shot consumers
			// fail open — sanitizeStyleValue saw a dangerous property as absent while a
			// later real "behavior:url(evil)" existed — and broke getCellAlign's
			// last-recognized-wins cascade on an empty first declaration.
			continue
		}
		return value, i + n, true
	}
	return "", len(style), false
}

// getCellAlign extracts the alignment from a table cell node.
// It first checks the align attribute, then the style attribute for text-align.
// Optimized to use a single loop through attributes.
//
// Attribute keys are compared as-is:
// the HTML tokenizer lowercases attribute names for HTML-namespace elements (only foreign content such as SVG keeps camelCase, and a <td>/<th> is never foreign), so a strings.ToLower per attribute was dead work on the per-cell hot path. The mixed-case markup case (<td ALIGN="Center">) is covered by the "mixed case alignment attributes" case of TestTableAlignmentPreservation.
func getCellAlign(n *html.Node) table.CellAlignment {
	if n == nil {
		return table.AlignDefault
	}

	var styleAttr string

	// Single pass through attributes - collect style and check align
	for _, attr := range n.Attr {
		switch attr.Key {
		case "align":
			alignVal := strings.ToLower(strings.TrimSpace(attr.Val))
			switch alignVal {
			case "left":
				return table.AlignLeft
			case "center":
				return table.AlignCenter
			case "right":
				return table.AlignRight
			case "justify":
				return table.AlignJustify
			}
		case "style":
			styleAttr = attr.Val
		}
	}

	// Check style attribute for text-align through the shared declaration matcher (case-insensitive name, whitespace before the colon,
	// "!important" stripped — the same rule the sanitizer and the width extraction apply,
	// so one inline style parses one way everywhere). CSS cascade:
	// the LAST text-align declaration wins,
	// so duplicate declarations are walked in order and the last one whose value names a recognized alignment is kept — an unrecognized value ("inherit") is skipped rather than shadowing a later "center", and "left;center" answers center the way the cascade does.
	if styleAttr != "" {
		align := table.AlignDefault
		for from := 0; ; {
			v, next, ok := cssDeclarationValueFrom(styleAttr, "text-align", from)
			if !ok {
				break
			}
			switch strings.ToLower(v) {
			case "justify":
				align = table.AlignJustify
			case "right":
				align = table.AlignRight
			case "center":
				align = table.AlignCenter
			case "left":
				align = table.AlignLeft
			}
			from = next
		}
		return align
	}

	return table.AlignDefault
}

// maxCellSpan caps colspan/rowspan values. Per the HTML spec,
// colspan clamps to 1000 and rowspan to 65534;
// the tighter uniform 1000 bound here is a library resource limit rather than a spec transcription,
// and oversized values are almost always malformed.
// Capping also bounds the placeholder cells the inline expansion in extractTableData (internal/table) allocates (colspan-1 per cell), which would otherwise let a single <td colspan="N"> exhaust memory.
const maxCellSpan = 1000

// getCellSpan extracts an integer span attribute (colspan or rowspan) from a table cell.
// Returns 1 when the attribute is absent or invalid.
// Values above maxCellSpan are clamped to that library limit (the spec clamps colspan to 1000 and rowspan to 65534; the uniform 1000 bound here is the library resource limit, not a spec transcription).
func getCellSpan(n *html.Node, attrKey string) int {
	if n == nil {
		return 1
	}
	for _, attr := range n.Attr {
		if attr.Key == attrKey {
			if val, err := strconv.Atoi(strings.TrimSpace(attr.Val)); err == nil && val > 0 {
				if val > maxCellSpan {
					return maxCellSpan
				}
				return val
			}
		}
	}
	return 1
}

// getColSpan extracts the colspan attribute value from a table cell.
func getColSpan(n *html.Node) int {
	return getCellSpan(n, "colspan")
}

// getRowSpan extracts the rowspan attribute value from a table cell.
func getRowSpan(n *html.Node) int {
	return getCellSpan(n, "rowspan")
}

// isZeroWidthValue reports whether a width value represents zero width ("",
// "0", "0px", "0%", case-insensitive).
// Such values carry no usable column-width information and are dropped so structure-row detection and style emission treat the cell as widthless. Shared by the width-attribute and style-attribute branches of getCellWidth so both apply the same filter.
func isZeroWidthValue(s string) bool {
	switch strings.ToLower(s) {
	case "", "0", "0px", "0%":
		return true
	}
	return false
}

// getCellWidth extracts the width from a table cell node.
// It checks both the width attribute and the style attribute in a single pass.
// The width attribute takes precedence over the style attribute's width property.
func getCellWidth(n *html.Node) string {
	if n == nil {
		return ""
	}
	// Scan attributes once: collect the first non-zero width attribute value (preferred) and remember the style attribute for fallback. The width attribute takes precedence over style per the HTML/CSS cascade for presentational hints.
	var styleAttr string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "width":
			// First non-zero width attribute value wins; a duplicate attribute is dropped by the parser,
			// and zero widths fall through to the style fallback below.
			widthVal := strings.TrimSpace(attr.Val)
			if !isZeroWidthValue(widthVal) {
				return widthVal
			}
		case "style":
			styleAttr = attr.Val
		}
	}
	// Check style attribute for width property through the shared declaration matcher:
	// name boundary ("border-width:" does not match), CSS whitespace before the colon,
	// and a trailing "!important" stripped — previously "width:100px !important" leaked the marker into the emitted CSS as "100pximportant" (sanitizeCSSWidth keeps letters) and "width : 100px" did not match at all.
	if styleAttr != "" {
		if widthVal, ok := cssDeclarationValue(styleAttr, "width"); ok && !isZeroWidthValue(widthVal) {
			return widthVal
		}
	}
	return ""
}
