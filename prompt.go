package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

func runForm(ctx context.Context, fields ...huh.Field) error {
	// Detect the background up front: the form's own first frame assumes light.
	p := colors()
	theme := huh.ThemeFunc(func(dark bool) *huh.Styles {
		s := huh.ThemeBase(dark)
		s.Focused.Base = s.Focused.Base.BorderForeground(p.accent)
		s.Focused.Title = s.Focused.Title.Foreground(p.accent).Bold(true)
		s.Focused.Description = s.Focused.Description.Foreground(p.muted)
		s.Focused.ErrorMessage = s.Focused.ErrorMessage.Foreground(p.danger)
		s.Focused.ErrorIndicator = s.Focused.ErrorIndicator.Foreground(p.danger)
		s.Focused.TextInput.Prompt = s.Focused.TextInput.Prompt.Foreground(p.accent)
		s.Focused.TextInput.Cursor = s.Focused.TextInput.Cursor.Foreground(p.accent)
		s.Focused.TextInput.Placeholder = s.Focused.TextInput.Placeholder.Foreground(p.muted)
		s.Blurred.Title = s.Blurred.Title.Foreground(p.muted)
		s.Blurred.Description = s.Blurred.Description.Foreground(p.muted)
		s.Blurred.TextInput.Placeholder = s.Blurred.TextInput.Placeholder.Foreground(p.muted)
		return s
	})
	// Prompts go to stderr so that stdout only ever carries the examples.
	return huh.NewForm(huh.NewGroup(fields...)).
		WithTheme(theme).WithShowHelp(false).WithOutput(os.Stderr).
		RunWithContext(ctx)
}

// promptRequest asks for whatever the command line left out.
func promptRequest(ctx context.Context, r *request) error {
	var fields []huh.Field
	title := "What do you want to do?"
	if r.Tool == "" {
		fields = append(fields, huh.NewInput().
			Title("Which command?").
			Description("Leave blank if you're not sure").
			Placeholder("du").
			Value(&r.Tool))
	} else {
		title = "What do you want to do with " + r.Tool + "?"
	}
	fields = append(fields, huh.NewInput().
		Title(title).
		Placeholder("find the biggest folders here").
		Validate(func(s string) error {
			if strings.TrimSpace(s) == "" && strings.TrimSpace(r.Tool) == "" {
				return errors.New("enter a command or a question")
			}
			return nil
		}).
		Value(&r.Query))
	if err := runForm(ctx, fields...); err != nil {
		return err
	}
	r.Tool, r.Query = strings.TrimSpace(r.Tool), strings.TrimSpace(r.Query)
	return nil
}

func runSetup(ctx context.Context, saved config) (config, error) {
	next := config{BaseURL: saved.BaseURL, Model: saved.Model}
	keyHelp := "Create one at https://openrouter.ai/settings/keys"
	if saved.APIKey != "" {
		keyHelp = "Leave blank to keep the saved key"
	}
	err := runForm(ctx,
		huh.NewInput().Title("API key").Description(keyHelp).
			EchoMode(huh.EchoModePassword).Value(&next.APIKey),
		huh.NewInput().Title("Model").Validate(huh.ValidateNotEmpty()).Value(&next.Model),
		huh.NewInput().Title("Base URL").Description("Any OpenAI-compatible endpoint").
			Validate(validateURL).Value(&next.BaseURL),
	)
	if err != nil {
		return saved, err
	}
	next.APIKey = strings.TrimSpace(next.APIKey)
	next.Model = strings.TrimSpace(next.Model)
	next.BaseURL = normalizeURL(next.BaseURL)
	// A saved key belongs to the endpoint it was entered for.
	if next.APIKey == "" && next.BaseURL == saved.BaseURL {
		next.APIKey = saved.APIKey
	}
	if next.APIKey == "" && isOpenRouter(next.BaseURL) && next.resolve("").APIKey == "" {
		return saved, errors.New("OpenRouter needs an API key, nothing was saved")
	}
	path, err := next.save()
	if err != nil {
		return saved, err
	}
	p := colors()
	lipgloss.Fprintln(os.Stderr, fg(p.str).Render("✓")+" Saved to "+path)
	return next, nil
}

func validateURL(s string) error {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("enter a full URL such as " + defaultBaseURL)
	}
	return nil
}
