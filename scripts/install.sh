#!/usr/bin/env sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
BIN_DEST="${BIN_DEST:-/usr/local/bin/tr-lcd}"
BIN_DIR=$(dirname -- "$BIN_DEST")
RULE_PATH="/etc/udev/rules.d/60-thermalright-lcd.rules"
SYSUSERS_PATH="/etc/sysusers.d/thermalright-lcd.conf"
TARGET_USER="${SUDO_USER:-$(id -un)}"

TMP_BIN=$(mktemp /tmp/tr-lcd.XXXXXX)
trap 'rm -f "$TMP_BIN"' EXIT INT TERM

echo "Building tr-lcd binary..."
(cd "$REPO_ROOT" && go build -o "$TMP_BIN" ./cmd/tr-lcd)

echo "Installing binary to $BIN_DEST..."
echo "Enter your password so sudo can install the binary and udev permissions for the Thermalright LCD device."
sudo -v

sudo mkdir -p "$BIN_DIR"
sudo install -m 0755 "$TMP_BIN" "$BIN_DEST"

echo "Creating dedicated 'powercap' group..."
sudo mkdir -p /etc/sysusers.d
printf 'g powercap - -\n' | sudo tee "$SYSUSERS_PATH" >/dev/null
sudo systemd-sysusers "$SYSUSERS_PATH"

if [ -n "$TARGET_USER" ] && [ "$TARGET_USER" != "root" ]; then
  echo "Adding $TARGET_USER to the 'powercap' group..."
  sudo usermod -aG powercap "$TARGET_USER"
fi

echo "Installing least-privilege udev rules to $RULE_PATH..."
sudo tee "$RULE_PATH" >/dev/null <<'EOF'
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="0416", ATTRS{idProduct}=="8001", TAG+="uaccess"
SUBSYSTEM=="powercap", KERNEL=="intel-rapl:*", ACTION=="add|change", TEST=="energy_uj", RUN+="/usr/bin/chgrp powercap /sys%p/energy_uj", RUN+="/usr/bin/chmod 0440 /sys%p/energy_uj"
EOF
sudo chmod 0644 "$RULE_PATH"

echo "Reloading udev rules..."
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=hidraw --action=add
sudo udevadm trigger --subsystem-match=powercap --action=add
sudo udevadm settle || sleep 0.5

echo "Done. Log out and back in once for the 'powercap' group membership to apply."
