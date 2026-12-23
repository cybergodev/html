package html_test

// output_test.go - Tests for output format functions
// This file tests ExtractToMarkdown, ExtractToJSON, and Result serialization.

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cybergodev/html"
	"github.com/cybergodev/html/internal/testutil"
)

// TestMarshalJSONEmitsEveryResultField guards the Result→jsonResult field mirror.
// Result.MarshalJSON copies fields one by one into the unexported jsonResult shape,
// so a field added to Result alone would silently vanish from ExtractToJSON output
// (the hazard documented on the Result struct). The test derives the expected JSON
// key set from Result's own json tags — plus the two documented duration renames —
// marshals a fully populated Result, and requires the emitted key set to match
// exactly: a dropped or extra key fails here instead of in production output.
func TestMarshalJSONEmitsEveryResultField(t *testing.T) {
	t.Parallel()

	want := make(map[string]bool)
	rt := reflect.TypeOf(html.Result{})
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if !f.IsExported() {
			continue
		}
		switch f.Name {
		case "ProcessingTime":
			// json:"-" in Result; MarshalJSON renames it to milliseconds.
			want["processing_time_ms"] = true
		case "ReadingTime":
			want["reading_time_ms"] = true
		default:
			tag := f.Tag.Get("json")
			if tag == "" || tag == "-" {
				t.Fatalf("Result field %s has no json-tag mapping; teach TestMarshalJSONEmitsEveryResultField the rename", f.Name)
			}
			want[strings.Split(tag, ",")[0]] = true
		}
	}

	result := &html.Result{
		Text:             "text",
		Title:            "title",
		Images:           []html.ImageInfo{{URL: "u", Alt: "a", Title: "t", Width: "1", Height: "1", IsDecorative: true, Position: 1}},
		Links:            []html.LinkInfo{{URL: "u", Text: "t", Title: "t", IsExternal: true, IsNoFollow: true, Position: 1}},
		Videos:           []html.VideoInfo{{URL: "u", Type: "video/mp4", Poster: "p", Width: "1", Height: "1", Duration: "1"}},
		Audios:           []html.AudioInfo{{URL: "u", Type: "audio/mpeg", Duration: "1"}},
		ProcessingTime:   time.Millisecond,
		WordCount:        1,
		ReadingTime:      time.Second,
		Author:           "author",
		PublishedTime:    time.Unix(1700000000, 0).UTC(),
		Description:      "desc",
		SiteName:         "site",
		CanonicalURL:     "https://e.com/c",
		Confidence:       1,
		ExtractionMethod: "article",
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	for key := range want {
		if _, ok := got[key]; !ok {
			t.Errorf("marshaled JSON missing key %q: the Result field exists but MarshalJSON never emits it", key)
		}
	}
	for key := range got {
		if !want[key] {
			t.Errorf("marshaled JSON has unexpected key %q: jsonResult emits a key no Result field maps to", key)
		}
	}
}

// TestExtractToMarkdown tests ExtractToMarkdown with various HTML inputs.
func TestExtractToMarkdown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		html          string
		contains      []string
		notContain    []string
		wantTrimEmpty bool // output must be empty/whitespace only
	}{
		{
			name:     "basic extraction",
			html:     `<html><body><h1>Title</h1><p>Content paragraph.</p></body></html>`,
			contains: []string{"Title", "Content"},
		},
		{
			name:     "markdown with images",
			html:     `<html><body><img src="test.jpg" alt="Test Image"><p>Text</p></body></html>`,
			contains: []string{"![Test Image](test.jpg)"},
		},
		{
			name:     "markdown with links",
			html:     `<html><body><a href="https://example.com">Link</a></body></html>`,
			contains: []string{"Link"},
		},
		{
			name:     "markdown with table",
			html:     `<html><body><table><tr><th>Name</th><th>Value</th></tr><tr><td>Test</td><td>100</td></tr></table></body></html>`,
			contains: []string{"|", "Name", "Value"},
		},
		{
			name:     "complex document",
			html:     `<!DOCTYPE html><html><head><title>Test Article</title></head><body><article><h1>Main Heading</h1><p>First paragraph with <strong>bold</strong> text.</p><h2>Subheading</h2><p>Second paragraph with <em>italic</em> text.</p><ul><li>Item 1</li><li>Item 2</li></ul></article></body></html>`,
			contains: []string{"Main Heading", "First paragraph", "Item 1"},
		},
		{
			name:          "empty HTML",
			html:          ``,
			wantTrimEmpty: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			markdown, err := html.ExtractToMarkdown([]byte(tt.html))
			if err != nil {
				t.Fatalf("ExtractToMarkdown() failed: %v", err)
			}

			for _, substr := range tt.contains {
				if !strings.Contains(markdown, substr) {
					t.Errorf("Markdown should contain %q, got: %s", substr, markdown)
				}
			}

			for _, substr := range tt.notContain {
				if strings.Contains(markdown, substr) {
					t.Errorf("Markdown should not contain %q", substr)
				}
			}

			if tt.wantTrimEmpty && strings.TrimSpace(markdown) != "" {
				t.Errorf("Markdown for empty input should be empty/whitespace, got: %q", markdown)
			}
		})
	}
}

// TestExtractToJSON tests ExtractToJSON with various HTML inputs.
func TestExtractToJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		html          string
		expectedTitle string
		expectedKeys  []string
	}{
		{
			name:          "basic JSON extraction",
			html:          `<html><head><title>Test Title</title></head><body><p>Test content.</p></body></html>`,
			expectedTitle: "Test Title",
			expectedKeys:  []string{"title", "text", "word_count"},
		},
		{
			name:         "empty HTML JSON",
			html:         ``,
			expectedKeys: []string{"title", "text"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonData, err := html.ExtractToJSON([]byte(tt.html))
			if err != nil {
				t.Fatalf("ExtractToJSON() failed: %v", err)
			}

			if len(jsonData) == 0 {
				t.Fatal("JSON data should not be empty")
			}

			var result map[string]interface{}
			if err := json.Unmarshal(jsonData, &result); err != nil {
				t.Fatalf("Invalid JSON: %v", err)
			}

			if tt.expectedTitle != "" {
				if title, ok := result["title"].(string); !ok || title != tt.expectedTitle {
					t.Errorf("title = %v, want %q", result["title"], tt.expectedTitle)
				}
			}

			for _, key := range tt.expectedKeys {
				if _, ok := result[key]; !ok {
					t.Errorf("JSON should have '%s' field", key)
				}
			}
		})
	}

	// End-to-end media arrays (absorbed from html_test.go's former
	// TestJSONOutput, whose per-type field structure is pinned by
	// TestMediaInfoJSONSerialization above; this keeps the markup→extract→JSON
	// integration oracle in one compact place).
	t.Run("media arrays carry extracted values", func(t *testing.T) {
		htmlContent := `<html><head><title>Media Page</title></head><body>
			<img src="image.jpg" alt="Test Image" width="100" height="50">
			<a href="http://example.com">Link</a>
			<video src="video.mp4" poster="poster.jpg"></video>
			<audio src="audio.mp3"></audio>
		</body></html>`

		jsonData, err := html.ExtractToJSON([]byte(htmlContent))
		if err != nil {
			t.Fatalf("ExtractToJSON() failed: %v", err)
		}

		var result map[string]interface{}
		if err := json.Unmarshal(jsonData, &result); err != nil {
			t.Fatalf("Invalid JSON: %v", err)
		}

		images, ok := result["images"].([]interface{})
		if !ok || len(images) != 1 {
			t.Fatalf("images = %v, want one entry", result["images"])
		}
		img := images[0].(map[string]interface{})
		if img["url"] != "image.jpg" || img["alt"] != "Test Image" || img["width"] != "100" || img["height"] != "50" {
			t.Errorf("image entry = %v, want url/alt/width/height preserved", img)
		}

		links, ok := result["links"].([]interface{})
		if !ok || len(links) != 1 {
			t.Fatalf("links = %v, want one entry", result["links"])
		}
		if links[0].(map[string]interface{})["url"] != "http://example.com" {
			t.Errorf("link url = %v, want http://example.com", links[0])
		}

		videos, ok := result["videos"].([]interface{})
		if !ok || len(videos) != 1 {
			t.Fatalf("videos = %v, want one entry", result["videos"])
		}
		if videos[0].(map[string]interface{})["poster"] != "poster.jpg" {
			t.Errorf("video poster = %v, want poster.jpg", videos[0])
		}

		audios, ok := result["audios"].([]interface{})
		if !ok || len(audios) != 1 {
			t.Fatalf("audios = %v, want one entry", result["audios"])
		}
		if audios[0].(map[string]interface{})["url"] != "audio.mp3" {
			t.Errorf("audio url = %v, want audio.mp3", audios[0])
		}
	})
}

// TestResultSerialization tests Result JSON marshaling/unmarshaling.
func TestResultSerialization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		result *html.Result
	}{
		{
			name: "result with all fields",
			result: &html.Result{
				Title:          "Test Title",
				Text:           "Test text content.",
				WordCount:      3,
				ReadingTime:    time.Millisecond * 500,
				ProcessingTime: time.Millisecond * 100,
				Images: []html.ImageInfo{
					{URL: "img.jpg", Alt: "Image", Width: "100", Height: "100"},
				},
				Links: []html.LinkInfo{
					{URL: "https://example.com", Text: "Link", IsExternal: true},
				},
				Videos: []html.VideoInfo{
					{URL: "video.mp4", Type: "video/mp4"},
				},
				Audios: []html.AudioInfo{
					{URL: "audio.mp3", Type: "audio/mp3"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonData, err := json.Marshal(tt.result)
			if err != nil {
				t.Fatalf("json.Marshal() failed: %v", err)
			}

			var unmarshaled html.Result
			if err := json.Unmarshal(jsonData, &unmarshaled); err != nil {
				t.Fatalf("json.Unmarshal() failed: %v", err)
			}

			if unmarshaled.Title != tt.result.Title {
				t.Errorf("Title = %q, want %q", unmarshaled.Title, tt.result.Title)
			}
			if unmarshaled.WordCount != tt.result.WordCount {
				t.Errorf("WordCount = %d, want %d", unmarshaled.WordCount, tt.result.WordCount)
			}

			// The media/links arrays are the only full-Result serialization
			// coverage: every populated slice must survive the round trip.
			if len(unmarshaled.Images) != 1 || unmarshaled.Images[0].URL != "img.jpg" || unmarshaled.Images[0].Alt != "Image" || unmarshaled.Images[0].Width != "100" {
				t.Errorf("Images round-trip = %+v, want the img.jpg entry preserved", unmarshaled.Images)
			}
			if len(unmarshaled.Links) != 1 || unmarshaled.Links[0].URL != "https://example.com" || unmarshaled.Links[0].Text != "Link" || !unmarshaled.Links[0].IsExternal {
				t.Errorf("Links round-trip = %+v, want the example.com entry preserved", unmarshaled.Links)
			}
			if len(unmarshaled.Videos) != 1 || unmarshaled.Videos[0].URL != "video.mp4" || unmarshaled.Videos[0].Type != "video/mp4" {
				t.Errorf("Videos round-trip = %+v, want the video.mp4 entry preserved", unmarshaled.Videos)
			}
			if len(unmarshaled.Audios) != 1 || unmarshaled.Audios[0].URL != "audio.mp3" || unmarshaled.Audios[0].Type != "audio/mp3" {
				t.Errorf("Audios round-trip = %+v, want the audio.mp3 entry preserved", unmarshaled.Audios)
			}
		})
	}
}

// TestMediaInfoJSONSerialization consolidates JSON serialization tests for all media info types.
func TestMediaInfoJSONSerialization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		data     interface{}
		expected map[string]interface{}
	}{
		{
			name: "image info full",
			data: html.ImageInfo{
				URL: "https://example.com/image.jpg", Alt: "Test image", Title: "Image title",
				Width: "800", Height: "600", IsDecorative: false, Position: 1,
			},
			expected: map[string]interface{}{"url": "https://example.com/image.jpg", "alt": "Test image", "title": "Image title"},
		},
		{
			name:     "image info minimal",
			data:     html.ImageInfo{URL: "https://example.com/minimal.jpg"},
			expected: map[string]interface{}{"url": "https://example.com/minimal.jpg"},
		},
		{
			name: "link info full",
			data: html.LinkInfo{
				URL: "https://example.com", Text: "Example", Title: "Example site",
				IsExternal: true, IsNoFollow: true,
			},
			expected: map[string]interface{}{"url": "https://example.com", "text": "Example", "is_external": true},
		},
		{
			name:     "link info minimal",
			data:     html.LinkInfo{URL: "https://example.com/minimal"},
			expected: map[string]interface{}{"url": "https://example.com/minimal"},
		},
		{
			name:     "video info full",
			data:     html.VideoInfo{URL: "https://example.com/video.mp4", Type: "video/mp4", Poster: "poster.jpg", Width: "640", Height: "480"},
			expected: map[string]interface{}{"url": "https://example.com/video.mp4", "type": "video/mp4"},
		},
		{
			name:     "video info minimal",
			data:     html.VideoInfo{URL: "https://example.com/minimal.mp4"},
			expected: map[string]interface{}{"url": "https://example.com/minimal.mp4"},
		},
		{
			name:     "audio info full",
			data:     html.AudioInfo{URL: "https://example.com/audio.mp3", Type: "audio/mp3"},
			expected: map[string]interface{}{"url": "https://example.com/audio.mp3", "type": "audio/mp3"},
		},
		{
			name:     "audio info minimal",
			data:     html.AudioInfo{URL: "https://example.com/minimal.mp3"},
			expected: map[string]interface{}{"url": "https://example.com/minimal.mp3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonData, err := json.Marshal(tt.data)
			if err != nil {
				t.Fatalf("json.Marshal() failed: %v", err)
			}

			var result map[string]interface{}
			if err := json.Unmarshal(jsonData, &result); err != nil {
				t.Fatalf("json.Unmarshal() failed: %v", err)
			}

			for key, expectedValue := range tt.expected {
				actualValue, ok := result[key]
				if !ok {
					t.Errorf("Missing expected field: %s", key)
					continue
				}
				if actualValue != expectedValue {
					t.Errorf("Field %s = %v, want %v", key, actualValue, expectedValue)
				}
			}
		})
	}
}

// TestOutputWrappers_ConfigErrors drives the two shared error branches that all
// package-level ExtractToMarkdown*/ExtractToJSON* convenience wrappers funnel
// through:
//
//  1. resolveConfig rejecting >=2 variadic configs (html.ErrMultipleConfigs) —
//     the "multiple configs" subtests. Covers resolveConfig's default branch and
//     each wrapper's `if err != nil` early return.
//  2. withProcessor failing when New(cfg) rejects an invalid single config —
//     the "invalid config" subtests (the New(cfg) error path). A negative
//     MaxInputSize is rejected by Config.Validate, so the processor is never
//     built.
//
// Both paths return before any I/O or context work, so the file path passed to
// the *FromFile variants need not exist.
func TestOutputWrappers_ConfigErrors(t *testing.T) {
	t.Parallel()

	valid := html.DefaultConfig()
	invalid := html.DefaultConfig()
	invalid.MaxInputSize = -1 // Config.Validate rejects this
	ctx := context.Background()
	htmlBytes := []byte("<p>x</p>")

	wrappers := []struct {
		name       string
		multi      func() error // passes two configs -> ErrMultipleConfigs
		oneInvalid func() error // passes one invalid config -> New() failure
	}{
		{"ExtractToMarkdown", func() error {
			_, err := html.ExtractToMarkdown(htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdown(htmlBytes, invalid)
			return err
		}},
		{"ExtractToMarkdownFromFile", func() error {
			_, err := html.ExtractToMarkdownFromFile("does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdownFromFile("does-not-exist.html", invalid)
			return err
		}},
		{"ExtractToJSON", func() error {
			_, err := html.ExtractToJSON(htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSON(htmlBytes, invalid)
			return err
		}},
		{"ExtractToJSONFromFile", func() error {
			_, err := html.ExtractToJSONFromFile("does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSONFromFile("does-not-exist.html", invalid)
			return err
		}},
		{"ExtractToMarkdownWithContext", func() error {
			_, err := html.ExtractToMarkdownWithContext(ctx, htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdownWithContext(ctx, htmlBytes, invalid)
			return err
		}},
		{"ExtractToMarkdownFromFileWithContext", func() error {
			_, err := html.ExtractToMarkdownFromFileWithContext(ctx, "does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToMarkdownFromFileWithContext(ctx, "does-not-exist.html", invalid)
			return err
		}},
		{"ExtractToJSONWithContext", func() error {
			_, err := html.ExtractToJSONWithContext(ctx, htmlBytes, valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSONWithContext(ctx, htmlBytes, invalid)
			return err
		}},
		{"ExtractToJSONFromFileWithContext", func() error {
			_, err := html.ExtractToJSONFromFileWithContext(ctx, "does-not-exist.html", valid, valid)
			return err
		}, func() error {
			_, err := html.ExtractToJSONFromFileWithContext(ctx, "does-not-exist.html", invalid)
			return err
		}},
	}

	for _, w := range wrappers {
		t.Run(w.name+"/multiple configs", func(t *testing.T) {
			t.Parallel()
			if err := w.multi(); err == nil {
				t.Errorf("%s with two configs: expected ErrMultipleConfigs, got nil", w.name)
			} else if !errors.Is(err, html.ErrMultipleConfigs) {
				t.Errorf("%s with two configs: expected ErrMultipleConfigs, got %v", w.name, err)
			}
		})
		t.Run(w.name+"/invalid config", func(t *testing.T) {
			t.Parallel()
			if err := w.oneInvalid(); err == nil {
				t.Errorf("%s with invalid config: expected validation error, got nil", w.name)
			}
		})
	}
}

// TestProcessorOutputMethodWrapperErrors table-drives the error-return
// branches of the context-aware *Processor output methods (output.go's
// extractWithFormatsWithContext / extractFromFileWithFormatsWithContext):
// an already-cancelled context propagates context.Canceled before any work,
// and a closed processor returns ErrProcessorClosed without panicking or
// doing I/O — paths the happy-path tests never reach.
func TestProcessorOutputMethodWrapperErrors(t *testing.T) {
	t.Parallel()

	p := testutil.NewTestProcessor(t)
	closedP := testutil.NewTestProcessor(t)
	if err := closedP.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	htmlBytes := []byte("<html><body><p>content</p></body></html>")
	tmpFile := testutil.CreateTempHTML(t, "<html><body><p>file</p></body></html>")

	// cancelledCtxCall adapts a ctx-taking method to the table's call shape.
	cancelledCtxCall := func(fn func(context.Context) error) func() error {
		return func() error {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return fn(ctx)
		}
	}

	tests := []struct {
		name    string
		call    func() error
		wantErr error
	}{
		{
			name: "ExtractToMarkdownWithContext cancelled context",
			call: cancelledCtxCall(func(ctx context.Context) error {
				md, err := p.ExtractToMarkdownWithContext(ctx, htmlBytes)
				if md != "" {
					t.Errorf("markdown = %q, want empty on error", md)
				}
				return err
			}),
			wantErr: context.Canceled,
		},
		{
			name: "ExtractToJSONWithContext cancelled context",
			call: cancelledCtxCall(func(ctx context.Context) error {
				data, err := p.ExtractToJSONWithContext(ctx, htmlBytes)
				if data != nil {
					t.Errorf("json = %d bytes, want nil on error", len(data))
				}
				return err
			}),
			wantErr: context.Canceled,
		},
		{
			name: "ExtractToMarkdownWithContext on closed processor",
			call: func() error {
				md, err := closedP.ExtractToMarkdownWithContext(context.Background(), htmlBytes)
				if md != "" {
					t.Errorf("markdown = %q, want empty", md)
				}
				return err
			},
			wantErr: html.ErrProcessorClosed,
		},
		{
			name: "ExtractToJSONWithContext on closed processor",
			call: func() error {
				data, err := closedP.ExtractToJSONWithContext(context.Background(), htmlBytes)
				if data != nil {
					t.Errorf("json = %d bytes, want nil", len(data))
				}
				return err
			},
			wantErr: html.ErrProcessorClosed,
		},
		{
			name: "ExtractToMarkdownFromFileWithContext on closed processor",
			call: func() error {
				md, err := closedP.ExtractToMarkdownFromFileWithContext(context.Background(), tmpFile)
				if md != "" {
					t.Errorf("markdown = %q, want empty", md)
				}
				return err
			},
			wantErr: html.ErrProcessorClosed,
		},
		{
			name: "ExtractToJSONFromFileWithContext on closed processor",
			call: func() error {
				data, err := closedP.ExtractToJSONFromFileWithContext(context.Background(), tmpFile)
				if data != nil {
					t.Errorf("json = %d bytes, want nil", len(data))
				}
				return err
			},
			wantErr: html.ErrProcessorClosed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.call(); !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want errors.Is %v", err, tt.wantErr)
			}
		})
	}
}

// TestProcessorOutputWithContext_HappyPath covers the non-error branches of
// extractWithFormatsWithContext and extractFromFileWithFormatsWithContext
// (both at 66.7%) by calling the context-aware output methods on a valid
// processor with an active context.
func TestProcessorOutputWithContext_HappyPath(t *testing.T) {
	t.Parallel()

	p := testutil.NewTestProcessor(t)
	ctx := context.Background()
	htmlBytes := []byte("<html><body><h1>Title</h1><p>Content</p></body></html>")

	t.Run("ExtractToMarkdownWithContext happy path", func(t *testing.T) {
		t.Parallel()

		md, err := p.ExtractToMarkdownWithContext(ctx, htmlBytes)
		if err != nil {
			t.Fatalf("ExtractToMarkdownWithContext() failed: %v", err)
		}
		if md == "" {
			t.Error("expected non-empty markdown")
		}
	})

	t.Run("ExtractToJSONWithContext happy path", func(t *testing.T) {
		t.Parallel()

		data, err := p.ExtractToJSONWithContext(ctx, htmlBytes)
		if err != nil {
			t.Fatalf("ExtractToJSONWithContext() failed: %v", err)
		}
		if len(data) == 0 {
			t.Error("expected non-empty JSON")
		}
	})

	t.Run("ExtractToMarkdownFromFileWithContext happy path", func(t *testing.T) {
		t.Parallel()

		tmpFile := testutil.CreateTempHTML(t, "<html><body><h1>File</h1><p>Content</p></body></html>")
		md, err := p.ExtractToMarkdownFromFileWithContext(ctx, tmpFile)
		if err != nil {
			t.Fatalf("ExtractToMarkdownFromFileWithContext() failed: %v", err)
		}
		if md == "" {
			t.Error("expected non-empty markdown")
		}
	})

	t.Run("ExtractToJSONFromFileWithContext happy path", func(t *testing.T) {
		t.Parallel()

		tmpFile := testutil.CreateTempHTML(t, "<html><body><h1>File</h1><p>Content</p></body></html>")
		data, err := p.ExtractToJSONFromFileWithContext(ctx, tmpFile)
		if err != nil {
			t.Fatalf("ExtractToJSONFromFileWithContext() failed: %v", err)
		}
		if len(data) == 0 {
			t.Error("expected non-empty JSON")
		}
	})
}

// ---------------------------------------------------------------------------
// Package-level wrappers with context (from the dissolved boundary_test.go)
// ---------------------------------------------------------------------------

// TestPackageLevelOutputHappyPaths table-drives the happy paths of the
// package-level WithContext entry points across the output-format and
// Extract families (their cancelled-context error contract is table-driven in
// layer_equivalence_test.go's TestPublicAPIPreCancelledContext).
func TestPackageLevelOutputHappyPaths(t *testing.T) {
	t.Parallel()

	doc := []byte(testutil.BoundaryTestHTML)
	boundaryFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)

	tests := []struct {
		name         string
		run          func() (string, error)
		wantContains string // when set, the call's output must contain it
		wantNotEmpty bool   // when set, the call's output must be non-empty
	}{
		{
			name:         "ExtractToMarkdownWithContext",
			run:          func() (string, error) { return html.ExtractToMarkdownWithContext(context.Background(), doc) },
			wantNotEmpty: true,
		},
		{
			name: "ExtractToMarkdownFromFileWithContext",
			run: func() (string, error) {
				return html.ExtractToMarkdownFromFileWithContext(context.Background(), boundaryFile)
			},
			wantNotEmpty: true,
		},
		{
			name: "ExtractToJSONWithContext",
			run: func() (string, error) {
				data, err := html.ExtractToJSONWithContext(context.Background(), doc)
				if err != nil {
					return "", err
				}
				return string(data), nil
			},
			wantNotEmpty: true,
		},
		{
			name: "ExtractToJSONFromFileWithContext",
			run: func() (string, error) {
				data, err := html.ExtractToJSONFromFileWithContext(context.Background(), boundaryFile)
				if err != nil {
					return "", err
				}
				return string(data), nil
			},
			wantNotEmpty: true,
		},
		{
			name: "ExtractWithContext",
			run: func() (string, error) {
				result, err := html.ExtractWithContext(context.Background(), doc)
				if err != nil {
					return "", err
				}
				return result.Title, nil
			},
			wantContains: "Boundary Test",
		},
		{
			name:         "ExtractTextWithContext",
			run:          func() (string, error) { return html.ExtractTextWithContext(context.Background(), doc) },
			wantNotEmpty: true,
		},
		{
			name: "ExtractFromFileWithContext",
			run: func() (string, error) {
				result, err := html.ExtractFromFileWithContext(context.Background(), boundaryFile)
				if err != nil {
					return "", err
				}
				return result.Title, nil
			},
			wantContains: "Boundary Test",
		},
		{
			name: "ExtractTextFromFileWithContext",
			run: func() (string, error) {
				return html.ExtractTextFromFileWithContext(context.Background(), boundaryFile)
			},
			wantNotEmpty: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := tt.run()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantContains != "" && !strings.Contains(got, tt.wantContains) {
				t.Errorf("output = %q, want it to contain %q", got, tt.wantContains)
			}
			if tt.wantNotEmpty && got == "" {
				t.Error("expected non-empty output")
			}
		})
	}
}

// ============================================================================
// Markdown-Output Audit Forwarding Regression (merged from regressions_test.go)
// ============================================================================

func TestExtractToMarkdownForwardsAudit(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.Audit.Enabled = true
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	_, err = p.ExtractToMarkdown([]byte(`<html><body><p>hi</p><script>evil()</script></body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	var sawBlockedTag bool
	for _, e := range p.GetAuditLog() {
		if e.EventType == html.AuditEventBlockedTag && e.Tag == "script" {
			sawBlockedTag = true
		}
	}
	if !sawBlockedTag {
		t.Error("ExtractToMarkdown sanitize events missing from GetAuditLog (audit blind spot)")
	}

	stats := p.GetStatistics()
	if stats.TotalProcessed == 0 {
		t.Error("ExtractToMarkdown run not reflected in GetStatistics")
	}

	// And the plain Extract path still audits, so coverage is now uniform.
	p.ClearAuditLog()
	if _, err := p.Extract([]byte(`<html><body><p>x</p><script>evil()</script></body></html>`)); err != nil {
		t.Fatal(err)
	}
	sawBlockedTag = false
	for _, e := range p.GetAuditLog() {
		if e.EventType == html.AuditEventBlockedTag && strings.EqualFold(e.Tag, "script") {
			sawBlockedTag = true
		}
	}
	if !sawBlockedTag {
		t.Error("Extract sanitize events missing from GetAuditLog")
	}
}

// ============================================================================
// Malformed Inline-Token Boundary (imageTokenEnd branches)
// ============================================================================

// TestExtractToMarkdownMalformedImageTokens pins imageTokenEnd's rejection of
// every malformed [IMAGE:…] shape: page text that merely looks like a token
// must pass through literally — never swallowed, never half-stripped — while
// the scanner still consumes well-formed tokens emitted by the extraction pass.
func TestExtractToMarkdownMalformedImageTokens(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.InlineImageFormat = "markdown"
	cfg.InlineLinkFormat = "markdown"
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// The real image yields a well-formed token that becomes markdown; the
	// four malformed shapes are literal body text that must survive verbatim.
	res, err := p.Extract([]byte(`<html><body>
<p>Real <img src="/pic.png" alt="Pic"> image.</p>
<p>Fake [IMAGE:x] and [IMAGE:12] and [IMAGE:] and [IMAGE:12abc] endings.</p>
</body></html>`))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(res.Text, "![Pic](/pic.png)") {
		t.Errorf("well-formed image token not formatted: %q", res.Text)
	}
	for _, literal := range []string{"[IMAGE:x]", "[IMAGE:12]", "[IMAGE:]", "[IMAGE:12abc]"} {
		if !strings.Contains(res.Text, literal) {
			t.Errorf("malformed token %q was mangled or dropped: %q", literal, res.Text)
		}
	}
}

// TestExtractToMarkdownOrphanImageToken pins imageByPosition's fallback scan:
// a rejected image still consumes its [IMAGE:n] position, so a well-formed
// token whose entry is absent from Result.Images must collapse to nothing —
// never substitute a neighboring image.
func TestExtractToMarkdownOrphanImageToken(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.InlineImageFormat = "markdown"
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// The javascript: image consumes position 1 but is not collected, so the
	// [IMAGE:1] token it emitted is orphaned; the real image is position 2.
	res, err := p.Extract([]byte(`<html><body>
<p><img src="javascript:alert(1)" alt="Evil"> <img src="/real.png" alt="Real"></p>
</body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "Evil") {
		t.Errorf("orphan token substituted the rejected image: %q", res.Text)
	}
	if !strings.Contains(res.Text, "![Real](/real.png)") {
		t.Errorf("real image markdown missing: %q", res.Text)
	}
}

// ---------------------------------------------------------------------------
// Package-level WithContext wrappers (moved from layer_equivalence_test.go,
// whose subject is package-vs-processor equivalence)
// ---------------------------------------------------------------------------

// TestExtractTextFromFileWithContextProcessor covers the Processor-method
// variant of ExtractTextFromFileWithContext on both its happy and error paths.
func TestExtractTextFromFileWithContextProcessor(t *testing.T) {
	t.Parallel()

	t.Run("valid file", func(t *testing.T) {
		t.Parallel()
		p, err := html.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		tmpFile := testutil.CreateTempHTML(t, testutil.BoundaryTestHTML)
		text, err := p.ExtractTextFromFileWithContext(context.Background(), tmpFile)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if text == "" {
			t.Error("expected non-empty text")
		}
	})

	t.Run("non-existent file", func(t *testing.T) {
		t.Parallel()
		p, err := html.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		_, err = p.ExtractTextFromFileWithContext(context.Background(), "nonexistent.html")
		if err == nil {
			t.Error("expected error for non-existent file")
		}
	})
}

// ============================================================================
// Table Rendering Suite (merged back from table_format_test.go; the weaker of
// the duplicated width+alignment subtests and of the nested-markup subtests
// were dropped in favor of their strictly stronger siblings. The former
// TestTableFormats, TestTableMarkdownFormat, and TestTableMarkdownEdgeCases
// are merged into TestTableRendering; width preservation and the alignment
// mechanics keep their dedicated suites below.)
// ============================================================================

// TestTableRendering table-drives the table renderer across both formats:
// markdown alignment markers, HTML style/colspan/rowspan preservation, and
// content extraction for empty, uneven, merged, and nested-markup tables.
func TestTableRendering(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		html            string
		tableFormat     string
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "markdown table with alignment markers",
			html: `
				<html><body>
					<table>
						<tr><th align="left">Name</th><th align="center">Age</th><th align="right">Score</th></tr>
						<tr><td>Alice</td><td>25</td><td>95</td></tr>
						<tr><td>Bob</td><td>30</td><td>87</td></tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{":---", ":--:", "---:", "Alice"},
		},
		{
			name: "html table format with alignment",
			html: `
				<html><body>
					<table>
						<tr><th align="left">Name</th><th align="center">Value</th></tr>
						<tr><td>Item1</td><td>100</td></tr>
					</table>
				</body></html>
			`,
			tableFormat:  "html",
			wantContains: []string{"<table>", `style="text-align:left"`, `style="text-align:center"`},
		},
		{
			name: "html table with cell merging",
			html: `
				<html><body>
					<table>
						<tr>
							<th colspan="2">Merged Header</th>
						</tr>
						<tr>
							<td rowspan="2">Merged Cell</td>
							<td>Cell 2</td>
						</tr>
						<tr>
							<td>Cell 3</td>
						</tr>
					</table>
				</body></html>
			`,
			tableFormat:  "html",
			wantContains: []string{"colspan=", "rowspan=", "Merged Header"},
		},
		{
			name: "markdown detects alignment from style attribute",
			html: `
				<html><body>
					<table>
						<tr><th style="text-align:right">Total</th></tr>
						<tr><td style="text-align:right">$100</td></tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{"---:"},
		},
		{
			name:            "empty table produces no separator",
			html:            `<html><body><table></table></body></html>`,
			tableFormat:     "markdown",
			wantNotContains: []string{"| --- |"},
		},
		{
			name: "default format is markdown",
			html: `
				<html><body>
					<table>
						<tr><th>Header</th></tr>
						<tr><td>Data</td></tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{"| --- |"},
		},
		{
			name: "markdown complex table with alignments and colspans",
			html: `
				<html><body>
					<table>
						<tr>
							<th align="left">Name</th>
							<th align="center">Age</th>
							<th align="right">Score</th>
						</tr>
						<tr>
							<td>Alice</td>
							<td>25</td>
							<td>95.5</td>
						</tr>
						<tr>
							<td colspan="2">Bob (combined)</td>
							<td>88.0</td>
						</tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{"Name", "Alice", "Bob"},
		},
		{
			name: "markdown table with uneven rows",
			html: `
				<html><body>
					<table>
						<tr><td>A</td><td>B</td><td>C</td></tr>
						<tr><td>D</td><td>E</td></tr>
						<tr><td>F</td></tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{"A", "D", "F"},
		},
		{
			name: "markdown table with empty cells",
			html: `
				<html><body>
					<table>
						<tr><td>A</td><td></td><td>C</td></tr>
						<tr><td></td><td>E</td><td></td></tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{"A", "E"},
		},
		{
			name: "markdown table with nested markup",
			html: `
				<html><body>
					<table>
						<tr>
							<td><strong>Bold</strong> and <em>italic</em></td>
							<td><a href="/link">Link</a></td>
						</tr>
					</table>
				</body></html>
			`,
			tableFormat:  "markdown",
			wantContains: []string{"Bold", "italic", "Link"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := html.DefaultConfig()
			cfg.TableFormat = tt.tableFormat
			p, err := html.New(cfg)
			if err != nil {
				t.Fatalf("New() failed: %v", err)
			}
			defer func() { _ = p.Close() }()

			result, err := p.Extract([]byte(tt.html))
			if err != nil {
				t.Fatalf("Extract() failed: %v", err)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(result.Text, want) {
					t.Errorf("expected text to contain %q, got:\n%s", want, result.Text)
				}
			}
			for _, deny := range tt.wantNotContains {
				if strings.Contains(result.Text, deny) {
					t.Errorf("expected text to NOT contain %q, got:\n%s", deny, result.Text)
				}
			}
		})
	}
}

func TestTableColumnWidths(t *testing.T) {
	t.Parallel()

	t.Run("html table preserves width from style attribute", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<th style="width:1.0%">Name</th>
						<th style="width:50%">Value</th>
						<th style="width:49%">Notes</th>
					</tr>
					<tr>
						<td>Item 1</td>
						<td>100</td>
						<td>First</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Check for width preservation in style attribute
		if !strings.Contains(result.Text, "width:1.0%") {
			t.Error("HTML table should preserve width:1.0%")
		}
		if !strings.Contains(result.Text, "width:50%") {
			t.Error("HTML table should preserve width:50%")
		}
		if !strings.Contains(result.Text, "width:49%") {
			t.Error("HTML table should preserve width:49%")
		}
	})

	t.Run("html table preserves width from width attribute", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<th width="100">Column 1</th>
						<th width="200px">Column 2</th>
					</tr>
					<tr>
						<td>Data 1</td>
						<td>Data 2</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Check for width preservation from width attribute
		if !strings.Contains(result.Text, "width:100") {
			t.Error("HTML table should preserve width=100")
		}
		if !strings.Contains(result.Text, "width:200px") {
			t.Error("HTML table should preserve width=200px")
		}
	})

	t.Run("markdown table includes width comment", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<th style="width:1.0%">Name</th>
						<th style="width:98%">Value</th>
					</tr>
					<tr>
						<td>Item 1</td>
						<td>Data</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "markdown"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Table metadata comments have been removed for cleaner output
		// Check that table structure is preserved instead
		if !strings.Contains(result.Text, "| Name |") {
			t.Error("Markdown table should include table structure")
		}
		if !strings.Contains(result.Text, "| Value |") {
			t.Error("Markdown table should include table structure")
		}
	})

	t.Run("table without width attributes works normally", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<th>Name</th>
						<th>Value</th>
					</tr>
					<tr>
						<td>Item 1</td>
						<td>100</td>
					</tr>
				</table>
			</body></html>
		`

		// Test HTML format
		cfgHTML := html.DefaultConfig()
		cfgHTML.TableFormat = "html"
		pHTML, _ := html.New(cfgHTML)
		defer func() { _ = pHTML.Close() }()

		result, err := pHTML.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should not have width in output
		if strings.Contains(result.Text, "width:") {
			t.Error("Table without width should not add width attributes")
		}

		// Test Markdown format
		cfgMD := html.DefaultConfig()
		cfgMD.TableFormat = "markdown"
		pMD, _ := html.New(cfgMD)
		defer func() { _ = pMD.Close() }()

		result, err = pMD.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should not have width comment
		if strings.Contains(result.Text, "<!-- Column widths:") {
			t.Error("Markdown table without widths should not include width comment")
		}
	})

	t.Run("complex table with mixed width units", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td style="width:50px">ID</td>
						<td style="width:20%">Name</td>
						<td style="width:1.5*">Score</td>
						<td>Description</td>
					</tr>
					<tr>
						<td>1</td>
						<td>Item</td>
						<td>95</td>
						<td>Test item</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Check for various width units
		if !strings.Contains(result.Text, "width:50px") {
			t.Error("HTML table should preserve pixel width")
		}
		if !strings.Contains(result.Text, "width:20%") {
			t.Error("HTML table should preserve percentage width")
		}
		// The description column has no width, so it shouldn't appear
	})

	t.Run("table preserves width with colspan", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<th style="width:50%" colspan="2">Merged Header</th>
						<th style="width:50%">Value</th>
					</tr>
					<tr>
						<td>A</td>
						<td>B</td>
						<td>C</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should preserve both width and colspan
		if !strings.Contains(result.Text, "colspan=") {
			t.Error("HTML table should preserve colspan")
		}
		if !strings.Contains(result.Text, "width:50%") {
			t.Error("HTML table should preserve width with colspan")
		}
	})
}

func TestTableAlignmentPreservation(t *testing.T) {
	t.Parallel()

	t.Run("html table preserves justify alignment", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td style="text-align:justify">This is justified text that should span the full width.</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Check for justify alignment in style attribute
		if !strings.Contains(result.Text, "text-align:justify") {
			t.Error("HTML table should preserve justify alignment")
		}
	})

	t.Run("html table preserves all alignment types", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td style="text-align:left">Left</td>
						<td style="text-align:center">Center</td>
						<td style="text-align:right">Right</td>
						<td style="text-align:justify">Justify</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Check all alignment types
		if !strings.Contains(result.Text, "text-align:left") {
			t.Error("HTML table should preserve left alignment")
		}
		if !strings.Contains(result.Text, "text-align:center") {
			t.Error("HTML table should preserve center alignment")
		}
		if !strings.Contains(result.Text, "text-align:right") {
			t.Error("HTML table should preserve right alignment")
		}
		if !strings.Contains(result.Text, "text-align:justify") {
			t.Error("HTML table should preserve justify alignment")
		}
	})

	t.Run("html table preserves align attribute", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td align="left">Left aligned</td>
						<td align="center">Center aligned</td>
						<td align="right">Right aligned</td>
						<td align="justify">Justify aligned</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// align attribute should be converted to style="text-align:..."
		if !strings.Contains(result.Text, "text-align:left") {
			t.Error("align='left' should convert to text-align:left")
		}
		if !strings.Contains(result.Text, "text-align:center") {
			t.Error("align='center' should convert to text-align:center")
		}
		if !strings.Contains(result.Text, "text-align:right") {
			t.Error("align='right' should convert to text-align:right")
		}
		if !strings.Contains(result.Text, "text-align:justify") {
			t.Error("align='justify' should convert to text-align:justify")
		}
	})

	t.Run("html table combines alignment with width", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td style="width:50%; text-align:justify">Combined</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should have both width and alignment in same style
		if !strings.Contains(result.Text, "width:50%") {
			t.Error("Should preserve width")
		}
		if !strings.Contains(result.Text, "text-align:justify") {
			t.Error("Should preserve justify alignment")
		}
		// Check they are in same style attribute with semicolon separator
		hasCombinedStyle := (strings.Contains(result.Text, "width:50%;text-align:justify") ||
			strings.Contains(result.Text, "text-align:justify;width:50%"))
		if !hasCombinedStyle {
			t.Error("Width and alignment should be in same style attribute")
		}
	})

	t.Run("markdown table with justify alignment shows warning", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<th style="text-align:left">Name</th>
						<th style="text-align:justify">Description</th>
					</tr>
					<tr>
						<td>Item</td>
						<td>Justified text content</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "markdown"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Table metadata comments have been removed for cleaner output
		// Justify alignment falls back to default (no alignment markers)
		if !strings.Contains(result.Text, "|") {
			t.Error("Table should be present in output")
		}
		if !strings.Contains(result.Text, "Name") {
			t.Error("Table should contain Name column")
		}
		if !strings.Contains(result.Text, "Description") {
			t.Error("Table should contain Description column")
		}
	})

	t.Run("table alignment priority: align over style", func(t *testing.T) {
		// When both align attribute and style attribute are present,
		// align attribute should take precedence
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td align="center" style="text-align:left">Should be center</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should use align attribute (center) not style (left)
		if !strings.Contains(result.Text, "text-align:center") {
			t.Error("align attribute should take precedence over style attribute")
		}
		if strings.Contains(result.Text, "text-align:left") {
			t.Error("Should not use style attribute when align is present")
		}
	})

	t.Run("extracts alignment from complex style attribute", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td style="color:red; text-align:right; font-size:12px">Right aligned</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should extract text-align from complex style
		if !strings.Contains(result.Text, "text-align:right") {
			t.Error("Should extract alignment from complex style attribute")
		}
	})

	t.Run("handles whitespace in style attribute", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td style="text-align : center">Center with spaces</td>
						<td style="text-align:center">Center without spaces</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Both should be detected as center alignment
		count := strings.Count(result.Text, "text-align:center")
		if count < 2 {
			t.Errorf("Expected 2 center-aligned cells, got %d", count)
		}
	})

	t.Run("mixed case alignment attributes", func(t *testing.T) {
		htmlContent := `
			<html><body>
				<table>
					<tr>
						<td ALIGN="Center">Mixed case align</td>
					</tr>
				</table>
			</body></html>
		`

		cfg := html.DefaultConfig()
		cfg.TableFormat = "html"
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()
		result, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		// Should handle case-insensitive align attribute
		if !strings.Contains(result.Text, "text-align:center") {
			t.Error("Should handle mixed case ALIGN attribute")
		}
	})
}
