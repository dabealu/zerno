#!/bin/bash
# HACK: re-enable the laptop panel and set the external DP output to its ~100 Hz mode.
# Not installed by `zerno sync`; run from the repo or copy to ~/bin.
set -e
EXT_DP=$( swaymsg --pretty -t get_outputs | awk '/Output DP/ {print $2}' | head -1 )
swaymsg -t command output eDP-1 enable
swaymsg -t command output eDP-1 scale 1.0
swaymsg -t command output "$EXT_DP" res 2560x1440@99.965Hz pos 0 0
swaymsg -t command output "$EXT_DP" scale 1.0
