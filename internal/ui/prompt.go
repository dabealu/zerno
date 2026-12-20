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

type lineReader struct {
	r      *bufio.Reader
	source io.Reader
}

func newLineReader(r io.Reader) *lineReader {
	return &lineReader{r: bufio.NewReader(r), source: r}
}

func (l *lineReader) ReadLine() (string, error) {
	line, err := l.r.ReadString('\n')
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

type prompter struct {
	in    *lineReader
	out   io.Writer
	pw    PasswordPrompt
	color bool
}

func (p *prompter) ask(label string) (string, error) {
	fmt.Fprint(p.out, label)
	line, err := p.in.ReadLine()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *prompter) printError(err error) {
	fmt.Fprintf(p.out, "error: %v\n", err)
}

// colorEnabled keeps ANSI styling opt-in for real terminals and honors the
// usual opt-outs. Basic terminals without color still get the plain marker.
func colorEnabled(out io.Writer) bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if term := os.Getenv("TERM"); term == "" || term == "dumb" {
		return false
	}
	file, ok := out.(*os.File)
	if !ok {
		return false
	}
	_, err := getTermios(int(file.Fd()))
	return err == nil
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

// askValidated prompts for a value, retrying until validate accepts it. Empty
// input keeps current (which is still validated, so invalid loaded values must
// be corrected). changed reports whether the user entered a new value.
func (p *prompter) askValidated(label, hint, current string, validate func(string) error) (value string, changed bool, err error) {
	for {
		input, err := p.ask(p.promptLabel(label, current, hint))
		if err != nil {
			return "", false, err
		}
		value, changed = current, false
		if input != "" {
			value, changed = input, true
		}
		if err := validate(value); err != nil {
			p.printError(err)
			continue
		}
		return value, changed, nil
	}
}

func (p *prompter) askBool(label string, current bool) (bool, error) {
	display := "false"
	if current {
		display = "true"
	}
	for {
		input, err := p.ask(p.promptLabel(label, display, "y/n"))
		if err != nil {
			return false, err
		}
		switch strings.ToLower(input) {
		case "":
			return current, nil
		case "y", "yes", "true", "1":
			return true, nil
		case "n", "no", "false", "0":
			return false, nil
		default:
			p.printError(errors.New("enter y or n"))
		}
	}
}
