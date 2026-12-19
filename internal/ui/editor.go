package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"zerno/internal/config"
)

const fieldCount = 14

// Options configures the interactive config editor. In, Out and PasswordPrompt
// are injectable for tests; nil uses the real terminal implementations.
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

type lineReader struct {
	r *bufio.Reader
}

func newLineReader(r io.Reader) *lineReader {
	return &lineReader{r: bufio.NewReader(r)}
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

type dashRow struct {
	line     uiLine
	fieldNum int
}

type editor struct {
	draft          *config.Config
	original       *config.Config
	path           string
	in             *lineReader
	out            io.Writer
	pw             PasswordPrompt
	term           terminalInfo
	scrollTop      int
	statusErr      string
	swapDefault    int
	swapDefaultErr error
}

// RunConfig runs the numbered configuration editor against an in-memory draft.
// Only 's' writes via SaveTo; q, EOF and read errors never write.
func RunConfig(draft, original *config.Config, opts Options) (Result, error) {
	if draft == nil {
		return ResultDiscarded, errors.New("no configuration draft")
	}
	if original == nil {
		original = draft.Clone()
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
	return runConfig(draft, original, opts, detectTerminal(opts.Out))
}

func runConfig(draft, original *config.Config, opts Options, term terminalInfo) (Result, error) {
	e := &editor{
		draft:    draft,
		original: original,
		path:     opts.Path,
		in:       newLineReader(opts.In),
		out:      opts.Out,
		pw:       opts.PasswordPrompt,
		term:     term,
	}
	e.recomputeSwapDefault()
	return e.loop()
}

func (e *editor) recomputeSwapDefault() {
	e.swapDefault, e.swapDefaultErr = recommendedSwapPercent()
}

func (e *editor) finishLine() {
	fmt.Fprintln(e.out)
}

func (e *editor) loop() (Result, error) {
	for {
		e.renderDashboard()
		line, err := e.in.ReadLine()
		if err != nil {
			e.finishLine()
			if errors.Is(err, io.EOF) {
				return ResultDiscarded, nil
			}
			return ResultDiscarded, err
		}

		cmd := strings.ToLower(strings.TrimSpace(line))
		e.statusErr = ""
		switch cmd {
		case "":
			continue
		case "q", "quit":
			e.finishLine()
			return ResultDiscarded, nil
		case "r":
			e.draft = config.NewDraft()
			e.scrollTop = 0
			e.recomputeSwapDefault()
		case "s":
			if err := e.draft.SaveTo(e.path); err != nil {
				e.statusErr = err.Error()
				continue
			}
			e.finishLine()
			return ResultSaved, nil
		case "p":
			e.scrollPage(-1)
		case "n":
			e.scrollPage(1)
		default:
			n, convErr := strconv.Atoi(cmd)
			if convErr != nil || n < 1 || n > fieldCount {
				e.statusErr = fmt.Sprintf("invalid choice %q: enter a field number 1-%d, s, r, or q", strings.TrimSpace(line), fieldCount)
				continue
			}
			e.ensureFieldVisible(n)
			if err := e.editField(n); err != nil {
				e.finishLine()
				if errors.Is(err, io.EOF) {
					return ResultDiscarded, nil
				}
				return ResultDiscarded, err
			}
		}
	}
}

func (e *editor) modifiedFields() [fieldCount + 1]bool {
	var m [fieldCount + 1]bool
	o, d := e.original, e.draft
	if o == nil {
		o = &config.Config{}
	}
	m[1] = o.Hostname != d.Hostname
	m[2] = o.Username != d.Username || o.UserID != d.UserID || o.UserGID != d.UserGID
	m[3] = o.Timezone != d.Timezone
	m[4] = o.BlockDevice != d.BlockDevice || o.PartNum != d.PartNum || o.PartNumPrefix != d.PartNumPrefix
	m[5] = o.SwapSizePercent != d.SwapSizePercent
	m[6] = o.SecureBoot != d.SecureBoot
	m[7] = o.NetDev != d.NetDev || o.NetDevISO != d.NetDevISO || o.WiFiEnabled != d.WiFiEnabled
	m[8] = o.WiFiSSID != d.WiFiSSID
	m[9] = o.WiFiPassword != d.WiFiPassword
	m[10] = !slices.Equal(o.DnsServers, d.DnsServers)
	m[11] = o.CpuGovernor != d.CpuGovernor
	m[12] = o.VoiceToText != d.VoiceToText
	m[13] = o.Steam != d.Steam
	m[14] = o.Qemu != d.Qemu
	return m
}

func (e *editor) modifiedCount() int {
	m := e.modifiedFields()
	count := 0
	for i := 1; i <= fieldCount; i++ {
		if m[i] {
			count++
		}
	}
	return count
}

func (e *editor) wifiDisabledLabel() string {
	d := e.draft
	if d.NetDevISO == "" && d.NetDev == "" {
		return "disabled (select an interface)"
	}
	if config.IsWirelessInterface(d.NetDevISO) {
		return "disabled (WiFi off)"
	}
	return "disabled (Ethernet)"
}

func boolValue(b bool) string {
	if b {
		return "[x]"
	}
	return "[ ]"
}

func boolStyle(b bool) sgr {
	if b {
		return sgrGreen
	}
	return ""
}

func (e *editor) swapDisplay() string {
	return swapDisplayValue(e.draft.SwapSizePercent, e.swapDefault, e.swapDefaultErr)
}

func swapDisplayValue(pct, recommended int, recErr error) string {
	if pct == 0 {
		return "disabled (0%)"
	}
	if recErr == nil && pct == recommended {
		return fmt.Sprintf("%d%% of RAM (recommended)", pct)
	}
	return fmt.Sprintf("%d%% of RAM", pct)
}

func displayDNS(servers []string) string {
	if len(servers) == 0 {
		return "DHCP (no DNS pinning)"
	}
	if slices.Equal(servers, config.DNSServersDefault) {
		return "default"
	}
	return "custom: " + strings.Join(servers, ", ")
}

func (e *editor) interfaceDisplay() string {
	d := e.draft
	if d.NetDevISO == "" && d.NetDev == "" {
		return "not selected"
	}
	kind := "Ethernet"
	if config.IsWirelessInterface(d.NetDevISO) || (d.NetDevISO == "" && d.WiFiEnabled) {
		kind = "WiFi"
	}
	switch {
	case d.NetDevISO == "":
		return fmt.Sprintf("%s (%s)", d.NetDev, kind)
	case d.NetDev == "":
		return fmt.Sprintf("%s (%s)", d.NetDevISO, kind)
	default:
		return fmt.Sprintf("%s -> %s (%s)", d.NetDevISO, d.NetDev, kind)
	}
}

func fieldLine(num int, label, value string, valueStyle sgr, modified, disabled bool) uiLine {
	if disabled {
		valueStyle = sgrMuted
	} else if modified && valueStyle != sgrGreen {
		valueStyle = sgrYellow
	}
	spans := []span{
		{text: fmt.Sprintf("  %2d  ", num)},
		{text: fmt.Sprintf("%-18s  ", label), style: sgrMuted},
		{text: value, style: valueStyle},
	}
	if modified {
		spans = append(spans, span{text: " *", style: sgrYellow})
	}
	return uiLine{spans: spans}
}

func sectionLine(title string) uiLine {
	return styledLine(sgrMuted, "  "+title)
}

func (e *editor) buildDashboardRows() []dashRow {
	mod := e.modifiedFields()
	d := e.draft
	row := func(num int, label, value string, valueStyle sgr, disabled bool) dashRow {
		return dashRow{
			line:     fieldLine(num, label, value, valueStyle, mod[num], disabled),
			fieldNum: num,
		}
	}
	heading := func(title string) dashRow {
		return dashRow{line: sectionLine(title)}
	}

	disk := "not selected"
	if d.BlockDevice != "" {
		disk = "/dev/" + d.BlockDevice
	}
	wifiSSID := d.WiFiSSID
	wifiSSIDDisabled := !d.WiFiEnabled
	if wifiSSIDDisabled {
		wifiSSID = e.wifiDisabledLabel()
	} else if wifiSSID == "" {
		wifiSSID = "not set"
	}
	wifiPassword := config.MaskedPassword
	wifiPassDisabled := !d.WiFiEnabled
	if wifiPassDisabled {
		wifiPassword = e.wifiDisabledLabel()
	} else if d.WiFiPassword == "" {
		wifiPassword = "not set (open network)"
	}
	governor := d.CpuGovernor
	if governor == "" {
		governor = "not set"
	}
	voice := d.VoiceToText
	if voice == "" {
		voice = "disabled"
	}

	rows := []dashRow{
		heading("SYSTEM"),
		row(1, "Hostname", d.Hostname, "", false),
		row(2, "Username", d.Username, "", false),
		row(3, "Timezone", d.Timezone, "", false),
		heading("STORAGE"),
		row(4, "Target disk", disk, "", false),
		row(5, "Swap", e.swapDisplay(), "", false),
		row(6, "Secure Boot", boolValue(d.SecureBoot), boolStyle(d.SecureBoot), false),
		heading("NETWORK"),
		row(7, "Interface", e.interfaceDisplay(), "", false),
		row(8, "WiFi SSID", wifiSSID, "", wifiSSIDDisabled),
		row(9, "WiFi password", wifiPassword, "", wifiPassDisabled),
		row(10, "DNS servers", displayDNS(d.DnsServers), "", false),
		heading("DESKTOP"),
		row(11, "CPU governor", governor, "", false),
		row(12, "Voice dictation", voice, "", false),
		row(13, "Steam", boolValue(d.Steam), boolStyle(d.Steam), false),
		row(14, "QEMU / KVM", boolValue(d.Qemu), boolStyle(d.Qemu), false),
	}
	return rows
}

func flattenError(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}

func (e *editor) statusLine(capacity, maxStart int) uiLine {
	var spans []span
	modified := e.modifiedCount()
	switch {
	case e.statusErr != "":
		spans = append(spans,
			span{text: "  error: ", style: sgrRed},
			span{text: flattenError(errors.New(e.statusErr)), style: sgrRed},
		)
	case e.draft.Validate() != nil:
		spans = append(spans,
			span{text: "  error: ", style: sgrRed},
			span{text: flattenError(e.draft.Validate()), style: sgrRed},
		)
	case modified > 0:
		word := "changes"
		if modified == 1 {
			word = "change"
		}
		spans = append(spans, span{
			text:  fmt.Sprintf("  * %d unsaved %s", modified, word),
			style: sgrYellow,
		})
	default:
		spans = append(spans, span{text: "  no unsaved changes", style: sgrMuted})
	}
	if maxStart > 0 {
		visible := capacity
		end := e.scrollTop + visible
		if end > maxStart+visible {
			end = maxStart + visible
		}
		spans = append(spans, span{
			text:  fmt.Sprintf("  |  rows %d-%d of %d", e.scrollTop+1, end, maxStart+visible),
			style: sgrMuted,
		})
	}
	return uiLine{spans: spans}
}

func (e *editor) actionsLine(scrollable bool) string {
	if scrollable {
		return "  [1-14] edit  [p] prev  [n] next  [s] save  [r] reset  [q] discard"
	}
	if e.term.width >= 78 {
		return "  [1-14] edit   [s] save & exit   [r] reset defaults   [q] discard & exit"
	}
	return "  [1-14] edit  [s] save  [r] reset  [q] discard"
}

func (e *editor) renderDashboard() {
	rows := e.buildDashboardRows()
	capacity := bodyCapacity(e.term.height)
	maxStart := 0
	if len(rows) > capacity {
		maxStart = len(rows) - capacity
	}
	if maxStart == 0 {
		e.scrollTop = 0
	} else {
		if e.scrollTop > maxStart {
			e.scrollTop = maxStart
		}
		if e.scrollTop < 0 {
			e.scrollTop = 0
		}
	}
	body := make([]uiLine, len(rows))
	for i, row := range rows {
		body[i] = row.line
	}
	status := e.statusLine(capacity, maxStart)
	actions := e.actionsLine(maxStart > 0)
	header := e.term.headerLine(e.path)
	clamped, _, _ := renderScreen(e.out, e.term, header, body, e.scrollTop, status, actions, "  > ")
	e.scrollTop = clamped
}

func (e *editor) scrollPage(direction int) {
	rows := e.buildDashboardRows()
	capacity := bodyCapacity(e.term.height)
	if len(rows) <= capacity {
		e.scrollTop = 0
		return
	}
	maxStart := len(rows) - capacity
	e.scrollTop += direction * capacity
	if e.scrollTop < 0 {
		e.scrollTop = 0
	}
	if e.scrollTop > maxStart {
		e.scrollTop = maxStart
	}
}

func (e *editor) ensureFieldVisible(num int) {
	rows := e.buildDashboardRows()
	idx := -1
	for i, row := range rows {
		if row.fieldNum == num {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	capacity := bodyCapacity(e.term.height)
	if len(rows) <= capacity {
		e.scrollTop = 0
		return
	}
	maxStart := len(rows) - capacity
	if idx < e.scrollTop {
		e.scrollTop = idx
	}
	if idx >= e.scrollTop+capacity {
		e.scrollTop = idx - capacity + 1
	}
	if e.scrollTop < 0 {
		e.scrollTop = 0
	}
	if e.scrollTop > maxStart {
		e.scrollTop = maxStart
	}
}
