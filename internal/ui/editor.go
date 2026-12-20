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
	detect         *detection // tests only; nil uses system detection
}

// RunConfig asks the configuration fields in order, validates each answer,
// and atomically saves the resulting config. It reports whether the config was
// saved. EOF discards without writing.
func RunConfig(draft *config.Config, opts Options) (saved bool, err error) {
	if draft == nil {
		return false, errors.New("no configuration draft")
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
	d := systemDetection()
	if opts.detect != nil {
		d = *opts.detect
	}
	p := newPrompter(opts.In, opts.Out, opts.PasswordPrompt, d)
	fmt.Fprintln(p.out, "zerno configuration (Enter keeps current, Ctrl-D discards)")

	fields := []func(*prompter, *config.Config) error{
		func(p *prompter, c *config.Config) error {
			return p.askText("Hostname", "", &c.Hostname, config.ValidateHostname)
		},
		promptUsername,
		func(p *prompter, c *config.Config) error {
			return p.askText("Timezone", "", &c.Timezone, config.ValidateTimezone)
		},
		promptDisk,
		promptSwap,
		func(p *prompter, c *config.Config) error {
			return p.askBool("Secure Boot", &c.SecureBoot)
		},
		promptInterface,
		promptWiFi,
		promptDNS,
		promptGovernor,
		promptVoice,
		func(p *prompter, c *config.Config) error {
			return p.askBool("Steam", &c.Steam)
		},
		func(p *prompter, c *config.Config) error {
			return p.askBool("QEMU/KVM", &c.Qemu)
		},
	}
	for _, field := range fields {
		if err := field(p, draft); err != nil {
			fmt.Fprintln(p.out)
			if errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
	}

	if err := draft.Validate(); err != nil {
		return false, fmt.Errorf("validate configuration: %w", err)
	}

	fmt.Fprintln(p.out, "\nConfiguration to save:")
	fmt.Fprintln(p.out, draft.String())
	fmt.Fprintln(p.out)
	confirmed, err := p.confirm("Save this configuration? [Enter/y=save, n=cancel] ")
	if err != nil {
		return false, fmt.Errorf("confirm save: %w", err)
	}
	if !confirmed {
		return false, nil
	}

	if err := draft.SaveTo(opts.Path); err != nil {
		return false, fmt.Errorf("save configuration: %w", err)
	}
	return true, nil
}
