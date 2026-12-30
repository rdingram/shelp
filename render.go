package main

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

const maxTextWidth = 88

type palette struct {
	accent, flag, str, operator, muted, danger color.Color
}

func newPalette(dark bool) palette {
	pick := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color {
		return pick(lipgloss.Color(light), lipgloss.Color(dark))
	}
	return palette{
		accent:   c("#6D28D9", "#B79CFF"),
		flag:     c("#0E7490", "#67D8EF"),
		str:      c("#15803D", "#9BE28A"),
		operator: c("#BE185D", "#FF8AC2"),
		muted:    c("#6B7280", "#8D93A6"),
		danger:   c("#B91C1C", "#FF7B7B"),
	}
}

// colors asks the terminal for its background once, and only when the output
// is going to a terminal at all.
var colors = sync.OnceValue(func() palette {
	dark := true
	for _, out := range []*os.File{os.Stdout, os.Stderr} {
		if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(out.Fd()) {
			dark = lipgloss.HasDarkBackground(os.Stdin, out)
			break
		}
	}
	return newPalette(dark)
})

func fg(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c).TabWidth(lipgloss.NoTabConversion)
}

func badge(text string) string {
	return lipgloss.NewStyle().Bold(true).Padding(0, 1).
		Foreground(lipgloss.Color("#FFFFFF")).
		Background(lipgloss.Color("#7C3AED")).
		Render(text)
}

func textWidth() int {
	w, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil || w <= 0 {
		return maxTextWidth
	}
	return max(20, min(w-2, maxTextWidth))
}

func printAnswer(r request, ans answer) {
	if ans.Question != "" {
		r.Tool, r.Query = ans.Tool, ans.Question
	}
	lipgloss.Fprint(os.Stdout, renderAnswer(r, ans, whereInstalled(firstNonEmpty(r.Tool, ans.Tool), ans.Examples), colors(), textWidth()))
}

func renderAnswer(r request, ans answer, installed []string, p palette, width int) string {
	title, subtitle := firstNonEmpty(r.Tool, ans.Tool), ans.Summary
	if title == "" {
		title = "shelp"
	}
	if r.Query != "" {
		subtitle = oneLine(r.Query)
	}

	var b strings.Builder
	b.WriteString("\n " + badge(title))
	if subtitle != "" {
		// Hang wrapped lines under the subtitle.
		indent := lipgloss.Width(title) + 5
		b.WriteString("  " + renderText(subtitle, fg(p.muted), indent, width))
	}
	b.WriteString("\n\n")
	for _, ex := range ans.Examples {
		b.WriteString("  " + renderText(ex.Description, lipgloss.NewStyle(), 2, width) + "\n")
		b.WriteString(renderCommand(ex.Command, p) + "\n\n")
	}
	note := fg(p.muted).Italic(true)
	for _, line := range installed {
		// Not wrapped, so that a long path can still be copied.
		b.WriteString("  " + note.Render(line) + "\n")
	}
	if ans.Source != "" {
		b.WriteString("  " + renderText(ans.Source, note, 2, width) + "\n")
	}
	if len(installed) > 0 || ans.Source != "" {
		b.WriteString("\n")
	}
	return b.String()
}

// renderText wraps text and indents every line after the first.
func renderText(s string, style lipgloss.Style, indent, width int) string {
	lines := strings.Split(lipgloss.Wrap(s, max(20, width-indent), ""), "\n")
	for i, line := range lines {
		lines[i] = style.Render(strings.TrimRight(line, " "))
	}
	return strings.Join(lines, "\n"+strings.Repeat(" ", indent))
}

// renderCommand colours a command but never wraps it. The terminal soft-wraps
// long lines, so selecting one still copies a single working command.
func renderCommand(cmd string, p palette) string {
	styles := map[tokenKind]lipgloss.Style{
		commandToken:  fg(p.accent).Bold(true),
		flagToken:     fg(p.flag),
		stringToken:   fg(p.str),
		operatorToken: fg(p.operator),
		commentToken:  fg(p.muted),
	}
	const indent = "    "
	var b strings.Builder
	b.WriteString(indent)
	for _, t := range tokenize(cmd) {
		for i, part := range strings.Split(t.text, "\n") {
			if i > 0 {
				b.WriteString("\n" + indent)
			}
			if style, ok := styles[t.kind]; ok && part != "" {
				part = style.Render(part)
			}
			b.WriteString(part)
		}
	}
	return b.String()
}

func printError(err error) {
	p := colors()
	lipgloss.Fprintln(os.Stderr, fg(p.danger).Bold(true).Render("✗")+" "+oneLine(err.Error()))
}

func printUsage(w io.Writer) {
	p := colors()
	row := func(left, right string) string {
		return "  " + fg(p.accent).Render(fmt.Sprintf("%-34s", left)) + right + "\n"
	}
	head := func(s string) string { return "\n" + fg(p.muted).Render(s) + "\n" }

	lipgloss.Fprint(w, "\n "+badge("shelp")+"  "+fg(p.muted).Render("quick examples for command-line tools")+"\n"+
		head("Usage")+
		row("shelp du", "common examples")+
		row("shelp du biggest folders here", "examples for something specific")+
		row("shelp -i du", "prompt for what you want to do")+
		row("shelp", "prompt for the command too")+
		row("shelp show my ip address", "when you don't know the command")+
		head("Options (before the command)")+
		row("-i", "ask what you want to do")+
		row("-n 4", "how many examples to show (default 4)")+
		row("-m "+defaultModel, "model to use")+
		row("--fresh", "skip the cached answer")+
		row("--web", "look it up online, for tools you don't have")+
		row("--no-docs", "don't read the installed documentation")+
		row("--setup", "set the API key, model and endpoint")+
		row("--version", "show the version")+"\n")
}

// startSpinner shows progress on stderr until the returned function is called.
func startSpinner() func() {
	if !term.IsTerminal(os.Stderr.Fd()) {
		return func() {}
	}
	p := colors()
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		tick := time.NewTicker(80 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			lipgloss.Fprint(os.Stderr, "\r "+fg(p.accent).Render(string(frames[i%len(frames)]))+
				fg(p.muted).Render(" looking up examples"))
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\x1b[K")
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
	}
}
