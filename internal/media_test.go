package internal

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// TestIsVideoURL tests video URL detection
func TestIsVideoURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want bool
	}{
		{
			name: "YouTube embed URL",
			url:  "https://www.youtube.com/embed/123456",
			want: true,
		},
		{
			name: "Vimeo embed URL",
			url:  "https://player.vimeo.com/video/123456",
			want: true,
		},
		{
			name: "Dailymotion embed URL",
			url:  "https://www.dailymotion.com/embed/video/123456",
			want: true,
		},
		{
			name: "MP4 file extension",
			url:  "https://example.com/video.MP4",
			want: true,
		},
		{
			name: "WebM file extension",
			url:  "https://example.com/video.webm",
			want: true,
		},
		{
			name: "OGG video extension",
			url:  "https://example.com/video.ogg",
			want: true,
		},
		{
			name: "MOV file extension",
			url:  "https://example.com/video.mov",
			want: true,
		},
		{
			name: "AVI file extension",
			url:  "https://example.com/video.avi",
			want: true,
		},
		{
			name: "WMV file extension",
			url:  "https://example.com/video.wmv",
			want: true,
		},
		{
			name: "FLV file extension",
			url:  "https://example.com/video.flv",
			want: true,
		},
		{
			name: "MKV file extension",
			url:  "https://example.com/video.mkv",
			want: true,
		},
		{
			name: "M4V file extension",
			url:  "https://example.com/video.m4v",
			want: true,
		},
		{
			name: "3GP file extension",
			url:  "https://example.com/video.3gp",
			want: true,
		},
		{
			name: "non-video URL",
			url:  "https://example.com/page.html",
			want: false,
		},
		{
			name: "image URL",
			url:  "https://example.com/image.jpg",
			want: false,
		},
		{
			name: "empty string",
			url:  "",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsVideoURL(tt.url); got != tt.want {
				t.Errorf("IsVideoURL() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestDetectVideoType tests video type detection
func TestDetectVideoType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "MP4 file",
			url:  "https://example.com/video.mp4",
			want: "video/mp4",
		},
		{
			name: "WebM file",
			url:  "https://example.com/video.webm",
			want: "video/webm",
		},
		{
			name: "OGG file",
			url:  "https://example.com/video.ogg",
			want: "video/ogg",
		},
		{
			name: "MOV file",
			url:  "https://example.com/video.mov",
			want: "video/quicktime",
		},
		{
			name: "AVI file",
			url:  "https://example.com/video.avi",
			want: "video/x-msvideo",
		},
		{
			name: "WMV file",
			url:  "https://example.com/video.wmv",
			want: "video/x-ms-wmv",
		},
		{
			name: "FLV file",
			url:  "https://example.com/video.flv",
			want: "video/x-flv",
		},
		{
			name: "MKV file",
			url:  "https://example.com/video.mkv",
			want: "video/x-matroska",
		},
		{
			name: "M4V file",
			url:  "https://example.com/video.m4v",
			want: "video/mp4",
		},
		{
			name: "3GP file",
			url:  "https://example.com/video.3gp",
			want: "video/3gpp",
		},
		{
			name: "YouTube embed",
			url:  "https://www.youtube.com/embed/123456",
			want: "embed",
		},
		{
			name: "Vimeo embed",
			url:  "https://player.vimeo.com/video/123456",
			want: "embed",
		},
		{
			name: "unknown video type",
			url:  "https://example.com/video.unknown",
			want: "",
		},
		{
			name: "non-video URL",
			url:  "https://example.com/page.html",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectVideoType(tt.url); got != tt.want {
				t.Errorf("DetectVideoType() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestDetectAudioType tests audio type detection
func TestDetectAudioType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "MP3 file",
			url:  "https://example.com/audio.mp3",
			want: "audio/mpeg",
		},
		{
			name: "WAV file",
			url:  "https://example.com/audio.wav",
			want: "audio/wav",
		},
		{
			name: "OGG audio file",
			url:  "https://example.com/audio.ogg",
			want: "audio/ogg",
		},
		{
			name: "OGA file",
			url:  "https://example.com/audio.oga",
			want: "audio/ogg",
		},
		{
			name: "M4A file",
			url:  "https://example.com/audio.m4a",
			want: "audio/mp4",
		},
		{
			name: "AAC file",
			url:  "https://example.com/audio.aac",
			want: "audio/aac",
		},
		{
			name: "FLAC file",
			url:  "https://example.com/audio.flac",
			want: "audio/flac",
		},
		{
			name: "WMA file",
			url:  "https://example.com/audio.wma",
			want: "audio/x-ms-wma",
		},
		{
			name: "Opus file",
			url:  "https://example.com/audio.opus",
			want: "audio/opus",
		},
		{
			name: "unknown audio type",
			url:  "https://example.com/audio.unknown",
			want: "",
		},
		{
			name: "non-audio URL",
			url:  "https://example.com/page.html",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectAudioType(tt.url); got != tt.want {
				t.Errorf("DetectAudioType() = %v, want %v", got, tt.want)
			}
		})
	}
}

// BenchmarkIsVideoURL benchmarks video URL detection
func BenchmarkIsVideoURL(b *testing.B) {
	urls := []string{
		"https://example.com/video.mp4",
		"https://www.youtube.com/embed/123456",
		"https://example.com/page.html",
	}

	b.ResetTimer()
	for b.Loop() {
		for _, url := range urls {
			IsVideoURL(url)
		}
	}
}

// BenchmarkDetectVideoType benchmarks video type detection
func BenchmarkDetectVideoType(b *testing.B) {
	url := "https://example.com/video.mp4"

	b.ResetTimer()
	for b.Loop() {
		DetectVideoType(url)
	}
}

// BenchmarkDetectAudioType benchmarks audio type detection
func BenchmarkDetectAudioType(b *testing.B) {
	url := "https://example.com/audio.mp3"

	b.ResetTimer()
	for b.Loop() {
		DetectAudioType(url)
	}
}

// TestHasMediaReference tests the allocation-free media-reference pre-filter that
// gates the expensive regex/raw-HTML media scans. It must never return false for
// content that the regex/tag scan could match (no false negatives), and must return
// false for ordinary text so the scans are skipped on the common no-media path.
func TestHasMediaReference(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    bool
	}{
		// Negatives: ordinary content that must not trigger the media scans.
		{name: "empty", content: "", want: false},
		{name: "plain text", content: "no media here, just words", want: false},
		{name: "non-media extensions", content: `<a href="page.html">x</a> <img src="a.jpg">`, want: false},
		{name: "dots but no media ext", content: "version 1.2.3 and 3.14159", want: false},

		// Positives: media file extensions (case-insensitive).
		{name: "mp4 extension", content: `<video src="https://x.com/v.mp4">`, want: true},
		{name: "uppercase MP3", content: "see HTTPS://X.COM/A.MP3 here", want: true},
		{name: "webm", content: "clip.webm", want: true},
		{name: "flac", content: "song.FLAC", want: true},
		{name: "extension inside longer token", content: "blobv.mp4extra", want: true},

		// Positives: embed-host patterns without a file extension.
		{name: "youtube embed", content: `<iframe src="https://www.youtube.com/embed/abc"></iframe>`, want: true},
		{name: "vimeo embed uppercase host", content: "WWW.PLAYER.VIMEO.COM/VIDEO/123", want: true},
		{name: "bilibili", content: "player.bilibili.com/page", want: true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := HasMediaReference(tt.content); got != tt.want {
				t.Errorf("HasMediaReference(%q) = %v, want %v", tt.content, got, tt.want)
			}
		})
	}
}

// BenchmarkHasMediaReference benchmarks the gate on a no-media document (the common
// path) so the cost of the pre-filter itself stays visible and bounded.
func BenchmarkHasMediaReference(b *testing.B) {
	content := "<html><body><p>" + strings.Repeat("the quick brown fox jumps over the lazy dog. ", 2000) + "</p></body></html>"
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = HasMediaReference(content)
	}
}

// hasMediaReferencePerByte is the reference implementation the dot-jump
// HasMediaReference is differentially tested against: the former single pass
// over every byte, dispatching each byte through the full signature table
// (extensions and embed-host patterns alike). It is intentionally spelled
// independently of the production tables so a future index bug cannot make the
// comparison vacuous.
func hasMediaReferencePerByte(content string) bool {
	sigs := make([]string, 0, len(videoExtensions)+len(audioExtensions)+len(embedPatterns))
	for ext := range videoExtensions {
		sigs = append(sigs, ext)
	}
	for ext := range audioExtensions {
		sigs = append(sigs, ext)
	}
	sigs = append(sigs, embedPatterns...)

	for i := range len(content) {
		for _, sig := range sigs {
			if len(content)-i >= len(sig) && asciiFoldHasPrefix(content[i:], sig) {
				return true
			}
		}
	}
	return false
}

// TestHasMediaReferenceMatchesPerByteScan locks the production dot-jump +
// embed-gate scan to the plain per-byte reference over the curated corpus,
// structured compositions, and deterministic pseudo-random strings built from
// signature fragments — the shapes where a jump-based scan most plausibly
// misses a match (a signature split across fragment boundaries, uppercase
// forms the ".com/" gate must still find, truncated signatures at the end of
// content).
func TestHasMediaReferenceMatchesPerByteScan(t *testing.T) {
	t.Parallel()

	corpus := []string{
		"",
		".",
		"..",
		"no media here, just words",
		`<a href="page.html">x</a> <img src="a.jpg">`,
		"version 1.2.3 and 3.14159",
		`<video src="https://x.com/v.mp4">`,
		"see HTTPS://X.COM/A.MP3 here",
		"clip.webm",
		"song.FLAC",
		"blobv.mp4extra",
		`<iframe src="https://www.youtube.com/embed/abc"></iframe>`,
		"WWW.PLAYER.VIMEO.COM/VIDEO/123",
		"player.bilibili.com/page",
		"youtube-nocookie.com/embed/x",
		"dailymotion.com/embed/y",
		"player.youku.com/z",
		"v.qq.com/w",
		// ".com/" present but no embed signature follows it.
		"see example.com/page for more",
		"WWW.EXAMPLE.COM/PAGE",
		// Media extension with mixed case and trailing content.
		".MP4", ".Mp4!", "a.WMV", ".3GP", "x.oga", ".OPUS",
		// Signatures truncated at the very end of the content.
		"watch this .mp", "https://x.com/v.mp", "youtube.com/embe",
		"player.vimeo.com/video", ".web", "embed at end bilibili.co",
		// Extension-like dots that are not signatures, adjacent to real ones.
		"a.b.c.mp4.d.e",
		"notes...MKV...",
		// CJK text with dots.
		"这是中文文本。没有媒体。第二句. With a dot.",
	}
	// Signature fragments for pseudo-random composition: every proper prefix
	// and suffix of every signature, plus filler bytes.
	fragments := []string{" ", "<", ">", "\"", "=", "/", "a", "Z", "0", "."}
	for _, sig := range append(
		append(append([]string{}, keysOf(videoExtensions)...), keysOf(audioExtensions)...),
		embedPatterns...) {
		for i := 1; i < len(sig); i++ {
			fragments = append(fragments, sig[:i], sig[i:])
		}
		fragments = append(fragments, strings.ToUpper(sig), sig)
	}
	rng := rand.New(rand.NewSource(20261209))
	for range 500 {
		var sb strings.Builder
		for range rng.Intn(12) {
			sb.WriteString(fragments[rng.Intn(len(fragments))])
		}
		corpus = append(corpus, sb.String())
	}

	for _, content := range corpus {
		if got, want := HasMediaReference(content), hasMediaReferencePerByte(content); got != want {
			t.Errorf("HasMediaReference(%q) = %v, per-byte reference = %v", content, got, want)
		}
	}
}

// keysOf lists the keys of an extension map (test helper for the corpus above).
func keysOf(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// TestDetectMediaTypeByExtension covers the query/fragment stripping and the
// case-sensitive HasSuffix contract of detectMediaTypeByExtension. The existing
// detectVideoType/detectAudioType tests exercise this only incidentally through
// the full extractor; these cases pin the boundaries directly.
func TestDetectMediaTypeByExtension(t *testing.T) {
	t.Parallel()

	exts := map[string]string{
		".mp4": "video/mp4",
		".mp3": "audio/mpeg",
		".ogg": "audio/ogg",
	}

	tests := []struct {
		name string
		url  string
		want string
	}{
		{"plain extension", "clip.mp4", "video/mp4"},
		{"query stripped", "song.mp3?v=2", "audio/mpeg"},
		{"fragment stripped", "song.mp3#audio", "audio/mpeg"},
		{"query then fragment", "song.mp3?v=2&t=1#audio", "audio/mpeg"},
		{"only fragment", "clip.mp4#frag", "video/mp4"},
		{"uppercase extension no match", "song.MP3", ""}, // HasSuffix is case-sensitive
		{"unknown extension", "song.xyz", ""},
		{"no extension", "song", ""},
		{"empty url", "", ""},
		{"path segment not extension", "http://host/mp3", ""}, // ends with /mp3, not .mp3
		{"extension mid-path", "song.mp3.txt", ""},            // ends with .txt, not .mp3
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectMediaTypeByExtension(tt.url, exts); got != tt.want {
				t.Errorf("detectMediaTypeByExtension(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

// oracleVideoRegex / oracleAudioRegex are byte-for-byte copies of the two media
// URL regexes ScanMediaURLs replaced. They exist only in this test file as the
// differential-equivalence oracle: the scanner must reproduce FindAllString's
// matches exactly, forever.
var (
	oracleVideoRegex = regexp.MustCompile(`(?i)https?://[^\s<>"',;)}\]]{1,500}\.(?:mp4|webm|ogg|mov|avi|wmv|flv|mkv|m4v|3gp)`)
	oracleAudioRegex = regexp.MustCompile(`(?i)https?://[^\s<>"',;)}\]]{1,500}\.(?:mp3|wav|ogg|m4a|aac|flac|wma|opus|oga)`)
)

// scanMediaURLsForTest collects ScanMediaURLs matches into a slice, mirroring
// FindAllString's collect-at-most-cap semantics.
func scanMediaURLsForTest(html string, video bool, cap int) []string {
	var out []string
	ScanMediaURLs(html, video, cap, func(url string) bool {
		out = append(out, url)
		return true
	})
	return out
}

// TestScanMediaURLsMatchesRegex runs the scanner against both oracle regexes on
// a corpus of hand-picked edge cases (greedy backoff, caps, case folding,
// disallowed bytes, adjacency) plus deterministic pseudo-random inputs.
func TestScanMediaURLsMatchesRegex(t *testing.T) {
	corpus := []string{
		`<video src="https://cdn.example.com/v/1.mp4"></video>`,
		`https://x.test/a.mp4`,
		`HTTPS://X.TEST/A.MP4`,
		`hTtPs://x.test/a.Mp4?t=1`,
		`http://x.test/a.mp4#frag`,
		`https://x.test/a.mp4.mp3`,    // greedy: longest run, rightmost ext
		`https://x.test/a.mp4zz`,      // ext mid-run, match ends early
		`https://x.test/a.ogg`,        // in both extension sets
		`https://x.test/a.oga`,        // audio only
		`https://x.test/a.mp3`,        // audio only
		`https://x.test/`,             // empty run: no match
		`https://<img>`,               // run starts with disallowed byte
		`https://x`,                   // no dot: no match
		`https://x.`,                  // dot with nothing after: no match
		`https://x.mp`,                // incomplete ext: no match
		`xhttps://a.mp4`,              // match starts at inner h
		`https://a.mp4https://b.mp3`,  // adjacent URLs, non-overlapping
		`https://a.mp4;https://b.mp4`, // ';' terminates the run
		`https://a b.mp4`,             // space terminates the run → no .mp4
		`see https://cdn/v/1.mp4, and (https://cdn/v/2.webm) ok`,
		`<a href="https://s.test/t.wav">w</a>`,
		`https://p.test/dir.d/x.mov?q="quoted"`,
		`https://p.test/'sq.mp4'`,
		`https://p.test/)par.mp4(`,
		`https://p.test/}brace.mp4{`,
		`https://p.test/]bracket.mp4[`,
		`https://p.test/\back.mp4`,
		`https://h.test/` + strings.Repeat("a", 600) + `.mp4`,  // run capped at 500
		`https://h.test/` + strings.Repeat("ab.", 300) + `mp4`, // many dots, rightmost wins
		`https://e.test/e.mp4.mp4.mp4`,
		`no urls here at all`,
		``,
		`h h h hthttp://a.mp4`,
		`httpa://a.mp4`,
		`https:/a.mp4`,
		`https://a.M4V`,
		`https://a.3GP`,
		`https://a.OPUS`,
		"\t\nhttps://tabbed.mp4\r\n",
		`https://mix.test/p.mp4 and https://mix.test/q.mp3 and https://mix.test/r.wav`,
	}
	// Deterministic pseudo-random corpus: URL-ish fragments glued together.
	rng := rand.New(rand.NewSource(1))
	fragments := []string{
		"https://", "http://", "hTtP://", "HTTP://", "x.test/", "a", "b.",
		".mp4", ".mp3", ".wav", ".ogg", ".oga", ".m4v", ".MP4", "z", "<", ">",
		" ", "\t", "\n", ";", ",", "'", `"`, ")", "}", "]", `\`, "=", "?", "#",
		"h", "H", "thttp://q.mp4", "ttps://", "s", "//", ".", strings.Repeat("c", 60),
	}
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		sb.Reset()
		n := 3 + rng.Intn(25)
		for j := 0; j < n; j++ {
			sb.WriteString(fragments[rng.Intn(len(fragments))])
		}
		corpus = append(corpus, sb.String())
	}

	for _, tc := range corpus {
		for _, video := range []bool{true, false} {
			oracle := oracleVideoRegex
			if !video {
				oracle = oracleAudioRegex
			}
			want := oracle.FindAllString(tc, 1000)
			got := scanMediaURLsForTest(tc, video, 1000)
			if len(want) != len(got) {
				t.Fatalf("video=%v corpus=%q: got %d matches %q, want %d %q",
					video, tc, len(got), got, len(want), want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("video=%v corpus=%q: match %d = %q, want %q (all: %q vs %q)",
						video, tc, i, got[i], want[i], got, want)
				}
			}
		}
	}
}

// TestScanMediaURLsCapAndEarlyStop verifies the match cap mirrors
// FindAllString's limit and that onURL's false stops the scan.
func TestScanMediaURLsCapAndEarlyStop(t *testing.T) {
	html := `https://a.test/1.mp4 https://b.test/2.mp4 https://c.test/3.mp4`

	got := scanMediaURLsForTest(html, true, 2)
	if len(got) != 2 || got[0] != `https://a.test/1.mp4` || got[1] != `https://b.test/2.mp4` {
		t.Fatalf("cap=2: got %q", got)
	}

	var first string
	ScanMediaURLs(html, true, 1000, func(url string) bool {
		first = url
		return false
	})
	if first != `https://a.test/1.mp4` {
		t.Fatalf("early stop: first callback saw %q", first)
	}
}

// TestScanMediaURLsMultibyteRunMatchesOracle pins that the URL run cap counts
// runes, not bytes: 250 CJK characters = 750 bytes, and a byte-counted {1,500}
// cap used to truncate the run before the ".mp4" while the oracle regex
// (which counts runes) still matched.
func TestScanMediaURLsMultibyteRunMatchesOracle(t *testing.T) {
	t.Parallel()
	content := "https://a.test/" + strings.Repeat("中", 250) + ".mp4"
	var got []string
	ScanMediaURLs(content, true, 10, func(u string) bool {
		got = append(got, u)
		return true
	})
	re := regexp.MustCompile(`(?i)https?://[^\s<>"',;)}\]]{1,500}\.(?:mp4|m4v|webm)`)
	want := re.FindAllString(content, -1)
	if len(want) == 0 {
		t.Fatal("oracle regex found no match; test input is wrong")
	}
	if len(got) != len(want) || got[0] != want[0] {
		t.Errorf("ScanMediaURLs = %v, oracle = %v", got, want)
	}
}

// TestIsValidMediaType pins the data-URL media-type validator at its format
// edges: empty, missing/misplaced slash, trailing slash, and disallowed
// characters.
func TestIsValidMediaType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		mediaType string
		want      bool
	}{
		{"image/png", true},
		{"image/svg+xml", true},
		{"text/plain", true},
		{"application/x-custom.v2+json", true},
		{"", false},            // empty
		{"imagepng", false},    // no slash
		{"/png", false},        // slash at index 0
		{"image/", false},      // trailing slash
		{"image/png ", false},  // whitespace
		{"image/pn;g", false},  // semicolon
		{"image/pn\"g", false}, // quote
		{"image/pn(g)", false}, // parentheses
	}

	for _, tt := range tests {
		t.Run(tt.mediaType, func(t *testing.T) {
			t.Parallel()
			if got := isValidMediaType(tt.mediaType); got != tt.want {
				t.Errorf("isValidMediaType(%q) = %v, want %v", tt.mediaType, got, tt.want)
			}
		})
	}
}

// TestIsEmbedVideoURL pins the AND-composition its doc comment promises keeps
// links.go's extractEmbedLinks and media.go's parse{Iframe,Embed}Node in
// agreement: a source qualifies an embed element only when it is both a
// usable URL and a recognized video source.
func TestIsEmbedVideoURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url  string
		want bool
	}{
		{"https://www.youtube.com/embed/abc123", true},
		{"http://example.com/video.mp4", true},
		// The extension scan reads the URL path only: a .webm in the query
		// string does not qualify the source.
		{"https://example.com/watch?v=x.webm", false},
		{"", false},                              // not a usable URL
		{"javascript:alert(1).mp4", false},       // video-shaped but unsafe URL
		{"https://example.com/page.html", false}, // usable URL, not a video
		{"player.vimeo.com/video/98765", true},   // embed-host pattern
	}
	for _, tt := range tests {
		if got := IsEmbedVideoURL(tt.url); got != tt.want {
			t.Errorf("IsEmbedVideoURL(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}

// TestEmbedPlatformName pins the boundary-checked platform labels: the known
// embed hosts map to their human-readable names, and — mirroring the
// hasEmbedPattern discipline — a host merely CONTAINING a platform token
// (notyoutube.com) must not be titled.
func TestEmbedPlatformName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url  string
		want string
	}{
		{"https://www.youtube.com/embed/abc", "YouTube"},
		{"https://www.youtube-nocookie.com/embed/abc", "YouTube"},
		{"HTTPS://WWW.YOUTUBE.COM/EMBED/ABC", "YouTube"}, // ToLower path
		{"https://player.vimeo.com/video/123", "Vimeo"},
		{"https://www.dailymotion.com/embed/video/x", "Dailymotion"},
		{"https://notyoutube.com/embed/abc", ""},
		{"https://example.com/watch?v=abc", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := EmbedPlatformName(tt.url); got != tt.want {
			t.Errorf("EmbedPlatformName(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}

// ---- Direct guards: scanner registry and raw-scan boundaries ----

// TestMediaScannerDirectGuards drives the media scanner's registry helpers
// and entry guards that document-shaped input cannot reach: the upper-case
// registration path, the empty-extension skip in the extension index, and
// ScanMediaURLs' degenerate arguments.
func TestMediaScannerDirectGuards(t *testing.T) {
	t.Parallel()

	t.Run("registerDualCase indexes both ASCII cases", func(t *testing.T) {
		t.Parallel()
		var idx [256][]string
		registerDualCase(&idx, "MP4")
		if len(idx['M']) != 1 || len(idx['m']) != 1 {
			t.Errorf("dual-case registration: M=%v m=%v, want both buckets filled", idx['M'], idx['m'])
		}
		// A digit-leading entry registers under its own byte only.
		var digits [256][]string
		registerDualCase(&digits, "4xl")
		if len(digits['4']) != 1 || len(digits['X'])+len(digits['x']) != 0 {
			t.Errorf("digit-leading entry misregistered: 4=%v X=%v x=%v", digits['4'], digits['X'], digits['x'])
		}
	})

	t.Run("indexURLExtensions skips empty extensions", func(t *testing.T) {
		t.Parallel()
		idx := indexURLExtensions(map[string]string{
			".":    "bogus",
			"":     "bogus",
			".mp4": "video/mp4",
		})
		saw := false
		for _, bucket := range idx {
			for _, entry := range bucket {
				if entry == "" {
					t.Error("empty extension registered in index")
				}
				if entry == "mp4" {
					saw = true
				}
			}
		}
		if !saw {
			t.Error("mp4 extension missing from index")
		}
	})

	t.Run("ScanMediaURLs degenerate arguments are no-ops", func(t *testing.T) {
		t.Parallel()
		ScanMediaURLs(`<video src="https://x.example/a.mp4">`, true, 0, nil)
		ScanMediaURLs(`<video src="https://x.example/a.mp4">`, true, -1, func(string) bool { return true })
		ScanMediaURLs(`<video src="https://x.example/a.mp4">`, true, 10, nil)
	})
}
