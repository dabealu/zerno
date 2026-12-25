# Steam

## Installation

Enable in `~/.zerno/parameters.json`:
```json
...
  "Steam": true
...
```
Then run `sudo zerno sync` (or set `Steam` to true with `zerno config` and save).

GPU vendor is auto-detected from sysfs (AMD `0x1002`, Intel `0x8086`; discrete
AMD preferred over Intel iGPU). NVIDIA is not supported yet — see [NVIDIA](#nvidia-manual-setup) below.

This enables multilib and installs Steam, gamescope, MangoHud and the matching Vulkan driver:

| GPU | Packages |
|-----|----------|
| Intel | `vulkan-intel lib32-vulkan-intel` |
| AMD | `vulkan-radeon lib32-vulkan-radeon` |

All modes also install: `ttf-liberation vulkan-tools lib32-mesa lib32-libpulse mangohud steam gamescope ntsync-autoload`

> The `lib32-*` Vulkan driver must match your GPU vendor. If pacman prompts for a 32-bit Vulkan driver, do NOT pick `lib32-nvidia-utils` on Intel/AMD.

> Multilib is still required even though Steam is now 64-bit: the Steam runtime,
> many games, and 32-bit drivers depend on it (Arch issue #34).

### System tweaks

Some Proton games need increased `vm.max_map_count`:
```sh
sudo sysctl -w vm.max_map_count=2147483642
```
Make it permanent: `sudo tee /etc/sysctl.d/80-game-compat.conf <<< "vm.max_map_count=2147483642"`

### NTSync

`ntsync-autoload` is installed with Steam and loads the kernel NTSync module at
boot for Windows synchronization primitives in Wine/Proton. After a reboot,
verify the device exists:
```sh
ls -l /dev/ntsync
```

## Proton

Proton (Steam Play) lets you run Windows games on Linux. It's built into Steam.

- Enable in Steam: *Settings → Compatibility → Enable Steam Play*
- "Proton Experimental" is the default since 2024
- Check game compatibility at [Protondb](https://www.protondb.com/)
- To force Proton for a specific game: right-click → *Properties → Compatibility → Force the use of a specific Steam Play compatibility tool*

Proton includes DXVK (DirectX 9/10/11 → Vulkan) and VKD3D-Proton (DirectX 12 → Vulkan), which is why a working Vulkan driver is essential.

## Optimizations

`gamescope` and `mangohud` are installed automatically when Steam is enabled.
`lib32-mangohud` is optional for overlays in 32-bit games:
`sudo pacman -S lib32-mangohud`.

### GameMode (optional)

GameMode is not installed automatically. It switches CPU/GPU to performance
mode on demand:
```sh
sudo pacman -S gamemode lib32-gamemode
sudo usermod -aG gamemode "$USER"   # log out and back in
gamemoded -t
```
Launch games with `gamemoderun %command%` in Steam launch options. Results are
mixed: some games benefit, while others see no change or worse performance, so
test with and without it.

Example Steam launch options:
```sh
gamemoderun gamescope -w 1280 -h 720 -W 1920 -H 1080 -F fsr -- %command%
# gamescope + mangohud with early FPS limiter and disabled vsync (1 to disable)
MANGOHUD_CONFIG="fps_limit=60,fps_limit_method=early,vsync=1" mangohud gamescope -f -w 1920 -h 1080 -W 2560 -H 1440 -- %command%
```

> Warning: in testing, `gamescope --mangoapp` with `-r` did not reliably limit
> FPS. Use MangoHud's `fps_limit` instead (see the tested example above).

- `gamemoderun` — sets CPU governor to performance, raises GPU power state, bumps IO/nice priority
- `gamescope` — sandboxed compositor, decouples game rendering from your desktop compositor
- `-w 1280 -h 720` — game renders internally at 720p (saves GPU)
- `-W 1920 -H 1080` — output scaled up to your display resolution
- `-F fsr` — AMD FidelityFX Super Resolution for the upscaling
- `-- %command%` — separator; everything after is the actual game command

### TTY gaming (no DE / parallel Sway)

Gamescope can run directly from a TTY without any desktop compositor:

```sh
# Switch to a free TTY (Ctrl+Alt+F3), login, run:
gamescope --backend drm -f -- steam -gamepadui
```

This bypasses Sway/DE entirely for minimal latency. You can also run Sway on
TTY1 and Gamescope on TTY3 — switch between them with Ctrl+Alt+F1/F3.

For other TTYs to work, enable getty on them first:

```sh
sudo systemctl enable getty@tty{2..6}.service
```

Switch between TTYs with `Ctrl+Alt+F<N>` or programmatically with:

```sh
sudo chvt 3   # same as Ctrl+Alt+F3
```

## VRR

Variable refresh rate (FreeSync/adaptive sync) is disabled by default in Sway.
Enable it per output in the Sway config:
```
output <output> adaptive_sync on
```
Or test at runtime with `swaymsg output <output> adaptive_sync on`.

## NVIDIA (manual setup)

NVIDIA is not auto-installed. Manual steps for Turing or newer
(GTX 16xx / RTX 20xx+); pre-Turing cards need legacy `nvidia-dkms` instead of
`nvidia-open-dkms`:

```sh
sudo pacman -S linux-headers nvidia-open-dkms nvidia-utils lib32-nvidia-utils
```

**Initramfs trap:** zerno's mkinitcpio HOOKS include `kms`, which bundles
nouveau into the initramfs/UKI. After installing the proprietary driver,
nouveau claims the card first and graphics break. Fix:

1. remove `kms` from the `HOOKS=(...)` line in `/etc/mkinitcpio.conf`
2. blacklist nouveau:
   ```sh
   echo 'blacklist nouveau' | sudo tee /etc/modprobe.d/nouveau.conf
   ```
3. regenerate the UKI: `sudo mkinitcpio -P`

Console falls back to simpledrm (basic resolution until Sway starts) — cosmetic only.

Optionally enable the persistence daemon (`systemctl enable --now nvidia-persistenced`)
to avoid GPU re-init latency between clients; not needed for typical desktop use.

## Links

- https://wiki.archlinux.org/title/Steam
- https://wiki.archlinux.org/title/Gamescope
- https://www.protondb.com/
