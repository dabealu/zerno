package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

type sgr string

const (
	sgrReset  sgr = "\x1b[0m"
	sgrMuted  sgr = "\x1b[2m"
	sgrGreen  sgr = "\x1b[32m"
	sgrYellow sgr = "\x1b[33m"
	sgrRed    sgr = "\x1b[31m"
	sgrCyan   sgr = "\x1b[36m"
)

type span struct {
	text  string
	style sgr
}

type uiLine struct {
	spans []span
}

func textLine(text string) uiLine {
	return uiLine{spans: []span{{text: text}}}
}

func styledLine(style sgr, text string) uiLine {
	return uiLine{spans: []span{{text: text, style: style}}}
}

type terminalInfo struct {
	width  int
	height int
	color  bool
	clear  bool
}

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func isTerminal(out io.Writer) bool {
	f, ok := out.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func terminalSize(out io.Writer) (width, height int, ok bool) {
	f, isFile := out.(*os.File)
	if !isFile {
		return 0, 0, false
	}
	var ws winsize
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 || ws.Col == 0 || ws.Row == 0 {
		return 0, 0, false
	}
	return int(ws.Col), int(ws.Row), true
}

func terminalInfoFor(width, height int, tty bool, getenv func(string) string) terminalInfo {
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	term := getenv("TERM")
	capable := tty && term != "" && term != "dumb"
	return terminalInfo{
		width:  width,
		height: height,
		color:  capable && getenv("NO_COLOR") == "",
		clear:  capable,
	}
}

func detectTerminal(out io.Writer) terminalInfo {
	width, height := 80, 24
	if w, h, ok := terminalSize(out); ok {
		width, height = w, h
	}
	return terminalInfoFor(width, height, isTerminal(out), os.Getenv)
}

func sanitize(text string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t':
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, text)
}

// renderSpans writes styled segments truncated to the terminal width. Styles
// are only emitted when color is enabled; truncation counts visible runes.
func renderSpans(spans []span, width int, color bool) string {
	if width <= 0 {
		return ""
	}
	total := 0
	for _, sp := range spans {
		total += utf8.RuneCountInString(sanitize(sp.text))
	}
	limit := width
	ellipsis := total > width
	if ellipsis {
		if width <= 3 {
			limit = width
			ellipsis = false
		} else {
			limit = width - 3
		}
	}

	var b strings.Builder
	used := 0
	var current sgr
	for _, sp := range spans {
		if used >= limit {
			break
		}
		text := sanitize(sp.text)
		runes := []rune(text)
		remain := limit - used
		if len(runes) > remain {
			runes = runes[:remain]
		}
		if len(runes) == 0 {
			continue
		}
		if color && sp.style != "" {
			if current != sp.style {
				if current != "" {
					b.WriteString(string(sgrReset))
				}
				b.WriteString(string(sp.style))
				current = sp.style
			}
		} else if current != "" {
			b.WriteString(string(sgrReset))
			current = ""
		}
		b.WriteString(string(runes))
		used += len(runes)
	}
	if current != "" {
		b.WriteString(string(sgrReset))
	}
	if ellipsis {
		b.WriteString("...")
	}
	return b.String()
}

// bodyCapacity returns how many body rows fit between the fixed header/status
// lines for the current terminal height. At >=24 rows the layout matches the
// 80x24 design with blank spacer lines; smaller terminals drop the spacers and
// scroll the body instead.
func bodyCapacity(height int) int {
	if height >= 24 {
		if height-6 < 1 {
			return 1
		}
		return height - 6
	}
	if height-4 < 1 {
		return 1
	}
	return height - 4
}

func renderScreen(out io.Writer, term terminalInfo, header uiLine, body []uiLine, scrollTop int, status uiLine, actions, prompt string) (clamped, maxStart, visible int) {
	capacity := bodyCapacity(term.height)
	if len(body) <= capacity {
		clamped = 0
		maxStart = 0
		visible = len(body)
	} else {
		maxStart = len(body) - capacity
		clamped = scrollTop
		if clamped < 0 {
			clamped = 0
		}
		if clamped > maxStart {
			clamped = maxStart
		}
		visible = capacity
	}

	if term.clear {
		fmt.Fprint(out, "\x1b[H\x1b[2J")
	}
	writeLine := func(line uiLine) {
		fmt.Fprintln(out, renderSpans(line.spans, term.width, term.color))
	}

	if term.height < 5 {
		var lines []uiLine
		if len(body) > 0 && clamped < len(body) {
			lines = append(lines, body[clamped])
		}
		if term.height >= 3 {
			lines = append(lines, status)
		}
		maxContent := term.height - 1
		if maxContent < 0 {
			maxContent = 0
		}
		if len(lines) > maxContent {
			lines = lines[len(lines)-maxContent:]
		}
		for _, line := range lines {
			writeLine(line)
		}
		fmt.Fprint(out, renderSpans([]span{{text: prompt}}, term.width, term.color))
		return clamped, maxStart, visible
	}

	writeLine(header)
	if term.height >= 24 {
		fmt.Fprintln(out)
	}
	for i := clamped; i < clamped+visible; i++ {
		writeLine(body[i])
	}
	if term.height >= 24 {
		fmt.Fprintln(out)
	}
	writeLine(status)
	fmt.Fprintln(out, renderSpans([]span{{text: actions, style: sgrCyan}}, term.width, term.color))
	fmt.Fprint(out, renderSpans([]span{{text: prompt}}, term.width, term.color))
	return clamped, maxStart, visible
}

func (t terminalInfo) headerLine(path string) uiLine {
	left := "  zerno / configuration"
	right := displayPath(path)
	lw := utf8.RuneCountInString(left)
	rw := utf8.RuneCountInString(right)
	if lw+2+rw <= t.width {
		pad := t.width - lw - rw
		return uiLine{spans: []span{
			{text: left},
			{text: strings.Repeat(" ", pad)},
			{text: right, style: sgrMuted},
		}}
	}
	return uiLine{spans: []span{
		{text: left},
		{text: "  "},
		{text: right, style: sgrMuted},
	}}
}

func displayPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && home != "/" {
		if path == home {
			return "~"
		}
		if strings.HasPrefix(path, home+string(os.PathSeparator)) {
			return "~" + strings.TrimPrefix(path, home)
		}
	}
	return path
}
