#!/usr/bin/env bash
# Ubuntu 22.04 / 24.04 Cloud VM provisioning & hardening script for BlitzGate
# Usage: sudo bash deploy/setup-vm.sh

set -euo pipefail

APP_DIR="/opt/blitzgate"
DEPLOY_USER="${SUDO_USER:-$USER}"

echo "[1/5] Updating system packages..."
apt-get update -y
apt-get install -y ca-certificates curl gnupg lsb-release ufw fail2ban

echo "[2/5] Installing Docker Engine & Docker Compose plugin..."
if ! command -v docker >/dev/null 2>&1; then
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg | gpg --dearmor -o /etc/apt/keyrings/docker.gpg
  chmod a+r /etc/apt/keyrings/docker.gpg
  echo \
    "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/ubuntu \
    $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | tee /etc/apt/sources.list.d/docker.list >/dev/null
  apt-get update -y
  apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
usermod -aG docker "$DEPLOY_USER" || true
systemctl enable --now docker

echo "[3/5] Configuring UFW firewall (allow SSH 22, HTTP 80, HTTPS 443 only)..."
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp comment 'SSH'
ufw allow 80/tcp comment 'HTTP (Caddy ACME/Redirect)'
ufw allow 443/tcp comment 'HTTPS (Caddy)'
ufw allow 443/udp comment 'HTTP/3 QUIC (Caddy)'
ufw --force enable
ufw status verbose

echo "[4/5] Enabling fail2ban SSH brute-force protection..."
systemctl enable --now fail2ban

echo "[5/5] Preparing application directory at ${APP_DIR}..."
mkdir -p "${APP_DIR}/deploy" "${APP_DIR}/migrations"
chown -R "${DEPLOY_USER}:${DEPLOY_USER}" "${APP_DIR}"

cat <<EOF

Provisioning complete!
Next steps on this VM:
  1. Clone the repository into ${APP_DIR} (or let GitHub Actions sync deploy/ and migrations/).
  2. Copy deploy/.env.prod.example -> deploy/.env.prod and fill strong secrets:
       openssl rand -hex 32
  3. (If GHCR packages are private) Log in to GHCR:
       echo "<GHCR_PAT>" | docker login ghcr.io -u <GITHUB_USER> --password-stdin
  4. Start the production stack:
       cd ${APP_DIR}
       docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env.prod up -d
  5. Verify HTTPS health:
       curl -i https://<your-domain>/health
EOF
