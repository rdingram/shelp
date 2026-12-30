package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type helpSupport int

const (
	noHelp    helpSupport = iota // do not run it
	topHelp                      // only "tool --help"
	namedHelp                    // also "tool command --help", for commands the user named
	fullHelp                     // any "tool command --help"
)

// parserLibraries are command-line libraries that always answer --help, on
// every subcommand, without doing anything else. Their names survive in
// compiled programs.
var parserLibraries = []string{
	"spf13/cobra", "urfave/cli", "alecthomas/kong", "alecthomas/kingpin", "clap_builder",
}

// supportsHelp decides how far it is safe to run "path ... --help". A
// home-made script may ignore its arguments and simply do its job, so a script
// has to show that it knows about --help or uses a standard argument parser.
func supportsHelp(path string) helpSupport {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	f, err := os.Open(path)
	if err != nil {
		return noHelp
	}
	defer f.Close()

	const chunk, overlap = 1 << 20, 64
	buf := make([]byte, overlap+chunk)
	n, err := io.ReadFull(f, buf[overlap:])
	if n == 0 {
		return noHelp
	}
	head := buf[overlap : overlap+n]
	has := func(s string) bool { return bytes.Contains(head, []byte(s)) }
	if !has("\x00") { // text, so a script with or without a #! line
		switch {
		case strings.Contains(path, "/node_modules/"), has("argparse"), has("sys.argv[0] ="):
			return namedHelp // npm packages, Python programs and pip launchers
		case has("--help"):
			return topHelp
		}
		return noHelp
	}
	// Scan the program in pieces that overlap, so no name is cut in half.
	for {
		window := buf[:overlap+n]
		for _, lib := range parserLibraries {
			if bytes.Contains(window, []byte(lib)) {
				return fullHelp
			}
		}
		if err != nil {
			return namedHelp
		}
		copy(buf, window[len(window)-overlap:])
		n, err = io.ReadFull(f, buf[overlap:])
	}
}

// helpTree holds the --help pages of a tool, keyed by subcommand path such as
// "" or "release create". Pages are fetched on demand, but only for commands
// that the page above them lists.
type helpTree struct {
	tool    string
	support helpSupport
	run     func(args ...string) string

	mu    sync.Mutex
	pages map[string]string
}

type subcommand struct {
	names []string // the name, then any aliases
	about string
}

var (
	// parserHelp matches help printed by argument parsers that also handle
	// --help after a subcommand.
	parserHelp     = regexp.MustCompile(`(?i)print help|help for \S+|show this (help )?message and exit|\[?command\]? --help`)
	commandHeading = regexp.MustCompile(`(?i)\b(commands|positional arguments)\b`)
	commandLine    = regexp.MustCompile(`^(\s+)([a-z][\w-]*(?:(?:, |\|)[\w-]+)*)\*?:?(?: [<\[]\S*)*(?:\s{2,}(.*)|\s*)$`)
	// needsCommand matches usage lines such as "fj repo [OPTIONS] <COMMAND>",
	// where the next word has to be a subcommand.
	needsCommand = regexp.MustCompile(`(?im)^(?:usage:)?\s*\S.*(?:<(?:sub)?command>|\[(?:sub)?command\]|\bCOMMAND)(?: \[(?:flags|options|args|arguments)\]| \[?(?:<args>|args)?\.\.\.\]?)*\s*$`)
	// partialList matches help that leaves some commands out.
	partialList = regexp.MustCompile(`(?im)^\s*\.\.\.|--list\b|all commands|plugins?\b|extensions?\b|aliases`)
)

// subcommands reads the command list from a help page.
func subcommands(page string) []subcommand {
	var out []subcommand
	inList, indent := false, ""
	for _, line := range strings.Split(page, "\n") {
		if line == "" {
			continue
		}
		if line[0] != ' ' {
			heading := strings.HasSuffix(line, ":") || line == strings.ToUpper(line)
			inList, indent = heading && commandHeading.MatchString(line), ""
			continue
		}
		m := commandLine.FindStringSubmatch(line)
		if !inList || m == nil {
			continue
		}
		if indent == "" {
			indent = m[1]
		}
		// Deeper lines continue the description above them.
		if m[1] == indent && m[2] != "help" {
			out = append(out, subcommand{strings.Split(strings.ReplaceAll(m[2], ", ", "|"), "|"), m[3]})
		}
	}
	return out
}

func find(cmds []subcommand, name string) (subcommand, bool) {
	i := slices.IndexFunc(cmds, func(c subcommand) bool { return slices.Contains(c.names, name) })
	if i < 0 {
		return subcommand{}, false
	}
	return cmds[i], true
}

// page returns the help for a path, running the tool if that is allowed.
func (t *helpTree) page(path string) string {
	t.mu.Lock()
	text, ok := t.pages[path]
	t.mu.Unlock()
	if ok {
		return text
	}
	args := strings.Fields(path)
	if len(args) > 0 {
		last := len(args) - 1
		parent := t.page(strings.Join(args[:last], " "))
		if _, listed := find(subcommands(parent), args[last]); !listed ||
			t.support < namedHelp || t.support == namedHelp && !parserHelp.MatchString(parent) {
			return ""
		}
	}
	text = t.run(append(args, "--help")...)
	if len(text) < 40 || !strings.Contains(strings.ToLower(text), "usage") && !strings.Contains(text, "--") {
		text = ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pages[path] = text
	return text
}

// load fetches several pages at once and returns those that exist.
func (t *helpTree) load(paths []string) []string {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, p := range paths {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			t.page(p)
		})
	}
	wg.Wait()
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return t.page(p) == "" })
}

// resolve follows the plain words of a command line through the tree. It
// returns the subcommand they lead to, and the first path that isn't listed.
func (t *helpTree) resolve(words []string) (path, unknown string) {
	for {
		page := t.page(path)
		cmds := subcommands(page)
		if len(cmds) == 0 {
			return path, ""
		}
		// Skip over words that are values of options, as in "--host x repo".
		i := slices.IndexFunc(words, func(w string) bool { _, ok := find(cmds, w); return ok })
		if i < 0 {
			if len(words) > 0 && needsCommand.MatchString(page) {
				return path, strings.TrimSpace(path + " " + words[0])
			}
			return path, ""
		}
		path = strings.TrimSpace(path + " " + words[i])
		words = words[i+1:]
	}
}

// partial reports whether the list that should contain path is incomplete.
func (t *helpTree) partial(path string) bool {
	parent := ""
	if i := strings.LastIndex(path, " "); i >= 0 {
		parent = path[:i]
	}
	return partialList.MatchString(t.page(parent))
}

func (t *helpTree) name(path string) string {
	return strings.Join(strings.Fields(t.tool+" "+path+" --help"), " ")
}

const (
	maxCommands = 60 // subcommands to read
	maxNested   = 6  // second-level pages to read
)

// readHelp reads a tool's --help and that of the subcommands that matter for
// the question. "list all repos" leads to "fj user repos", although the
// question never mentions "user".
func readHelp(ctx context.Context, tool, path string, support helpSupport, query string) (docs, bool) {
	if support == noHelp {
		return docs{}, false
	}
	t := &helpTree{tool: tool, support: support, pages: map[string]string{}}
	t.run = func(args ...string) string {
		return plainText(capture(ctx, 3*time.Second, path, args...))
	}
	top := t.page("")
	if top == "" {
		return docs{}, false
	}

	words := keywords(query)
	named := func(c subcommand) bool {
		return slices.ContainsFunc(words, func(w string) bool { return singular(w) == singular(c.names[0]) })
	}
	var first []string
	for _, c := range subcommands(top) {
		if support == fullHelp || named(c) {
			first = append(first, c.names[0])
		}
	}
	first = t.load(first[:min(len(first), maxCommands)])

	type match struct {
		path  string
		score int
	}
	var matches []match
	for _, p := range first {
		for _, c := range subcommands(t.page(p)) {
			score := 3*relevance(words, c.names[0]) + 2*relevance(words, p) + relevance(words, c.about)
			if score >= 3 && (support == fullHelp || named(c)) {
				matches = append(matches, match{p + " " + c.names[0], score})
			}
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return b.score - a.score })
	var nested []string
	for _, m := range matches[:min(len(matches), maxNested)] {
		nested = append(nested, m.path)
	}

	nested = t.load(nested)
	if support != fullHelp {
		// Only what the user named may run, so not what the model names later.
		t.run = func(...string) string { return "" }
	}

	// The closest matches come first, in case the text has to be shortened.
	var b strings.Builder
	b.WriteString(top)
	for _, p := range append(nested, first...) {
		b.WriteString("\n\n" + strings.ToUpper(t.name(p)) + "\n\n" + t.page(p))
	}
	return docs{Name: t.name(""), Where: onThisSystem, Text: compact(b.String()), help: t}, true
}

var fillerWords = strings.Fields("a an the all any my me of in on to for from with and or by it its is as at how what which do i that this")

// keywords returns the words of a question that say what it is about.
func keywords(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r == '-' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	return slices.DeleteFunc(words, func(w string) bool { return slices.Contains(fillerWords, w) })
}

// relevance counts the question's words that occur in text, treating plurals
// and short forms such as "repo" and "repositories" as equal.
func relevance(words []string, text string) int {
	n := 0
	for _, w := range words {
		w = singular(w)
		if slices.ContainsFunc(keywords(text), func(k string) bool {
			k = singular(k)
			return k == w || len(k) > 3 && strings.HasPrefix(w, k) || len(w) > 3 && strings.HasPrefix(k, w)
		}) {
			n++
		}
	}
	return n
}

func singular(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 4 && (strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "shes") || strings.HasSuffix(w, "xes")):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		return w[:len(w)-1]
	}
	return w
}
