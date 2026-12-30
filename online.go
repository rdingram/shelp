package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Sites with manual pages for packages that aren't installed here.
var (
	archManuals   = "https://man.archlinux.org"
	debianManuals = "https://manpages.debian.org"
)

// findOnline looks for a manual page online and falls back to a web search.
func findOnline(ctx context.Context, cfg config, r request) (docs, error) {
	if toolName.MatchString(r.Tool) {
		if d, ok := onlineManual(ctx, r.Tool); ok {
			return addSubpage(ctx, d, r), nil
		}
	}
	if !isOpenRouter(cfg.BaseURL) {
		return docs{}, errors.New("no online manual found, and searching the web needs OpenRouter")
	}
	d, err := searchWeb(ctx, cfg, r)
	if err != nil {
		return d, fmt.Errorf("web search failed: %w", err)
	}
	return d, nil
}

// addSubpage adds one more page when the manual refers to it and the question
// is about it, such as restic-backup(1) for "restic backup a folder".
func addSubpage(ctx context.Context, d docs, r request) docs {
	words := keywords(r.Query)
	all := strings.Fields(strings.ToLower(r.Query))
	for i := 1; i < len(all); i++ {
		words = append(words, all[i-1]+all[i]) // "back up" is "backup"
	}
	for _, w := range words {
		name := r.Tool + "-" + singular(w)
		if !strings.Contains(d.Text, name+"(") {
			continue
		}
		if sub, ok := onlineManual(ctx, name); ok {
			sub.Text += "\n\n" + d.Text
			return sub
		}
		break
	}
	return d
}

// onlineManual tries Debian first. Arch covers some programs that Debian
// doesn't, but its site soon blocks computers that ask for many pages.
func onlineManual(ctx context.Context, name string) (docs, bool) {
	if page, final, err := fetch(ctx, debianManuals+"/"+url.PathEscape(name)); err == nil {
		// The address of the page tells which section it belongs to.
		if h := debianPage.FindStringSubmatch(final); h != nil {
			if text := manualText(page); text != "" {
				return manual(h[1], h[2], debianManuals, text), true
			}
		}
	}
	if text, _, err := fetch(ctx, archManuals+"/man/"+url.PathEscape(name)+".txt"); err == nil {
		text = compact(plainText(text))
		if h := manHeader.FindStringSubmatch(text); h != nil {
			return manual(h[1], h[2], archManuals, text), true
		}
	}
	return docs{}, false
}

func manual(name, section, site, text string) docs {
	return docs{
		Name:   fmt.Sprintf("the %s(%s) manual", strings.ToLower(name), section),
		Where:  " at " + strings.TrimPrefix(site, "https://"),
		Text:   text,
		online: true,
	}
}

func fetch(ctx context.Context, address string) (body, final string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept-Language", "en")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", errors.New(resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDocOutput))
	return string(data), resp.Request.URL.Path, err
}

var (
	debianPage  = regexp.MustCompile(`/([^/]+)\.([168])[a-z]*\.en\.html$`)
	manualBody  = regexp.MustCompile(`(?s)<div class="manual-text">(.*?)(?:<table class="foot"|</main>|</body>|$)`)
	preformat   = regexp.MustCompile(`(?s)<pre[^>]*>.*?</pre>`)
	anchorMark  = regexp.MustCompile(`<a class="anchor"[^>]*>[^<]*</a>`)
	whitespace  = regexp.MustCompile(`\s+`)
	headingTag  = regexp.MustCompile(`\s*<h[1-6][^>]*>\s*`)
	entryTag    = regexp.MustCompile(`<dt[^>]*>\s*`)
	detailTag   = regexp.MustCompile(`<dd[^>]*>\s*`)
	blockTag    = regexp.MustCompile(`<(?:p|div|pre|ul|table)\b[^>]*>\s*`)
	lineTag     = regexp.MustCompile(`<(?:br|li|tr)\b[^>]*>\s*`)
	anyTag      = regexp.MustCompile(`<[^>]*>`)
	plainDashes = strings.NewReplacer("‐", "-", "−", "-", "–-", "--")
)

// manualText turns Debian's HTML manual pages into the layout man prints.
func manualText(page string) string {
	m := manualBody.FindStringSubmatch(page)
	if m == nil {
		return ""
	}
	convert := func(s string, reflow bool) string {
		if reflow {
			s = whitespace.ReplaceAllString(s, " ")
		}
		s = headingTag.ReplaceAllString(anchorMark.ReplaceAllString(s, ""), "\n\n")
		s = entryTag.ReplaceAllString(s, "\n\n  ")
		s = detailTag.ReplaceAllString(s, "\n    ")
		s = blockTag.ReplaceAllString(s, "\n\n  ")
		s = lineTag.ReplaceAllString(s, "\n  ")
		return plainDashes.Replace(html.UnescapeString(anyTag.ReplaceAllString(s, "")))
	}
	var b strings.Builder
	last := 0
	for _, span := range preformat.FindAllStringIndex(m[1], -1) {
		b.WriteString(convert(m[1][last:span[0]], true))
		b.WriteString(convert(m[1][span[0]:span[1]], false))
		last = span[1]
	}
	b.WriteString(convert(m[1][last:], true))
	return compact(plainText(b.String()))
}

type webPage struct {
	URL     string `json:"url"`
	Content string `json:"content"`
}

// searchWeb has OpenRouter search for documentation and returns the pages it
// found. The search is forced: asked politely, models tend to answer from
// memory and say they searched.
func searchWeb(ctx context.Context, cfg config, r request) (docs, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	prompt := "Search the web once"
	if r.Tool != "" {
		prompt += " for the documentation, options and usage examples of the command-line program " + r.Tool
	} else {
		prompt += " for a command-line program that can do this, with usage examples"
	}
	if r.Query != "" {
		prompt += ". The user wants to: " + oneLine(r.Query)
	}
	prompt += ". Then reply with just: OK"

	var got reply
	var err error
	// Some models can't turn reasoning off.
	for _, effort := range []string{"none", "low"} {
		got, err = complete(ctx, cfg, map[string]any{
			"model":      cfg.Model,
			"max_tokens": 1000,
			"reasoning":  map[string]any{"effort": effort},
			"messages":   []map[string]string{{"role": "user", "content": prompt}},
			"tools": []any{map[string]any{
				"type": "openrouter:web_search",
				"parameters": map[string]any{
					"engine": "parallel", "mode": "fast",
					"max_results": 4, "max_total_results": 4, "max_characters": 6000,
				},
			}},
			"tool_choice":    "required",
			"max_tool_calls": 1,
		})
		var apiErr *apiError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
			break
		}
	}
	if err != nil {
		return docs{}, err
	}

	var b strings.Builder
	var sites []string
	for _, p := range got.Pages {
		text := compact(plainText(p.Content))
		u, err := url.Parse(p.URL)
		if err != nil || text == "" {
			continue
		}
		// A search for an unknown name returns pages about something else.
		if !strings.Contains(strings.ToLower(text+p.URL), strings.ToLower(r.Tool)) {
			continue
		}
		site := strings.TrimPrefix(u.Hostname(), "www.")
		if !slices.Contains(sites, site) {
			sites = append(sites, site)
		}
		b.WriteString("PAGE FROM " + site + "\n\n" + text + "\n\n")
	}
	if len(sites) == 0 {
		return docs{}, nil
	}
	name := sites[0]
	if n := len(sites); n > 1 {
		name = strings.Join(sites[:n-1], ", ") + " and " + sites[n-1]
	}
	return docs{Name: "a web search of " + name, Text: plainDashes.Replace(b.String()), online: true}, nil
}
