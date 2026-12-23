package html

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/cybergodev/html/internal"
	stdxhtml "golang.org/x/net/html"
)

// ExtractAllLinks extracts all links from HTML bytes with automatic encoding detection.
// The method automatically detects the character encoding (Windows-1252, UTF-8, GBK, Shift_JIS, etc.) from the HTML bytes and converts it to UTF-8 before extracting links,
// ensuring that link titles and text are properly decoded.
//
// Unlike Extract,
// this method intentionally does not apply HTML sanitization (EnableSanitization has no effect here) so that resource links living inside tags sanitization would otherwise strip — such as <script src>,
// <iframe>, <link>, and <embed> — are still enumerated.
// Returns the same errors as [Processor.Extract].
func (p *Processor) ExtractAllLinks(htmlBytes []byte) ([]LinkResource, error) {
	return recoverPanic(func() ([]LinkResource, error) {
		// The context is background (this is the no-context entry point);
		// extractAllLinksCore applies only the ProcessingTimeout deadline when configured.
		return p.extractAllLinksCore(context.Background(), htmlBytes)
	})
}

// ExtractAllLinksFromFile extracts all links from an HTML file with automatic encoding detection.
// The method automatically detects the character encoding (Windows-1252, UTF-8, GBK, Shift_JIS, etc.) from the HTML file and converts it to UTF-8 before extracting links.
// Use this when you have a file path instead of raw bytes.
// Returns the same errors as [Processor.ExtractFromFile].
func (p *Processor) ExtractAllLinksFromFile(filePath string) ([]LinkResource, error) {
	return recoverPanic(func() ([]LinkResource, error) {
		if p == nil || p.closed.Load() {
			return nil, ErrProcessorClosed
		}

		data, err := p.validateAndReadFile(filePath, "ExtractAllLinksFromFile")
		if err != nil {
			return nil, err
		}

		return p.ExtractAllLinks(data)
	})
}

// ExtractAllLinksWithContext extracts all links from HTML bytes with context support for cancellation.
// This method provides cooperative cancellation,
// allowing long-running extractions to be interrupted when the context is cancelled.
// In addition to the errors returned by [Processor.ExtractAllLinks],
// this method returns context.Canceled or context.DeadlineExceeded when ctx is cancelled.
func (p *Processor) ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte) ([]LinkResource, error) {
	return recoverPanic(func() ([]LinkResource, error) {
		return p.extractAllLinksCore(ctx, htmlBytes)
	})
}

// ExtractAllLinksFromFileWithContext extracts all links from an HTML file with context support.
// Returns the same errors as [Processor.ExtractAllLinksFromFile],
// plus context.Canceled or context.DeadlineExceeded when ctx is cancelled.
func (p *Processor) ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string) ([]LinkResource, error) {
	return recoverPanic(func() ([]LinkResource, error) {
		// Early cancellation check
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		if p == nil || p.closed.Load() {
			return nil, ErrProcessorClosed
		}

		data, err := p.validateAndReadFile(filePath, "ExtractAllLinksFromFile")
		if err != nil {
			return nil, err
		}

		return p.ExtractAllLinksWithContext(ctx, data)
	})
}

// ============================================================================
// Package-level Convenience Functions
// ============================================================================

// ExtractAllLinks extracts all link resources from HTML bytes with automatic encoding detection.
// See Processor.ExtractAllLinks for the output contract and errors.
func ExtractAllLinks(htmlBytes []byte, cfg ...Config) ([]LinkResource, error) {
	return withConfig(cfg, func(p *Processor) ([]LinkResource, error) {
		return p.ExtractAllLinks(htmlBytes)
	})
}

// ExtractAllLinksFromFile extracts all link resources from an HTML file with encoding detection.
// See Processor.ExtractAllLinksFromFile for the output contract and errors.
func ExtractAllLinksFromFile(filePath string, cfg ...Config) ([]LinkResource, error) {
	return withConfig(cfg, func(p *Processor) ([]LinkResource, error) {
		return p.ExtractAllLinksFromFile(filePath)
	})
}

// ExtractAllLinksWithContext extracts link resources from HTML bytes, honoring ctx cancellation.
// See Processor.ExtractAllLinksWithContext for the output contract and errors.
func ExtractAllLinksWithContext(ctx context.Context, htmlBytes []byte, cfg ...Config) ([]LinkResource, error) {
	return withConfig(cfg, func(p *Processor) ([]LinkResource, error) {
		return p.ExtractAllLinksWithContext(ctx, htmlBytes)
	})
}

// ExtractAllLinksFromFileWithContext extracts an HTML file's links, honoring ctx cancellation.
// See Processor.ExtractAllLinksFromFileWithContext for the output contract and errors.
func ExtractAllLinksFromFileWithContext(ctx context.Context, filePath string, cfg ...Config) ([]LinkResource, error) {
	return withConfig(cfg, func(p *Processor) ([]LinkResource, error) {
		return p.ExtractAllLinksFromFileWithContext(ctx, filePath)
	})
}

// extractAllLinksCore is the shared body of the ExtractAllLinks entry points:
// the runPipeline skeleton (validation, encoding detection, deadline-bounded processing,
// statistics and audit accounting) with the link-extraction stage body and an empty-input short-circuit. Validation runs before the empty-input check so a closed processor consistently reports ErrProcessorClosed, the same contract the Extract path enforces.
func (p *Processor) extractAllLinksCore(ctx context.Context, htmlBytes []byte) ([]LinkResource, error) {
	emptyShortCircuit := func() ([]LinkResource, bool, error) {
		// An empty document is not an extraction: it adds no statistics,
		// matching the original skeleton position before timing starts.
		if len(htmlBytes) == 0 {
			return []LinkResource{}, true, nil
		}
		return nil, false, nil
	}
	links, _, err := runPipeline(p, ctx, "ExtractAllLinks", htmlBytes, emptyShortCircuit, func(stageCtx context.Context, utf8Content string) ([]LinkResource, error) {
		return p.extractAllLinksFromContent(stageCtx, utf8Content)
	})
	return links, err
}

func (p *Processor) extractAllLinksFromContent(ctx context.Context, htmlContent string) ([]LinkResource, error) {
	// Entry check so a cancellation landing before the blank short-circuit below is
	// reported instead of returning an empty success (mirrors processContentWithContext).
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Reuse the allocation-free blank check used by the Extract path for consistency.
	if p.isBlankContent(htmlContent) {
		return []LinkResource{}, nil
	}

	doc, err := stdxhtml.Parse(strings.NewReader(htmlContent))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidHTML, err)
	}

	// Honor cancellation between the parse (which may have consumed the bulk of the time budget) and the depth walk + link scan that follow.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Validate depth during extraction to avoid duplicate traversal
	if err := p.validateDepthTraversal(ctx, doc, 0); err != nil {
		return nil, err
	}

	// Honor cancellation before the full-document link scan.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Trim the caller-supplied base like the detected candidates are trimmed (see
	// usableDetectedBase): template padding around Config.BaseURL used to defeat the
	// scheme test and garble every resolved URL, and a whitespace-only value set
	// baseFromCaller and silently disabled base detection. The dangerous-scheme gate
	// makes the caller path run ONE scheme policy with the detected path: a caller base
	// of "javascript:alert(1)/" resolved into every link — and with an HTML inline
	// format shipped a live script-scheme href in the library's own output. A rejected
	// caller base is treated as unset, so detection runs (a dangerous base was producing
	// garbage either way); relative caller bases ("/app/") remain legal and untouched.
	baseURL := strings.TrimSpace(p.config.BaseURL)
	// The control-byte gate makes the caller base pass the byte class IsValidURL enforces
	// on every collected URL: an interior LF/CR/tab survives the trim and the scheme test,
	// and NormalizeBaseURL does not cut at control bytes — every link resolved against such
	// a base would inherit the raw byte (a LF in a Markdown destination terminates it).
	// A rejected caller base is treated as unset, so detection runs — matching the
	// dangerous-scheme behavior below.
	if internal.ContainsDangerousScheme(baseURL) || internal.HasControlByte(baseURL) {
		baseURL = ""
	}
	baseFromCaller := baseURL != ""
	if p.config.ResolveRelativeURLs && baseURL == "" {
		baseURL = p.detectBaseURL(ctx, doc)
	}

	linkMap := make(map[string]LinkResource, linkMapCap)
	p.extractLinksFromDocument(ctx, doc, baseURL, baseFromCaller, linkMap)

	// The link walk aborts on cancellation (WalkNodesCtx), leaving a partial map —
	// report the cancellation instead of returning the partial link list as a
	// successful extraction on the synchronous (no-timeout) path.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	// Collect into a deterministic order.
	// Map iteration order is randomized in Go,
	// so draining the map directly yielded a different slice order on every call — making results and downstream caches non-reproducible.
	// Sorting by URL fixes that without changing deduplication or title-selection semantics (the map already resolved each URL to its final LinkResource).
	links := make([]LinkResource, 0, len(linkMap))
	for _, link := range linkMap {
		links = append(links, link)
	}
	sort.Slice(links, func(i, j int) bool {
		return links[i].URL < links[j].URL
	})

	return links, nil
}

// usableDetectedBase trims a base candidate detected in the document and accepts it only
// when it is an absolute HTTP(S) or protocol-relative URL that normalizes to a base.
//
// Three rejections are deliberate:
//   - A non-HTTP scheme (about:blank, data:, javascript:) normalizes to "" — not a usable base — and falls through the ladder.
//   - A dangerous scheme in protocol-relative disguise ("//javascript:…", "//data:…") passes IsExternalURL
//     (it starts with "//") and NormalizeBaseURL truncates it to a non-empty "base" — but adopting it
//     made every resolved link carry that scheme prefix ("//javascript:alert(1)/page.html"), output the
//     library's own scheme policy rejects, while the metadata path dropped the same value.
//     The shared scheme predicate rejects the candidate so both paths agree.
//   - A RELATIVE candidate (<base href="/app/">, a relative canonical or og:url) also normalizes to itself,
//     but resolving against it leaves every link still relative,
//     silently breaking the "relative URLs are resolved to absolute URLs" contract for consumers that
//     treat resolved output as absolute (fetchers, dedup stores, allowlist joins).
//     A relative declaration is therefore not a usable base either and falls through the ladder,
//     exactly like the non-normalizable schemes.
//
// Trimming matches CollectMetadata (which trims the canonical href) and browser behavior:
// attribute values routinely carry template padding, and a leading space used to defeat
// hasSchemePrefix/hasHTTPScheme and steer the padded value into the relative branch,
// garbling every URL resolved against it.
func usableDetectedBase(candidate string) string {
	trimmed := strings.TrimSpace(candidate)
	// HasControlByte keeps detected candidates inside the byte class every collected URL
	// must pass (IsValidURL rejects bytes < 0x20 and 0x7F): an og:url/canonical content
	// value preserves interior LF/CR/tab, the scheme gate strips them only for its own
	// comparison, and resolution composes them raw into every URL steered by the base.
	if trimmed == "" || !internal.IsExternalURL(trimmed) || internal.ContainsDangerousScheme(trimmed) || internal.HasControlByte(trimmed) {
		return ""
	}
	return internal.NormalizeBaseURL(trimmed)
}

// detectBaseURL attempts to detect base URL from HTML document.
// ctx is checked per node; a done context abandons the ladder walk (empty result).
func (p *Processor) detectBaseURL(ctx context.Context, doc *stdxhtml.Node) string {
	if baseNode := internal.FindElementByTag(doc, "base"); baseNode != nil {
		for _, attr := range baseNode.Attr {
			if attr.Key == "href" && attr.Val != "" {
				// A <base> value that is not an absolute HTTP(S)/protocol-relative URL —
				// a non-normalizable scheme (about:blank, data:) or a relative path —
				// is not a usable base: fall through to the canonical / og:url / first-absolute-href ladder below instead of disabling URL resolution for the whole document.
				if u := usableDetectedBase(attr.Val); u != "" {
					return u
				}
				break
			}
		}
	}

	var canonicalLink, ogURL, metaCanonical, firstAbsoluteURL string
	// The walk short-circuits once all four candidates are found.
	_ = internal.WalkNodesCtx(ctx, doc, func(n *stdxhtml.Node) bool {
		if n.Type != stdxhtml.ElementNode {
			return true
		}

		switch n.Data {
		case "meta":
			var property, content string
			for _, attr := range n.Attr {
				switch attr.Key {
				case "property":
					property = attr.Val
				case "content":
					content = attr.Val
				}
			}
			if content != "" {
				// The same predicates CollectMetadata matches with: the two walks previously disagreed on case sensitivity ("Canonical" missed here) and on which source wins.
				if ogURL == "" && internal.IsOgURLProperty(property) {
					ogURL = content
				} else if metaCanonical == "" && internal.IsCanonicalProperty(property) {
					metaCanonical = content
				}
			}
		case "link":
			if canonicalLink == "" {
				var rel, href string
				for _, attr := range n.Attr {
					switch attr.Key {
					case "rel":
						rel = attr.Val
					case "href":
						href = attr.Val
					}
				}
				if href != "" && internal.IsCanonicalRel(rel) {
					canonicalLink = href
				}
			}
		default:
			if firstAbsoluteURL == "" {
				for _, attr := range n.Attr {
					// The dangerous-scheme gate matches usableDetectedBase: a protocol-relative
					// dangerous href ("//javascript:…" — including the one ON the <base> tag
					// itself, which reaches this fallback after its usableDetectedBase rejection)
					// passes the IsExternalURL shape test and would otherwise be adopted as the
					// base and resolved into every link.
					if attr.Key != "href" && attr.Key != "src" {
						continue
					}
					// Trim inside the key check so the fallback's attr scan does not trim
					// every attribute value on the page while the base is still unfilled.
					trimmed := strings.TrimSpace(attr.Val)
					if internal.IsExternalURL(trimmed) && !internal.ContainsDangerousScheme(trimmed) {
						if base := internal.ExtractBaseFromURL(trimmed); base != "" {
							firstAbsoluteURL = base
							break
						}
					}
				}
			}
		}
		return canonicalLink == "" || ogURL == "" || metaCanonical == "" || firstAbsoluteURL == ""
	})

	// Source ladder mirrors CollectMetadata's documented priority (link rel=canonical over og:url) so ExtractAllLinks and Extract report ONE canonical location for the same document;
	// the nonstandard meta[property=canonical] is the last declared-source tier before the first-absolute-href fallback.
	// Each candidate must be an absolute, trimmable-to-usable base — a data:/about:blank declaration or a relative canonical falls through to the next tier (see usableDetectedBase).
	for _, candidate := range [...]string{canonicalLink, ogURL, metaCanonical} {
		if candidate == "" {
			continue
		}
		if u := usableDetectedBase(candidate); u != "" {
			return u
		}
	}
	return firstAbsoluteURL
}

// extractLinksFromDocument walks the whole document collecting link resources into linkMap.
// baseFromCaller records whether baseURL came from Config.BaseURL (true) or was detected
// inside the document (false): it decides which form the external/internal classification
// uses (see extractContentLinks).
// A done ctx abandons the walk; the caller's next checkpoint reports the error.
func (p *Processor) extractLinksFromDocument(ctx context.Context, doc *stdxhtml.Node, baseURL string, baseFromCaller bool, linkMap map[string]LinkResource) {
	_ = internal.WalkNodesCtx(ctx, doc, func(n *stdxhtml.Node) bool {
		if n.Type != stdxhtml.ElementNode {
			return true
		}

		switch n.Data {
		case "a":
			if p.config.IncludeContentLinks || p.config.IncludeExternalLinks {
				p.extractContentLinks(n, baseURL, baseFromCaller, linkMap)
			}
		case "img":
			if p.config.IncludeImages {
				p.extractImageLinks(n, baseURL, linkMap)
			}
		case "video":
			if p.config.IncludeVideos {
				p.extractMediaLink(n, baseURL, linkMap, "video")
			}
		case "audio":
			if p.config.IncludeAudios {
				p.extractMediaLink(n, baseURL, linkMap, "audio")
			}
		case "source":
			if p.config.IncludeVideos || p.config.IncludeAudios {
				p.extractSourceLinks(n, baseURL, linkMap)
			}
		case "link":
			p.extractLinkTagLinks(n, baseURL, linkMap)
		case "script":
			if p.config.IncludeJS {
				p.extractScriptLinks(n, baseURL, linkMap)
			}
		case "iframe", "embed", "object":
			if p.config.IncludeVideos {
				p.extractEmbedLinks(n, baseURL, linkMap)
			}
		}
		return true
	})
}

// resolveURLIfEnabled resolves raw against baseURL when relative-URL resolution is enabled,
// and returns raw unchanged otherwise.
// Centralizing this keeps the ResolveRelativeURLs contract uniform across every link type: previously only content (a[href]) links honored the flag,
// while image/media/source/script/ embed/link tags resolved whenever baseURL was non-empty,
// silently ignoring it.
func (p *Processor) resolveURLIfEnabled(baseURL, raw string) string {
	if p.config.ResolveRelativeURLs && baseURL != "" {
		return internal.ResolveURL(baseURL, raw)
	}
	return raw
}

func (p *Processor) extractContentLinks(n *stdxhtml.Node, baseURL string, baseFromCaller bool, linkMap map[string]LinkResource) {
	var href, title string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "href":
			href = attr.Val
		case "title":
			title = attr.Val
		}
	}

	if href == "" || !internal.IsValidURL(href) {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, href)

	// With a CALLER-supplied base, isExternal reflects IsExternalURL(href) on the raw form:
	// a relative href resolved from that base always lands on the caller's own site,
	// so the former IsDifferentDomain refinement on the resolved form could never flip the result (before the authority-bounded ExtractDomain fix it could only misfire, flagging same-site "/@user" profile links as cross-domain).
	//
	// With a DETECTED base (from <base>/canonical/og:url — attacker-controlled content),
	// the raw form lies: a relative href classified "internal" resolves to an absolute
	// cross-origin URL, slipping past the IncludeExternalLinks=false gate while the same
	// URL written as an absolute href would have been excluded. The resolved form decides
	// the classification there. (A detected base is guaranteed absolute by usableDetectedBase,
	// so a relative href always resolves to an external URL.)
	isExternal := internal.IsExternalURL(href)
	if !baseFromCaller && resolvedURL != href {
		isExternal = internal.IsExternalURL(resolvedURL)
	}

	if isExternal && !p.config.IncludeExternalLinks {
		return
	}
	if !isExternal && !p.config.IncludeContentLinks {
		return
	}

	if title == "" {
		title = strings.TrimSpace(internal.GetTextContent(n))
		if title == "" {
			title = "Link"
		}
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: title,
		Type:  "link",
	}
}

func (p *Processor) extractImageLinks(n *stdxhtml.Node, baseURL string, linkMap map[string]LinkResource) {
	var src, alt, title string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src":
			src = attr.Val
		case "alt":
			alt = attr.Val
		case "title":
			title = attr.Val
		}
	}

	if src == "" || !internal.IsValidURL(src) {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, src)

	displayName := title
	if displayName == "" {
		displayName = alt
	}
	if displayName == "" {
		displayName = lastPathSegment(resolvedURL)
		if displayName == "" {
			displayName = "Image"
		}
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: displayName,
		Type:  "image",
	}
}

func (p *Processor) extractMediaLink(n *stdxhtml.Node, baseURL string, linkMap map[string]LinkResource, mediaType string) {
	var src, title string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src":
			src = attr.Val
		case "title":
			title = attr.Val
		}
	}

	if src == "" || !internal.IsValidURL(src) {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, src)

	displayName := title
	if displayName == "" {
		displayName = lastPathSegment(resolvedURL)
		if displayName == "" {
			if mediaType != "" {
				displayName = strings.ToUpper(mediaType[:1]) + mediaType[1:]
			} else {
				displayName = "Media"
			}
		}
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: displayName,
		Type:  mediaType,
	}
}

func (p *Processor) extractSourceLinks(n *stdxhtml.Node, baseURL string, linkMap map[string]LinkResource) {
	var src, mediaType string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src":
			src = attr.Val
		case "type":
			mediaType = attr.Val
		}
	}

	if src == "" || !internal.IsValidURL(src) {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, src)

	// MIME types are case-insensitive ("VIDEO/MP4" is legal markup),
	// and extractLinkTagLinks's rel-token matching below already matches its tokens case-insensitively — classify the type attribute the same way instead of dropping mixed-case declarations into the extension fallback.
	mediaType = strings.ToLower(mediaType)
	resourceType := "media"
	if strings.HasPrefix(mediaType, "video/") {
		resourceType = "video"
	} else if strings.HasPrefix(mediaType, "audio/") {
		resourceType = "audio"
	} else {
		if internal.DetectVideoType(resolvedURL) != "" {
			resourceType = "video"
		} else if internal.DetectAudioType(resolvedURL) != "" {
			resourceType = "audio"
		}
	}

	// The dispatch gate in extractLinksFromDocument admits a <source> when EITHER media flag is set,
	// because the resource's type is only known after this classification.
	// Re-check the specific flag so a video <source> is not emitted when IncludeVideos is false (and symmetrically for audio) — every other tag checks its own flag at dispatch.
	// An unclassified "media" resource stays admitted by the OR gate.
	if resourceType == "video" && !p.config.IncludeVideos {
		return
	}
	if resourceType == "audio" && !p.config.IncludeAudios {
		return
	}

	title := lastPathSegment(resolvedURL)
	if title == "" {
		title = "Media"
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: title,
		Type:  resourceType,
	}
}

func (p *Processor) extractLinkTagLinks(n *stdxhtml.Node, baseURL string, linkMap map[string]LinkResource) {
	var href, rel, linkType, title, asAttr string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "href":
			href = attr.Val
		case "rel":
			rel = attr.Val
		case "type":
			linkType = attr.Val
		case "title":
			title = attr.Val
		case "as":
			asAttr = attr.Val
		}
	}

	if href == "" || !internal.IsValidURL(href) {
		return
	}

	resourceType := "link"
	include := false

	// rel is a case-insensitive, whitespace-separated token list per the HTML spec.
	// Matching individual tokens (rather than the raw attribute string) classifies "StyleSheet",
	// "shortcut icon", and "preload stylesheet" like their canonical spellings;
	// the former exact-value switch silently dropped any mixed-case or multi-token spelling into the type-attribute fallback below.
	// When several tokens match, the last one wins.
	for tok := range strings.FieldsSeq(strings.ToLower(rel)) {
		switch tok {
		case "stylesheet":
			if p.config.IncludeCSS {
				resourceType = "css"
				include = true
			}
		case "icon", "apple-touch-icon", "apple-touch-icon-precomposed":
			if p.config.IncludeIcons {
				resourceType = "icon"
				include = true
			}
		case "preload", "prefetch", "dns-prefetch", "preconnect":
			switch asAttr {
			case "style":
				if p.config.IncludeCSS {
					resourceType = "css"
					include = true
				}
			case "script":
				if p.config.IncludeJS {
					resourceType = "js"
					include = true
				}
			case "image":
				if p.config.IncludeImages {
					resourceType = "image"
					include = true
				}
			case "video":
				if p.config.IncludeVideos {
					resourceType = "video"
					include = true
				}
			case "audio":
				if p.config.IncludeAudios {
					resourceType = "audio"
					include = true
				}
			}
		}
	}
	if !include {
		// The type attribute's MIME value is case-insensitive ("text/CSS" is legal markup);
		// match it lowercased so mixed-case declarations are classified instead of silently dropped.
		lowerType := strings.ToLower(linkType)
		if strings.Contains(lowerType, "css") && p.config.IncludeCSS {
			resourceType = "css"
			include = true
		} else if strings.Contains(lowerType, "javascript") && p.config.IncludeJS {
			resourceType = "js"
			include = true
		}
	}

	if !include {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, href)

	if title == "" {
		title = lastPathSegment(resolvedURL)
	}
	if title == "" {
		title = resourceType
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: title,
		Type:  resourceType,
	}
}

func (p *Processor) extractScriptLinks(n *stdxhtml.Node, baseURL string, linkMap map[string]LinkResource) {
	var src string
	for _, attr := range n.Attr {
		if attr.Key == "src" {
			src = attr.Val
			break
		}
	}

	if src == "" || !internal.IsValidURL(src) {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, src)

	title := lastPathSegment(resolvedURL)
	if title == "" {
		title = "Script"
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: title,
		Type:  "js",
	}
}

func (p *Processor) extractEmbedLinks(n *stdxhtml.Node, baseURL string, linkMap map[string]LinkResource) {
	var src, title string
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src", "data":
			src = attr.Val
		case "title":
			title = attr.Val
		}
	}

	// Only usable video URLs qualify (the same predicate media.go's iframe/ embed parsers apply, so ExtractAllLinks and Result.Videos agree).
	if !internal.IsEmbedVideoURL(src) {
		return
	}

	resolvedURL := p.resolveURLIfEnabled(baseURL, src)

	if title == "" {
		// Platform label from the embed host,
		// boundary-checked like the classification above (a bare substring match titled "YouTube Video" on any host containing "youtube", lookalikes included).
		if platform := internal.EmbedPlatformName(resolvedURL); platform != "" {
			title = platform + " Video"
		} else {
			title = "Embedded Video"
		}
	}

	linkMap[resolvedURL] = LinkResource{
		URL:   resolvedURL,
		Title: title,
		Type:  "video",
	}
}

// GroupLinksByType groups links by their Type field.
// Links with an empty Type are grouped under "unknown".
// Keys match the LinkResource.Type values: "link", "image", "video", "audio", "css", "js", "icon",
// or "media".
func GroupLinksByType(links []LinkResource) map[string][]LinkResource {
	if len(links) == 0 {
		return make(map[string][]LinkResource)
	}

	grouped := make(map[string][]LinkResource, 8)
	for _, link := range links {
		if link.Type != "" {
			grouped[link.Type] = append(grouped[link.Type], link)
		} else {
			grouped["unknown"] = append(grouped["unknown"], link)
		}
	}
	return grouped
}

// lastPathSegment returns the substring after the final '/' in url, or "" if url contains no '/'.
// It centralizes the filename extraction shared by the link/image/media/script title fallbacks below.
func lastPathSegment(url string) string {
	if i := strings.LastIndexByte(url, '/'); i >= 0 {
		return url[i+1:]
	}
	return ""
}
