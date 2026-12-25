#!/bin/bash -e
# HACK: power off the external DDC/CI monitor (display 1) via ddcutil.
# Not installed by `zerno sync`; run from the repo or copy to ~/bin.

if ! lsmod | grep -q i2c_dev; then
  echo "loading module"
  sudo modprobe i2c-dev
fi

sudo ddcutil --display 1 setvcp D6 05
