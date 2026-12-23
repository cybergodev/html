package html_test

// config_test.go — black-box tests for Config construction and validation:
// DefaultConfig() field contracts, the processor lifecycle, the
// SecurePoolClear wiring, link-extraction config merging, the inline-format
// constants, the AuditConfig validation, and the Validate() bounds table.
// Split out of the former html_test.go catch-all.

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cybergodev/html"
	"github.com/cybergodev/html/internal"
)

// TestSecurePoolClearWiring verifies that Config.SecurePoolClear reaches the
// process-global pool flag with upgrade-only semantics, table-driven over the
// three wiring postures: enabling raises the flag, a later DefaultConfig
// processor cannot downgrade a raised posture, and HighSecurityConfig enables.
// Runs sequentially, rows in order (the flag is package-global, parallel New
// calls would race the assertions, and row 2's precondition is row 1 having
// raised the flag).
func TestSecurePoolClearWiring(t *testing.T) {
	t.Cleanup(func() { internal.SetPoolSecureClear(false) })

	tests := []struct {
		name        string
		cfgFactory  func() html.Config
		wantEnabled bool
	}{
		{"SecurePoolClear=true enables secure clearing", func() html.Config {
			cfg := html.DefaultConfig()
			cfg.SecurePoolClear = true
			return cfg
		}, true},
		{"DefaultConfig cannot downgrade a raised posture", html.DefaultConfig, true},
		{"HighSecurityConfig enables secure clearing", html.HighSecurityConfig, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := html.New(tt.cfgFactory())
			if err != nil {
				t.Fatalf("New(%s) failed: %v", tt.name, err)
			}
			defer func() { _ = p.Close() }()

			if got := internal.PoolSecureClearEnabled(); got != tt.wantEnabled {
				t.Fatalf("after New(%s): PoolSecureClearEnabled() = %v, want %v", tt.name, got, tt.wantEnabled)
			}
		})
	}
}

func TestProcessorLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("New with valid config", func(t *testing.T) {
		cfg := html.DefaultConfig()
		p, err := html.New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()
		if p == nil {
			t.Fatal("New() returned nil processor")
		}
	})

	t.Run("New with no config uses defaults", func(t *testing.T) {
		p, err := html.New()
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()
		if p == nil {
			t.Fatal("New() returned nil processor")
		}

		// Verify it works with default config by extracting some content
		result, err := p.Extract([]byte("<html><body><h1>Test</h1></body></html>"))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}
		if result.Title != "Test" {
			t.Errorf("Expected title 'Test', got %q", result.Title)
		}
	})

	t.Run("New with empty config returns error", func(t *testing.T) {
		// Empty config should be rejected - users must use DefaultConfig()
		_, err := html.New(html.Config{})
		if err == nil {
			t.Fatal("New(Config{}) should fail with validation error")
		}
		if !errors.Is(err, html.ErrInvalidConfig) {
			t.Errorf("Expected ErrInvalidConfig, got: %v", err)
		}
	})

	t.Run("Close idempotent", func(t *testing.T) {
		p, _ := html.New()
		if err := p.Close(); err != nil {
			t.Fatalf("Close() failed: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("Close() should be idempotent: %v", err)
		}
	})
}

// TestDefaultConfigValues pins the DefaultConfig() field contract: the
// numeric limits and the default extraction/preservation toggles.
func TestDefaultConfigValues(t *testing.T) {
	t.Parallel()

	t.Run("DefaultConfig values", func(t *testing.T) {
		cfg := html.DefaultConfig()
		if cfg.MaxInputSize <= 0 {
			t.Error("MaxInputSize should be positive")
		}
		if cfg.MaxCacheEntries < 0 {
			t.Error("MaxCacheEntries should be non-negative")
		}
		if cfg.CacheTTL < 0 {
			t.Error("CacheTTL should be non-negative")
		}
		if cfg.WorkerPoolSize <= 0 {
			t.Error("WorkerPoolSize should be positive")
		}
		if !cfg.EnableSanitization {
			t.Error("EnableSanitization should be true by default")
		}
		if cfg.MaxDepth <= 0 {
			t.Error("MaxDepth should be positive")
		}
		if cfg.ProcessingTimeout != 30*time.Second {
			t.Errorf("ProcessingTimeout = %v, want %v", cfg.ProcessingTimeout, 30*time.Second)
		}
	})

	t.Run("DefaultExtractionConfig values", func(t *testing.T) {
		cfg := html.DefaultConfig()
		if !cfg.ExtractArticle {
			t.Error("ExtractArticle should be true")
		}
		if !cfg.PreserveImages {
			t.Error("PreserveImages should be true")
		}
		if !cfg.PreserveLinks {
			t.Error("PreserveLinks should be true")
		}
		if !cfg.PreserveVideos {
			t.Error("PreserveVideos should be true")
		}
		if !cfg.PreserveAudios {
			t.Error("PreserveAudios should be true")
		}
		if cfg.InlineImageFormat != "none" {
			t.Errorf("InlineImageFormat = %q, want 'none'", cfg.InlineImageFormat)
		}
		if cfg.TableFormat != "markdown" {
			t.Errorf("TableFormat = %q, want 'markdown'", cfg.TableFormat)
		}
	})
}

func TestResolveLinkExtractionConfigMerge(t *testing.T) {
	t.Parallel()

	t.Run("no config returns defaults", func(t *testing.T) {
		p, err := html.New()
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		htmlContent := `<html><head><title>Test</title></head><body>
			<a href="https://example.com">Link</a>
			<img src="image.jpg">
			<video src="video.mp4"></video>
		</body></html>`

		// Call without config - should use defaults
		links, err := p.ExtractAllLinks([]byte(htmlContent))
		if err != nil {
			t.Fatalf("ExtractAllLinks() failed: %v", err)
		}

		// DefaultLinkExtractionConfig has all Include* fields set to true
		if len(links) == 0 {
			t.Error("Expected links, images, and videos to be extracted with default config")
		}
	})

	t.Run("explicit true overrides default false", func(t *testing.T) {
		// Create config with IncludeVideos=false, IncludeImages=true
		cfg := html.DefaultConfig()
		cfg.IncludeVideos = false
		cfg.IncludeImages = true

		p, err := html.New(cfg)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		htmlContent := `<html><head><title>Test</title></head><body>
			<a href="https://example.com">Link</a>
			<img src="image.jpg">
			<video src="video.mp4"></video>
		</body></html>`

		// Extract with custom config: IncludeImages=true, IncludeVideos=false
		links, err := p.ExtractAllLinks([]byte(htmlContent))
		if err != nil {
			t.Fatalf("ExtractAllLinks() failed: %v", err)
		}

		// When IncludeImages is true, hasExplicitTrue becomes true
		// So all user's boolean values are used: IncludeImages=true, IncludeVideos=false, etc.
		hasImages := false
		hasVideos := false
		for _, link := range links {
			if link.Type == "image" {
				hasImages = true
			}
			if link.Type == "video" {
				hasVideos = true
			}
		}
		if !hasImages {
			t.Error("Expected images to be included (IncludeImages=true)")
		}
		if hasVideos {
			t.Error("Expected videos to NOT be included (IncludeVideos=false)")
		}
	})
}

// TestFormatConstantsAcceptedByValidate pins which format constants each
// format field accepts: the inline fields take none/markdown/html, TableFormat
// requires markdown/html (a table must render), and the positional
// placeholder is an InlineImageFormat-only value.
func TestFormatConstantsAcceptedByValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value            string
		img, link, table bool
	}{
		{html.FormatNone, true, true, false},
		{html.FormatMarkdown, true, true, true},
		{html.FormatHTML, true, true, true},
		{html.FormatPlaceholder, true, false, false},
	}
	for _, tt := range tests {
		for _, field := range []struct {
			name   string
			accept bool
		}{
			{"InlineImageFormat", tt.img},
			{"InlineLinkFormat", tt.link},
			{"TableFormat", tt.table},
		} {
			t.Run(tt.value+"/"+field.name, func(t *testing.T) {
				t.Parallel()

				cfg := html.DefaultConfig()
				switch field.name {
				case "InlineImageFormat":
					cfg.InlineImageFormat = tt.value
				case "InlineLinkFormat":
					cfg.InlineLinkFormat = tt.value
				case "TableFormat":
					cfg.TableFormat = tt.value
				}
				err := cfg.Validate()
				if field.accept && err != nil {
					t.Errorf("Validate() rejected %q for %s: %v", tt.value, field.name, err)
				}
				if !field.accept && err == nil {
					t.Errorf("Validate() accepted %q for %s", tt.value, field.name)
				}
			})
		}
	}
}

// TestFormatPlaceholderRejectedOutsideInlineImageFormat pins that the
// positional-placeholder format is an InlineImageFormat-only value: the link
// and table fields reject it (placeholders are substituted per resource kind,
// and only image positions exist).
func TestFormatPlaceholderRejectedOutsideInlineImageFormat(t *testing.T) {
	t.Parallel()

	for _, field := range []struct{ name, value string }{
		{"InlineLinkFormat", html.FormatPlaceholder},
		{"TableFormat", html.FormatPlaceholder},
	} {
		t.Run(field.name, func(t *testing.T) {
			t.Parallel()

			cfg := html.DefaultConfig()
			switch field.name {
			case "InlineLinkFormat":
				cfg.InlineLinkFormat = field.value
			case "TableFormat":
				cfg.TableFormat = field.value
			}
			if err := cfg.Validate(); err == nil {
				t.Errorf("Validate() accepted FormatPlaceholder for %s", field.name)
			}
		})
	}

	t.Run("accepted for InlineImageFormat", func(t *testing.T) {
		t.Parallel()
		cfg := html.DefaultConfig()
		cfg.InlineImageFormat = html.FormatPlaceholder
		if err := cfg.Validate(); err != nil {
			t.Errorf("Validate() rejected FormatPlaceholder for InlineImageFormat: %v", err)
		}
	})
}

// TestFormatConstantsMatchDefaultAndPresets pins that the exported format
// constants equal the literal field values of DefaultConfig() and the preset
// constructors, and that every preset constructs a working processor.
func TestFormatConstantsMatchDefaultAndPresets(t *testing.T) {
	t.Parallel()

	t.Run("constants match DefaultConfig fields", func(t *testing.T) {
		cfg := html.DefaultConfig()
		if cfg.InlineImageFormat != html.FormatNone {
			t.Errorf("DefaultConfig InlineImageFormat = %q, want FormatNone", cfg.InlineImageFormat)
		}
		if cfg.InlineLinkFormat != html.FormatNone {
			t.Errorf("DefaultConfig InlineLinkFormat = %q, want FormatNone", cfg.InlineLinkFormat)
		}
		if cfg.TableFormat != html.FormatMarkdown {
			t.Errorf("DefaultConfig TableFormat = %q, want FormatMarkdown", cfg.TableFormat)
		}
	})

	t.Run("MarkdownConfig preset fields", func(t *testing.T) {
		cfg := html.MarkdownConfig()
		if !cfg.PreserveImages || !cfg.PreserveLinks {
			t.Error("MarkdownConfig should preserve images and links")
		}
		if cfg.InlineImageFormat != html.FormatMarkdown {
			t.Errorf("MarkdownConfig InlineImageFormat = %q, want FormatMarkdown", cfg.InlineImageFormat)
		}
		if cfg.TableFormat != html.FormatMarkdown {
			t.Errorf("MarkdownConfig TableFormat = %q, want FormatMarkdown", cfg.TableFormat)
		}
	})

	t.Run("every preset constructs", func(t *testing.T) {
		presets := []struct {
			name string
			cfg  html.Config
		}{
			{"DefaultConfig", html.DefaultConfig()},
			{"MarkdownConfig", html.MarkdownConfig()},
			{"TextOnlyConfig", html.TextOnlyConfig()},
			{"HighSecurityConfig", html.HighSecurityConfig()},
		}
		for _, p := range presets {
			proc, err := html.New(p.cfg)
			if err != nil {
				t.Errorf("New(%s) failed: %v", p.name, err)
				continue
			}
			_ = proc.Close()
		}
	})
}

// TestAuditConfigValidate pins the AuditConfig valid extremes; the invalid
// Audit.* bounds are table-driven in audit_sink_test.go's
// TestConfigValidateAuditBounds (typed *ConfigError assertions).
func TestAuditConfigValidate(t *testing.T) {
	t.Parallel()

	t.Run("zero value and default pass", func(t *testing.T) {
		t.Parallel()
		if err := (html.AuditConfig{}).Validate(); err != nil {
			t.Errorf("AuditConfig{}.Validate() = %v, want nil", err)
		}
		if err := html.DefaultAuditConfig().Validate(); err != nil {
			t.Errorf("DefaultAuditConfig().Validate() = %v, want nil", err)
		}
	})
}

// TestConfigValidateBounds table-drives Config.Validate's numeric and format
// boundaries: valid extremes (at-cap, zero-where-allowed, preset case forms)
// and invalid ones (negative, zero-where-required, overflow, over-cap, and
// non-format strings), each valid row also asserted to construct via New().
// The Audit.* bounds live in audit_sink_test.go's TestConfigValidateAuditBounds.
func TestConfigValidateBounds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*html.Config)
		wantErr bool
		errMsg  string
	}{
		// Valid extremes.
		{name: "WorkerPoolSize at maximum", mutate: func(c *html.Config) { c.WorkerPoolSize = 256 }},
		{name: "MaxDepth at maximum", mutate: func(c *html.Config) { c.MaxDepth = 500 }},
		{name: "MaxInputSize at maximum", mutate: func(c *html.Config) { c.MaxInputSize = 50 * 1024 * 1024 }},
		{name: "zero MaxCacheEntries is valid", mutate: func(c *html.Config) { c.MaxCacheEntries = 0 }},
		{name: "zero CacheTTL is valid", mutate: func(c *html.Config) { c.CacheTTL = 0 }},
		{name: "zero CacheCleanup is valid", mutate: func(c *html.Config) { c.CacheCleanup = 0 }},
		{name: "zero MaxCacheMemoryBytes is valid", mutate: func(c *html.Config) { c.MaxCacheMemoryBytes = 0 }},
		{name: "MaxCacheMemoryBytes at maximum", mutate: func(c *html.Config) { c.MaxCacheMemoryBytes = 1024 * 1024 * 1024 }},
		{name: "zero ProcessingTimeout is valid", mutate: func(c *html.Config) { c.ProcessingTimeout = 0 }},
		{
			name: "empty format strings are valid",
			mutate: func(c *html.Config) {
				c.InlineImageFormat = ""
				c.InlineLinkFormat = ""
				c.TableFormat = ""
			},
		},
		{
			name: "case-insensitive format strings",
			mutate: func(c *html.Config) {
				c.InlineImageFormat = "MARKDOWN"
				c.InlineLinkFormat = "HTML"
				c.TableFormat = "Markdown"
			},
		},
		// Invalid extremes.
		{name: "MaxInputSize zero", mutate: func(c *html.Config) { c.MaxInputSize = 0 }, wantErr: true, errMsg: "must be positive"},
		{name: "MaxInputSize negative", mutate: func(c *html.Config) { c.MaxInputSize = -1 }, wantErr: true, errMsg: "must be positive"},
		{name: "MaxInputSize overflow", mutate: func(c *html.Config) { c.MaxInputSize = 1 << 40 }, wantErr: true},
		{name: "MaxInputSize exceeds maximum", mutate: func(c *html.Config) { c.MaxInputSize = 50*1024*1024 + 1 }, wantErr: true, errMsg: "exceeds maximum"},
		{name: "negative MaxCacheEntries", mutate: func(c *html.Config) { c.MaxCacheEntries = -1 }, wantErr: true, errMsg: "cannot be negative"},
		{name: "MaxCacheEntries exceeds maximum", mutate: func(c *html.Config) { c.MaxCacheEntries = 1000001 }, wantErr: true, errMsg: "exceeds maximum"},
		{name: "MaxCacheEntries overflow", mutate: func(c *html.Config) { c.MaxCacheEntries = 1 << 40 }, wantErr: true},
		{name: "negative CacheTTL", mutate: func(c *html.Config) { c.CacheTTL = -time.Second }, wantErr: true, errMsg: "cannot be negative"},
		{name: "negative CacheCleanup", mutate: func(c *html.Config) { c.CacheCleanup = -time.Second }, wantErr: true},
		{name: "negative MaxCacheMemoryBytes", mutate: func(c *html.Config) { c.MaxCacheMemoryBytes = -1 }, wantErr: true, errMsg: "cannot be negative"},
		{name: "MaxCacheMemoryBytes exceeds maximum", mutate: func(c *html.Config) { c.MaxCacheMemoryBytes = 1024*1024*1024 + 1 }, wantErr: true, errMsg: "exceeds maximum"},
		{name: "MaxCacheMemoryBytes overflow", mutate: func(c *html.Config) { c.MaxCacheMemoryBytes = 1 << 62 }, wantErr: true},
		{name: "zero WorkerPoolSize", mutate: func(c *html.Config) { c.WorkerPoolSize = 0 }, wantErr: true, errMsg: "must be positive"},
		{name: "negative WorkerPoolSize", mutate: func(c *html.Config) { c.WorkerPoolSize = -1 }, wantErr: true, errMsg: "must be positive"},
		{name: "WorkerPoolSize overflow", mutate: func(c *html.Config) { c.WorkerPoolSize = 1 << 20 }, wantErr: true},
		{name: "WorkerPoolSize exceeds maximum", mutate: func(c *html.Config) { c.WorkerPoolSize = 257 }, wantErr: true, errMsg: "exceeds maximum"},
		{name: "zero MaxDepth", mutate: func(c *html.Config) { c.MaxDepth = 0 }, wantErr: true, errMsg: "must be positive"},
		{name: "negative MaxDepth", mutate: func(c *html.Config) { c.MaxDepth = -1 }, wantErr: true, errMsg: "must be positive"},
		{name: "MaxDepth overflow", mutate: func(c *html.Config) { c.MaxDepth = 1 << 20 }, wantErr: true},
		{name: "MaxDepth exceeds maximum", mutate: func(c *html.Config) { c.MaxDepth = 501 }, wantErr: true, errMsg: "exceeds maximum"},
		{name: "negative ProcessingTimeout", mutate: func(c *html.Config) { c.ProcessingTimeout = -time.Second }, wantErr: true, errMsg: "cannot be negative"},
		{name: "invalid InlineImageFormat", mutate: func(c *html.Config) { c.InlineImageFormat = "invalid" }, wantErr: true, errMsg: "valid values"},
		{name: "invalid InlineLinkFormat", mutate: func(c *html.Config) { c.InlineLinkFormat = "invalid" }, wantErr: true, errMsg: "valid values"},
		{name: "invalid TableFormat", mutate: func(c *html.Config) { c.TableFormat = "invalid" }, wantErr: true, errMsg: "valid values"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := html.DefaultConfig()
			tt.mutate(&cfg)
			p, err := html.New(cfg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("New() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
				t.Errorf("error should contain %q, got %q", tt.errMsg, err.Error())
			}
			if !tt.wantErr {
				_ = p.Close()
			}
		})
	}
}

// TestNewRejectsMultipleConfigs pins New's config-argument arity guard: two
// configs is a caller bug and must fail with the standard config error, not
// silently merge or take the first.
func TestNewRejectsMultipleConfigs(t *testing.T) {
	t.Parallel()
	_, err := html.New(html.DefaultConfig(), html.DefaultConfig())
	if err == nil {
		t.Fatal("New(cfg, cfg) returned nil error, want an arity error")
	}
	if !strings.Contains(err.Error(), "at most one Config") {
		t.Errorf("error = %v, want the config-arity wording", err)
	}
}
