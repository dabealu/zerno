# Zerno Agent Guidelines

## Overview

Zerno automates Arch Linux + Sway installation. It is one self-contained Go
binary; configs and templates are embedded at build time.

Three user flows:

- `config` (c) - line-oriented editor; the only command that creates or writes
  `parameters.json`.
- `bootstrap` (b) - one-time destructive install from the ArchISO.
- `sync` (s) - repeatable setup on the installed system; applies saved config.

`bootstrap` and `sync` never prompt for settings: they load the saved config,
run preflight checks, then execute tasks.

## Repository Map

| Path | Purpose |
|------|---------|
| `cmd/` | CLI dispatch, preflight, exit codes |
| `internal/config/` | Config struct, validation, defaults, detection, load/save |
| `internal/ui/` | Interactive config editor and prompts |
| `internal/install/` | `bootstrap` / `sync` task lists and install steps |
| `internal/steps/` | File, command, and shell helpers |
| `internal/task/` | Task list runner |
| `internal/paths/` | Home/config/repo path resolution |
| `assets/` | Embedded configs, templates, scripts, README |

## Configuration

- `zerno config` is the only editor. It shows current/default values, validates
  each field, re-prompts on invalid input, and saves only after a masked preview
  and confirmation. Enter keeps the current value; EOF discards without writing.
- `LoadForEdit()` is the only config reader. It decodes without field validation
  so invalid values can be fixed in the editor. Malformed JSON is never
  overwritten; the user must repair it manually.
- `SaveTo()` validates common fields, writes a same-directory temp file, syncs,
  and renames it into place with mode `0640`. Existing ownership is preserved;
  new files created as root are owned by `SUDO_USER` when set.
- `Config.String()` (preview) masks any nonempty WiFi password with
  `config.MaskedPassword`. Saved JSON and command arguments keep the real value.
- `DnsServers`: a nonempty list pins global DNS; empty `[]` means no pinning
  (per-link DHCP DNS wins). `config.NewDraft()` writes the recommended list;
  `LoadForEdit()` does not default missing values.
- `SwapSizePercent` is an `int`; `0` disables swap. `sync` creates `/swapfile`
  once and never resizes or removes it.

## Safety and Preflight

- `bootstrap` requires root, UEFI, an existing physical target disk, partition
  number 2, and a matching partition prefix. It asks for explicit y/n
  confirmation naming `/dev/<disk>` before any install task runs.
- `sync` requires root and an existing configured user whose UID/GID match the
  config. Diskless configs are allowed for sync.
- Missing, malformed, or invalid config fails before any install task with the
  path, reason, and `Run zerno config` guidance.
- Never silently continue with a config that failed preflight.

## Commands, Secrets, and Logs

- `PacmanPackages()` uses `pacman -S --needed --noconfirm`; never add `-Sy` or
  `-u` (partial upgrades are unsupported). `sync` starts with
  `pacman -Syu --noconfirm`; Steam also runs it when enabling multilib for the
  first time. The live-ISO keyring refresh is the deliberate exception:
  `bootstrap` may run `pacman -Sy archlinux-keyring`.
- `RunCmd`/`RunCmdIn` mask values passed via `--passphrase` (including
  `--passphrase=...`) in command logs, returned failure output, and errors.
  Actual exec arguments are never modified.
- Failed commands write full output to a unique private temp file
  (`$TMPDIR/zerno-install-*.log`, mode `0600`). The returned error includes the
  last output lines and that path. Logs are diagnostic and ephemeral.
- Prefer `RunCmd` with argv for anything containing user data or config values.
  Use `RunShell` only for fixed scripts.

## Paths and Assets

- Use `internal/paths` for home, config, repo, and ISO paths. Do not hardcode
  user or install paths.
- Add assets under `assets/`; restore them with `assets.Restore`,
  `assets.RestoreTemplate`, or `assets.RestoreDir`. Templates receive
  `*config.Config`.
- System utilities live in `assets/files/*.py` (Python stdlib only) and are
  installed extensionless by `installUtils()`. Desktop scripts go through
  `swayConfigs()`.

## Boot

- systemd-boot + Unified Kernel Images only. UEFI is required; MBR/BIOS is not
  supported.
- ESP layout: `/efi/EFI/systemd/` for the boot manager and
  `/efi/EFI/Linux/arch-linux*.efi` for UKIs. `/boot` holds kernel build inputs,
  not bootloader files.
- `bootstrap` writes `/etc/kernel/cmdline`. UKIs are always generated through
  mkinitcpio - never raw `ukify`, which bypasses signing hooks.
- mkinitcpio hooks:
  `HOOKS=(base systemd autodetect microcode modconf kms keyboard sd-vconsole block sd-encrypt filesystems fsck)`
  Keep this in sync with upstream's systemd + encrypted-root example.
- Two UKIs are installed: stable and LTS. `sync` preserves/upgrades both.
- Secure Boot is opt-in (`SecureBoot`, default false). When enabled, `bootstrap`
  installs/signs sbctl material and `sync` keeps every EFI binary signed. All
  activation/enrollment is manual; see the README's Secure Boot section.

## Network and DNS

- Stack: iwd (WiFi) -> systemd-networkd (DHCP) -> systemd-resolved (DNS).
- iwd owns WiFi profiles in `/var/lib/iwd/`; never hand-write a `.psk` file.
  Connect with `iwctl ... station <dev> connect <ssid>`.
- Skip connecting when a default route already exists. When offline, forget a
  stale profile, connect, and wait for the route; failure is a hard error.
- Start iwd; never restart it during `sync` (restarting can drop a working
  link). Per-link network overrides belong in `.network.d/` drop-ins, not in
  files that `sync` rewrites.
- DNS pinning: a nonempty `DnsServers` writes a resolved drop-in with
  `DNS=...` and `Domains=~.`; an empty list removes it. Do not edit the
  generated `.network` files for DNS overrides.

## Desktop

- Sway/waybar configs and the `waybar-nav.py` daemon live in `assets/conf/`.
  Colors are literal hex values duplicated across sway, waybar, and nav files;
  keep them in sync manually.
- Neovim config is embedded from `assets/nvim/` and deployed by `sync`.
  See `vim.md` and `vim-cheatsheet.md`.
- Audio uses pipewire/wireplumber/rtkit. rtkit is D-Bus activated: do not
  enable or start `rtkit-daemon.service`; leave it disabled. Idle audio
  suspension is a known WirePlumber default, not a bug to fix casually.

## Development

```bash
./build.sh               # fmt, vet, test, build, install to /usr/local/bin/zerno
./build.sh --no-install  # fmt, vet, test, build only (./zerno in repo root)
```

- `build.sh` always runs fmt + vet + tests; there are no other subcommands.
- Run `go test ./...` while iterating. Integration tests use real files in temp
  dirs; set `HOME`/`TMPDIR` when a test needs isolation.
- No external Go dependencies, no Makefile, no full-screen TUI. Prefer stdlib
  and simple line-oriented prompts.
- Do not add a general command-recorder test seam without discussing the design
  first; existing argv helpers are tested directly.

## Design Decisions

- Reliability over convenience: fail loudly at sync time rather than silently
  delaying failure.
- Prefer the simplest predictable implementation over clever shortcuts.
- Keep `zerno` self-contained; the repo is only needed for `build-iso`.
- Assets are embedded; the binary lives in the repo root.
- systemd-boot over GRUB; MBR/BIOS is intentionally unsupported.
- Keep a single active `linux.preset` and, when Secure Boot is enabled, keep
  every EFI binary signed.
