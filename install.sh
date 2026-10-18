#!/usr/bin/env bash
set -euo pipefail

echo "================================================="
echo " Installing Niflheimd Thermal Management Daemon"
echo "================================================="

if [ "$EUID" -ne 0 ]; then
    echo "ERROR: Please run this script as root (sudo ./install.sh)"
    exit 1
fi

echo "=> 1. Creating 'niflheim' system user and group..."
if ! getent group niflheim > /dev/null 2>&1; then
    groupadd --system niflheim
fi
if ! getent passwd niflheim > /dev/null 2>&1; then
    useradd --system --gid niflheim --no-create-home --shell /usr/sbin/nologin niflheim
fi

echo "=> 2. Configuring udev rules for IPMI (/dev/ipmi0)..."
cat <<EOF > /etc/udev/rules.d/99-niflheim-ipmi.rules
# Allow niflheim group to access IPMI character device for telemetry and fail-safe
KERNEL=="ipmi0", MODE="0660", GROUP="niflheim"
EOF
udevadm control --reload-rules
udevadm trigger

echo "=> 3. Compiling and installing the binary..."
if ! command -v go &> /dev/null; then
    echo "ERROR: Go toolchain not found. Please install Go to build the daemon."
    exit 1
fi

make build
install -m 0755 build/niflheimd /usr/local/bin/niflheimd

echo "=> 4. Setting up configuration directory (/etc/niflheimd)..."
mkdir -p /etc/niflheimd
if [ ! -f "/etc/niflheimd/config.yaml" ]; then
    if [ -f "config.yaml.example" ]; then
        install -m 0640 -o niflheim -g niflheim config.yaml.example /etc/niflheimd/config.yaml
        echo "Default config.yaml.example copied."
    else
        echo "WARNING: config.yaml.example not found, skipping config copy."
    fi
else
    echo "Configuration already exists, preserving it."
fi
chown -R niflheim:niflheim /etc/niflheimd
chmod 0750 /etc/niflheimd

echo "=> 5. Installing systemd service..."
install -m 0644 niflheimd.service /etc/systemd/system/niflheimd.service
systemctl daemon-reload

echo "================================================="
echo " Installation Complete!"
echo "================================================="
echo "- Review configuration at : /etc/niflheimd/config.yaml"
echo "- Enable at boot and start: systemctl enable --now niflheimd.service"
echo "- View logs               : journalctl -fu niflheimd.service"