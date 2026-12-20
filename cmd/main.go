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
  c, config                edit installation settings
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
		if code := requireNoArgs(args, "config", errOut); code != 0 {
			return code
		}
		return runConfigCommand(in, out, errOut, d)

	case "b", "bootstrap":
		if code := requireNoArgs(args, "bootstrap", errOut); code != 0 {
			return code
		}
		return runInstall("bootstrap", d.validateBootstrap, d.runBootstrap, errOut)

	case "s", "sync":
		if code := requireNoArgs(args, "sync", errOut); code != 0 {
			return code
		}
		return runInstall("sync", d.validateSync, d.runSync, errOut)

	case "m", "build-iso":
		if code := requireNoArgs(args, "build-iso", errOut); code != 0 {
			return code
		}
		if err := d.createISO(); err != nil {
			fmt.Fprintf(errOut, "error: %v\n", err)
			return 1
		}
		return 0

	case "f", "boot-dev":
		if len(args) != 3 {
			fmt.Fprintln(errOut, "usage: zerno boot-dev <dev> <iso>")
			return 2
		}
		if err := d.formatDevice(args[1], args[2]); err != nil {
			fmt.Fprintf(errOut, "error: %v\n", err)
			return 1
		}
		return 0

	case "v", "version":
		if code := requireNoArgs(args, "version", errOut); code != 0 {
			return code
		}
		fmt.Fprintln(out, version)
		return 0

	case "r", "readme":
		if code := requireNoArgs(args, "readme", errOut); code != 0 {
			return code
		}
		fmt.Fprint(out, assets.Readme())
		return 0

	default:
		fmt.Fprintf(errOut, "error: unknown command %q\n", args[0])
		printHelp(errOut)
		return 1
	}
}

// requireNoArgs rejects unexpected arguments so destructive commands never
// silently ignore input that looks like a flag or an override.
func requireNoArgs(args []string, name string, errOut io.Writer) int {
	if len(args) == 1 {
		return 0
	}
	fmt.Fprintf(errOut, "usage: zerno %s\n", name)
	return 2
}

// reportConfigLoadError prints a config load failure and, for malformed JSON,
// the one recovery hint that applies to every command.
func reportConfigLoadError(errOut io.Writer, err error) {
	fmt.Fprintf(errOut, "error: %v\n", err)
	if errors.Is(err, config.ErrInvalidJSON) {
		fmt.Fprintln(errOut, "The configuration file is not valid JSON. Repair the file manually, then run `zerno config`.")
	}
}

// loadExistingConfig loads the saved configuration for commands that cannot
// create one.
func loadExistingConfig(errOut io.Writer) (*config.Config, string, bool) {
	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		reportConfigLoadError(errOut, err)
		if !errors.Is(err, config.ErrInvalidJSON) {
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

func runConfigCommand(in io.Reader, out, errOut io.Writer, d deps) int {
	cfg, path, exists, err := config.LoadForEdit()
	if err != nil {
		reportConfigLoadError(errOut, err)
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

func runInstall(kind string, validate func(*config.Config) error, run func(*config.Config), errOut io.Writer) int {
	cfg, path, ok := loadExistingConfig(errOut)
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
