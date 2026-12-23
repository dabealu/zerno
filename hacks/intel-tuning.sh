#!/bin/sh

# intel-tuning.sh - opt-in Intel-only WiFi/BT and split-lock kernel tweaks.
#
# Zerno used to deploy these hardware-specific overrides during sync (iwlwifi
# unconditionally, splitlock on GenuineIntel CPUs). They were moved out of the
# core install into this hack so normal installs stay vendor-neutral.
#
# Installs:
#   /etc/modprobe.d/iwlwifi.conf
#     iwlwifi power_save=0: less WiFi latency and fewer BT coexistence issues,
#     at the cost of slightly higher idle power draw.
#     iwlmvm power_scheme=1: Intel "Active" mode for BT coexistence.
#   /etc/sysctl.d/30-splitlock.conf
#     kernel.split_lock_mitigate=0: removes the kernel's split-lock stall
#     (helps some Proton/Wine games); detection warnings are still printed.
#
# USAGE (run on Intel hardware):
#   sudo ./hacks/intel-tuning.sh            install both overrides
#   sudo ./hacks/intel-tuning.sh --remove   remove both overrides
#   ./hacks/intel-tuning.sh --show          show installed files and live sysctl
#
# Reboot after install/remove to apply/clear the WiFi module options. The
# split-lock sysctl is also applied immediately (1 is the kernel default).

set -eu

iwl_conf=/etc/modprobe.d/iwlwifi.conf
sysctl_conf=/etc/sysctl.d/30-splitlock.conf

usage() {
    echo "usage: $0 [--remove | --show]" >&2
    exit 1
}

show() {
    for f in "$iwl_conf" "$sysctl_conf"; do
        if [ -f "$f" ]; then
            echo "installed: $f"
        else
            echo "absent:    $f"
        fi
    done
    printf 'kernel.split_lock_mitigate = '
    cat /proc/sys/kernel/split_lock_mitigate 2>/dev/null || echo "(unavailable)"
}

[ "$#" -le 1 ] || usage
case "${1:-}" in
    --show)
        show
        exit 0
        ;;
    "") ;;
    --remove) ;;
    *) usage ;;
esac

if [ "$(id -u)" -ne 0 ]; then
    echo "run as root (sudo $0 $*)" >&2
    exit 1
fi

if [ "${1:-}" = "--remove" ]; then
    rm -f "$iwl_conf" "$sysctl_conf"
    sysctl -w kernel.split_lock_mitigate=1 >/dev/null 2>&1 || true
    echo "removed: $iwl_conf $sysctl_conf"
    echo "reboot to clear the current iwlwifi/iwlmvm module options"
    exit 0
fi

mkdir -p /etc/modprobe.d /etc/sysctl.d

cat >"$iwl_conf" <<'EOF'
# WiFi power management for Intel wireless cards
#
# power_save=0: Disables WiFi radio sleep between beacons (802.11 Dynamic Power Save).
#   Eliminates latency spikes caused by radio wake cycles.
#   Trade-off: slightly higher power draw during light use.
#
# power_scheme=1: "Active" mode for iwlmvm driver (Intel-recommended for BT coexistence).
#   Prevents aggressive power saving that can interfere with Bluetooth audio on
#   combo WiFi/BT chips. Default (2=Balanced) may cause A2DP drops on some hardware.
options iwlwifi power_save=0
options iwlmvm power_scheme=1
EOF

cat >"$sysctl_conf" <<'EOF'
# soften the intel split-lock penalty: since kernel 5.19 the kernel stalls
# processes taking split locks, which cripples some proton/wine games.
# detection warnings are kept, only the stall is removed.
# installed by hacks/intel-tuning.sh; useful on GenuineIntel CPUs only.
kernel.split_lock_mitigate = 0
EOF

sysctl -w kernel.split_lock_mitigate=0 >/dev/null 2>&1 || true
echo "installed: $iwl_conf $sysctl_conf"
echo "reboot for the iwlwifi/iwlmvm options to take effect (sysctl applied now)"
