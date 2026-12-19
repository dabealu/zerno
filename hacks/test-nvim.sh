#!/bin/sh

# test-nvim.sh - smoke-test Zerno's Neovim config after editor or plugin updates.
#
# Run: ./hacks/test-nvim.sh
# Requires Neovim 0.13+, Go, and the plugins and gopls installed by Zerno's config.
#
# Loads assets/nvim in a temporary project and checks startup, Flash jumps,
# Go imports and formatting on save, code actions, and unsaved edits in large
# files. Prints PASS for each check and exits nonzero on the first failure.

set -e
cd "$(dirname "$0")/.."
exec nvim -l hacks/test-nvim.lua
