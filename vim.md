# Neovim Config

Neovim 0.13+ configuration targeting Go, Terraform, Bash and YAML.

## Installation

Dependencies:
```sh
# node required for bash and yaml LSPs, node depends on simdjson
pacman -S --needed neovim ripgrep fd fzf nodejs simdjson ttf-jetbrains-mono-nerd
```

For a first install from the repository root:
```sh
mkdir -p ~/.config
cp -r assets/nvim ~/.config/nvim
```

Upgrading an existing setup to 0.13? Run `:packupdate dropbar.nvim flash.nvim`
and restart Neovim. Dropbar versions before 14.3.0 can stop startup with
`Invalid 'event': 'BufModifiedSet'`. Older Flash revisions fail on the first
search character with `search_match_lines: symbol not found`. Updating the
plugins fixes both errors.

## Architecture

```
nvim/
  init.lua                  ← entry point
  lua/config/
    options.lua             ← editor settings (numbers, whitespace, clipboard, etc.)
    keymaps.lua             ← all keybindings (non-plugin)
    autocmds.lua            ← auto-commands (format on save, session, etc.)
  lua/plugins/
    snacks.lua              ← fuzzy finder, file explorer, project switcher
    lsp.lua                 ← LSP setup, Mason, autocompletion
    git.lua                 ← git gutter signs, blame, hunk operations
    oil.lua                 ← buffer-based file explorer
    surround.lua            ← add/change/delete surrounding chars
    scrollbar.lua           ← scrollbar with git/diagnostic markers
    dropbar.lua             ← breadcrumb navigation bar
    lualine.lua             ← statusline (branch, diagnostics, LSP, mode)
    flash.lua               ← labelled jumps and Treesitter selections
    markdown.lua            ← Markdown rendering and preview
    ui.lua                  ← which-key, colorscheme
    auto-layout.lua         ← automatic keyboard layout switching via swaymsg
    treesitter.lua          ← treesitter parser config and highlights
    vim.lua                 ← vim reflection commands (health, mason, etc.)
```

### Plugin Manager: vim.pack (native)

Plugins are declared in `init.lua` with `vim.pack.add()`. Run `:packupdate` to
review updates, then `:restart` to reload the config and restore the session.

### Plugins

| Plugin | What | Why |
|--------|------|-----|
| [snacks.nvim](https://github.com/folke/snacks.nvim) | Picker, explorer, projects, notifications | Replaces telescope + nvim-tree + project.nvim in one package |
| [nvim-lspconfig](https://github.com/neovim/nvim-lspconfig) | LSP server configs | Provides config files consumed by native `vim.lsp.config()` |
| [mason.nvim](https://github.com/mason-org/mason.nvim) | LSP server installer | Auto-installs gopls, terraform-ls, etc. |
| [mason-lspconfig](https://github.com/mason-org/mason-lspconfig.nvim) | Mason <-> lspconfig bridge | Auto-enables servers installed by Mason |
| [blink.cmp](https://github.com/saghen/blink.cmp) | Autocompletion | Automatic LSP completion with current-buffer fallback |
| [which-key.nvim](https://github.com/folke/which-key.nvim) | Keybinding popup | Press Space and wait — shows all available keys |
| [gitsigns.nvim](https://github.com/lewis6991/gitsigns.nvim) | Git gutter + blame | Shows added/modified/deleted lines, inline blame |
| [oil.nvim](https://github.com/stevearc/oil.nvim) | File manager as buffer | Edit filesystem like text: rename, delete, create files |
| [nvim-surround](https://github.com/kylechui/nvim-surround) | Surround operations | Add/change/delete quotes, brackets, tags (`ys`, `cs`, `ds`) |
| [nvim-scrollbar](https://github.com/petertriho/nvim-scrollbar) | Scrollbar with markers | Shows git changes and diagnostics in scrollbar |
| [dropbar.nvim](https://github.com/Bekaboo/dropbar.nvim) | Breadcrumb bar | File path + code structure navigation at top of window |
| [nvim-web-devicons](https://github.com/nvim-tree/nvim-web-devicons) | Filetype icons | Icons for file explorers, pickers, which-key |
| [lualine.nvim](https://github.com/nvim-lualine/lualine.nvim) | Statusline | Lightweight, themed statusline with mode/branch/etc |
| [nightfox.nvim](https://github.com/EdenEast/nightfox.nvim) | Colorscheme | Carbonfox dark theme |
| [nvim-treesitter](https://github.com/nvim-treesitter/nvim-treesitter) | Treesitter | Enhanced syntax highlighting and text objects |
| [flash.nvim](https://github.com/folke/flash.nvim) | Navigation | Labelled jumps and Treesitter selections |
| [render-markdown.nvim](https://github.com/MeanderingProgrammer/render-markdown.nvim) | Markdown | Inline rendering and side preview |

### LSP Servers (auto-installed by Mason)

| Server | Language |
|--------|----------|
| gopls | Go |
| terraform-ls | Terraform / HCL |
| bash-language-server | Bash |
| yaml-language-server | YAML |
| json-language-server | JSON |
| lua-language-server | Lua |
| pyright | Python |
| taplo | TOML |
| marksman | Markdown |

## Keybindings

Leader key is **Space**.
See [vim-cheatsheet.md](vim-cheatsheet.md) for the full keybinding reference.

### Most Important

| Key | Action |
|-----|--------|
| `<Space>ff` | Find file (fuzzy) |
| `<Space>fg` | Grep across project |
| `<Space>f.` | Resume the last picker |
| `<Space>fu` | Browse undo history with diff previews |
| `<Space>fq` | Search the quickfix list |
| `<Space>fk` | Search global and current-buffer keybindings |
| `<Space>fb` | Switch between open files (buffers) |
| `<Space>e` | Toggle file explorer sidebar |
| `-` | Open directory browser (oil.nvim) |
| `<Space>p` | Switch project (scans ~/src/) |
| `gd` | Go to definition |
| `grr` | Find references |
| `gri` | Find implementations |
| `K` | Hover documentation |
| `<Space>ln` / `grn` | Rename symbol |
| `<Space>la` | Code action |
| `<Space>ld` / `<Space>lb` | Search all diagnostics / current buffer diagnostics |
| `<Space>ls` / `<Space>lw` | Search document / workspace symbols |
| `<Space>ll` | Search LSP locations and incoming/outgoing calls |
| `<Space>tH` | Toggle inlay hints for this buffer when supported by the language server |
| `<Space>fT` | Search the project for TODO, FIXME, HACK, NOTE, BUG and WARN markers followed by a colon |

Snacks pickers replace the Trouble panels. Use `<Space>ld` and `<Space>ls`
instead of `<Space>lD` and `<Space>lS`.

### Project sessions

Start `nvim` without file arguments to restore the current directory's buffers
and splits and save them on exit. Opening a file directly (e.g. `nvim README.md`)
skips both steps, so a quick edit won't replace your saved layout.

### Large files

Snacks enters big-file mode for files over 5 MiB or with an average line
length over 5,000 bytes. It skips syntax highlighting, LSP, completion and
Git signs, and turns off wrapping and automatic folding. `<Space>vB` restores
normal filetype handling for this buffer without discarding unsaved edits.

### Completion

Completion appears automatically as you type, or on an LSP trigger such as `.`. Words from the current buffer are used only when the LSP returns nothing.

| Key | Action |
|-----|--------|
| `Up` / `Down` | Select previous / next suggestion |
| `Tab` | Accept selected suggestion |
| `C-e` | Dismiss suggestions and remain in insert mode |
| `Esc` | Dismiss suggestions and leave insert mode |
| `Enter` | Insert a newline normally |

## Plugin Administration

### How vim.pack works

Each entry has a `src` (GitHub URL) and an optional `version` range. Neovim
prompts to install missing plugins. `zerno sync` replaces the config directory,
including the generated lockfile. On the next launch, `vim.pack` rebuilds the
lockfile from installed revisions. A one-time "Repaired corrupted lock data"
message is expected. Use `:packupdate` to fetch newer revisions within the
configured ranges.

### Key paths

| What | Path |
|------|------|
| Plugin declarations | `~/.config/nvim/init.lua` |
| Plugin files on disk | `~/.local/share/nvim/site/pack/core/opt/<plugin-name>/` |
| Local lockfile (generated on install/update) | `~/.config/nvim/nvim-pack-lock.json` |
| Mason LSP servers | `~/.local/share/nvim/mason/` |

### Update all plugins

Inside nvim:
```vim
:packupdate
```
This fetches new commits, shows a changelog.
The local lockfile is automatically updated with new commit hashes.

Use `:packupdate!` to skip review and update all plugins immediately. If a
plugin error blocks startup after a Neovim upgrade, press Enter and run
`:packupdate!`, then `:restart` (or from a shell:
`nvim --headless "+packupdate!" +qa`).

### Update a single plugin

```vim
:packupdate snacks.nvim
```
Pass the plugin **name** (not URL).

### Add a new plugin

1. Add an entry to `vim.pack.add({...})` in `init.lua`:
   ```lua
   { src = "https://github.com/author/plugin.nvim", version = vim.version.range("~1") },
   ```
2. Create a config file in `lua/plugins/` (or add to an existing one)
3. Add `require("plugins.newplugin")` at the bottom of `init.lua`
4. Restart nvim — it will prompt to install the new plugin

### Remove a plugin

1. Remove the entry from `vim.pack.add({...})` in `init.lua`
2. Remove the corresponding `require()` line
3. Delete or clean up the config file in `lua/plugins/`
4. Restart Neovim, then remove the inactive plugin from disk and the lockfile:
   ```vim
   :packdel plugin-name
   ```

### Nuclear reset (reinstall everything)

If plugins get into a broken state:
```bash
# Remove all plugins from disk
rm -rf ~/.local/share/nvim/site/pack/core/opt/*

# Remove lockfile (forces fresh version resolution)
rm -f ~/.config/nvim/nvim-pack-lock.json

# Restart nvim — will prompt to reinstall everything
nvim
```

### LSP server management (Mason)

Mason manages LSP servers separately from vim.pack.

```vim
:Mason              " Open Mason UI
```

Inside the Mason UI:
- `i` — install a server (cursor on the server name)
- `u` — update a server
- `U` — update all servers
- `X` — uninstall a server

LSP servers live in `~/.local/share/nvim/mason/`. To nuke and reinstall:
```bash
rm -rf ~/.local/share/nvim/mason/
```
Then restart nvim — Mason will reinstall `ensure_installed` servers automatically.

## Smoke test

After upgrading Neovim or plugins, run `./hacks/test-nvim.sh` from
the repo root. It loads `assets/nvim` with your installed plugins and `gopls`,
edits a temporary project and exits nonzero on failure. Run the regular config
once first so plugin and language server installation can finish.

## Troubleshooting

```vim
:checkhealth           " General health check
:checkhealth vim.lsp   " LSP status
:checkhealth vim.pack  " Plugin status
:Mason                 " LSP server status
:messages              " Recent messages/errors
```

If LSP isn't working for a file:
1. Check the server is installed: `:Mason`
2. Check it's running: `:lua vim.print(vim.lsp.get_clients())`
3. Check for errors: `:LspLog`

### Clipboard

`opt.clipboard = "unnamedplus"` requires a system clipboard provider,
install `wl-clipboard` (`pacman -S wl-clipboard`)

### Terminal keycodes

iTerm2 translates `Ctrl+Left/Right` into `<M-b>`/`<M-f>` (readline sequences).
Alacritty sends actual `<C-Left>`/`<C-Right>`.
Both are mapped in `keymaps.lua` — no switching needed.

## Notes

### Registers: Multiple Clipboards

Vim has 26+ named registers (a-z) plus special ones. Think of them as labeled
slots you can yank/delete into and paste from independently.

**Using named registers** — prefix any yank/delete/paste with `"X` (quote + letter):

| Command | What it does |
|---------|-------------|
| `"ayy` | Yank line into register `a` |
| `"ap` | Paste from register `a` |
| `"bdiw` | Delete word into register `b` |
| `:reg` | Show all register contents |

**Special registers worth knowing:**

| Register | Contents | Use case |
|----------|----------|----------|
| `"` | Default (last yank or delete) | Normal `p` uses this |
| `0` | Last **yank only** (ignores deletes) | `"0p` after accidental `dd` overwrites clipboard |
| `+` | System clipboard | Linked via `unnamedplus` — same as Cmd+C/V |
| `_` | Black hole (discards) | `"_d` = true delete without touching clipboard |
| `/` | Last search pattern | |
| `.` | Last inserted text | |

**The "0 trick**: When you yank something, then delete other text (which overwrites
the default register), `"0p` still has your original yank. This is an alternative
to the visual-paste-without-yanking approach.

**In insert mode**: `Ctrl+r` then a register letter pastes from that register
without leaving insert mode. E.g. `Ctrl+r 0` pastes last yank, `Ctrl+r +`
pastes system clipboard.

**When to use named registers**: Rarely needed in practice. The main scenario is
collecting multiple things to paste later (e.g. `"a` gets a function name, `"b`
gets a URL, then paste each where needed). Most daily work uses just the default
register + the `"0` trick.

### Surround: Add/Change/Delete Surrounding Chars

Three operations, all from normal mode:

| Command | Before | After |
|---------|--------|-------|
| `ys iw "` | `hello` | `"hello"` |
| `ys iw }` | `hello` | `{hello}` |
| `cs " '` | `"hello"` | `'hello'` |
| `cs ( [` | `(hello)` | `[hello]` |
| `ds "` | `"hello"` | `hello` |
| `ds (` | `(hello)` | `hello` |

Pattern: **ys** (add) + text object + delimiter, **cs** (change) + old + new, **ds** (delete) + delimiter.

In visual mode: select text, then `S` + delimiter wraps selection.

Useful for Go/Terraform: `ysiw"` to quote a word, `cs"` + `` ` `` to switch quote style,
`ds{` to unwrap a block.

## Buffers & Windows

### The Three Concepts

#### Buffer = an open file

Defaults:
```
:ls              Show all open buffers
:b <name>        Switch to buffer by partial name (Tab to autocomplete)
:bd              Close (delete) current buffer
```

Config:
- `<leader>fb` opens a fuzzy-searchable list of all buffers (your "tab switcher")
- `<leader>bp` / `<leader>bn` cycles through buffers (like Ctrl+Tab in VSCode)
- `<leader>bd` closes the current buffer

#### Window = a visible area showing a buffer

A window is a viewport into a buffer.
```
<C-w>v           Split vertically (side by side)
<C-w>s           Split horizontally (stacked)
<C-w>h/j/k/l    Move between windows
<C-w>q           Close current window
```

`Ctrl+h/j/k/l` moves between windows (no need for `<C-w>` prefix).

#### Tab = a layout of windows

It's a separate workspace layout — a collection of windows.
`:tabnew` creates a new tab page, `gt`/`gT` switches between them.

### Daily Workflow

#### Open a file
- `<leader>ff` — fuzzy find by filename
- `<leader>e` — sidebar file explorer
- `-` — oil.nvim, navigate directories as editable buffers

#### Switch to another open file
- `<leader>fb` — fuzzy search open buffers
- `<leader>bp` / `<leader>bn` — cycle through buffers in order

#### See two files side by side
- Open first file, then `<C-w>v` to split, then `<leader>ff` to open second file
- Or: `<leader>e`, navigate to second file, press `<C-v>` to open in vertical split

#### Browse/manage files (Oil.nvim)
- `-` — opens the parent directory of the current file as an editable buffer
- `Enter` on a file — opens it
- `-` again — goes up one more directory
- `/pattern` — search for a filename (normal vim search works here)
- Rename: edit the filename text, then `:w` to apply
- Delete: `dd` on a file line, then `:w` to apply
- Create: `o` to add a new line, type the filename, then `:w`
- `q` — close oil

#### Close a file
- `<leader>bd` — close the buffer

#### See openened files
- `<leader>fb` — shows all buffers with fuzzy search
- `:ls` — shows all buffers in a list

### Scrolling (No Trackpad Swipe)

Neovim doesn't use trackpad scrolling.

| Key | What it does | Think of it as... |
|-----|-------------|-------------------|
| `Ctrl+d` | Half page down | Your scroll-down gesture |
| `Ctrl+u` | Half page up | Your scroll-up gesture |
| `Ctrl+f` | Full page down | Fast scan forward |
| `Ctrl+b` | Full page up | Fast scan backward |
| `{` / `}` | Jump between code blocks | Skip to next function/section |
| `gg` / `G` | Top / bottom of file | Instant jump to extremes |
| `zz` | Center current line | Re-orient after jumping |
