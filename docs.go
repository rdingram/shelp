package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const (
	// docsBudget caps how much documentation is sent, about 10,000 tokens.
	docsBudget = 40_000
	// maxDocOutput caps what is read from a program that prints forever.
	maxDocOutput = 2 << 20
)

// docs is the documentation for a tool.
type docs struct {
	Name   string // how to refer to it, such as "the du(1) manual"
	Where  string // follows the name, such as " on this system"
	Text   string
	help   *helpTree // set when the text comes from --help
	online bool
}

const (
	onThisSystem = " on this system"
	fromMemory   = "From the model's memory, not checked"
)

var (
	toolName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	manHeader = regexp.MustCompile(`^\s*([^\s()]+)\(([168])[A-Za-z]*\)`)
	wideGap   = regexp.MustCompile(` {3,}`)
	manyLines = regexp.MustCompile(`\n{3,}`)
)

// findDocs looks for a manual page, then falls back to the tool's own --help.
func findDocs(ctx context.Context, r request) (docs, bool) {
	if !toolName.MatchString(r.Tool) {
		return docs{}, false
	}
	words := strings.Fields(strings.ToLower(r.Query))
	// "git rebase ..." is documented in git-rebase(1).
	if len(words) > 0 && toolName.MatchString(words[0]) {
		if d, ok := manPage(ctx, r.Tool+"-"+words[0]); ok {
			return d, true
		}
	}
	man, ok := manPage(ctx, r.Tool)
	path, err := exec.LookPath(r.Tool)
	if err != nil {
		return man, ok
	}
	support := supportsHelp(path)
	if ok && support != fullHelp {
		return man, true
	}
	// The manual of a tool with subcommands says little about each of them, so
	// then prefer the tool's own help. Otherwise the manual has more detail.
	if d, found := readHelp(ctx, r.Tool, path, support, r.Query); found && (!ok || len(subcommands(d.help.page(""))) > 0) {
		return d, true
	}
	return man, ok
}

// pickTool returns the first suggested command that is installed and has a
// manual. The names come from the model, so none of them is ever run, not even
// with --help: that is reserved for tools the user named.
func pickTool(ctx context.Context, names []string) (string, docs) {
	for _, name := range names {
		if !toolName.MatchString(name) {
			continue
		}
		if _, err := exec.LookPath(name); err != nil {
			continue
		}
		if d, ok := manPage(ctx, name); ok {
			return name, d
		}
	}
	return "", docs{}
}

func manPage(ctx context.Context, name string) (docs, bool) {
	path, err := exec.LookPath("man")
	if err != nil {
		return docs{}, false
	}
	out := capture(ctx, 5*time.Second, path, name)
	text := compact(plainText(out))
	// Only pages about programs count: section 2 describes system calls, and
	// minimal systems replace man with a script that prints a notice.
	header := manHeader.FindStringSubmatch(text)
	if header == nil {
		return docs{}, false
	}
	return docs{
		Name:  fmt.Sprintf("the %s(%s) manual", strings.ToLower(header[1]), header[2]),
		Where: onThisSystem,
		Text:  text,
	}, true
}

// capture runs a program cut off from the terminal, the display and the
// current folder, and returns whatever it printed before the time limit.
func capture(ctx context.Context, limit time.Duration, path string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out := &cappedBuffer{}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = "/"
	cmd.Stdout, cmd.Stderr = out, out
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "DISPLAY", "WAYLAND_DISPLAY", "SHELP_API_KEY", "OPENROUTER_API_KEY":
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}
	// The C locale keeps option dashes as plain ASCII.
	cmd.Env = append(cmd.Env, "LC_ALL=C", "MANWIDTH=120", "MANPAGER=cat", "PAGER=cat", "NO_COLOR=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 500 * time.Millisecond
	// The exit code is ignored: many tools print usage and exit with an error.
	_ = cmd.Run()
	return out.String()
}

type cappedBuffer struct{ buf bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := maxDocOutput - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string { return b.buf.String() }

var overstrike = regexp.MustCompile(`[^\n]\x08`)

// plainText removes terminal formatting.
func plainText(s string) string {
	s = overstrike.ReplaceAllString(strings.ToValidUTF8(s, ""), "")
	s = strings.ReplaceAll(printable(ansi.Strip(s)), "\t", "    ")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// compact removes the wide indentation and gaps of manuals.
func compact(s string) string {
	return manyLines.ReplaceAllString(wideGap.ReplaceAllString(s, "  "), "\n\n")
}

// shorten fits documentation into budget bytes. It keeps the synopsis and
// examples, then paragraphs that mention the question, then the opening lines
// of everything else, so that most options stay visible by name.
func shorten(text, query string, budget int) string {
	if len(text) <= budget {
		return text
	}
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r == '-' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(w) > 3 {
			words = append(words, w)
		}
	}
	blocks := strings.Split(text, "\n\n")
	kept := make([]string, len(blocks))
	used := 0
	keep := func(i int, s string) {
		if extra := len(s) + 2 - len(kept[i]); used+extra <= budget {
			kept[i] = s
			used += extra
		}
	}

	section := ""
	var rest []int
	matches := map[int]int{}
	for i, block := range blocks {
		first, _, _ := strings.Cut(block, "\n")
		if first != "" && first[0] != ' ' {
			section = strings.ToUpper(first)
		}
		if i == 0 || strings.Contains(section, "NAME") || strings.Contains(section, "SYNOPSIS") || strings.Contains(section, "EXAMPLE") {
			// Leave room for the options even if a manual is mostly examples.
			if used < budget/3 {
				keep(i, block)
				continue
			}
		}
		lower := strings.ToLower(block)
		for _, w := range words {
			if strings.Contains(lower, w) {
				matches[i]++
			}
		}
		rest = append(rest, i)
	}
	slices.SortStableFunc(rest, func(a, b int) int { return matches[b] - matches[a] })
	for _, i := range rest {
		if matches[i] > 0 && used < budget*2/3 {
			keep(i, blocks[i])
		}
	}
	slices.Sort(rest)
	for _, i := range rest {
		if kept[i] == "" {
			lines := strings.SplitN(blocks[i], "\n", 3)
			keep(i, strings.Join(lines[:min(2, len(lines))], "\n"))
		}
	}
	return strings.Join(slices.DeleteFunc(kept, func(s string) bool { return s == "" }), "\n\n")
}

// describeSource says where an answer came from. Rather than trust the model,
// it looks up every option the examples pass to the tool. Options missing from
// d are also tried in the subcommand's own manual, such as git-reset(1), which
// lookup finds.
func describeSource(tool string, d docs, examples []example, lookup func(name string) (docs, bool)) string {
	if d.Text == "" {
		return fromMemory
	}
	if d.help != nil {
		return describeHelp(tool, d, examples)
	}
	used := false
	var missing, extra []string
	pages := map[string]docs{}
	for _, ex := range examples {
		for _, u := range toolUses(tool, ex.Command) {
			used = true
			for _, f := range u.flags {
				if documented(f, d.Text) {
					continue
				}
				sub := u.sub()
				page, tried := pages[sub]
				if !tried && sub != "" {
					page, _ = lookup(tool + "-" + sub)
					pages[sub] = page
				}
				if documented(f, page.Text) {
					if !slices.Contains(extra, page.Name) {
						extra = append(extra, page.Name)
					}
				} else if !slices.Contains(missing, f) {
					missing = append(missing, f)
				}
			}
		}
	}
	if !used {
		return fromMemory
	}
	source := "Based on " + d.Name + d.Where
	if len(extra) > 0 {
		source += ", options checked in " + strings.Join(extra, " and ")
	}
	if len(missing) > 0 {
		source += ", except " + strings.Join(missing, ", ") + " (from memory)"
	}
	return source
}

// describeHelp is describeSource for tools documented by --help. Options have
// to appear on the page of the subcommand they are used with, or above it.
func describeHelp(tool string, d docs, examples []example) string {
	used := false
	var missing, pages []string
	miss := func(s string) {
		if !slices.Contains(missing, s) {
			missing = append(missing, s)
		}
	}
	for _, ex := range examples {
		for _, u := range toolUses(tool, ex.Command) {
			used = true
			path, unknown := d.help.resolve(u.words)
			if unknown != "" {
				miss(tool + " " + unknown)
			}
			if d.help.page(path) != "" && !slices.Contains(pages, path) {
				pages = append(pages, path)
			}
			text := ""
			for p := path; ; {
				text += d.help.page(p) + "\n"
				if p == "" {
					break
				}
				p = p[:max(0, strings.LastIndex(p, " "))]
			}
			for _, f := range u.flags {
				if !documented(f, text) {
					miss(f)
				}
			}
		}
	}
	if !used {
		return fromMemory
	}
	name := d.Name
	if len(pages) == 1 {
		name = d.help.name(pages[0])
	} else if len(pages) > 1 {
		name = "the " + d.Name + " pages"
	}
	source := "Based on " + name + d.Where
	if len(missing) > 0 {
		source += ", except " + strings.Join(missing, ", ") + " (from memory)"
	}
	return source
}

// dropUnknown removes examples that use a subcommand the tool doesn't have,
// and returns the names of those subcommands.
func dropUnknown(tool string, d docs, examples []example) (kept []example, unknown []string) {
	if d.help == nil {
		return examples, nil
	}
	for _, ex := range examples {
		bad := ""
		for _, u := range toolUses(tool, ex.Command) {
			if _, name := d.help.resolve(u.words); name != "" && !d.help.partial(name) {
				bad = tool + " " + name
			}
		}
		if bad == "" {
			kept = append(kept, ex)
		} else if !slices.Contains(unknown, bad) {
			unknown = append(unknown, bad)
		}
	}
	return kept, unknown
}

// toolUse is one call of a tool within a command line.
type toolUse struct {
	words []string // unquoted words that are not options
	flags []string
}

// sub is the first word, which may be a subcommand.
func (u toolUse) sub() string {
	if len(u.words) == 0 {
		return ""
	}
	return u.words[0]
}

func toolUses(tool, cmd string) []toolUse {
	var uses []toolUse
	inTool := false
	for _, t := range tokenize(cmd) {
		switch t.kind {
		case commandToken:
			if inTool = t.text == tool; inTool {
				uses = append(uses, toolUse{})
			}
		case operatorToken:
			if !strings.ContainsAny(t.text, "<>") {
				inTool = false
			}
		case plainToken:
			if u := len(uses) - 1; inTool && toolName.MatchString(t.text) {
				uses[u].words = append(uses[u].words, t.text)
			}
		case flagToken:
			// Skip "-" for stdin, "--", and numbers such as "head -5".
			if !inTool || t.text == "-" || t.text[1] >= '0' && t.text[1] <= '9' {
				continue
			}
			if t.text == "--" {
				inTool = false
				continue
			}
			u := len(uses) - 1
			uses[u].flags = append(uses[u].flags, t.text)
			switch t.text {
			case "-exec", "-execdir", "-ok", "-okdir":
				inTool = false // what follows belongs to another program
			}
		}
	}
	return uses
}

// documented reports whether an option appears in the documentation. Joined
// short options such as -xzf count when each letter does.
func documented(flag, text string) bool {
	if mentions(text, flag) {
		return true
	}
	if name, ok := strings.CutPrefix(flag, "--"); ok {
		name = strings.TrimPrefix(name, "no-")
		return mentions(text, "--[no-]"+name) || flag != "--"+name && mentions(text, "--"+name)
	}
	for i, r := range flag[1:] {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter {
			return i > 0 // the rest is a value, as in -n5
		}
		if !mentions(text, "-"+string(r)) {
			return false
		}
	}
	return true
}

func mentions(text, flag string) bool {
	isName := func(c byte) bool {
		return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	for from := 0; ; {
		i := strings.Index(text[from:], flag)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(flag)
		if (start == 0 || !isName(text[start-1])) && (end == len(text) || !isName(text[end])) {
			return true
		}
		from = start + 1
	}
}

// toolVersion identifies the installed copy of a tool without running it, so
// cached answers are dropped when it is upgraded.
func toolVersion(tool string) string {
	if !toolName.MatchString(tool) {
		return ""
	}
	path, err := exec.LookPath(tool)
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s %d %d", path, info.Size(), info.ModTime().Unix())
}

// shellBuiltins are commands that usually exist only inside the shell, so they
// are not found in PATH although they work.
var shellBuiltins = strings.Fields(`alias bg bind break builtin caller case cd
	command compgen complete compopt continue declare dirs disown do done elif else
	enable esac eval exec exit export fc fg fi for function getopts hash help history if jobs let local
	logout mapfile popd pushd read readarray readonly return select set setopt
	shift shopt source suspend then times trap type typeset ulimit umask unalias unset
	until wait while`)

// isCommand reports whether the shell would find a command by this name.
func isCommand(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil || slices.Contains(shellBuiltins, name)
}

// programs lists the commands worth pointing out in a set of examples: the one
// doing the main work in each, and any that is missing on this system. Helpers
// that are present, such as sort in a pipeline, are left out.
func programs(tool string, examples []example) []string {
	var main, missing []string
	add := func(list *[]string, name string) {
		if !slices.Contains(*list, name) {
			*list = append(*list, name)
		}
	}
	for _, ex := range examples {
		var used []string
		for _, t := range tokenize(ex.Command) {
			if t.kind == commandToken && t.text != "sudo" && toolName.MatchString(t.text) &&
				(t.text == tool || !slices.Contains(shellBuiltins, t.text)) {
				used = append(used, t.text)
			}
		}
		if slices.Contains(used, tool) {
			add(&main, tool)
		} else if len(used) > 0 {
			add(&main, used[0])
		}
		for _, name := range used {
			if !isCommand(name) {
				add(&missing, name)
			}
		}
	}
	for _, name := range missing {
		add(&main, name)
	}
	return main
}

// whereInstalled says where the commands in the examples live, like which. It
// runs nothing and is never cached, so it is right even after installing or
// removing a tool.
func whereInstalled(tool string, examples []example) []string {
	names := programs(tool, examples)
	place := func(name string) (path string, builtin bool) {
		if path, err := exec.LookPath(name); err == nil {
			return path, false
		}
		return "", slices.Contains(shellBuiltins, name)
	}
	if len(names) == 1 {
		switch path, builtin := place(names[0]); {
		case path != "":
			return []string{names[0] + " is installed at " + path}
		case builtin:
			return []string{names[0] + " is built into the shell"}
		}
		return []string{names[0] + " isn't installed, or isn't in your PATH"}
	}
	width := 0
	for _, name := range names {
		width = max(width, len(name))
	}
	var lines []string
	for _, name := range names {
		path, builtin := place(name)
		if builtin {
			path = "built into the shell"
		} else if path == "" {
			path = "not installed"
		}
		lines = append(lines, fmt.Sprintf("%-*s  %s", width, name, path))
	}
	return lines
}
