package internal

// url_test.go — table tests for the base-URL builders and resolver
// (ExtractBaseFromURL, NormalizeBaseURL, ResolveURL, asDirectoryBase).
//
// The D-002 P1 authority-delimiter fixes (originally pinned by
// url_authority_regression_test.go's TestAuthorityDelimiters) are absorbed as
// named rows here: the base builders cut at the first '/', '?', or '#' after
// the authority so a query/fragment-only tail can no longer end up inside the
// base ("https://e.com?x=1/" corrupted every relative URL resolved against
// it). (The ExtractDomain userinfo half of the original fix was deleted with
// that production-dead helper.)

import "testing"

func TestExtractBaseFromURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "HTTP URL with path",
			url:  "http://example.com/path/to/page",
			want: "http://example.com/",
		},
		{
			name: "HTTPS URL with path",
			url:  "https://example.com/path",
			want: "https://example.com/",
		},
		{
			name: "HTTP URL without path",
			url:  "http://example.com",
			want: "http://example.com/",
		},
		{
			name: "HTTPS URL without path",
			url:  "https://example.com",
			want: "https://example.com/",
		},
		{
			name: "protocol-relative URL with path",
			url:  "//example.com/path",
			want: "//example.com/",
		},
		{
			name: "protocol-relative URL without path",
			url:  "//example.com",
			want: "//example.com/",
		},
		{
			name: "URL with port",
			url:  "http://example.com:8080/path",
			want: "http://example.com:8080/",
		},
		{
			name: "URL with subdomain",
			url:  "https://sub.example.com/path",
			want: "https://sub.example.com/",
		},
		{
			name: "relative path returns empty",
			url:  "/path/to/page",
			want: "",
		},
		{
			name: "empty string returns empty",
			url:  "",
			want: "",
		},
		{
			name: "no scheme and no leading slash returns empty",
			url:  "example.com",
			want: "",
		},
		{
			name: "complex URL with query",
			url:  "https://example.com/path?query=value",
			want: "https://example.com/",
		},
		{
			name: "query only drops to root (from p2_regression_test.go)",
			url:  "https://example.com?ref=x",
			want: "https://example.com/",
		},
		{
			name: "path then query drops to root (from p2_regression_test.go)",
			url:  "https://example.com/p?ref=x",
			want: "https://example.com/",
		},
		{
			// From the D-002 authority-delimiter regression set: the cut must
			// land on the fragment delimiter, not keep it in the base. (The
			// query-after-authority shape is already pinned by the
			// "query only drops to root" row above.)
			name: "fragment right after authority drops to root",
			url:  "https://cdn.example.com#top",
			want: "https://cdn.example.com/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractBaseFromURL(tt.url)
			if got != tt.want {
				t.Errorf("ExtractBaseFromURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "HTTP URL without trailing slash",
			url:  "http://example.com",
			want: "http://example.com/",
		},
		{
			name: "HTTP URL with trailing slash",
			url:  "http://example.com/",
			want: "http://example.com/",
		},
		{
			name: "HTTPS URL without trailing slash",
			url:  "https://example.com",
			want: "https://example.com/",
		},
		{
			name: "HTTPS URL with trailing slash",
			url:  "https://example.com/",
			want: "https://example.com/",
		},
		{
			name: "HTTP URL with path",
			url:  "http://example.com/path",
			want: "http://example.com/",
		},
		{
			name: "protocol-relative URL without trailing slash",
			url:  "//example.com",
			want: "//example.com/",
		},
		{
			name: "protocol-relative URL with trailing slash",
			url:  "//example.com/",
			want: "//example.com/",
		},
		{
			name: "relative path with leading slash - truncates to last slash",
			url:  "/path/to/page",
			want: "/path/to/",
		},
		{
			name: "relative path without leading slash - truncates to last slash",
			url:  "path/to/page",
			want: "path/to/",
		},
		{
			name: "empty string returns empty",
			url:  "",
			want: "",
		},
		{
			name: "javascript URL returns empty",
			url:  "javascript:void(0)",
			want: "",
		},
		{
			name: "data URL returns empty",
			url:  "data:text/html,<html></html>",
			want: "",
		},
		{
			name: "mailto URL returns empty",
			url:  "mailto:test@example.com",
			want: "",
		},
		{
			name: "ftp URL returns empty",
			url:  "ftp://example.com",
			want: "",
		},
		{
			name: "URL with fragment",
			url:  "http://example.com/path#fragment",
			want: "http://example.com/",
		},
		// Case-insensitive scheme recognition (RFC 3986 §3.1): an uppercase
		// scheme is still recognized as HTTP and normalized rather than
		// dropped as a non-HTTP URL, matching browser behavior.
		{
			name: "uppercase HTTP scheme recognized",
			url:  "HTTP://example.com",
			want: "HTTP://example.com/",
		},
		{
			name: "uppercase HTTPS scheme with path recognized",
			url:  "HTTPS://example.com/path",
			want: "HTTPS://example.com/",
		},
		{
			name: "mixed-case scheme recognized",
			url:  "HtTp://example.com",
			want: "HtTp://example.com/",
		},
		// hasSchemePrefix guard (D-002): a protocol-relative base with a port
		// or userinfo contains ':' but has no scheme; the old
		// strings.Contains(":") rejection disabled URL resolution for every
		// link on such pages while the port-less form worked.
		{
			name: "protocol-relative with port preserved",
			url:  "//static.example.com:8080/",
			want: "//static.example.com:8080/",
		},
		{
			name: "protocol-relative with port and path truncates",
			url:  "//static.example.com:8080/assets/",
			want: "//static.example.com:8080/",
		},
		{
			name: "protocol-relative with userinfo preserved",
			url:  "//user:pass@cdn.example.com/",
			want: "//user:pass@cdn.example.com/",
		},
		{
			name: "about scheme returns empty",
			url:  "about:blank",
			want: "",
		},
		// D-002 authority delimiters: the cut lands on the first '?'/#
		// delimiter after the authority so a query/fragment-only tail cannot
		// end up inside the base.
		{
			name: "query right after authority truncates",
			url:  "https://e.com?x=1",
			want: "https://e.com/",
		},
		{
			name: "fragment right after authority truncates",
			url:  "https://e.com#top",
			want: "https://e.com/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeBaseURL(tt.url)
			if got != tt.want {
				t.Errorf("NormalizeBaseURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

func TestResolveURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		baseURL     string
		relativeURL string
		want        string
	}{
		{
			name:        "absolute HTTP URL",
			baseURL:     "http://example.com/path/",
			relativeURL: "http://other.com/page",
			want:        "http://other.com/page",
		},
		{
			name:        "absolute HTTPS URL",
			baseURL:     "http://example.com/path/",
			relativeURL: "https://other.com/page",
			want:        "https://other.com/page",
		},
		{
			name:        "protocol-relative URL is returned as-is (considered external)",
			baseURL:     "http://example.com/path/",
			relativeURL: "//other.com/page",
			want:        "//other.com/page",
		},
		{
			name:        "absolute path with base",
			baseURL:     "http://example.com/path/to/page/",
			relativeURL: "/other/path",
			want:        "http://example.com/other/path",
		},
		{
			name:        "absolute path with base without trailing slash",
			baseURL:     "http://example.com/path",
			relativeURL: "/other",
			want:        "http://example.com/other",
		},
		{
			name:        "relative path with base",
			baseURL:     "http://example.com/path/",
			relativeURL: "other/page.html",
			want:        "http://example.com/path/other/page.html",
		},
		{
			name:        "relative path with dot slash",
			baseURL:     "http://example.com/path/",
			relativeURL: "./page.html",
			want:        "http://example.com/path/./page.html",
		},
		{
			name:        "relative path with double dot",
			baseURL:     "http://example.com/path/",
			relativeURL: "../page.html",
			want:        "http://example.com/path/../page.html",
		},
		{
			name:        "empty relative URL returns empty",
			baseURL:     "http://example.com/path/",
			relativeURL: "",
			want:        "",
		},
		{
			name:        "empty base URL returns relative URL",
			baseURL:     "",
			relativeURL: "page.html",
			want:        "page.html",
		},
		{
			name:        "both empty returns empty",
			baseURL:     "",
			relativeURL: "",
			want:        "",
		},
		{
			name:        "query string as relative URL",
			baseURL:     "http://example.com/path/",
			relativeURL: "?query=value",
			want:        "http://example.com/path/?query=value",
		},
		{
			name:        "fragment as relative URL",
			baseURL:     "http://example.com/path/",
			relativeURL: "#section",
			want:        "http://example.com/path/#section",
		},
		{
			// RFC 3986 §5.3: a fragment-only reference preserves the base path.
			// A file-style base must NOT be treated as a directory here, or the
			// last segment ("page.html") is dropped.
			name:        "fragment against file-style base preserves path",
			baseURL:     "http://example.com/path/page.html",
			relativeURL: "#top",
			want:        "http://example.com/path/page.html#top",
		},
		{
			name:        "query against file-style base preserves path",
			baseURL:     "http://example.com/path/page.html",
			relativeURL: "?q=1",
			want:        "http://example.com/path/page.html?q=1",
		},
		{
			name:        "query against base with existing query replaces query",
			baseURL:     "http://example.com/path/page.html?old=1",
			relativeURL: "?new=2",
			want:        "http://example.com/path/page.html?new=2",
		},
		{
			name:        "fragment against base with existing fragment replaces fragment",
			baseURL:     "http://example.com/path/page.html#old",
			relativeURL: "#new",
			want:        "http://example.com/path/page.html#new",
		},
		{
			// Absolute path against a base that has a scheme but no path after
			// the domain: the domain has no trailing '/', so the base is reused
			// verbatim and the absolute path appended to it.
			name:        "absolute path, base has scheme but no path after domain",
			baseURL:     "http://example.com",
			relativeURL: "/other/path",
			want:        "http://example.com/other/path",
		},
		{
			// Absolute path against a base with no scheme (no "://"): the base is
			// unusable, so the absolute path is returned on its own.
			name:        "absolute path, base has no scheme",
			baseURL:     "example.com",
			relativeURL: "/other/path",
			want:        "/other/path",
		},
		// Scheme-bearing references are returned verbatim (they are absolute
		// by definition), while the ':' scheme-detector only fires before any
		// '/', '?', '#' — and digits cannot start a scheme (RFC 3986: scheme
		// = ALPHA ...).
		{
			name:        "mailto scheme reference returned verbatim",
			baseURL:     "https://site.com/page",
			relativeURL: "mailto:user@example.com",
			want:        "mailto:user@example.com",
		},
		{
			name:        "tel scheme reference returned verbatim",
			baseURL:     "https://site.com/page",
			relativeURL: "tel:+1-555-0100",
			want:        "tel:+1-555-0100",
		},
		{
			name:        "ftp scheme reference returned verbatim",
			baseURL:     "https://site.com/page",
			relativeURL: "ftp://files.example.com/x",
			want:        "ftp://files.example.com/x",
		},
		{
			name:        "data scheme reference returned verbatim",
			baseURL:     "https://site.com/page",
			relativeURL: "data:image/png;base64,AAA",
			want:        "data:image/png;base64,AAA",
		},
		{
			name:        "colon after slash is not a scheme",
			baseURL:     "https://site.com/page",
			relativeURL: "path/to:file",
			want:        "https://site.com/path/to:file",
		},
		{
			name:        "colon after question mark is not a scheme",
			baseURL:     "https://site.com/page",
			relativeURL: "q?a:b",
			want:        "https://site.com/q?a:b",
		},
		{
			name:        "colon after fragment marker is not a scheme",
			baseURL:     "https://site.com/page",
			relativeURL: "#frag:x",
			want:        "https://site.com/page#frag:x",
		},
		{
			name:        "digits cannot start a scheme",
			baseURL:     "https://site.com/dir/",
			relativeURL: "2024:report.html",
			want:        "https://site.com/dir/2024:report.html",
		},
		// The base's host must survive when resolving rooted references
		// against a protocol-relative base.
		{
			name:        "rooted ref against protocol-relative base with path",
			baseURL:     "//cdn.example.com/assets/",
			relativeURL: "/clip.mp4",
			want:        "//cdn.example.com/clip.mp4",
		},
		{
			name:        "rooted ref against bare protocol-relative base",
			baseURL:     "//cdn.example.com",
			relativeURL: "/clip.mp4",
			want:        "//cdn.example.com/clip.mp4",
		},
		// RFC 3986 §5.3 query-reference rule on a fragment-bearing base: the
		// base's fragment is dropped even when a '?' appears inside it,
		// instead of the new query being appended after the fragment.
		{
			name:        "query ref drops fragment containing a question mark",
			baseURL:     "http://e.com/p#f?x",
			relativeURL: "?q=1",
			want:        "http://e.com/p?q=1",
		},
		{
			name:        "query ref drops plain fragment",
			baseURL:     "http://e.com/p#f",
			relativeURL: "?q=1",
			want:        "http://e.com/p?q=1",
		},
		{
			name:        "query ref drops base query and fragment",
			baseURL:     "http://e.com/p?f=1#frag",
			relativeURL: "?q=2",
			want:        "http://e.com/p?q=2",
		},
		// D-002 authority delimiters in ResolveURL's rooted-reference branch
		// and asDirectoryBase: the base is cut at the first '/', '?', or '#'
		// after the authority, so a query/fragment-only tail can no longer end
		// up inside the base.
		{
			name:        "rooted ref cuts at base query",
			baseURL:     "https://example.com?x=1",
			relativeURL: "/img.png",
			want:        "https://example.com/img.png",
		},
		{
			name:        "rooted ref cuts at base fragment",
			baseURL:     "https://example.com#top",
			relativeURL: "/img.png",
			want:        "https://example.com/img.png",
		},
		{
			name:        "rooted ref cuts at base path",
			baseURL:     "https://example.com/section/page.html",
			relativeURL: "/img.png",
			want:        "https://example.com/img.png",
		},
		{
			name:        "relative ref into query-only base",
			baseURL:     "https://host?q=1",
			relativeURL: "a/b.html",
			want:        "https://host/a/b.html",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveURL(tt.baseURL, tt.relativeURL)
			if got != tt.want {
				t.Errorf("ResolveURL(%q, %q) = %q, want %q", tt.baseURL, tt.relativeURL, got, tt.want)
			}
		})
	}
}

// TestAsDirectoryBase pins all three branches of asDirectoryBase: an
// already-directory base is unchanged, a file-style base drops its last
// segment, and an authority-only base gains a trailing slash.
func TestAsDirectoryBase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		base string
		want string
	}{
		{"already a directory base", "https://example.com/path/", "https://example.com/path/"},
		{"file-style base drops last segment", "https://example.com/path/page.html", "https://example.com/path/"},
		{"root file drops to root", "https://example.com/page.html", "https://example.com/"},
		{"authority without path gains slash", "http://example.com", "http://example.com/"},
		{"relative directory base unchanged", "dir/sub/", "dir/sub/"},
		{"relative file base drops to its directory", "dir/sub/page.html", "dir/sub/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := asDirectoryBase(tt.base); got != tt.want {
				t.Errorf("asDirectoryBase(%q) = %q, want %q", tt.base, got, tt.want)
			}
		})
	}
}

// ---- Boundary notes ----

// The former TestNormalizeBaseURLSlashEdges ("authority only gains slash",
// "trailing slash preserved", "path collapses to authority root") was fully
// absorbed by the existing NormalizeBaseURL matrix rows above —
// "HTTP URL without trailing slash", "HTTP URL with trailing slash", and
// "HTTP URL with path" pin the identical input→output pairs — so no unique
// rows remained to carry over.

// TestHasControlByte pins the byte class the base-composition gates share with
// IsValidURL's collected-URL scan: C0 controls (< 0x20) and DEL (0x7F) reject;
// everything else — spaces, non-ASCII (incl. NBSP), valid URL bytes — passes.
func TestHasControlByte(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"https://example.com/", false},
		{"https://example.com/a b/", false},
		{"https://example.com\nBAD/", true},
		{"https://example.com\rBAD/", true},
		{"https://example.com\tBAD/", true},
		{"https://example.com\x0bBAD/", true},
		{"\x00", true},
		{"\x1f", true},
		{"\x7f", true},
		{"https://example.com/caf\u00e9\u00a0/", false},
	}
	for _, tc := range cases {
		if got := HasControlByte(tc.in); got != tc.want {
			t.Errorf("HasControlByte(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
