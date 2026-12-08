package html_test

// cache_test.go — black-box tests for the extraction-result cache and its
// statistics: hit/miss counting, disabled mode, ClearCache/ResetStatistics
// semantics, multi-point cache-key sampling on large documents, and
// concurrent extraction against cache clearing. Split out of the former
// html_test.go catch-all.

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cybergodev/html"
)

func TestCache(t *testing.T) {
	t.Parallel()

	t.Run("cache hit on repeated extraction", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.MaxCacheEntries = 100
		cfg.CacheTTL = time.Hour
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><p>Test content</p></body></html>`

		// First extraction - cache miss
		result1, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		stats1 := p.GetStatistics()
		if stats1.CacheHits != 0 {
			t.Errorf("First extraction should have 0 cache hits, got %d", stats1.CacheHits)
		}

		// Second extraction - cache hit
		result2, err := p.Extract([]byte(htmlContent))
		if err != nil {
			t.Fatalf("Extract() failed: %v", err)
		}

		stats2 := p.GetStatistics()
		if stats2.CacheHits != 1 {
			t.Errorf("Second extraction should have 1 cache hit, got %d", stats2.CacheHits)
		}

		// Results should be identical
		if result1.Text != result2.Text {
			t.Error("Cached result should match original")
		}
	})

	t.Run("cache cleared", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><p>Test</p></body></html>`

		_, _ = p.Extract([]byte(htmlContent))
		statsBefore := p.GetStatistics()
		p.ClearCache()

		stats := p.GetStatistics()
		// Statistics should be preserved after ClearCache
		if stats.CacheHits != statsBefore.CacheHits || stats.CacheMisses != statsBefore.CacheMisses {
			t.Error("Cache stats should be preserved after ClearCache()")
		}

		// ResetStatistics should clear the stats
		p.ResetStatistics()
		statsAfterReset := p.GetStatistics()
		if statsAfterReset.CacheHits != 0 || statsAfterReset.CacheMisses != 0 {
			t.Error("Cache stats should be reset after ResetStatistics()")
		}
	})

	t.Run("cache disabled", func(t *testing.T) {
		cfg := html.DefaultConfig()
		cfg.MaxCacheEntries = 0
		p, _ := html.New(cfg)
		defer func() { _ = p.Close() }()

		htmlContent := `<html><body><p>Test</p></body></html>`

		_, _ = p.Extract([]byte(htmlContent))
		_, _ = p.Extract([]byte(htmlContent))

		stats := p.GetStatistics()
		if stats.CacheHits != 0 {
			t.Errorf("With cache disabled, cache hits should be 0, got %d", stats.CacheHits)
		}
	})

	t.Run("statistics tracked", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		stats := p.GetStatistics()
		if stats.TotalProcessed != 0 {
			t.Errorf("Initial TotalProcessed = %d, want 0", stats.TotalProcessed)
		}

		htmlContent := `<html><body><p>Test</p></body></html>`
		_, _ = p.Extract([]byte(htmlContent))

		stats = p.GetStatistics()
		if stats.TotalProcessed != 1 {
			t.Errorf("TotalProcessed = %d, want 1", stats.TotalProcessed)
		}
	})
}

func TestConcurrency(t *testing.T) {
	t.Parallel()

	t.Run("concurrent with cache clearing", func(t *testing.T) {
		p, _ := html.New()
		defer func() { _ = p.Close() }()

		const goroutines = 20
		var wg sync.WaitGroup

		for i := range goroutines {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				htmlContent := fmt.Sprintf(`<html><body><p>Content %d</p></body></html>`, id)
				_, _ = p.Extract([]byte(htmlContent))
				if id%5 == 0 {
					p.ClearCache()
				}
			}(i)
		}

		wg.Wait()

		stats := p.GetStatistics()
		if stats.TotalProcessed != goroutines {
			t.Errorf("TotalProcessed = %d, want %d", stats.TotalProcessed, goroutines)
		}
	})
}

// TestCacheKeyGenerationLargeDocuments pins the multi-point sampling of the
// cache key: unique documents larger than the whole-buffer threshold must not
// collide into hits, so a small cache sees (near-)all misses.
func TestCacheKeyGenerationLargeDocuments(t *testing.T) {
	t.Parallel()

	cfg := html.DefaultConfig()
	cfg.MaxCacheEntries = 10
	p, err := html.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// Generate unique large documents (>64KB to trigger multi-point sampling)
	for i := range 100 {
		content := fmt.Sprintf(`<html><body><p id="%d">%s</p></body></html>`,
			i, strings.Repeat("x", 70000))
		_, _ = p.Extract([]byte(content))
	}

	stats := p.GetStatistics()
	// Cache should have evicted entries (with small cache and unique docs)
	if stats.CacheMisses < 90 {
		t.Errorf("Expected high cache misses, got %d", stats.CacheMisses)
	}
}
