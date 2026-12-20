package ui

import (
	"errors"
	"fmt"
	"io"
	"os"

	"zerno/internal/config"
)

// Options configures the interactive configuration editor. In, Out and
// PasswordPrompt are injectable for tests; nil uses the real terminal
// implementations.
type Options struct {
	In             io.Reader
	Out            io.Writer
	Path           string
	PasswordPrompt PasswordPrompt
}

// Result reports whether the editor wrote the configuration.
type Result int

const (
	ResultDiscarded Result = iota
	ResultSaved
)

func (r Result) String() string {
	if r == ResultSaved {
		return "saved"
	}
	return "discarded"
}

// RunConfig asks the configuration fields in order, validates each answer,
// and atomically saves the resulting config. EOF discards without writing.
func RunConfig(draft *config.Config, opts Options) (Result, error) {
	if draft == nil {
		return ResultDiscarded, errors.New("no configuration draft")
	}
	if opts.In == nil {
		opts.In = os.Stdin
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.Path == "" {
		opts.Path = config.ParametersPath()
	}
	if opts.PasswordPrompt == nil {
		opts.PasswordPrompt = SystemPasswordPrompt
	}

	p := &prompter{
		in:    newLineReader(opts.In),
		out:   opts.Out,
		pw:    opts.PasswordPrompt,
		color: colorEnabled(opts.Out),
	}
	fmt.Fprintln(p.out, "zerno configuration (Enter keeps current, Ctrl-D discards)")

	fields := []func(*prompter, *config.Config) error{
		promptHostname,
		promptUsername,
		promptTimezone,
		promptDisk,
		promptSwap,
		promptSecureBoot,
		promptInterface,
		promptWiFi,
		promptDNS,
		promptGovernor,
		promptVoice,
		promptSteam,
		promptQemu,
	}
	for _, field := range fields {
		if err := field(p, draft); err != nil {
			fmt.Fprintln(p.out)
			if errors.Is(err, io.EOF) {
				return ResultDiscarded, nil
			}
			return ResultDiscarded, err
		}
	}

	if err := draft.Validate(); err != nil {
		return ResultDiscarded, fmt.Errorf("validate configuration: %w", err)
	}

	fmt.Fprintln(p.out, "\nConfiguration to save:")
	fmt.Fprintln(p.out, draft.String())
	fmt.Fprintln(p.out)
	confirmed, err := p.confirm("Save this configuration? [Enter=save, Esc/Ctrl-C=cancel] ")
	if err != nil {
		return ResultDiscarded, fmt.Errorf("confirm save: %w", err)
	}
	if !confirmed {
		return ResultDiscarded, nil
	}

	if err := draft.SaveTo(opts.Path); err != nil {
		return ResultDiscarded, fmt.Errorf("save configuration: %w", err)
	}
	return ResultSaved, nil
}
