#!/usr/bin/env sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
DEPLOY_DIR="$REPO_ROOT/deploy"

BIN_DEST="${BIN_DEST:-/usr/local/bin/tr-lcd}"
BIN_DIR=$(dirname -- "$BIN_DEST")
RULE_SRC="$DEPLOY_DIR/60-thermalright-lcd.rules"
RULE_DEST="/etc/udev/rules.d/60-thermalright-lcd.rules"
SERVICE_SRC="$DEPLOY_DIR/tr-lcd.service"
SERVICE_DEST="/etc/systemd/system/tr-lcd.service"
SYSUSERS_DEST="/etc/sysusers.d/thermalright-lcd.conf"
TARGET_USER="${SUDO_USER:-$(id -un)}"

if ! command -v go >/dev/null 2>&1; then
  echo "Error: 'go' not found in PATH. Run ./scripts/install.sh as your normal user (not with sudo)." >&2
  exit 1
fi

TMP_BIN=$(mktemp /tmp/tr-lcd.XXXXXX)
TMP_SERVICE=$(mktemp /tmp/tr-lcd.service.XXXXXX)

cleanup() {
  rm -f "$TMP_BIN" "$TMP_SERVICE"
}
trap cleanup EXIT
trap 'cleanup; exit 130' INT
trap 'cleanup; exit 143' TERM

echo "Building tr-lcd binary..."
(cd "$REPO_ROOT" && go build -o "$TMP_BIN" ./cmd/tr-lcd)

sed "s|^ExecStart=.*|ExecStart=$BIN_DEST|" "$SERVICE_SRC" >"$TMP_SERVICE"

echo "Installing binary, udev rules, and systemd service..."
echo "Enter your password so sudo can install tr-lcd and configure system permissions."
sudo -v

sudo mkdir -p "$BIN_DIR"
sudo install -m 0755 "$TMP_BIN" "$BIN_DEST"

echo "Creating 'tr-lcd' service user and 'powercap' group..."
sudo mkdir -p /etc/sysusers.d
sudo tee "$SYSUSERS_DEST" >/dev/null <<'EOF'
g powercap - -
u tr-lcd - "Thermalright LCD controller"
m tr-lcd powercap
EOF
sudo chmod 0644 "$SYSUSERS_DEST"
sudo systemd-sysusers "$SYSUSERS_DEST"

if [ -n "$TARGET_USER" ] && [ "$TARGET_USER" != "root" ]; then
  echo "Adding $TARGET_USER to the 'powercap' group..."
  sudo usermod -aG powercap "$TARGET_USER"
fi

echo "Installing udev rules to $RULE_DEST..."
sudo install -m 0644 "$RULE_SRC" "$RULE_DEST"

echo "Reloading udev rules..."
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=hidraw --action=add
sudo udevadm trigger --subsystem-match=powercap --action=add
sudo udevadm settle || sleep 0.5

echo "Installing and starting systemd service ($SERVICE_DEST)..."
sudo install -m 0644 "$TMP_SERVICE" "$SERVICE_DEST"
sudo systemctl daemon-reload
sudo systemctl enable tr-lcd.service
sudo systemctl restart tr-lcd.service

echo "Done! tr-lcd is enabled at boot and running now."
echo "Check status with: systemctl status tr-lcd.service"
echo "View logs with:    journalctl -u tr-lcd.service -f"
