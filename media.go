package html

import (
	"context"
	htmlstd "html"
	"strings"

	"github.com/cybergodev/html/internal"
	stdxhtml "golang.org/x/net/html"
)

// appendUniqueVideoURLs appends each url that is a valid, not-yet-seen video URL to videos,
// recording it in seen. Appending stops at maxMediaMatches, the per-kind cap shared by
// every media source (see the constant's doc).
// It centralizes the validate-and-deduplicate logic shared by the iframe, embed,
// and object raw-HTML extraction paths.
// DetectVideoType is called once per url: a non-empty result is exactly IsVideoURL's condition (extension or embed-host match),
// so classifying and re-checking would re-lowercase and re-scan the same URL twice.
//
// URLs reach this function as slices of the raw document string,
// which on the zero-copy decode path is a view of the caller's input []byte (see internal.DetectAndConvertToUTF8String),
// so the retained value is cloned.
// This is the only raw-HTML funnel that reaches Result.Videos without passing through a ScanMediaURLs callback,
// so the clone has to happen here.
func appendUniqueVideoURLs(urls []string, seen map[string]bool, videos []VideoInfo) []VideoInfo {
	for _, url := range urls {
		if len(videos) >= maxMediaMatches {
			return videos
		}
		if !internal.IsValidURL(url) || seen[url] {
			continue
		}
		if mediaType := internal.DetectVideoType(url); mediaType != "" {
			url = strings.Clone(url)
			seen[url] = true
			videos = append(videos, VideoInfo{
				URL:  url,
				Type: mediaType,
			})
		}
	}
	return videos
}

// extractMedia extracts video and audio sources in a single pass. wantVideos and wantAudios gate both the DOM walk branches and the raw-HTML scans,
// so a caller that preserves only one media kind never pays for the other: the earlier shape always ran the full combined extraction and threw half of it away,
// including a whole extra ScanMediaURLs pass over the document.
// Each kind is capped at maxMediaMatches entries across ALL of its sources (raw tag scan, DOM walk, raw URL scan — see the constant's doc); later finds are dropped.
//
// Both returned slices are non-nil: an empty but present result is what callers marshal (JSON "videos": [] rather than null) and what the tests assert on.
// A done ctx abandons the DOM walk; the caller's next checkpoint reports the error and the partial slices are discarded.
func (p *Processor) extractMedia(ctx context.Context, node *stdxhtml.Node, htmlContent string, canContainMedia, wantVideos, wantAudios bool) (videos []VideoInfo, audios []AudioInfo) {
	// Entry check: skip the raw-HTML scans and the walk entirely on an already-done
	// context (the caller's final checkpoint discards the result either way).
	if err := ctx.Err(); err != nil {
		return nil, nil
	}

	var videoSeen, audioSeen map[string]bool

	// ensure lazily allocates the per-kind slice and dedup set,
	// so a media kind that yields nothing allocates nothing.
	ensureVideo := func() {
		if videoSeen == nil {
			videoSeen = make(map[string]bool, initialMapCap)
		}
		if videos == nil {
			videos = make([]VideoInfo, 0, initialSliceCap)
		}
	}
	ensureAudio := func() {
		if audioSeen == nil {
			audioSeen = make(map[string]bool, initialMapCap)
		}
		if audios == nil {
			audios = make([]AudioInfo, 0, initialSliceCap)
		}
	}
	// addVideo/addAudio are the single funnel for every media result,
	// so the dedup bookkeeping and the maxMediaMatches cap live here.
	// They deliberately do NOT clone the URL: parseVideoNode and friends return values the HTML parser owns (the tokenizer copies attribute values out of its buffer),
	// and the two raw-HTML paths that DO hand over slices of the decoded document — appendUniqueVideoURLs and the ScanMediaURLs callbacks below — clone before they get here.
	// Cloning unconditionally would add an allocation per DOM media element,
	// which is the common case.
	addVideo := func(v VideoInfo) {
		if v.URL == "" || videoSeen[v.URL] || len(videos) >= maxMediaMatches {
			return
		}
		ensureVideo()
		videoSeen[v.URL] = true
		videos = append(videos, v)
	}
	addAudio := func(a AudioInfo) {
		if a.URL == "" || audioSeen[a.URL] || len(audios) >= maxMediaMatches {
			return
		}
		ensureAudio()
		audioSeen[a.URL] = true
		audios = append(audios, a)
	}

	// Raw-HTML extraction for iframe/embed/object happens first because sanitization removes those elements from the DOM: parsing the raw markup is the only way to see them.
	// Each scan's raw-match cap bounds the scratch; the result cap lives in appendUniqueVideoURLs.
	if canContainMedia && wantVideos {
		ensureVideo()
		videos = appendUniqueVideoURLs(
			p.extractTagAttributes(htmlContent, "iframe", maxMediaMatches, "src"), videoSeen, videos)
		videos = appendUniqueVideoURLs(
			p.extractTagAttributes(htmlContent, "embed", maxMediaMatches, "src", "data"), videoSeen, videos)
		videos = appendUniqueVideoURLs(
			p.extractTagAttributes(htmlContent, "object", maxMediaMatches, "data"), videoSeen, videos)
	}

	// One DOM walk serves both kinds.
	_ = internal.WalkNodesCtx(ctx, node, func(n *stdxhtml.Node) bool {
		if n.Type != stdxhtml.ElementNode {
			return true
		}
		switch n.Data {
		case "video":
			if wantVideos {
				addVideo(p.parseVideoNode(n))
			}
		case "iframe":
			if wantVideos {
				addVideo(p.parseIframeNode(n))
			}
		case "embed", "object":
			if wantVideos {
				addVideo(p.parseEmbedNode(n))
			}
		case "audio":
			if wantAudios {
				addAudio(p.parseAudioNode(n))
			}
		}
		return true
	})

	// Regex-equivalent scans for media URLs in the raw HTML,
	// which reach content that never becomes a media element (JSON payloads, comments).
	// ScanMediaURLs hands back substrings of htmlContent,
	// so the retained URL is cloned (see appendUniqueVideoURLs for why that matters).
	// The scan itself is not ctx-aware; this gate keeps a cancellation from paying up to
	// three passes over the document before the caller's final checkpoint runs.
	if canContainMedia && ctx.Err() == nil {
		if wantVideos {
			ensureVideo()
			internal.ScanMediaURLs(htmlContent, true, maxMediaMatches, func(url string) bool {
				if internal.IsValidURL(url) {
					addVideo(VideoInfo{URL: strings.Clone(url), Type: internal.DetectVideoType(url)})
				}
				// Returning false once capped stops the scan itself instead of
				// letting it keep matching into a full addVideo.
				return len(videos) < maxMediaMatches
			})
		}
		if wantAudios {
			ensureAudio()
			internal.ScanMediaURLs(htmlContent, false, maxMediaMatches, func(url string) bool {
				if internal.IsValidURL(url) {
					addAudio(AudioInfo{URL: strings.Clone(url), Type: internal.DetectAudioType(url)})
				}
				return len(audios) < maxMediaMatches
			})
		}
	}

	// Normalize only the kinds the caller asked for.
	// A kind that was not requested stays nil so it is omitted from the JSON result,
	// matching what the previous split extractors produced by assigning only their own field.
	if wantVideos && videos == nil {
		videos = make([]VideoInfo, 0)
	}
	if wantAudios && audios == nil {
		audios = make([]AudioInfo, 0)
	}
	return videos, audios
}

// parseVideoNode reads a <video> element.
// The URL comes from src, or from the first <source> child when the element declares none,
// and Type prefers an explicit <source type> (a server may serve a different container than the extension suggests) before falling back to the extension-derived MIME type.
func (p *Processor) parseVideoNode(n *stdxhtml.Node) VideoInfo {
	video := VideoInfo{}
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src":
			// An explicitly empty src="" is treated exactly like a missing one — browsers fall back to the <source> children,
			// and so does the video.URL == "" branch below;
			// only a non-empty invalid value rejects the element.
			if attr.Val == "" {
				continue
			}
			if !internal.IsValidURL(attr.Val) {
				return VideoInfo{}
			}
			video.URL = attr.Val
		case "poster":
			// The poster is an URL field like src, so it passes the same scheme gate:
			// this walk runs pre-sanitization semantics even when sanitization is
			// disabled (a legal config), and an ungated poster let a hostile
			// poster="javascript:…"/"data:text/html…" reach the public struct and the
			// JSON output. An invalid poster blanks the field (the element stays,
			// mirroring a missing poster) rather than rejecting the video.
			if attr.Val != "" && !internal.IsValidURL(attr.Val) {
				continue
			}
			video.Poster = attr.Val
		case "width":
			video.Width = attr.Val
		case "height":
			video.Height = attr.Val
		case "duration":
			video.Duration = attr.Val
		}
	}

	if video.URL == "" {
		video.URL, video.Type = p.findSourceURL(n)
	}

	if !internal.IsValidURL(video.URL) {
		return VideoInfo{}
	}

	// Fill Type from the URL when no <source type> declared one,
	// so the common "<video src=…>" shape (and every video found by the raw-HTML scan) still reports its container.
	// DetectVideoType returns the container MIME type ("video/mp4", "video/webm", …) or "" for an unrecognized URL,
	// which is left empty rather than guessed.
	if video.Type == "" {
		video.Type = internal.DetectVideoType(video.URL)
	}

	return video
}

// parseIframeNode reads an <iframe>,
// reporting Type "embed" because the frame itself is not a media container.
func (p *Processor) parseIframeNode(n *stdxhtml.Node) VideoInfo {
	var video VideoInfo
	foundSrc := false
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src":
			if internal.IsEmbedVideoURL(attr.Val) {
				video.URL = attr.Val
				video.Type = "embed"
				foundSrc = true
			}
		case "width":
			video.Width = attr.Val
		case "height":
			video.Height = attr.Val
		}
	}
	if !foundSrc {
		return VideoInfo{}
	}
	return video
}

// parseEmbedNode reads an <embed> or <object>, whose source may live in src or data.
func (p *Processor) parseEmbedNode(n *stdxhtml.Node) VideoInfo {
	var video VideoInfo
	foundMedia := false
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src", "data":
			if internal.IsEmbedVideoURL(attr.Val) {
				video.URL = attr.Val
				foundMedia = true
			}
		case "type":
			video.Type = attr.Val
		case "width":
			video.Width = attr.Val
		case "height":
			video.Height = attr.Val
		}
	}
	if !foundMedia {
		return VideoInfo{}
	}
	// Mirror parseVideoNode: an <embed>/<object> without a type attribute still reports its container MIME type rather than an empty one.
	if video.Type == "" {
		video.Type = internal.DetectVideoType(video.URL)
	}
	return video
}

func (p *Processor) parseAudioNode(n *stdxhtml.Node) AudioInfo {
	audio := AudioInfo{}
	for _, attr := range n.Attr {
		switch attr.Key {
		case "src":
			// Empty src="" is absence, not invalidity — see parseVideoNode;
			// the <source> fallback below still gets its chance.
			if attr.Val == "" {
				continue
			}
			if !internal.IsValidURL(attr.Val) {
				return AudioInfo{}
			}
			audio.URL = attr.Val
		case "duration":
			audio.Duration = attr.Val
		}
	}

	if audio.URL == "" {
		// A <source> child may declare its own type, which is authoritative.
		audio.URL, audio.Type = p.findSourceURL(n)
	}

	if !internal.IsValidURL(audio.URL) {
		return AudioInfo{}
	}

	// Fill Type from the URL when no <source type> declared one,
	// matching parseVideoNode: "<audio src=…>" otherwise reported an empty Type while a <source>-based audio reported its container MIME type.
	if audio.Type == "" {
		audio.Type = internal.DetectAudioType(audio.URL)
	}

	return audio
}

func (p *Processor) findSourceURL(n *stdxhtml.Node) (url, mediaType string) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == stdxhtml.ElementNode && c.Data == "source" {
			var srcURL, srcType string
			for _, attr := range c.Attr {
				switch attr.Key {
				case "src":
					srcURL = attr.Val
				case "type":
					srcType = attr.Val
				}
			}
			if srcURL != "" {
				return srcURL, srcType
			}
		}
	}
	return "", ""
}

// extractTagAttributes extracts specified attributes from all occurrences of a tag in HTML content,
// stopping once maxMatches values have been collected — checked per VALUE, so a
// tag carrying several requested attributes cannot push the slice past the cap —
// the same raw-match semantics as ScanMediaURLs' maxMatches: the cap bounds the
// scan scratch (a hostile document dense in matching tags previously materialized
// an input-proportional slice before the result cap applied), not the post-filter
// result, which appendUniqueVideoURLs caps separately. A non-positive maxMatches
// collects nothing without scanning (fail-closed).
// This function operates on raw HTML strings before sanitization,
// allowing extraction from tags that might be removed during HTML sanitization (e.g., iframe, embed, object).
func (p *Processor) extractTagAttributes(htmlContent, tagName string, maxMatches int, attrNames ...string) []string {
	results := make([]string, 0, extractTagCap)
	// Fail-closed before any scan work: a non-positive cap collects nothing,
	// not even the first tag discovery.
	if maxMatches <= 0 {
		return results
	}
	// Convert tag name to lowercase once for comparison
	lowerTag := "<" + strings.ToLower(tagName)

	pos := 0
	for pos < len(htmlContent) {
		// Find the next occurrence of the tag using case-insensitive search We'll search in chunks to avoid converting the entire HTML to lowercase
		tagStart := findTagIgnoreCase(htmlContent[pos:], lowerTag)
		if tagStart == -1 {
			break
		}
		tagStart += pos

		// Verify it's a complete tag name (not a partial match)
		if tagStart+len(lowerTag) < len(htmlContent) {
			nextChar := htmlContent[tagStart+len(lowerTag)]
			// The tag name should be followed by whitespace, '>', or '/'
			if nextChar != ' ' && nextChar != '\t' && nextChar != '\n' &&
				nextChar != '\r' && nextChar != '>' && nextChar != '/' {
				pos = tagStart + len(lowerTag)
				continue
			}
		}

		// Find the end of the opening tag,
		// skipping quoted attribute values: HTML permits '>' inside quotes,
		// and cutting at the first one both truncated the value being read and left the scan position inside the tag — any real attribute after a '>' within an earlier quoted value was never reached.
		tagEnd := indexTagEnd(htmlContent[tagStart:])
		if tagEnd == -1 {
			break
		}
		tagEnd += tagStart + 1

		tagContent := htmlContent[tagStart:tagEnd]

		// Extract requested attributes from this tag.
		// The cap is checked per VALUE, inside the loop: a tag carrying both
		// requested attributes appended len(attrNames)-1 values past a per-tag
		// check, contradicting the documented "stopping once maxMatches values
		// have been collected" contract. Check-before-append also makes a
		// non-positive cap collect nothing without scanning further tags.
		for _, attrName := range attrNames {
			if len(results) >= maxMatches {
				// Fail-closed fast path: a non-positive cap must not even walk
				// the remaining tags looking for values it will never keep.
				return results
			}
			if value := extractAttributeValue(tagContent, attrName); value != "" {
				// Attribute values here come from RAW, pre-parse HTML — unlike the DOM paths,
				// no parser has decoded character references yet.
				// Decode exactly one level so URLs extracted from tags the sanitizer removes match their DOM-extracted counterparts ("?a=1&amp;b=2" → "?a=1&b=2").
				results = append(results, htmlstd.UnescapeString(value))
			}
		}

		pos = tagEnd
	}

	return results
}

// indexTagEnd returns the index of the first '>' in s that lies outside a quoted attribute value,
// or -1.
// An unterminated quote falls back to the raw first '>' — the pre-existing truncation behavior (pinned by media_internal_test.go) — so a value is still read from a tag whose source was cut inside a quoted value.
func indexTagEnd(s string) int {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\'':
			end := strings.IndexByte(s[i+1:], s[i])
			if end < 0 {
				return strings.IndexByte(s, '>')
			}
			i += end + 1
		case '>':
			return i
		}
	}
	return -1
}

// findTagIgnoreCase returns the index of the first occurrence of lowerTag (e.g. "<iframe") in html,
// comparing ASCII case-insensitively, or -1 if absent.
// The scan jumps between '<' candidates with the vectorized strings.IndexByte and verifies each with EqualFold,
// so the FIRST match in document order wins regardless of letter case.
// A strings.Index exact-match fast path here would jump to a later exact-case occurrence and permanently skip an earlier mixed-case tag (e.g. <IFRAME> before <iframe>),
// silently dropping its URLs from extraction.
func findTagIgnoreCase(html, lowerTag string) int {
	tagLen := len(lowerTag)
	if tagLen == 0 || len(html) < tagLen {
		return -1
	}
	for i := 0; i+tagLen <= len(html); {
		if html[i] != '<' {
			next := strings.IndexByte(html[i:], '<')
			if next < 0 {
				return -1
			}
			i += next
			continue
		}
		if strings.EqualFold(html[i:i+tagLen], lowerTag) {
			return i
		}
		i++
	}
	return -1
}

// extractAttributeValue extracts a single attribute value from a tag string.
// It handles quoted (single and double) and unquoted attribute values.
// The attribute name is matched case-insensitively (HTML attribute names are case-insensitive, and raw HTML may use any case).
func extractAttributeValue(tagContent, attrName string) string {
	// search is compared byte-for-byte against lowercased content bytes below,
	// so normalize it to lowercase once.
	// Without this,
	// an uppercase attrName would never match (the scan lowercases content but not the search string).
	search := strings.ToLower(attrName) + "="
	searchLen := len(search)
	tagLen := len(tagContent)

	// Case-insensitive search for the attribute
	pos := 0
	for pos <= tagLen-searchLen {
		// Skip quoted attribute values: an occurrence of the name inside another attribute's value (title="video src=here") is text,
		// not an attribute.
		// Advancing to the closing quote keeps name-position matches outside values;
		// an unterminated quote means the tag was truncated inside a value (the caller cut it at a '>'),
		// so no further name-position match is trustworthy.
		if q := tagContent[pos]; q == '"' || q == '\'' {
			end := strings.IndexByte(tagContent[pos+1:], q)
			if end < 0 {
				break
			}
			pos += end + 2
			continue
		}
		match := true
		for j := range searchLen {
			c := tagContent[pos+j]
			sc := search[j]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			if c != sc {
				match = false
				break
			}
		}
		if !match {
			pos++
			continue
		}

		// Verify we're matching a complete attribute name (not a substring).
		// A name character immediately before the match ('-' in "data-src", a letter in "datasrc") rejects it outright.
		// Whitespace or the tag open accepts it. '/' is the remaining case: a legal attribute separator per the HTML5 tokenizer (a parse error the parser recovers from — <iframe/src="…"> yields a real src attribute),
		// but also a legal character INSIDE an unquoted value (title=/a/src=b.mp4 — the tokenizer consumes "/a/src=b.mp4" as title's value and parses no src at all).
		// Disambiguate by walking the '/' run back to the segment since the last tag boundary: a segment containing '=' means the match sits inside an unquoted value and is rejected;
		// a bare tag name ("<iframe") or an adjacent separator means a real boundary.
		if pos > 0 {
			prev := tagContent[pos-1]
			accept := false
			switch {
			case internal.IsHTML5ASCIIWhitespace(prev) || prev == '<':
				accept = true
			case prev == '/':
				sep := pos - 1
				for sep >= 0 && tagContent[sep] == '/' {
					sep--
				}
				if sep < 0 || internal.IsHTML5ASCIIWhitespace(tagContent[sep]) || tagContent[sep] == '<' {
					// The '/' run sits directly after whitespace, the tag open,
					// or the string start: a separator run.
					accept = true
				} else {
					start := sep
					for start >= 0 {
						c := tagContent[start]
						if internal.IsHTML5ASCIIWhitespace(c) || c == '<' || c == '>' || c == '"' || c == '\'' {
							break
						}
						start--
					}
					accept = !strings.Contains(tagContent[start+1:sep+1], "=")
				}
			}
			if !accept {
				pos++
				continue
			}
		}

		valueStart := pos + searchLen

		// Skip all five HTML5 whitespace bytes after '='.
		for valueStart < tagLen && internal.IsHTML5ASCIIWhitespace(tagContent[valueStart]) {
			valueStart++
		}

		if valueStart >= tagLen {
			return ""
		}

		// Extract quoted or unquoted value
		switch tagContent[valueStart] {
		case '"', '\'':
			quote := tagContent[valueStart]
			valueStart++
			valueEnd := strings.IndexByte(tagContent[valueStart:], quote)
			if valueEnd == -1 {
				return strings.TrimSpace(tagContent[valueStart:])
			}
			return strings.TrimSpace(tagContent[valueStart : valueStart+valueEnd])
		default:
			valueEnd := valueStart
			for valueEnd < tagLen {
				c := tagContent[valueEnd]
				if c == '>' || internal.IsHTML5ASCIIWhitespace(c) {
					break
				}
				valueEnd++
			}
			return strings.TrimSpace(tagContent[valueStart:valueEnd])
		}
	}

	return ""
}
