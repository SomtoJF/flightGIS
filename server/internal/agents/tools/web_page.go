package tools

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	markdown "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/JohannesKaufmann/html-to-markdown/plugin"
	"github.com/PuerkitoBio/goquery"
	"github.com/gocolly/colly/v2"
	"github.com/temoto/robotstxt"
)

const (
	maxPageBytes     = 1 << 20
	maxPageMarkdown  = 8000
	searchUserAgent  = "FlightGISBot/1.0"
	maxPageRedirects = 5
)

var (
	webCitation    = regexp.MustCompile(`\[\[web-[^\]\r\n]*\]\]`)
	markdownBlanks = regexp.MustCompile(`\n[\t \n]*\n`)
	hiddenStyle    = regexp.MustCompile(`(?i)(?:^|;)\s*(?:display\s*:\s*none|(?:content-)?visibility\s*:\s*hidden)\s*(?:!\s*important\s*)?(?:;|$)`)
	tableBreaks    = regexp.MustCompile(`[\t ]*(?:<br>[\t ]*)+`)
	pageWhitespace = strings.NewReplacer("\u200b", "", "\ufeff", "", "\u00a0", " ")
	publicIPv6     = netip.MustParsePrefix("2000::/3")
	specialIPs     = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

func pageURL(raw string) (*url.URL, error) {
	if strings.ContainsAny(raw, "<>\\ \t\n\r") {
		return nil, errors.New("unsafe page URL")
	}
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.Opaque != "" || target.Hostname() == "" ||
		target.User != nil || (target.Port() != "" && target.Port() != "443") {
		return nil, errors.New("page URL must use public HTTPS")
	}
	host := strings.ToLower(strings.TrimSuffix(target.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, errors.New("local page host")
	}
	if ip, err := netip.ParseAddr(host); err == nil && !publicPageIP(ip) {
		return nil, errors.New("nonpublic page address")
	}
	// Canonicalize host and default port for deduplication.
	target.Host = host
	if strings.Contains(host, ":") {
		target.Host = "[" + host + "]"
	}
	if target.Path == "" {
		target.Path = "/"
	}
	return target, nil
}

func publicPageIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || (ip.Is6() && !publicIPv6.Contains(ip)) {
		return false
	}
	for _, prefix := range specialIPs {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func publicPageTransport() *http.Transport {
	return &http.Transport{DialContext: dialPublicPage}
}

func dialPublicPage(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, errors.New("invalid HTTPS dial address")
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	var dialErr error = errors.New("page host has no public address")
	for _, ip := range addresses {
		if publicPageIP(ip) {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			dialErr = err
		}
	}
	return nil, dialErr
}

func validatePageRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxPageRedirects {
		return errors.New("too many page redirects")
	}
	_, err := pageURL(req.URL.String())
	return err
}

func checkPageRobots(ctx context.Context, client *http.Client, target *url.URL) error {
	robotsURL := url.URL{Scheme: "https", Host: target.Host, Path: "/robots.txt"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", searchUserAgent)
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPageBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxPageBytes {
		return errors.New("robots.txt exceeds size limit")
	}
	rules, err := robotstxt.FromStatusAndBytes(response.StatusCode, body)
	if err != nil {
		return err
	}
	path := target.EscapedPath()
	if path == "" {
		path = "/"
	}
	if target.RawQuery != "" {
		path += "?" + target.RawQuery
	}
	if !rules.TestAgent(path, searchUserAgent) {
		return colly.ErrRobotsTxtBlocked
	}
	return nil
}

func scrapePage(ctx context.Context, transport http.RoundTripper, link string) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	target, err := pageURL(link)
	if err != nil {
		return ""
	}
	robots := &http.Client{Transport: transport, CheckRedirect: validatePageRedirect}
	if checkPageRobots(ctx, robots, target) != nil {
		return ""
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if err := validatePageRedirect(req, via); err != nil {
			return err
		}
		return checkPageRobots(ctx, robots, req.URL)
	}}
	collector := colly.NewCollector(colly.StdlibContext(ctx), colly.UserAgent(searchUserAgent), colly.MaxBodySize(maxPageBytes))
	// Check robots ourselves so redirected paths obey the same timeout, byte limit and rules.
	collector.IgnoreRobotsTxt = true
	collector.CacheDir = ""
	collector.Async = false
	collector.SetClient(client)
	var content *goquery.Selection
	collector.OnHTML("body", func(element *colly.HTMLElement) {
		contentType, _, _ := mime.ParseMediaType(element.Response.Headers.Get("Content-Type"))
		if contentType == "text/html" || contentType == "application/xhtml+xml" {
			content = mainPageContent(element.DOM)
		}
	})
	if collector.Visit(target.String()) != nil || ctx.Err() != nil || content == nil {
		return ""
	}
	converter := markdown.NewConverter("", true, nil)
	converter.Use(plugin.Table())
	// Keep text labels and inline technical identifiers without link or formatting markup.
	converter.AddRules(markdown.Rule{
		Filter: []string{"a", "abbr", "b", "code", "del", "em", "font", "i", "ins", "kbd", "mark", "s", "samp", "small", "span", "strike", "strong", "sub", "sup", "u", "var"},
		Replacement: func(content string, _ *goquery.Selection, _ *markdown.Options) *string {
			return &content
		},
	})
	cleaned := pageWhitespace.Replace(converter.Convert(content))
	cleaned = tableBreaks.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(markdownBlanks.ReplaceAllString(cleaned, "\n\n"))
	characters := []rune(cleaned)
	return string(characters[:min(len(characters), maxPageMarkdown)])
}

func mainPageContent(body *goquery.Selection) *goquery.Selection {
	body.Find("script, style, link, meta, template, noscript, iframe, object, embed, canvas, svg, math, " +
		"picture, img, video, audio, source, track, nav, footer, aside, dialog, form, input, select, textarea, " +
		"[hidden], [inert], [aria-hidden=true], [role=navigation], [role=banner], [role=contentinfo], " +
		".breadcrumbs, .breadcrumb, .Breadcrumb, .Breadcrumbs, .header-anchor, .headerlink").Remove()
	body.Find("[style]").FilterFunction(func(_ int, element *goquery.Selection) bool {
		return hiddenStyle.MatchString(element.AttrOr("style", ""))
	}).Remove()
	body.Find("pre").Remove()
	body.ChildrenFiltered("header").Remove()
	for _, selector := range []string{"article", "[role='main']", "main", ".content", "#content", ".post-content", ".entry-content", ".article-content"} {
		main := body.Find(selector).First()
		if strings.TrimSpace(main.Text()) != "" {
			return main
		}
	}
	return body
}
