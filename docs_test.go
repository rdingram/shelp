package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBin puts executable scripts first in PATH and returns their folder.
func fakeBin(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return dir
}

func TestFindDocsReadsManualPages(t *testing.T) {
	fakeBin(t, map[string]string{"man": `case "$1" in
foo) printf 'FOO(1)          User Commands\n\nN\bNA\bAM\bME\bE\n       foo - do things\n\n       -\b-a\ba, --all\n' ;;
foo-sync) printf 'FOO-SYNC(1)\n\nNAME\n' ;;
bar) printf 'BAR(2)   System Calls\n\nNAME\n' ;;
*) echo 'This system has been minimized' ;;
esac`})
	d, ok := findDocs(context.Background(), request{Tool: "foo", Query: "list all"})
	if !ok || d.Name != "the foo(1) manual" || !strings.Contains(d.Text, "NAME\n  foo - do things") || !strings.Contains(d.Text, "-a, --all") {
		t.Errorf("got %v %+v", ok, d)
	}
	if d, _ := findDocs(context.Background(), request{Tool: "foo", Query: "sync two folders"}); d.Name != "the foo-sync(1) manual" {
		t.Errorf("subcommand page: got %q", d.Name)
	}
	for _, tool := range []string{"bar", "nosuchtool", "--version", "../foo"} {
		if d, ok := findDocs(context.Background(), request{Tool: tool}); ok {
			t.Errorf("%s: unexpected docs %+v", tool, d)
		}
	}
}

func TestGeneralQuestionUsesAnInstalledTool(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeBin(t, map[string]string{
		"man":   `case "$1" in good|absent) printf 'GOOD(1)\n\nNAME\n  good\n\n  --real  an option\n' ;; *) exit 1 ;; esac`,
		"noman": "touch " + marker + " # --help",
		"good":  "touch " + marker + " # --help",
	})
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		prompts = append(prompts, string(body))
		reply := `{"commands":["absent","../good","noman","good"]}`
		if len(prompts) == 2 {
			reply = `{"summary":"s","examples":[{"description":"d","command":"good --real"}]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": reply}}}})
	}))
	defer srv.Close()

	ans, err := lookUp(context.Background(), config{BaseURL: srv.URL, Model: "m"}, request{Query: "do it", Count: 4}, localDocs)
	if err != nil || ans.Tool != "good" || ans.Source != "Based on the good(1) manual on this system" {
		t.Errorf("got %+v, %v", ans, err)
	}
	if len(prompts) != 2 || !strings.Contains(prompts[1], "Command: good") || !strings.Contains(prompts[1], "--real") {
		t.Errorf("prompts: %q", prompts)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a suggested tool was run")
	}
}

func TestHelpTextOnlyRunsToolsThatSupportIt(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeBin(t, map[string]string{
		"man": "exit 1",
		// Ignores its arguments and does something.
		"deploy": "touch " + marker,
		// Handles --help itself, but a subcommand would run for real.
		"homemade": `[ "$1" = --help ] && { echo "usage: homemade [command]"; echo "Commands:"; echo "  wipe   wipe it all"; echo "  -h  Print help"; exit; }
touch ` + marker,
		// Uses a real parser (argparse), so subcommands are safe to ask.
		"proper": `# argparse
case "$*" in
--help) echo "usage: proper"; echo "Commands:"; echo "  release   manage releases"; echo "  other     unrelated"; echo "Options:"; echo "  -h, --help  Print help" ;;
"release --help") echo "usage: proper release"; echo "Commands:"; echo "  create   make one"; echo "Options:"; echo "  --help  Print help" ;;
"release create --help") echo "usage: proper release create --attach FILE and more" ;;
*) touch ` + marker + ` ;;
esac`,
	})
	ctx := context.Background()
	if _, ok := findDocs(ctx, request{Tool: "deploy", Query: "now"}); ok {
		t.Error("deploy should have no docs")
	}
	if d, ok := findDocs(ctx, request{Tool: "homemade", Query: "wipe disk"}); !ok || d.Name != "homemade --help" {
		t.Errorf("homemade: got %+v", d)
	}
	d, ok := findDocs(ctx, request{Tool: "proper", Query: "create a release"})
	if !ok || !strings.Contains(d.Text, "--attach") {
		t.Errorf("proper: got %+v", d)
	}
	// The model naming another command must not make shelp run it.
	if got := describeSource("proper", d, []example{{"", "proper other --x"}, {"", "proper release create --attach a"}}, nil); got != "Based on proper release create --help on this system, except --x (from memory)" {
		t.Errorf("proper: got %s", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a tool was run for real")
	}
}

func TestCaptureStopsRunawayPrograms(t *testing.T) {
	dir := fakeBin(t, map[string]string{"stuck": "echo usage; sleep 30 & sleep 30", "chatty": "yes"})
	start := time.Now()
	if out := capture(context.Background(), 200*time.Millisecond, filepath.Join(dir, "stuck")); out != "usage\n" {
		t.Errorf("got %q", out)
	}
	if out := capture(context.Background(), 200*time.Millisecond, filepath.Join(dir, "chatty")); len(out) > maxDocOutput {
		t.Errorf("read %d bytes", len(out))
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestShortenKeepsWhatMatters(t *testing.T) {
	var b strings.Builder
	b.WriteString("BIG(1)\n\nNAME\n  big - a big tool\n\nOPTIONS\n")
	for i := range 400 {
		b.WriteString("\n  --opt" + strings.Repeat("x", i%7) + "\n  does something\n  " + strings.Repeat("filler ", 40) + "\n")
	}
	b.WriteString("\n  --bwlimit=RATE\n  sets\n  the maximum bandwidth allowed\n\nEXAMPLES\n  big --all\n")
	got := shorten(b.String(), "limit bandwidth", 20_000)
	if len(got) > 20_000 {
		t.Errorf("too long: %d", len(got))
	}
	for _, want := range []string{"big - a big tool", "the maximum bandwidth allowed", "big --all", "--optxxx"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if s := "short"; shorten(s, "", 10) != s {
		t.Error("short text should be untouched")
	}
}

func TestDescribeSource(t *testing.T) {
	d := docs{Name: "the foo(1) manual", Where: onThisSystem, Text: "-a, --all\n -z  -x\n--max-depth=N\n--[no-]color\n -n NUM\n-name PATTERN\n-exec CMD"}
	lookup := func(name string) (docs, bool) {
		if name == "foo-sync" {
			return docs{Name: "the foo-sync(1) manual", Text: "--deep"}, true
		}
		return docs{}, false
	}
	tests := []struct{ cmd, want string }{
		{"foo -azx --max-depth=1 . | sort -rh", "Based on the foo(1) manual on this system"},
		{"sudo foo --no-color -n5 -name 'x' 2>/dev/null -a", "Based on the foo(1) manual on this system"},
		{"foo -exec rm -f {} +", "Based on the foo(1) manual on this system"},
		{"foo --max -aq", "Based on the foo(1) manual on this system, except --max, -aq (from memory)"},
		{"foo sync --deep", "Based on the foo(1) manual on this system, options checked in the foo-sync(1) manual"},
		{"foo sync --deep --bad", "Based on the foo(1) manual on this system, options checked in the foo-sync(1) manual, except --bad (from memory)"},
		{"bar -a", "From the model's memory, not checked"},
	}
	for _, tt := range tests {
		if got := describeSource("foo", d, []example{{"", tt.cmd}}, lookup); got != tt.want {
			t.Errorf("%s\ngot  %s\nwant %s", tt.cmd, got, tt.want)
		}
	}
	if got := describeSource("foo", docs{}, []example{{"", "foo -a"}}, lookup); got != "From the model's memory, not checked" {
		t.Errorf("no docs: got %s", got)
	}
}

func FuzzToolUses(f *testing.F) {
	for _, s := range []string{"foo -a - -- -b", "sudo foo x -5 -", "foo | foo -exec foo -ok", "foo --"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, u := range toolUses("foo", s) {
			for _, flag := range u.flags {
				documented(flag, "-a, --all "+flag)
			}
		}
	})
}

// forge imitates a program built with a known library: "forge repo" has no
// "list", repositories are listed by "forge user repos".
const forge = `case "$*" in
--help) printf 'Usage: forge [OPTIONS] <COMMAND>\n\nCommands:\n  repo        \n  user        \n\nOptions:\n  -H, --host <HOST>\n          \n' ;;
"repo --help") printf 'Usage: forge repo <COMMAND>\n\nCommands:\n  create  Create a new repository\n          online\n  clone   Clone a repo\n\nOptions:\n  --help\n' ;;
"user --help") printf 'Usage: forge user <COMMAND>\n\nCommands:\n  view    View a profile\n  repos   List repositories of a user\n\nOptions:\n  --help\n' ;;
"user repos --help") printf 'Usage: forge user repos [OPTIONS] [USER]\n\nOptions:\n  --starred  List starred repos\n' ;;
"repo c"*" --help") printf 'Usage: forge repo create [OPTIONS] <NAME>\n\nOptions:\n  --private  Hide it\n' ;;
*) echo "$*" >> "$MARKER" ;;
esac
exit
` + "\x00 clap_builder"

func TestHelpTreeFindsAndChecksSubcommands(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	t.Setenv("MARKER", marker)
	fakeBin(t, map[string]string{"man": "exit 1", "forge": forge})

	d, ok := findDocs(context.Background(), request{Tool: "forge", Query: "list all repos"})
	if !ok || !strings.Contains(d.Text, "--starred") {
		t.Fatalf("forge user repos was not read: %v %s", ok, d.Text)
	}
	good := example{"", "forge --host x.org user repos --starred"}
	kept, unknown := dropUnknown("forge", d, []example{
		{"", "forge repo list"}, {"", "forge --host x.org repo list"}, good, {"", "forge repos"}, {"", "forge repo create demo"},
	})
	if len(kept) != 2 || kept[0] != good || strings.Join(unknown, "|") != "forge repo list|forge x.org" && strings.Join(unknown, "|") != "forge repo list|forge repos" {
		t.Errorf("kept %v, unknown %q", kept, unknown)
	}
	tests := []struct {
		cmds []string
		want string
	}{
		{[]string{good.Command}, "Based on forge user repos --help on this system"},
		{[]string{good.Command, "forge repo create x --private"}, "Based on the forge --help pages on this system"},
		{[]string{"forge repo create x --starred"}, "Based on forge repo create --help on this system, except --starred (from memory)"},
	}
	for _, tt := range tests {
		var exs []example
		for _, c := range tt.cmds {
			exs = append(exs, example{"", c})
		}
		if got := describeSource("forge", d, exs, nil); got != tt.want {
			t.Errorf("%q\ngot  %s\nwant %s", tt.cmds, got, tt.want)
		}
	}
	if data, err := os.ReadFile(marker); err == nil {
		t.Errorf("forge was run with %s", data)
	}
}

func TestMadeUpSubcommandIsRetried(t *testing.T) {
	fakeBin(t, map[string]string{"man": "exit 1", "forge": forge})
	replies := []string{"forge repo list", "forge user repos"}
	calls := 0
	var last string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		last = string(body)
		reply := `{"summary":"s","examples":[{"description":"d","command":"` + replies[min(calls, 1)] + `"}]}`
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": reply}}}})
	}))
	defer srv.Close()
	ans, err := lookUp(context.Background(), config{BaseURL: srv.URL, Model: "m"}, request{Tool: "forge", Query: "show them", Count: 4}, localDocs)
	if err != nil || calls != 2 || len(ans.Examples) != 1 || ans.Examples[0].Command != "forge user repos" {
		t.Errorf("got %+v, %v after %d calls", ans, err, calls)
	}
	if !strings.Contains(last, "do not exist: forge repo list") {
		t.Error("the retry did not point out the mistake")
	}
}

func TestSubcommandsReadsCommonLayouts(t *testing.T) {
	tests := map[string]string{
		"cobra":   "Usage:\n  x [command]\n\nAvailable Commands:\n  get         Show things\n  help        Help about any command\n\nFlags:\n  -h, --help   help for x",
		"gh":      "USAGE\n  gh <command> [flags]\n\nCORE COMMANDS\n  get:          Show things\n\nFLAGS\n  --help      Show help",
		"docker":  "Usage:  docker [OPTIONS] COMMAND\n\nManagement Commands:\n  get*        Show things\n\nGlobal Options:\n      --config string",
		"cargo":   "Usage: cargo [OPTIONS] [COMMAND]\n\nCommands:\n    get, g      Show things\n    ...         See all",
		"claude":  "Usage: claude [options] [command] [prompt]\n\nCommands:\n  get|fetch [options] <id|name>   Show things\n                                  again",
		"options": "Commands:\n  get\n      wrapped\n\nOptions:\n  fast\n",
	}
	for name, page := range tests {
		got := subcommands(page)
		if len(got) != 1 || got[0].names[0] != "get" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func FuzzHelpTree(f *testing.F) {
	f.Add("Usage: x <COMMAND>\n\nCommands:\n  get, g  Show\n  put|p [options]\n", "get x --y put")
	f.Fuzz(func(t *testing.T, page, words string) {
		tree := &helpTree{tool: "x", support: fullHelp, pages: map[string]string{}}
		calls := 0
		tree.run = func(args ...string) string {
			if calls++; calls > 200 {
				t.Fatal("too many calls")
			}
			return plainText(page)
		}
		w := strings.Fields(words)
		path, _ := tree.resolve(w[:min(len(w), 20)])
		tree.partial(path)
	})
}

func TestManualOrHelp(t *testing.T) {
	const end = "\nexit\n\x00 clap_builder"
	fakeBin(t, map[string]string{
		"man":    `printf 'X(1)  General Commands Manual  X(1)\n\nNAME\n  x\n'`,
		"simple": "echo 'Usage: simple [OPTIONS] [FILE]...'; echo; echo 'Options:'; echo '  -a, --all'" + end,
		"nested": "echo 'Usage: nested <COMMAND>'; echo; echo 'Commands:'; echo '  get  Show things'" + end,
	})
	for tool, want := range map[string]string{"simple": "the x(1) manual", "nested": "nested --help"} {
		if d, _ := findDocs(context.Background(), request{Tool: tool}); d.Name != want {
			t.Errorf("%s: got %q, want %q", tool, d.Name, want)
		}
	}
}

func TestWhereInstalled(t *testing.T) {
	dir := fakeBin(t, map[string]string{"here": "exit 1", "other": "exit 1", "helper": "exit 1"})
	here, other := filepath.Join(dir, "here"), filepath.Join(dir, "other")
	tests := []struct {
		tool, cmds, want string
	}{
		{"here", "here -a | helper", "here is installed at " + here},
		{"gone", "helper x | gone -a", "gone isn't installed, or isn't in your PATH"},
		{"export", "export A=1", "export is built into the shell"},
		// The commands shown count, not the word that was typed.
		{"show", "here a b;;sudo other -x;;here c", "here   " + here + "|other  " + other},
		{"", "here a;;gone b", "here  " + here + "|gone  not installed"},
		// A missing helper matters, one that is present doesn't.
		{"here", "here | helper;;here | gone", "here  " + here + "|gone  not installed"},
		{"", "for f in *; do here $f; done", "here is installed at " + here},
		{"", "./run.sh", ""},
	}
	for _, tt := range tests {
		var exs []example
		for _, c := range strings.Split(tt.cmds, ";;") {
			exs = append(exs, example{"", c})
		}
		if got := strings.Join(whereInstalled(tt.tool, exs), "|"); got != tt.want {
			t.Errorf("%q in %q:\ngot  %q\nwant %q", tt.tool, tt.cmds, got, tt.want)
		}
	}
}

// The layout of manuals differs between systems, so read a real one too.
func TestRealManual(t *testing.T) {
	d, ok := manPage(context.Background(), "ls")
	if !ok {
		t.Skip("no manual for ls here")
	}
	if d.Name != "the ls(1) manual" || !documented("-l", d.Text) || strings.Contains(d.Text, "\x08") {
		t.Errorf("got %q %.300q", d.Name, d.Text)
	}
}
