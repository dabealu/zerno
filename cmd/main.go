package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"zerno/assets"
	"zerno/internal/config"
	"zerno/internal/install"
	"zerno/internal/ui"
)

var version = "dev"

// Injectable seams for tests.
var (
	archISO = config.IsArchISO

	runEditor = ui.RunConfig

	validateBootstrap = func(cfg *config.Config) error { return cfg.ValidateBootstrap() }
	validateSync      = func(cfg *config.Config) error { return cfg.ValidateSync() }
	runBootstrap      = install.Bootstrap
	runSync           = install.Sync
	createISO         = install.CreateISO
	formatDevice      = install.FormatDevice
)

func printHelp(w io.Writer) {
	fmt.Fprint(w, `available commands:
  c, config                edit installation settings (--show, --validate)
  b, bootstrap             from ArchISO: wipe selected disk and install base system
  s, sync                  install desktop and apply settings
  m, build-iso             create iso with zerno bin included
  f, boot-dev <dev> <iso>  format device with storage + boot partitions
  v, version               print version and exit
  r, readme                print embedded README.md to stdout
`)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printHelp(out)
		return 0
	}

	switch args[0] {
	case "c", "config":
		return runConfigCommand(args[1:], in, out, errOut)

	case "b", "bootstrap":
		return runInstall("bootstrap", errOut)

	case "s", "sync":
		return runInstall("sync", errOut)

	case "m", "build-iso":
		if err := createISO(); err != nil {
			fmt.Fprintf(errOut, "error: %v\n", err)
			return 1
		}
		return 0

	case "f", "boot-dev":
		if len(args) < 3 {
			printHelp(out)
			return 1
		}
		if err := formatDevice(args[1], args[2]); err != nil {
			fmt.Fprintf(errOut, "error: %v\n", err)
			return 1
		}
		return 0

	case "v", "version":
		fmt.Fprintln(out, version)
		return 0

	case "r", "readme":
		fmt.Fprint(out, assets.Readme())
		return 0

	default:
		fmt.Fprintf(errOut, "error: unknown command %q\n", args[0])
		printHelp(errOut)
		return 1
	}
}

func reportLoadError(w io.Writer, err error) {
	fmt.Fprintf(w, "error: %v\n", err)
	if errors.Is(err, config.ErrInvalidJSON) {
		fmt.Fprintln(w, "The configuration file is not valid JSON. Repair the file manually, then run `zerno config` to edit or validate the configuration.")
	}
}

func runConfigCommand(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(errOut, "usage: zerno config [--show|--validate]")
		return 2
	}
	if len(args) == 1 {
		switch args[0] {
		case "--show":
			return runConfigShow(out, errOut)
		case "--validate":
			return runConfigValidate(out, errOut)
		default:
			fmt.Fprintf(errOut, "error: unknown config option %q\nusage: zerno config [--show|--validate]\n", args[0])
			return 2
		}
	}

	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		reportLoadError(errOut, err)
		return 1
	}

	var draft, original *config.Config
	if exists {
		draft = cfg
		original = cfg.Clone()
	} else {
		draft = config.NewDraft()
		original = draft.Clone()
	}

	result, err := runEditor(draft, original, ui.Options{
		In:   in,
		Out:  out,
		Path: path,
	})
	if err != nil {
		fmt.Fprintf(errOut, "error: configuration editor: %v\n", err)
		return 1
	}
	if result != ui.ResultSaved {
		fmt.Fprintln(out, "configuration discarded; no changes were saved")
		return 0
	}

	fmt.Fprintf(out, "saved configuration to %s\n", path)
	if archISO() {
		fmt.Fprintln(out, "next: run `zerno bootstrap` from this ArchISO.")
	} else {
		fmt.Fprintln(out, "next: run `sudo zerno sync` on the installed system.")
	}
	return 0
}

func runConfigShow(out, errOut io.Writer) int {
	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		reportLoadError(errOut, err)
		return 1
	}
	if !exists {
		fmt.Fprintf(errOut, "error: configuration not found at %s\nRun zerno config to create it.\n", path)
		return 1
	}
	fmt.Fprintln(out, cfg.String())
	return 0
}

func runConfigValidate(out, errOut io.Writer) int {
	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		reportLoadError(errOut, err)
		return 1
	}
	if !exists {
		fmt.Fprintf(errOut, "error: configuration not found at %s\nRun zerno config to create it.\n", path)
		return 1
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(errOut, "invalid configuration at %s: %v\nRun zerno config to fix it.\n", path, err)
		return 1
	}
	fmt.Fprintf(out, "configuration at %s is valid\n", path)
	return 0
}

func runInstall(kind string, errOut io.Writer) int {
	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		reportLoadError(errOut, err)
		if !errors.Is(err, config.ErrInvalidJSON) {
			fmt.Fprintln(errOut, "Run zerno config to inspect or replace the configuration.")
		}
		return 1
	}
	if !exists {
		fmt.Fprintf(errOut, "error: configuration not found at %s\nRun zerno config to create it.\n", path)
		return 1
	}

	var validateErr error
	switch kind {
	case "bootstrap":
		validateErr = validateBootstrap(cfg)
	case "sync":
		validateErr = validateSync(cfg)
	default:
		validateErr = fmt.Errorf("unknown installation command %q", kind)
	}
	if validateErr != nil {
		fmt.Fprintf(errOut, "error: configuration at %s is not valid for %s: %v\nRun zerno config to fix it.\n", path, kind, validateErr)
		return 1
	}

	switch kind {
	case "bootstrap":
		runBootstrap(cfg)
	case "sync":
		runSync(cfg)
	}
	return 0
}
