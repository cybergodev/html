// Package main demonstrates link and media extraction with ExtractAllLinks.
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/cybergodev/html"
)

// This example demonstrates link extraction, URL resolution, and media extraction.
// Learn how to extract links, images, videos, and audio from HTML content.
//
// NOTE: For brevity, extraction errors are elided in this example;
// see 07_error_handling for proper error-handling patterns.
func main() {
	fmt.Println("=== Links & Media Extraction ===")
	fmt.Println()

	htmlContent := `
		<html>
			<head>
				<base href="https://example.com/blog/">
				<link rel="stylesheet" href="/assets/style.css">
				<link rel="icon" href="/favicon.ico">
			</head>
			<body>
				<nav>
					<a href="/">Home</a>
					<a href="/about">About</a>
					<a href="https://golang.org">Official Site</a>
				</nav>
				<article>
					<h1>Go Programming</h1>
					<img src="hero.jpg" alt="Hero Image" width="800" height="400">
					<p>Read more at <a href="tutorial.html">Tutorial</a></p>
					<p>Sponsor: <a href="https://partner.example.org" rel="nofollow">Partner</a> ·
						<a href="#top">Back to top</a> · <a href="javascript:void(0)">Popup</a></p>
					<video src="demo.mp4" poster="thumb.jpg" width="640">
						<source src="demo.webm" type="video/webm">
					</video>
					<audio src="podcast.mp3" controls></audio>
				</article>
			</body>
		</html>
	`

	processor, err := html.New()
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = processor.Close() }()

	// ============================================================ PART 1:
	// Link extraction with URL resolution ============================================================
	fmt.Println("Part 1: Link Extraction")
	fmt.Println("-----------------------")

	links, err := processor.ExtractAllLinks([]byte(htmlContent))
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Found %d links:\n", len(links))

	// Categorize links (results are sorted by URL, so the order is stable)
	for _, link := range links {
		icon := "•"
		switch link.Type {
		case "css":
			icon = "🎨"
		case "icon":
			icon = "⭐"
		case "link":
			// Distinguish external links (https and not our base host) from internal ones;
			// otherwise the external case below never fires.
			if strings.HasPrefix(link.URL, "https://") && !strings.Contains(link.URL, "example.com") {
				icon = "🔗"
			} else {
				icon = "📄"
			}
		}
		fmt.Printf("  %s %s [%s]\n", icon, link.URL, link.Type)
	}

	// ============================================================ PART 2:
	// Content links from the extracted article (Result.Links)
	// ============================================================
	fmt.Println("\nPart 2: Content Links (Result.Links)")
	fmt.Println("------------------------------------")

	// Result.Links lists the <a> elements of the SELECTED content (the <article> — the nav above is excluded) in document order, each with its Position. Fragment-only hrefs ("#top") and unsafe schemes (javascript:) are page-internal or unsafe navigation and produce no LinkInfo — the same rule ExtractAllLinks applies in Part 1.
	result, _ := processor.Extract([]byte(htmlContent))
	fmt.Printf("Found %d content links (article only, nav excluded):\n", len(result.Links))
	for _, l := range result.Links {
		fmt.Printf("  #%d %q -> %s (external=%v, nofollow=%v)\n",
			l.Position, l.Text, l.URL, l.IsExternal, l.IsNoFollow)
	}

	// ============================================================ PART 3:
	// URL resolution with an explicit BaseURL ============================================================
	fmt.Println("\nPart 3: URL Resolution (BaseURL)")
	fmt.Println("--------------------------------")

	// The fixture above carried its own <base> tag.
	// A fetched page usually has none — set BaseURL to the page's URL and relative references resolve against it (ResolveRelativeURLs defaults to true).
	noBaseHTML := `<html><body>
		<a href="tutorial.html">Tutorial</a>
		<img src="img/hero.jpg">
	</body></html>`

	baseCfg := html.DefaultConfig()
	baseCfg.BaseURL = "https://example.com/blog/"
	resolved, _ := html.ExtractAllLinks([]byte(noBaseHTML), baseCfg)
	fmt.Println("ResolveRelativeURLs=true (default):")
	for _, l := range resolved {
		fmt.Printf("  %s [%s]\n", l.URL, l.Type)
	}

	// ResolveRelativeURLs=false keeps the original relative references.
	relCfg := html.DefaultConfig()
	relCfg.BaseURL = "https://example.com/blog/"
	relCfg.ResolveRelativeURLs = false
	rawLinks, _ := html.ExtractAllLinks([]byte(noBaseHTML), relCfg)
	fmt.Println("ResolveRelativeURLs=false:")
	for _, l := range rawLinks {
		fmt.Printf("  %s [%s]\n", l.URL, l.Type)
	}

	// ============================================================ PART 4:
	// Filter links by type using custom config ============================================================
	fmt.Println("\nPart 4: Filter Links by Type")
	fmt.Println("----------------------------")

	// Mind the external/internal split: "external" means ABSOLUTE http/https,
	// NOT "different domain than BaseURL".
	// IncludeExternalLinks=false drops every absolute link regardless of host (golang.org and partner.example.org); IncludeContentLinks=false drops only the RELATIVE <a> links — each gate owns half of the <a> set.
	scenarios := []struct {
		label string
		set   func(*html.Config)
	}{
		{"no CSS/JS", func(c *html.Config) { c.IncludeCSS = false; c.IncludeJS = false }},
		{"no external (absolute) links", func(c *html.Config) { c.IncludeExternalLinks = false }},
		{"no internal (relative) <a> links", func(c *html.Config) { c.IncludeContentLinks = false }},
		{"no media URLs (img/video/audio)", func(c *html.Config) {
			c.IncludeImages = false
			c.IncludeVideos = false
			c.IncludeAudios = false
		}},
		{"no icons", func(c *html.Config) { c.IncludeIcons = false }},
	}

	unfiltered, _ := html.ExtractAllLinks([]byte(htmlContent))
	fmt.Printf("  %-32s: %d\n", "unfiltered", len(unfiltered))
	for _, s := range scenarios {
		cfg := html.DefaultConfig()
		s.set(&cfg)
		filtered, _ := html.ExtractAllLinks([]byte(htmlContent), cfg)
		fmt.Printf("  %-32s: %d\n", s.label, len(filtered))
	}

	// ============================================================ PART 5:
	// Image extraction ============================================================
	fmt.Println("\nPart 5: Image Extraction")
	fmt.Println("------------------------")

	fmt.Printf("Found %d images:\n", len(result.Images))
	for i, img := range result.Images {
		fmt.Printf("  %d. %s\n", i+1, img.URL)
		fmt.Printf("     Alt: %q, Size: %sx%s\n", img.Alt, img.Width, img.Height)
		if strings.TrimSpace(img.Alt) == "" {
			fmt.Printf("     ⚠ Missing alt text (bad for accessibility)\n")
		}
	}

	// ============================================================ PART 6:
	// Video extraction ============================================================
	fmt.Println("\nPart 6: Video Extraction")
	fmt.Println("------------------------")

	fmt.Printf("Found %d videos:\n", len(result.Videos))
	for i, vid := range result.Videos {
		fmt.Printf("  %d. %s\n", i+1, vid.URL)
		vidType := vid.Type
		if vidType == "" {
			vidType = "video"
		}
		fmt.Printf("     Type: %s, Poster: %s\n", vidType, vid.Poster)
		if vid.Width != "" || vid.Height != "" {
			fmt.Printf("     Size: %sx%s\n", vid.Width, vid.Height)
		}
	}

	// ============================================================ PART 7:
	// Audio extraction ============================================================
	fmt.Println("\nPart 7: Audio Extraction")
	fmt.Println("------------------------")

	fmt.Printf("Found %d audio files:\n", len(result.Audios))
	for i, aud := range result.Audios {
		fmt.Printf("  %d. %s\n", i+1, aud.URL)
		audType := aud.Type
		if audType == "" {
			audType = "audio"
		}
		fmt.Printf("     Type: %s\n", audType)
	}

	// ============================================================ PART 8:
	// Selective media extraction ============================================================
	fmt.Println("\nPart 8: Selective Media Extraction")
	fmt.Println("----------------------------------")

	// Images only (disable video and audio)
	imageOnlyCfg := html.DefaultConfig()
	imageOnlyCfg.PreserveVideos = false
	imageOnlyCfg.PreserveAudios = false
	imageProcessor, err := html.New(imageOnlyCfg)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = imageProcessor.Close() }()

	imgResult, _ := imageProcessor.Extract([]byte(htmlContent))
	fmt.Printf("Images only: %d images, %d videos, %d audio\n",
		len(imgResult.Images), len(imgResult.Videos), len(imgResult.Audios))

	// Video and audio only (disable images)
	mediaOnlyCfg := html.DefaultConfig()
	mediaOnlyCfg.PreserveImages = false
	mediaProcessor, err := html.New(mediaOnlyCfg)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = mediaProcessor.Close() }()

	mediaResult, _ := mediaProcessor.Extract([]byte(htmlContent))
	fmt.Printf("Media only: %d images, %d videos, %d audio\n",
		len(mediaResult.Images), len(mediaResult.Videos), len(mediaResult.Audios))

	// ============================================================ Summary ============================================================
	fmt.Println("\n=== Quick Reference ===")
	fmt.Println("Two link views:")
	fmt.Println("  ExtractAllLinks → every resource on the whole page (LinkResource)")
	fmt.Println("  Result.Links    → <a> elements of the selected content (LinkInfo)")
	fmt.Println()
	fmt.Println("Link filtering (in Config):")
	fmt.Println("  IncludeCSS, IncludeJS, IncludeImages, IncludeVideos, IncludeAudios")
	fmt.Println("  IncludeContentLinks, IncludeExternalLinks, IncludeIcons")
	fmt.Println()
	fmt.Println("URL resolution:")
	fmt.Println("  ResolveRelativeURLs=true, BaseURL=\"https://example.com/\"")
	fmt.Println()
	fmt.Println("Media extraction:")
	fmt.Println("  PreserveImages, PreserveVideos, PreserveAudios")
}
