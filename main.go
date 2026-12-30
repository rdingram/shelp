// shelp prints short, copyable examples for command-line tools.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/term"
)

const maxExamples = 20

// version is set by scripts/release.sh.
var version = "dev"

func init() {
	// Set for copies installed with "go install".
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && strings.HasPrefix(info.Main.Version, "v") && !strings.Contains(info.Main.Version, "-") {
		version = strings.TrimPrefix(info.Main.Version, "v")
	}
}

// request is one lookup. Either field may be empty, but not both.
type request struct {
	Tool  string
	Query string
	Count int

	// Unsure means Tool may just be the first word of a question, as in
	// "show a visual diff".
	Unsure bool
}

// text is everything the user typed, as one question.
func (r request) text() string {
	return strings.TrimSpace(r.Tool + " " + r.Query)
}

type options struct {
	interactive bool
	setup       bool
	fresh       bool
	version     bool
	noDocs      bool
	web         bool
	count       int
	model       string
	args        []string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := run(ctx, os.Args[1:])
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.Is(err, huh.ErrUserAborted), errors.Is(err, context.Canceled):
		os.Exit(130)
	default:
		printError(err)
		os.Exit(1)
	}
}

func parseArgs(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("shelp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.interactive, "i", false, "")
	fs.BoolVar(&o.setup, "setup", false, "")
	fs.BoolVar(&o.fresh, "fresh", false, "")
	fs.BoolVar(&o.web, "web", false, "")
	fs.BoolVar(&o.noDocs, "no-docs", false, "")
	fs.BoolVar(&o.version, "version", false, "")
	fs.IntVar(&o.count, "n", 4, "")
	fs.StringVar(&o.model, "m", "", "")
	// Parsing stops at the first non-flag, so in "shelp tar -xzf" the -xzf
	// is part of the question rather than an option for shelp.
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if o.count < 1 || o.count > maxExamples {
		return o, fmt.Errorf("-n must be between 1 and %d", maxExamples)
	}
	if o.web && o.noDocs {
		return o, errors.New("--web and --no-docs can't be used together")
	}
	o.args = fs.Args()
	return o, nil
}

// docSource says where documentation may come from.
type docSource string

const (
	noDocs    docSource = "none"
	localDocs docSource = "local"
	webDocs   docSource = "web"
)

func (o options) source() docSource {
	switch {
	case o.noDocs:
		return noDocs
	case o.web:
		return webDocs
	}
	return localDocs
}

// newRequest splits arguments into a tool and an optional question. A quoted
// phrase in first position is a question with no particular tool in mind.
func newRequest(args []string, count int) request {
	r := request{Count: count}
	if len(args) == 0 {
		return r
	}
	first := strings.TrimSpace(args[0])
	if strings.ContainsAny(first, " \t\n") {
		r.Query = strings.TrimSpace(strings.Join(args, " "))
		return r
	}
	r.Tool = first
	r.Query = strings.TrimSpace(strings.Join(args[1:], " "))
	r.Unsure = maybeQuestion(r.Tool, r.Query)
	return r
}

// maybeQuestion reports whether a command name followed by words could also be
// a plain sentence. That is so if there is no such command here, or if the next
// word is one that rarely follows a command: "make a folder" is probably not
// about make.
func maybeQuestion(tool, query string) bool {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 || strings.HasPrefix(words[0], "-") {
		return false
	}
	return !isCommand(tool) || slices.Contains(sentenceWords, words[0])
}

var sentenceWords = strings.Fields(`a an the my your our this that these those all
	any some every each what which who where when why how do does is are can i me
	to in on of for from with and only`)

func run(ctx context.Context, args []string) error {
	opts, err := parseArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		printUsage(os.Stdout)
		return err
	}
	if err != nil {
		return fmt.Errorf("%w (see shelp --help)", err)
	}

	if opts.version {
		fmt.Println("shelp " + version)
		return nil
	}

	canPrompt := term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd())
	if (opts.setup || opts.interactive) && !canPrompt {
		return errors.New("prompts need an interactive terminal")
	}

	saved, err := loadConfig()
	if err != nil {
		return err
	}
	if opts.setup {
		_, err := runSetup(ctx, saved)
		return err
	}

	req := newRequest(opts.args, opts.count)
	if req.Tool == "" && req.Query == "" && !canPrompt {
		printUsage(os.Stderr)
		return errors.New("no command given")
	}

	cfg := saved.resolve(opts.model)
	if cfg.APIKey == "" && isOpenRouter(cfg.BaseURL) {
		if !canPrompt {
			return errors.New("no API key: set OPENROUTER_API_KEY or run shelp --setup")
		}
		if saved, err = runSetup(ctx, saved); err != nil {
			return err
		}
		cfg = saved.resolve(opts.model)
	}

	if opts.interactive || (req.Tool == "" && req.Query == "") {
		if err := promptRequest(ctx, &req); err != nil {
			return err
		}
		req.Unsure = false // the prompt asks for the command separately
	}

	key := cacheKey(cfg, req, opts.source())
	if !opts.fresh {
		if ans, ok := readCache(key); ok {
			printAnswer(req, ans)
			return nil
		}
	}

	stopSpinner := startSpinner()
	ans, err := lookUp(ctx, cfg, req, opts.source())
	stopSpinner()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if len(ans.Examples) == 0 {
		if req.Tool != "" && ans.Question == "" {
			return fmt.Errorf("no examples found for %q", req.Tool)
		}
		return errors.New("no examples found, try rephrasing")
	}
	writeCache(key, ans)
	printAnswer(req, ans)
	return nil
}

// lookUp gathers documentation and asks the model.
func lookUp(ctx context.Context, cfg config, req request, source docSource) (answer, error) {
	picked := ""
	var found docs
	var names []string
	var err error
	question := ""
	switch {
	case req.Unsure:
		var isQuestion bool
		if isQuestion, names, err = interpret(ctx, cfg, req); err != nil {
			return answer{}, err
		}
		if isQuestion {
			question = req.text()
			req = request{Query: question, Count: req.Count}
		}
	case req.Tool == "" && source != noDocs:
		if names, err = suggestTools(ctx, cfg, req); err != nil {
			return answer{}, err
		}
	}
	switch source {
	case localDocs:
		if req.Tool != "" {
			found, _ = findDocs(ctx, req)
		} else if picked, found = pickTool(ctx, names); picked != "" {
			req.Tool = picked
		}
	case webDocs:
		// Online, a suggested command doesn't have to be installed.
		if i := slices.IndexFunc(names, toolName.MatchString); req.Tool == "" && i >= 0 {
			picked = names[i]
			req.Tool = picked
		}
		if found, err = findOnline(ctx, cfg, req); err != nil {
			return answer{}, err
		}
	}

	ans, err := ask(ctx, cfg, req, found, nil)
	if err != nil {
		return ans, err
	}
	// Never show a subcommand the tool doesn't have. If nothing else is left,
	// point out the mistake and ask once more.
	var unknown []string
	ans.Examples, unknown = dropUnknown(req.Tool, found, ans.Examples)
	if len(ans.Examples) == 0 && len(unknown) > 0 {
		if ans, err = ask(ctx, cfg, req, found, unknown); err != nil {
			return ans, err
		}
		ans.Examples, _ = dropUnknown(req.Tool, found, ans.Examples)
	}
	ans.Tool, ans.Question = picked, question
	ans.Source = describeSource(req.Tool, found, ans.Examples, func(name string) (docs, bool) {
		switch {
		case !found.online:
			return manPage(ctx, name)
		case strings.Contains(found.Text, name+"("):
			return onlineManual(ctx, name)
		}
		return docs{}, false
	})
	if ans.Source == fromMemory && source == localDocs {
		ans.Source += ". To look it up online, use shelp --web"
	}
	return ans, nil
}
