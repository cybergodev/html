package internal

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// Video and audio MIME types
	mimeMP4       = "video/mp4"
	mimeWebM      = "video/webm"
	mimeOGGVideo  = "video/ogg"
	mimeQuicktime = "video/quicktime"
	mimeAVI       = "video/x-msvideo"
	mimeWMV       = "video/x-ms-wmv"
	mimeFLV       = "video/x-flv"
	mimeMKV       = "video/x-matroska"
	mime3GP       = "video/3gpp"

	mimeMPEG  = "audio/mpeg"
	mimeWAV   = "audio/wav"
	mimeOGG   = "audio/ogg"
	mimeM4A   = "audio/mp4"
	mimeAAC   = "audio/aac"
	mimeFLAC  = "audio/flac"
	mimeWMA   = "audio/x-ms-wma"
	mimeOpus  = "audio/opus"
	mimeEmbed = "embed"
)

// videoExtensions and audioExtensions map file extensions to MIME types for the regex/tag-based media extraction in the public package. They intentionally overlap on ".ogg": an OGG container can carry either video (Theora) or audio (Vorbis/Opus), and the extension alone cannot disambiguate, so a single ".ogg" URL is detected as both video (video/ogg) and audio (audio/ogg) and may appear in both Result.Videos and Result.Audios. The audio-only variant ".oga" is listed only under audioExtensions.
var (
	// Video extensions for video-specific detection
	videoExtensions = map[string]string{
		".mp4": mimeMP4, ".m4v": mimeMP4, ".webm": mimeWebM,
		".ogg": mimeOGGVideo, ".mov": mimeQuicktime, ".avi": mimeAVI,
		".wmv": mimeWMV, ".flv": mimeFLV, ".mkv": mimeMKV,
		".3gp": mime3GP,
	}

	// Audio extensions for audio-specific detection
	audioExtensions = map[string]string{
		".mp3": mimeMPEG, ".wav": mimeWAV, ".ogg": mimeOGG,
		".oga": mimeOGG, ".m4a": mimeM4A, ".aac": mimeAAC,
		".flac": mimeFLAC, ".wma": mimeWMA, ".opus": mimeOpus,
	}

	embedPatterns = []string{
		"youtube.com/embed/",
		"youtube-nocookie.com/embed/",
		"player.vimeo.com/video/",
		"dailymotion.com/embed/",
		"player.youku.com/",
		"v.qq.com/",
		"bilibili.com/",
	}

	// mediaExtSignatures lists the media file-extension signatures (".mp4",
	// ".mp3", ...). Every entry begins with '.',
	// so a match can only start at a '.' byte — the HasMediaReference scan jumps dot-to-dot instead of visiting every byte.
	mediaExtSignatures []string

	// mediaEmbedScanClass maps each byte to a dense bucket id (1+) for the embed-host signature buckets that begin with it, or 0 when no embed signature starts with that byte; mediaEmbedScanBuckets[id-1] is the bucket assigned class id. The embed scan in HasMediaReference consults this class table per input byte (dual-case registered, so no per-byte case-fold branch). uint16 like every densifyFirstByteIndex table: every bucket stays representable.
	mediaEmbedScanClass   [256]uint16
	mediaEmbedScanBuckets [][]string

	// mediaEmbedGateCom reports whether every embed signature contains ".com/",
	// which licenses HasMediaReference's presence pre-gate:
	// content without that substring cannot match any embed signature,
	// so the per-byte embed scan is skipped entirely.
	// init clears the flag if a future pattern breaks the invariant, and the scan then always runs.
	mediaEmbedGateCom = true

	// embedHostGateSig is the substring every current embed signature shares and the pre-gate below searches for.
	embedHostGateSig = ".com/"
)

func init() {
	// Extension signatures all begin with '.' by construction (the maps are keyed by dot-prefixed extensions); sorted so the scan order is deterministic across runs.
	for ext := range videoExtensions {
		mediaExtSignatures = append(mediaExtSignatures, ext)
	}
	for ext := range audioExtensions {
		mediaExtSignatures = append(mediaExtSignatures, ext)
	}
	slices.Sort(mediaExtSignatures)
	// ".ogg" is deliberately listed in both extension maps (an OGG container may hold video or audio);
	// compact the sorted list so the scan checks it once.
	mediaExtSignatures = slices.Compact(mediaExtSignatures)

	// Embed signatures are indexed under BOTH ASCII cases of their first byte (e.g.
	// under both 'y' and 'Y'), so the scan looks up its bucket directly without a per-byte case-fold branch; the match itself (AsciiFoldHasPrefix) is still case-insensitive over the whole signature.
	var embedIndexed [256][]string
	for _, pattern := range embedPatterns {
		if pattern == "" {
			continue
		}
		registerDualCase(&embedIndexed, pattern)
		if !strings.Contains(pattern, embedHostGateSig) {
			mediaEmbedGateCom = false
		}
	}
	// Densify the non-empty buckets behind the one-byte class table — via the shared helper (see densifyFirstByteIndex in scorer.go).
	mediaEmbedScanClass, mediaEmbedScanBuckets = densifyFirstByteIndex(embedIndexed)
}

// IsVideoURL checks if a URL is a video based on extension or embed pattern
func IsVideoURL(url string) bool {
	lowerURL := strings.ToLower(url)
	return detectVideoType(lowerURL) != "" || hasEmbedPattern(lowerURL)
}

// IsEmbedVideoURL reports whether src qualifies an iframe/embed/object element as a video source:
// a usable URL that IsVideoURL accepts.
// It is the single source for links.go's extractEmbedLinks and media.go's parse{Iframe,Embed}Node — the predicate was previously composed independently in both files and agreed only by manual discipline, so any one-sided change would have made ExtractAllLinks and Result.Videos disagree about the same element.
func IsEmbedVideoURL(src string) bool {
	return IsValidURL(src) && IsVideoURL(src)
}

// DetectVideoType detects the video MIME type from a URL
func DetectVideoType(url string) string {
	lowerURL := strings.ToLower(url)
	if mimeType := detectVideoType(lowerURL); mimeType != "" {
		return mimeType
	}
	if hasEmbedPattern(lowerURL) {
		return mimeEmbed
	}
	return ""
}

// DetectAudioType detects the audio MIME type from a URL
func DetectAudioType(url string) string {
	lowerURL := strings.ToLower(url)
	return detectAudioType(lowerURL)
}

// detectMediaTypeByExtension returns the MIME type for url based on a trailing extension in exts.
// Query parameters and fragments are stripped first so that URLs like "song.mp3?v=2#audio" still match. The two callers pass the video and audio extension maps, which intentionally overlap on ".ogg" (see the comment above videoExtensions); the last-dot extraction below performs a single O(1) lookup per map, so the overlap cannot make iteration order matter.
//
// Instead of iterating every extension with strings.HasSuffix (O(n) map iteration),
// it extracts the suffix after the last '.' and does a single O(1) map lookup.
// This is both faster (one hash lookup vs n suffix comparisons) and more correct:
// the longest trailing extension wins deterministically.
func detectMediaTypeByExtension(url string, exts map[string]string) string {
	// Remove query parameters and fragments
	if idx := strings.IndexByte(url, '?'); idx >= 0 {
		url = url[:idx]
	}
	if idx := strings.IndexByte(url, '#'); idx >= 0 {
		url = url[:idx]
	}

	// Extract the file extension: everything from the last '.' onward.
	// A direct map lookup replaces the O(n) iteration of HasSuffix checks.
	dotIdx := strings.LastIndexByte(url, '.')
	if dotIdx < 0 {
		return ""
	}
	return exts[url[dotIdx:]]
}

// detectVideoType performs lookup for video extensions.
// Handles URLs with query parameters and fragments by stripping them first.
func detectVideoType(url string) string {
	return detectMediaTypeByExtension(url, videoExtensions)
}

// detectAudioType performs lookup for audio extensions.
// Handles URLs with query parameters and fragments by stripping them first.
func detectAudioType(url string) string {
	return detectMediaTypeByExtension(url, audioExtensions)
}

// hasEmbedPattern reports whether url contains a known embed-host pattern at a domain boundary:
// the character before the match must be start-of-string,
// '/', or '.' (the subdomain separator).
// A plain substring match also hit lookalike hosts such as fakebilibili.com or x-youtubeknockoff embeds, which contain the pattern but are unrelated domains and were misclassified as embed videos.
func hasEmbedPattern(url string) bool {
	for _, pattern := range embedPatterns {
		if embedPatternAtBoundary(url, pattern) {
			return true
		}
	}
	return false
}

// embedPatternAtBoundary reports whether pattern occurs in url at a domain boundary (start-of-string, '/', or '.'); see hasEmbedPattern. Factored out so EmbedPlatformName can classify WHICH platform matched without a bare substring test.
func embedPatternAtBoundary(url, pattern string) bool {
	start := 0
	for {
		idx := strings.Index(url[start:], pattern)
		if idx < 0 {
			return false
		}
		idx += start
		if idx == 0 || url[idx-1] == '/' || url[idx-1] == '.' {
			return true
		}
		start = idx + 1
	}
}

// embedPlatformLabels maps the embed-host patterns of the supported embed platforms (the only ones the embed title fallback ever named) to their labels. Kept in sync with embedPatterns by construction: both lists are lowercase host paths, and the label lookup runs the same boundary-checked match.
var embedPlatformLabels = [...]struct{ pattern, label string }{
	{"youtube.com/embed/", "YouTube"},
	{"youtube-nocookie.com/embed/", "YouTube"},
	{"player.vimeo.com/video/", "Vimeo"},
	{"dailymotion.com/embed/", "Dailymotion"},
}

// EmbedPlatformName returns the human-readable platform label ("YouTube",
// "Vimeo", "Dailymotion") when url points at that platform's known embed host, or "" otherwise.
// Exported for links.go's embed title fallback,
// whose bare-substring form titled a URL on ANY host containing "youtube" (notyoutube.com included); the boundary-checked match here is the same discipline hasEmbedPattern applies to classification.
func EmbedPlatformName(url string) string {
	lowerURL := strings.ToLower(url)
	for _, p := range embedPlatformLabels {
		if embedPatternAtBoundary(lowerURL, p.pattern) {
			return p.label
		}
	}
	return ""
}

// HasMediaReference reports whether content contains a byte sequence that could form a media URL:
// a recognized media file extension (".mp4", ".mp3",
// ...) or a known embed-host pattern ("youtube.com/embed/", ...).
// The scan is allocation-free and ASCII case-insensitive.
//
// Extension signatures begin with '.', so they are matched at '.' positions only (IndexByte jumps).
// Embed signatures all contain ".com/";
// when that substring is absent the per-byte embed dispatch (see mediaEmbedScanClass and mediaEmbedScanBuckets) is skipped entirely, and otherwise it runs over every byte.
//
// This is a necessary condition for the public package's media scans to match anything:
// a video/audio regex match, or an iframe/embed/object source that resolves to a video,
// always contains one of these substrings.
// Callers therefore use a false result to skip those expensive scans with no change in output;
// a false result provably implies the scans would have been empty.
//
// A prefix (not suffix-delimited) match is used for extensions:
// the regex can match an extension even when immediately followed by other characters,
// so any occurrence must be treated as a potential match to avoid a false negative.
func HasMediaReference(content string) bool {
	// Extension signatures and the ".com/" embed pre-gate can only match at a '.' byte,
	// so the scan jumps dot-to-dot via vectorized IndexByte instead of visiting every byte.
	// On media-free documents (the common case) whole text spans the former per-byte pass walked are skipped.
	foundEmbedHost := false
	for i := 0; i < len(content); {
		j := strings.IndexByte(content[i:], '.')
		if j < 0 {
			break
		}
		i += j
		for _, sig := range mediaExtSignatures {
			if AsciiFoldHasPrefix(content[i:], sig) {
				return true
			}
		}
		if !foundEmbedHost && AsciiFoldHasPrefix(content[i:], embedHostGateSig) {
			foundEmbedHost = true
		}
		i++
	}
	// Every embed signature contains ".com/",
	// so content without that substring cannot match one and the per-byte embed scan is skipped entirely (mediaEmbedGateCom licenses this invariant; init clears the flag if a future pattern breaks it).
	if mediaEmbedGateCom && !foundEmbedHost {
		return false
	}
	// Embed signatures begin with letters, so they need the per-byte dispatch over the whole content;
	// mediaEmbedScanClass (dual-case registered) rejects non-candidate bytes with a single one-byte table load.
	for i := range len(content) {
		if class := mediaEmbedScanClass[content[i]]; class != 0 {
			for _, sig := range mediaEmbedScanBuckets[class-1] {
				if AsciiFoldHasPrefix(content[i:], sig) {
					return true
				}
			}
		}
	}
	return false
}

// AsciiFoldHasPrefix reports whether s begins with prefix, comparing ASCII bytes case-insensitively on BOTH sides so a prefix that is not pre-lowercased (e.g. a filesystem path) folds correctly. Non-ASCII bytes compare exactly, so no rune is split. The single spelling shared by the media scanner, the sanitizer's scheme policy, and the root package's path containment check.
func AsciiFoldHasPrefix(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		p := prefix[i]
		if p >= 'A' && p <= 'Z' {
			p += 32
		}
		if c != p {
			return false
		}
	}
	return true
}

// mediaURLRunDisallowed lists the bytes excluded by the media-URL run class [^\s<>"',;)}\]]:
// Go's regexp \s is [\t\n\f\r ],
// plus the nine delimiters that terminate a URL in running HTML text ('\' is written escaped in the class only to close it — a backslash IS an allowed run byte).
const mediaURLRunDisallowed = "\t\n\f\r <>\"',;)}]"

// mediaURLRunAllowed is the complement of mediaURLRunDisallowed,
// precomputed for the per-byte scan loop in matchMediaURLAt.
var mediaURLRunAllowed = func() [256]bool {
	var allowed [256]bool
	for i := range allowed {
		allowed[i] = true
	}
	for _, b := range []byte(mediaURLRunDisallowed) {
		allowed[b] = false
	}
	return allowed
}()

// registerDualCase appends entry to its first-byte bucket idx[first] and, for an ASCII letter,
// under the opposite case as well,
// so scans can look the bucket up directly without a per-byte case-fold branch.
// It backs both first-byte indexes in this file (init's signature table and indexURLExtensions),
// which previously spelled the case-pair logic out twice.
func registerDualCase(idx *[256][]string, entry string) {
	first := entry[0]
	idx[first] = append(idx[first], entry)
	var other byte
	if first >= 'a' && first <= 'z' {
		other = first - 32
	} else if first >= 'A' && first <= 'Z' {
		other = first + 32
	}
	if other != 0 {
		idx[other] = append(idx[other], entry)
	}
}

// indexURLExtensions builds a first-byte index over the extensions (without the leading '.') of an extension→MIME map, registering each under both ASCII cases of its first byte so the scanner dispatches without a case-fold branch.
func indexURLExtensions(exts map[string]string) [256][]string {
	var idx [256][]string
	for ext := range exts {
		e := strings.TrimPrefix(ext, ".")
		if e == "" {
			continue
		}
		registerDualCase(&idx, e)
	}
	return idx
}

// videoURLExtIndex / audioURLExtIndex index the extension alternations of the media-URL pattern,
// derived from the same maps DetectVideoType/DetectAudioType consult so the scanner and the classifier cannot drift apart.
var (
	videoURLExtIndex = indexURLExtensions(videoExtensions)
	audioURLExtIndex = indexURLExtensions(audioExtensions)
)

// mediaURLMaxRun bounds the URL run length,
// mirroring the {1,500} quantifier of the pattern ScanMediaURLs replaces.
const mediaURLMaxRun = 500

// nextHTTPCandidate returns the position of the first 'h' or 'H' at or after from,
// using two vectorized IndexByte searches.
func nextHTTPCandidate(s string, from int) (int, bool) {
	lo := strings.IndexByte(s[from:], 'h')
	hi := strings.IndexByte(s[from:], 'H')
	switch {
	case lo < 0:
		if hi < 0 {
			return 0, false
		}
		return from + hi, true
	case hi < 0 || lo < hi:
		return from + lo, true
	default:
		return from + hi, true
	}
}

// matchMediaURLAt reports the media-URL match starting at candidate position p ('h' or 'H'),
// or "" when the pattern does not match there.
// It reproduces the leftmost-first semantics of (?i)https?://[^\s<>"',;)}\]]{1,500}\.(?:ext|...):
// a fold-case "https?://" prefix, a greedy run of allowed bytes capped at mediaURLMaxRun,
// then a greedy one-byte-at-a-time backoff to the rightmost '.' + extension that fits.
func matchMediaURLAt(s string, p int, exts *[256][]string) string {
	n := len(s)
	if !AsciiFoldHasPrefix(s[p:], "http") {
		return ""
	}
	q := p + 4
	if q < n && (s[q] == 's' || s[q] == 'S') {
		q++
	}
	if !AsciiFoldHasPrefix(s[q:], "://") {
		return ""
	}
	q += 3

	// Greedy run of allowed bytes. runEnd lands on the first disallowed byte,
	// the end of input, or the {1,500} cap — which counts RUNES,
	// matching the quantifier of the regex this reproduces: Go's regexp counts repetitions in runes,
	// and a byte-counted cap truncated multibyte URLs (a 250-CJK- character URL is 750 bytes) that the oracle pattern still matched.
	runEnd := q
	runes := 0
	for runEnd < n && runes < mediaURLMaxRun && mediaURLRunAllowed[s[runEnd]] {
		_, width := utf8.DecodeRuneInString(s[runEnd:])
		runEnd += width
		runes++
	}
	if runEnd == q {
		return "" // {1,500} requires at least one byte
	}

	// Back off from the longest run: the match ends after the first (rightmost)
	// '.' that a known extension follows.
	for e := runEnd; e > q; e-- {
		if e >= n || s[e] != '.' || e+1 >= n {
			continue
		}
		for _, ext := range exts[s[e+1]] {
			end := e + 1 + len(ext)
			if end <= n && AsciiFoldHasPrefix(s[e+1:end], ext) {
				return s[p:end]
			}
		}
	}
	return ""
}

// ScanMediaURLs reports every substring of html matching the media-URL pattern for the chosen extension set (video: mp4/webm/…, audio: mp3/wav/…), in document order, invoking onURL for each until maxMatches URLs have been reported or onURL returns false. It is a hand-rolled equivalent of the two regexes the library previously compiled for this purpose: the profiler attributed roughly half of media-path CPU to the regexp engine stepping over every document byte, while the pattern's shape — a fold-case literal prefix,
// a bounded run over an explicit byte set,
// and a fixed-length suffix — admits a direct scan that touches only candidate bytes.
//
// CONCURRENCY: html may alias a caller-owned byte slice.
// extractMedia passes the zero-copy decoded document straight from detectAndConvertToUTF8StringCore,
// whose (unsafe) contract permits that aliasing,
// so onURL receives substrings that share memory with that slice.
// A caller that retains a match past the scan must copy it before the slice is reused or mutated (appendUniqueVideoURLs and addVideo/addAudio in the html package copy at the append site).
func ScanMediaURLs(html string, video bool, maxMatches int, onURL func(string) bool) {
	if maxMatches <= 0 || onURL == nil {
		return
	}
	// The index tables are 6 KiB ([256][]string);
	// pass a pointer — a value parameter copied the whole array into matchMediaURLAt's frame on every call, once per candidate byte in the document.
	exts := &audioURLExtIndex
	if video {
		exts = &videoURLExtIndex
	}
	matches := 0
	i := 0
	for matches < maxMatches {
		p, ok := nextHTTPCandidate(html, i)
		if !ok {
			return
		}
		if match := matchMediaURLAt(html, p, exts); match != "" {
			matches++
			if !onURL(match) {
				return
			}
			i = p + len(match)
		} else {
			i = p + 1
		}
	}
}
