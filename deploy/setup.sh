#!/usr/bin/env bash
# Install or update AP Bus Times on a fresh Ubuntu 22.04/24.04 VM (Oracle Cloud Always Free, ARM or AMD).
# First run:  curl -fsSL https://raw.githubusercontent.com/notashock/project-bustrack/main/deploy/setup.sh | bash
# Update:     bash ~/project-bustrack/deploy/setup.sh
# Optional:   DOMAIN=bus.example.com bash setup.sh   (default: <ip>.sslip.io, HTTPS without buying a domain)
set -euo pipefail
# Everything below is one { } block: bash reads it whole before running, so under `curl | bash`
# no command can swallow the rest of the script from stdin.
{
REPO=${REPO:-https://github.com/notashock/project-bustrack.git}
DIR=${DIR:-$HOME/project-bustrack}

echo "== Docker"
if ! command -v docker >/dev/null; then
  curl -fsSL https://get.docker.com | sudo sh
  sudo usermod -aG docker "$USER" # lets you run docker without sudo after you log in again
fi

if [ "$(awk '/MemTotal/ {print $2}' /proc/meminfo)" -lt 2000000 ] && ! swapon --show | grep -q .; then
  echo "== Swap: under 2 GB RAM (free AMD micro VM), adding 2 GB so the build fits"
  sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
  echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab >/dev/null
fi

echo "== Firewall: open 80 and 443 (Oracle's Ubuntu image rejects everything but SSH)"
for p in 80 443; do
  sudo iptables -C INPUT -p tcp --dport "$p" -j ACCEPT 2>/dev/null || sudo iptables -I INPUT 1 -p tcp --dport "$p" -j ACCEPT
done
sudo iptables -C INPUT -p udp --dport 443 -j ACCEPT 2>/dev/null || sudo iptables -I INPUT 1 -p udp --dport 443 -j ACCEPT
if command -v netfilter-persistent >/dev/null; then sudo netfilter-persistent save; fi

echo "== Code"
if [ -d "$DIR/.git" ]; then git -C "$DIR" pull --ff-only; else git clone "$REPO" "$DIR"; fi
cd "$DIR/backend"

if [ ! -f .env ]; then
  echo "== Secrets (backend/.env, written once; back it up)"
  domain=${DOMAIN:-$(curl -fsS https://api.ipify.org | tr . -).sslip.io}
  (umask 077; cat > .env <<EOF
DOMAIN=$domain
POSTGRES_PASSWORD=$(openssl rand -hex 24)
TOKEN_SECRET=$(openssl rand -hex 32)
EOF
  )
fi
. ./.env

C="sudo docker compose -f docker-compose.yml -f ../deploy/docker-compose.prod.yml"
echo "== Build and start"
$C up -d --build --wait
echo "== Timetable"
$C run --rm -T api import /data/gtfs/gtfs.zip
$C run --rm -T api export

echo "== Nightly database backup (03:00 IST, keeps 7 days in ~/backups)"
mkdir -p "$HOME/backups"
( crontab -l 2>/dev/null | grep -v '# bustrack-backup' || true
  echo "30 21 * * * cd $DIR/backend && $C exec -T db pg_dump -U bus -Fc bus > \$HOME/backups/bus-\$(date +\%a).dump # bustrack-backup"
) | crontab -

echo "== Check"
for i in $(seq 30); do curl -fsS -o /dev/null "https://$DOMAIN/healthz" && break; sleep 2; done
curl -fsS "https://$DOMAIN/v1/stats" && echo
echo "Live at https://$DOMAIN"
}
