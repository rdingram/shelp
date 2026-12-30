package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestNewRequest(t *testing.T) {
	tests := []struct {
		args        []string
		tool, query string
	}{
		{[]string{"du"}, "du", ""},
		{[]string{"du", "biggest", "folders"}, "du", "biggest folders"},
		{[]string{"tar", "-xzf"}, "tar", "-xzf"},
		{[]string{"find duplicate files"}, "", "find duplicate files"},
	}
	for _, tt := range tests {
		opts, err := parseArgs(tt.args)
		if err != nil {
			t.Fatalf("%q: %v", tt.args, err)
		}
		r := newRequest(opts.args, opts.count)
		if r.Tool != tt.tool || r.Query != tt.query {
			t.Errorf("%q: got tool %q query %q", tt.args, r.Tool, r.Query)
		}
	}
}

func TestTokenize(t *testing.T) {
	got := tokenize(`sudo find . -name '*.log' | xargs grep --color="auto" x 2>&1 # hi`)
	var kinds []token
	for _, tok := range got {
		if strings.TrimSpace(tok.text) != "" {
			kinds = append(kinds, tok)
		}
	}
	want := []token{
		{commandToken, "sudo"}, {commandToken, "find"}, {plainToken, "."},
		{flagToken, "-name"}, {stringToken, "'*.log'"}, {operatorToken, "|"},
		{commandToken, "xargs"}, {plainToken, "grep"}, {flagToken, "--color"},
		{plainToken, "="}, {stringToken, `"auto"`}, {plainToken, "x"},
		{plainToken, "2"}, {operatorToken, ">&"}, {plainToken, "1"},
		{commentToken, "# hi"},
	}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("got  %v\nwant %v", kinds, want)
	}
}

func FuzzRenderKeepsCommand(f *testing.F) {
	for _, s := range []string{
		`find . -exec rm {} \;`, `echo "unterminated \`, `awk '{print $1}' a.txt`,
		"a \\\n  b", "x\ty", `FOO=1 bar`, `\`, `'`, `diff <(ls a) <(ls b)`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = printable(strings.ToValidUTF8(s, ""))
		got := ansi.Strip(renderCommand(s, newPalette(true)))
		want := "    " + strings.ReplaceAll(s, "\n", "\n    ")
		if got != want {
			t.Errorf("rendering changed the command\ngot  %q\nwant %q", got, want)
		}
	})
}

func TestParseAnswer(t *testing.T) {
	ans, err := parseAnswer("```json\n"+`{"summary":"Disk\u001b[2J usage","examples":[
		{"description":"One","command":"du \u202e-sh\u0007"},
		{"description":"Blank","command":"  "},
		{"description":"Two","command":"du\t-a"},
		{"description":"Three","command":"du -b"}]}`+"\n```", 2)
	if err != nil {
		t.Fatal(err)
	}
	want := answer{Summary: "Disk[2J usage", Examples: []example{{"One", "du -sh"}, {"Two", `du\t-a`}}}
	if !reflect.DeepEqual(ans, want) {
		t.Errorf("got %+v", ans)
	}
	if _, err := parseAnswer("sorry, no", 2); err == nil {
		t.Error("expected an error for prose")
	}
}

func TestResolveKeepsKeysWithTheirEndpoint(t *testing.T) {
	for _, k := range []string{"SHELP_API_KEY", "SHELP_MODEL", "SHELP_BASE_URL"} {
		t.Setenv(k, "")
	}
	t.Setenv("OPENROUTER_API_KEY", "env-key")
	saved := config{APIKey: "saved-key", BaseURL: defaultBaseURL, Model: "m"}

	if got := saved.resolve(""); got.APIKey != "env-key" {
		t.Errorf("openrouter: got key %q", got.APIKey)
	}
	t.Setenv("SHELP_BASE_URL", "http://localhost:11434/v1/")
	if got := saved.resolve("x"); got.APIKey != "" || got.Model != "x" || got.BaseURL != "http://localhost:11434/v1" {
		t.Errorf("custom endpoint: got %+v", got)
	}
}

func TestAskFallsBackWhenParametersAreRejected(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Header.Get("Authorization") != "Bearer k" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("bad request: %s %v", r.URL.Path, r.Header)
		}
		if _, ok := body["response_format"]; ok {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"unsupported","message":"no response_format"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"summary\":\"s\",\"examples\":[{\"description\":\"d\",\"command\":\"du\"}]}"}}]}`))
	}))
	defer srv.Close()

	ans, err := ask(context.Background(), config{APIKey: "k", BaseURL: srv.URL + "/v1", Model: "m"}, request{Tool: "du", Count: 4}, docs{}, nil)
	if err != nil || len(ans.Examples) != 1 || calls != 2 {
		t.Errorf("got %+v, %v after %d calls", ans, err, calls)
	}
}

func TestAskReportsErrors(t *testing.T) {
	tests := []struct {
		status     int
		body, want string
	}{
		{401, `{"error":{"code":401,"message":"nope"}}`, "API key was rejected"},
		{200, `{"error":{"code":429,"message":"slow down"}}`, "rate limited"},
		{200, `{"choices":[{"finish_reason":"error","error":{"code":502,"message":"provider died"},"message":{"content":"{"}}]}`, "502: provider died"},
		{200, `<html>`, "check the base URL"},
		{200, `{"choices":[{"finish_reason":"length","message":{"content":"{"}}]}`, "cut off"},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(tt.body))
		}))
		_, err := ask(context.Background(), config{BaseURL: srv.URL, Model: "m"}, request{Tool: "du", Count: 4}, docs{}, nil)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %q", tt.body, err, tt.want)
		}
	}
}

func TestRestoreEscapes(t *testing.T) {
	tests := [][2]string{
		{"find . -printf '%s\t%p\n' | sort", `find . -printf '%s\t%p\n' | sort`},
		{"tr ' ' '\n'", `tr ' ' '\n'`},
		{"python3 -c 'import os\nprint(1)'", "python3 -c 'import os\nprint(1)'"},
		{"a \\\n  b", "a \\\n  b"},
	}
	for _, tt := range tests {
		if got := restoreEscapes(tt[0]); got != tt[1] {
			t.Errorf("got %q, want %q", got, tt[1])
		}
	}
}

func TestLongPathIsNotWrapped(t *testing.T) {
	note := "x is installed at /" + strings.Repeat("long-folder/", 20) + "x"
	out := ansi.Strip(renderAnswer(request{Tool: "x"}, answer{Examples: []example{{"d", "x"}}}, []string{note}, newPalette(true), 40))
	if !strings.Contains(out, note) {
		t.Errorf("path was wrapped:\n%s", out)
	}
}

func TestUnsureRequests(t *testing.T) {
	fakeBin(t, map[string]string{"tar": "exit 1", "make": "exit 1"})
	tests := map[string]bool{
		"tar":                     false,
		"tar extract one file":    false,
		"tar -xzf":                false,
		"missing":                 false,
		"missing --all":           false,
		"missing show values":     true,
		"show a visual diff":      true,
		"make a folder":           true,
		"make install":            false,
		"history search for text": false,
	}
	for line, want := range tests {
		if got := newRequest(strings.Fields(line), 4).Unsure; got != want {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
}

func TestQuestionWithoutQuotes(t *testing.T) {
	fakeBin(t, map[string]string{"man": `printf 'DIFF(1)\n\nNAME\n  diff\n\n  --color\n'`, "diff": "exit 1"})
	var prompts []string
	kind := `{\"kind\":\"question\",\"commands\":[\"git diff\",\"delta\",\"diff\"]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		prompts = append(prompts, string(body))
		content := kind
		if len(prompts) > 1 {
			content = `{\"summary\":\"s\",\"examples\":[{\"description\":\"d\",\"command\":\"diff --color a b\"}]}`
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + content + `"}}]}`))
	}))
	defer srv.Close()
	cfg := config{BaseURL: srv.URL, Model: "m"}

	r := newRequest(strings.Fields("show a visual diff"), 4)
	ans, err := lookUp(context.Background(), cfg, r, localDocs)
	if err != nil || ans.Tool != "diff" || ans.Question != "show a visual diff" || !strings.HasPrefix(ans.Source, "Based on the diff(1) manual") {
		t.Errorf("got %+v, %v", ans, err)
	}
	if len(prompts) != 2 || !strings.Contains(prompts[1], "Request: show a visual diff") {
		t.Errorf("prompts: %q", prompts)
	}

	// The model's best suggestion being the first word settles it.
	prompts, kind = nil, `{\"kind\":\"question\",\"commands\":[\"just\",\"make\"]}`
	r = newRequest(strings.Fields("just list recipes"), 4)
	if ans, err = lookUp(context.Background(), cfg, r, localDocs); err != nil || ans.Question != "" || !strings.Contains(prompts[1], "Command: just") {
		t.Errorf("just: got %+v, %v", ans, err)
	}
}
