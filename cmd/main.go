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

// deps holds the command entry points so tests can replace them without
// mutating package globals.
type deps struct {
	archISO           func() bool
	runEditor         func(*config.Config, ui.Options) (bool, error)
	validateBootstrap func(*config.Config) error
	validateSync      func(*config.Config) error
	runBootstrap      func(*config.Config)
	runSync           func(*config.Config)
	createISO         func() error
	formatDevice      func(string, string) error
}

func defaultDeps() deps {
	return deps{
		archISO:           config.IsArchISO,
		runEditor:         ui.RunConfig,
		validateBootstrap: (*config.Config).ValidateBootstrap,
		validateSync:      (*config.Config).ValidateSync,
		runBootstrap:      install.Bootstrap,
		runSync:           install.Sync,
		createISO:         install.CreateISO,
		formatDevice:      install.FormatDevice,
	}
}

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
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, defaultDeps()))
}

func run(args []string, in io.Reader, out, errOut io.Writer, d deps) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printHelp(out)
		return 0
	}

	switch args[0] {
	case "c", "config":
		return runConfigCommand(args[1:], in, out, errOut, d)

	case "b", "bootstrap":
		return runInstall("bootstrap", d.validateBootstrap, d.runBootstrap, errOut)

	case "s", "sync":
		return runInstall("sync", d.validateSync, d.runSync, errOut)

	case "m", "build-iso":
		if err := d.createISO(); err != nil {
			fmt.Fprintf(errOut, "error: %v\n", err)
			return 1
		}
		return 0

	case "f", "boot-dev":
		if len(args) < 3 {
			printHelp(out)
			return 1
		}
		if err := d.formatDevice(args[1], args[2]); err != nil {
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

// loadExistingConfig loads the saved configuration for commands that cannot
// create one. readErrHint adds the generic recovery hint for non-JSON read
// errors (install commands); malformed JSON already has a repair hint.
func loadExistingConfig(errOut io.Writer, readErrHint bool) (*config.Config, string, bool) {
	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		fmt.Fprintf(errOut, "error: %v\n", err)
		switch {
		case errors.Is(err, config.ErrInvalidJSON):
			fmt.Fprintln(errOut, "The configuration file is not valid JSON. Repair the file manually, then run `zerno config` to edit or validate the configuration.")
		case readErrHint:
			fmt.Fprintln(errOut, "Run zerno config to inspect or replace the configuration.")
		}
		return nil, path, false
	}
	if !exists {
		fmt.Fprintf(errOut, "error: configuration not found at %s\nRun zerno config to create it.\n", path)
		return nil, path, false
	}
	return cfg, path, true
}

func runConfigCommand(args []string, in io.Reader, out, errOut io.Writer, d deps) int {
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
		fmt.Fprintf(errOut, "error: %v\n", err)
		if errors.Is(err, config.ErrInvalidJSON) {
			fmt.Fprintln(errOut, "The configuration file is not valid JSON. Repair the file manually, then run `zerno config` to edit or validate the configuration.")
		}
		return 1
	}

	var draft *config.Config
	if exists {
		draft = cfg
	} else {
		draft = config.NewDraft()
	}

	saved, err := d.runEditor(draft, ui.Options{
		In:   in,
		Out:  out,
		Path: path,
	})
	if err != nil {
		fmt.Fprintf(errOut, "error: configuration editor: %v\n", err)
		return 1
	}
	if !saved {
		fmt.Fprintln(out, "configuration discarded; no changes were saved")
		return 0
	}

	fmt.Fprintf(out, "saved configuration to %s\n", path)
	if d.archISO() {
		fmt.Fprintln(out, "next: run `zerno bootstrap` from this ArchISO.")
	} else {
		fmt.Fprintln(out, "next: run `sudo zerno sync` on the installed system.")
	}
	return 0
}

func runConfigShow(out, errOut io.Writer) int {
	cfg, _, ok := loadExistingConfig(errOut, false)
	if !ok {
		return 1
	}
	fmt.Fprintln(out, cfg.String())
	return 0
}

func runConfigValidate(out, errOut io.Writer) int {
	cfg, path, ok := loadExistingConfig(errOut, false)
	if !ok {
		return 1
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(errOut, "invalid configuration at %s: %v\nRun zerno config to fix it.\n", path, err)
		return 1
	}
	fmt.Fprintf(out, "configuration at %s is valid\n", path)
	return 0
}

func runInstall(kind string, validate func(*config.Config) error, run func(*config.Config), errOut io.Writer) int {
	cfg, path, ok := loadExistingConfig(errOut, true)
	if !ok {
		return 1
	}
	if err := validate(cfg); err != nil {
		fmt.Fprintf(errOut, "error: configuration at %s is not valid for %s: %v\nRun zerno config to fix it.\n", path, kind, err)
		return 1
	}
	run(cfg)
	return 0
}
