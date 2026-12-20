package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	promptSymbol = ">"
	ansiReset    = "\x1b[0m"
	ansiPrompt   = "\x1b[32m"
	ansiValue    = "\x1b[90m"
)

type prompter struct {
	in     *bufio.Reader
	out    io.Writer
	pw     PasswordPrompt
	color  bool
	detect detection
}

func newPrompter(in io.Reader, out io.Writer, pw PasswordPrompt, detect detection) *prompter {
	return &prompter{
		in:     bufio.NewReader(in),
		out:    out,
		pw:     pw,
		color:  colorEnabled(),
		detect: detect,
	}
}

func (p *prompter) readLine() (string, error) {
	line, err := p.in.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			if line == "" {
				return "", io.EOF
			}
			return strings.TrimRight(line, "\r\n"), nil
		}
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (p *prompter) ask(label string) (string, error) {
	fmt.Fprint(p.out, label)
	line, err := p.readLine()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *prompter) printError(err error) {
	fmt.Fprintf(p.out, "error: %v\n", err)
}

// colorEnabled disables ANSI styling when NO_COLOR is set or TERM is empty
// or dumb.
func colorEnabled() bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	term := os.Getenv("TERM")
	return term != "" && term != "dumb"
}

func (p *prompter) style(code, text string) string {
	if !p.color {
		return text
	}
	return code + text + ansiReset
}

func (p *prompter) marker() string {
	return p.style(ansiPrompt, promptSymbol)
}

func (p *prompter) promptLabel(label, current, hint string) string {
	if current != "" {
		label += " " + p.style(ansiValue, "["+current+"]")
	}
	if hint != "" {
		label += fmt.Sprintf(" (%s)", hint)
	}
	return p.marker() + " " + label + ": "
}

func (p *prompter) askValidated(label, hint, current string, validate func(string) error) (string, error) {
	for {
		input, err := p.ask(p.promptLabel(label, current, hint))
		if err != nil {
			return "", err
		}
		value := current
		if input != "" {
			value = input
		}
		if err := validate(value); err != nil {
			p.printError(err)
			continue
		}
		return value, nil
	}
}

func (p *prompter) askText(label, hint string, dst *string, validate func(string) error) error {
	value, err := p.askValidated(label, hint, *dst, validate)
	if err != nil {
		return err
	}
	*dst = value
	return nil
}

// parseYesNo recognizes the explicit yes/no answers shared by boolean fields
// and the save confirmation.
func parseYesNo(input string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(input)) {
	case "y", "yes":
		return true, true
	case "n", "no":
		return false, true
	default:
		return false, false
	}
}

// confirm asks whether to save. Enter/y/yes saves, n/no cancels, and EOF
// cancels; Ctrl-C is the terminal's normal interrupt and writes nothing.
func (p *prompter) confirm(label string) (bool, error) {
	prompt := p.marker() + " " + label
	for {
		input, err := p.ask(prompt)
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(p.out)
				return false, nil
			}
			return false, err
		}
		if input == "" {
			return true, nil
		}
		if value, ok := parseYesNo(input); ok {
			return value, nil
		}
		fmt.Fprintln(p.out, "enter or y to save, n to cancel")
	}
}

func (p *prompter) askBool(label string, dst *bool) error {
	display := "false"
	if *dst {
		display = "true"
	}
	for {
		input, err := p.ask(p.promptLabel(label, display, "y/n"))
		if err != nil {
			return err
		}
		if input == "" {
			return nil
		}
		if value, ok := parseYesNo(input); ok {
			*dst = value
			return nil
		}
		p.printError(errors.New("enter y or n"))
	}
}
