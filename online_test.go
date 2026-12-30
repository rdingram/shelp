package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeSites stands in for both manual sites and returns the paths requested.
func fakeSites(t *testing.T) *[]string {
	t.Helper()
	var paths []string
	arch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, "arch"+r.URL.Path)
		switch r.URL.Path {
		case "/man/calc.txt":
			fmt.Fprint(w, "CALC(1)     User Commands     CALC(1)\n\nNAME\n       calc - add things, see calc-group(1)\n\n       -s, --sort\n")
		case "/man/calc-group.txt":
			fmt.Fprint(w, "CALC-GROUP(1)\n\nNAME\n       calc-group\n\n       --by FIELD\n")
		case "/man/open.txt":
			fmt.Fprint(w, "open(n)    Tcl Built-In Commands\n\nNAME\n")
		default:
			http.NotFound(w, r)
		}
	}))
	debian := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, "debian"+r.URL.Path)
		switch r.URL.Path {
		case "/gron":
			http.Redirect(w, r, "/trixie/gron/gron.1.en.html", http.StatusFound)
		case "/trixie/gron/gron.1.en.html":
			fmt.Fprint(w, `<nav>menu</nav><div class="manual-text"><section class="Sh"><h1 class="Sh" id="N">NAME<a class="anchor" href="#N">¶</a></h1>
<p class="Pp"><b>gron</b> - make JSON
  &lt;greppable&gt;</p></section><dl><dt id="u"><a href="#u">-u, –-ungron</a></dt><dd>reverse it</dd></dl><pre>gron a.json
gron -u b</pre></div><table class="foot"><tr><td>footer</td></tr></table>`)
		case "/printf":
			http.Redirect(w, r, "/trixie/manpages-dev/printf.3.en.html", http.StatusFound)
		case "/trixie/manpages-dev/printf.3.en.html":
			fmt.Fprint(w, `<div class="manual-text">printf in C</div>`)
		default:
			http.NotFound(w, r)
		}
	}))
	oldArch, oldDebian := archManuals, debianManuals
	archManuals, debianManuals = arch.URL, debian.URL
	t.Cleanup(func() {
		arch.Close()
		debian.Close()
		archManuals, debianManuals = oldArch, oldDebian
	})
	return &paths
}

func TestOnlineManual(t *testing.T) {
	fakeSites(t)
	ctx := context.Background()

	d, ok := onlineManual(ctx, "gron")
	want := "NAME\n\n  gron - make JSON <greppable>\n\n  -u, --ungron\n  reverse it\n\n  gron a.json\ngron -u b"
	if !ok || d.Name != "the gron(1) manual" || d.Text != want {
		t.Errorf("got %v %q %q", ok, d.Name, d.Text)
	}
	// Only manuals of programs count.
	for _, name := range []string{"open", "printf", "nothing"} {
		if d, ok := onlineManual(ctx, name); ok {
			t.Errorf("%s: unexpected %+v", name, d)
		}
	}

	d, err := findOnline(ctx, config{}, request{Tool: "calc", Query: "add a gro up"})
	if err != nil || d.Name != "the calc-group(1) manual" || !strings.Contains(d.Text, "--by") || !strings.Contains(d.Text, "--sort") {
		t.Errorf("subpage: got %+v, %v", d, err)
	}
	if _, err := findOnline(ctx, config{BaseURL: "http://localhost/v1"}, request{Tool: "nothing"}); err == nil {
		t.Error("expected an error without OpenRouter")
	}
}

func TestLookUpOnline(t *testing.T) {
	paths := fakeSites(t)
	fakeBin(t, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"summary\":\"s\",\"examples\":[{\"description\":\"d\",\"command\":\"calc -s --bogus\"}]}"}}]}`)
	}))
	defer srv.Close()
	cfg := config{BaseURL: srv.URL, Model: "m"}

	ans, err := lookUp(context.Background(), cfg, request{Tool: "calc", Count: 4}, webDocs)
	site := strings.TrimPrefix(archManuals, "https://")
	if want := "Based on the calc(1) manual at " + site + ", except --bogus (from memory)"; err != nil || ans.Source != want {
		t.Errorf("got %q, %v", ans.Source, err)
	}
	// Without --web nothing is fetched, but the option is mentioned.
	*paths = nil
	ans, err = lookUp(context.Background(), cfg, request{Tool: "calc", Count: 4}, localDocs)
	if err != nil || !strings.HasPrefix(ans.Source, fromMemory) || !strings.Contains(ans.Source, "--web") || len(*paths) != 0 {
		t.Errorf("got %q, %v, fetched %q", ans.Source, err, *paths)
	}
}

func TestSearchWebIsForcedAndNamesItsSources(t *testing.T) {
	var body map[string]any
	pages := `{"type":"url_citation","url_citation":{"url":"https://www.a.dev/x","content":"foo: use \u001b[31m--foo"}},
		{"type":"url_citation","url_citation":{"url":"https://a.dev/y","content":"more foo"}},
		{"type":"url_citation","url_citation":{"url":"https://b.org","content":"Foo --bar"}},
		{"type":"url_citation","url_citation":{"url":"https://unrelated.org","content":"other"}},
		{"type":"url_citation","url_citation":{"url":"https://empty.org"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"OK","annotations":[%s]}}]}`, pages)
	}))
	defer srv.Close()

	d, err := searchWeb(context.Background(), config{BaseURL: srv.URL}, request{Tool: "foo", Query: "x"})
	if err != nil || body["tool_choice"] != "required" {
		t.Errorf("tool_choice %v, %v", body["tool_choice"], err)
	}
	if got := describeSource("foo", d, []example{{"", "foo --foo --bar"}}, nil); got != "Based on a web search of a.dev and b.org" {
		t.Errorf("got %q", got)
	}
	if strings.Contains(d.Text, "\x1b") {
		t.Error("escape sequence kept")
	}

	// No pages means no claim to have found anything.
	pages = ""
	if d, err = searchWeb(context.Background(), config{BaseURL: srv.URL}, request{Tool: "foo"}); err != nil || d.Text != "" {
		t.Errorf("got %+v, %v", d, err)
	}
}

func FuzzManualText(f *testing.F) {
	f.Add(`<div class="manual-text"><h1>A</h1><pre>x <b>y</pre><dt>-a<dd>b</div>`)
	f.Fuzz(func(t *testing.T, s string) {
		if out := manualText(`<div class="manual-text">` + s); strings.ContainsAny(out, "\x1b\x07\r") {
			t.Errorf("control characters kept: %q", out)
		}
	})
}
