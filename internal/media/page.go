package media

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// pageResult caches the media URL extracted from an HTML page.
type pageResult struct {
	media string
	title string
	ok    bool
	at    time.Time
}

var (
	pageMu    sync.Mutex
	pageCache = map[string]pageResult{}
)

const (
	pageTTL      = 10 * time.Minute
	maxPageBytes = 2 << 20
	maxSniff     = 16 << 10
	webUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36 Lumina/1.0"
)

func webClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

// ResolveEmbeddedMedia turns a web page URL into the direct media URL it
// embeds (<video>/<audio>/<source>, OpenGraph/Twitter metadata, HLS links or
// JSON-LD contentUrl). Direct media URLs are returned unchanged.
func ResolveEmbeddedMedia(ctx context.Context, raw string) (mediaURL, pageTitle string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return raw, "", false
	}
	pageMu.Lock()
	if c, found := pageCache[raw]; found && time.Since(c.at) < pageTTL {
		pageMu.Unlock()
		if c.ok {
			return c.media, c.title, true
		}
		return raw, "", false
	}
	pageMu.Unlock()

	if !looksLikeHTMLPage(ctx, raw) {
		return raw, "", false
	}
	media, title, ok := parsePageMedia(ctx, raw)
	pageMu.Lock()
	pageCache[raw] = pageResult{media: media, title: title, ok: ok, at: time.Now()}
	if len(pageCache) > 64 {
		for k, v := range pageCache {
			if time.Since(v.at) > pageTTL {
				delete(pageCache, k)
			}
		}
	}
	pageMu.Unlock()
	if !ok {
		return raw, "", false
	}
	return media, title, true
}

// looksLikeHTMLPage sniffs the first bytes without downloading media files.
func looksLikeHTMLPage(ctx context.Context, raw string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Range", "bytes=0-16383")
	resp, err := webClient().Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") {
		return true
	}
	if ct != "" && !strings.Contains(ct, "octet-stream") && !strings.Contains(ct, "text/plain") {
		return false
	}
	buf := make([]byte, maxSniff)
	n, _ := io.ReadFull(resp.Body, buf)
	if n <= 0 {
		return false
	}
	head := strings.ToLower(string(buf[:n]))
	return strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html") ||
		strings.Contains(head, "<video") || strings.Contains(head, "<audio") ||
		strings.Contains(head, "<meta")
}

type candidate struct {
	url   string
	score int
}

var jsonContentURL = regexp.MustCompile(`"(?:contentUrl|contentURL)"\s*:\s*"([^"]+)"`)

// parsePageMedia downloads the page and extracts its embedded media.
func parsePageMedia(ctx context.Context, raw string) (string, string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", "", false
	}
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	resp, err := webClient().Do(req)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil && len(body) == 0 {
		return "", "", false
	}
	base := resp.Request.URL
	var cands []candidate
	title := ""
	inVideo, inAudio := false, false
	baseHref := ""

	z := html.NewTokenizer(strings.NewReader(string(body)))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt == html.TextToken {
			if title == "" { /* handled below via title tag state */
			}
			continue
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		tok := z.Token()
		name := strings.ToLower(tok.Data)
		attrs := map[string]string{}
		for _, a := range tok.Attr {
			attrs[strings.ToLower(a.Key)] = a.Val
		}
		switch name {
		case "base":
			if baseHref == "" && attrs["href"] != "" {
				baseHref = attrs["href"]
			}
		case "title":
			if tt == html.StartTagToken {
				if t := z.Next(); t == html.TextToken {
					title = strings.TrimSpace(html.UnescapeString(string(z.Text())))
				}
			}
		case "video":
			inVideo = true
			if src := attrs["src"]; src != "" {
				cands = append(cands, candidate{src, 100})
			}
		case "audio":
			inAudio = true
			if src := attrs["src"]; src != "" {
				cands = append(cands, candidate{src, 80})
			}
		case "source":
			src := attrs["src"]
			if src == "" {
				continue
			}
			typ := strings.ToLower(attrs["type"])
			score := 60
			switch {
			case inVideo:
				score = 96
			case inAudio:
				score = 78
			case strings.HasPrefix(typ, "video/"):
				score = 94
			case strings.HasPrefix(typ, "audio/"):
				score = 76
			case strings.Contains(typ, "mpegurl"):
				score = 88
			}
			cands = append(cands, candidate{src, score})
		case "meta":
			prop := strings.ToLower(attrs["property"])
			if prop == "" {
				prop = strings.ToLower(attrs["name"])
			}
			content := strings.TrimSpace(attrs["content"])
			if content == "" {
				continue
			}
			score := 0
			switch prop {
			case "og:video", "og:video:url", "og:video:secure_url", "twitter:player:stream":
				score = 90
			case "og:audio", "og:audio:url", "og:audio:secure_url":
				score = 72
			case "og:title", "twitter:title":
				if title == "" {
					title = content
				}
			}
			if score > 0 {
				cands = append(cands, candidate{content, score})
			}
		case "link":
			rel := strings.ToLower(attrs["rel"])
			typ := strings.ToLower(attrs["type"])
			href := strings.TrimSpace(attrs["href"])
			if href == "" {
				continue
			}
			if rel == "alternate" && (strings.Contains(typ, "mpegurl") || strings.Contains(href, ".m3u8")) {
				cands = append(cands, candidate{href, 88})
			}
		case "script":
			typ := strings.ToLower(attrs["type"])
			if strings.Contains(typ, "ld+json") {
				if t := z.Next(); t == html.TextToken {
					for _, m := range jsonContentURL.FindAllStringSubmatch(string(z.Text()), -1) {
						cands = append(cands, candidate{m[1], 50})
					}
				}
			}
		}
		if tt == html.EndTagToken {
			switch name {
			case "video":
				inVideo = false
			case "audio":
				inAudio = false
			}
		}
	}

	resolve := func(s string) string {
		s = strings.TrimSpace(strings.ReplaceAll(s, "&amp;", "&"))
		if s == "" {
			return ""
		}
		low := strings.ToLower(s)
		if strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "blob:") || strings.HasPrefix(low, "javascript:") || strings.HasPrefix(low, "about:") {
			return ""
		}
		if baseHref != "" {
			if b, err := base.Parse(baseHref); err == nil {
				base = b
			}
		}
		ref, err := url.Parse(s)
		if err != nil {
			return ""
		}
		abs := base.ResolveReference(ref)
		if abs.Scheme != "http" && abs.Scheme != "https" {
			return ""
		}
		return abs.String()
	}

	best, bestScore := "", 0
	for _, c := range cands {
		u := resolve(c.url)
		if u == "" {
			continue
		}
		if c.score > bestScore {
			best, bestScore = u, c.score
		}
	}
	if best == "" {
		return "", title, false
	}
	return best, title, true
}
