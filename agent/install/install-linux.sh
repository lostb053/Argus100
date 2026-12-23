#!/bin/sh
# Installs argus-agent as a systemd service, or updates it. Run as root, with
# the downloaded argus-agent-linux-amd64 in the same folder:
#
#   sudo sh install-linux.sh --listen 192.168.1.10:7780
#
#   --listen ADDR:PORT  address the Argus app reaches it at; repeat for more
#   --docker            let it list Docker containers. This puts its user in the
#                       docker group, which amounts to root on this machine.
#   --remove            uninstall; keeps the config and data unless --purge
set -eu

name=argus-agent
bin=/usr/local/bin/$name
etc=/etc/$name
data=/var/lib/$name
unit=/etc/systemd/system/$name.service
sudoers=/etc/sudoers.d/$name

die() { echo "error: $*" >&2; exit 1; }

listen='' docker='' remove='' purge=''
while [ $# -gt 0 ]; do
  case $1 in
    --listen)
      case ${2-} in *[!A-Za-z0-9.:\[\]-]*|'') die "--listen needs ADDR:PORT" ;; *:*) ;; *) die "--listen needs ADDR:PORT" ;; esac
      listen="$listen $2"; shift ;;
    --docker) docker=1 ;;
    --remove) remove=1 ;;
    --purge) purge=1 ;;
    *) die "unknown option $1" ;;
  esac
  shift
done
[ "$(id -u)" = 0 ] || die "run this as root (sudo)"

if [ -n "$remove" ]; then
  systemctl disable --now $name 2>/dev/null || true
  rm -f "$unit" "$bin" "$sudoers" "$sudoers-fixes"
  systemctl daemon-reload
  if [ -n "$purge" ]; then
    rm -rf "$etc" "$data"
    userdel $name 2>/dev/null || true
    echo "Removed, with its config and data."
  else
    echo "Removed. The config in $etc and the data in $data are still there."
  fi
  exit 0
fi

src=$(dirname "$0")/argus-agent-linux-amd64
[ -f "$src" ] || die "$src is missing; download it from the release first"

id $name >/dev/null 2>&1 || useradd --system --home-dir "$data" --shell /usr/sbin/nologin $name
if [ -n "$docker" ]; then
  getent group docker >/dev/null || die "there is no docker group"
  usermod -aG docker $name
fi

# Not copied over the old one: a running program can't be written to.
install -m 0755 "$src" "$bin.new"
mv "$bin.new" "$bin"

install -d -m 0750 -g $name "$etc"
if [ ! -e "$etc/config.yaml" ]; then
  token=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  (
    umask 027
    {
      echo "listen:"
      echo "  - \"127.0.0.1:7780\"   # for managing it on this machine or through an SSH tunnel"
      for a in $listen; do echo "  - \"$a\""; done
      echo "token: \"$token\""
      echo "data_dir: $data"
      echo "hosts:"
      echo "  - name: $(hostname | tr -cd 'A-Za-z0-9.-')"
      echo "    mode: local"
      if [ -n "$docker" ]; then echo "    docker: true"; fi
    } > "$etc/config.yaml"
  )
  chgrp $name "$etc/config.yaml"
  echo "Wrote $etc/config.yaml with a new token."
elif [ -n "$listen" ]; then
  echo "Kept $etc/config.yaml: change listen there."
fi
if [ -n "$docker" ] && ! grep -q "^ *docker: true" "$etc/config.yaml"; then
  echo "To list containers, add \"docker: true\" under this host in $etc/config.yaml and restart the agent."
fi

# Drive health needs root. This allows exactly the one read-only command.
if command -v smartctl >/dev/null && command -v visudo >/dev/null; then
  tmp=$(mktemp)
  smartctl=$(command -v smartctl)
  printf '%s ALL=(root) NOPASSWD: %s ^-n standby -j -i -H -A /dev/(sd[a-z]+|nvme[0-9]+n[0-9]+)$\n' $name "$smartctl" > "$tmp"
  if ! visudo -cqf "$tmp" 2>/dev/null; then
    # sudo before 1.9.10 and sudo-rs (Ubuntu 26.04) have no patterns: name each drive.
    : > "$tmp"
    for d in /sys/block/sd* /sys/block/nvme*n*; do
      [ -e "$d" ] || continue
      printf '%s ALL=(root) NOPASSWD: %s -n standby -j -i -H -A /dev/%s\n' $name "$smartctl" "${d##*/}" >> "$tmp"
    done
    echo "This sudo has no patterns, so drive health covers the drives present now. Run this again after adding one."
  fi
  if visudo -cqf "$tmp"; then
    install -m 0440 "$tmp" "$sudoers"
  else
    echo "sudo refused the rule, so drive health is left out."
  fi
  rm -f "$tmp"
else
  echo "Install smartmontools and sudo, then run this again, to see drive health."
fi

# Options that imply NoNewPrivileges would break sudo smartctl, so only these.
cat > "$unit" <<UNIT
[Unit]
Description=Argus Agent: host health and service uptime
Documentation=https://github.com/lostb053/Argus100
Wants=network-online.target
After=network-online.target docker.service
# An address in listen may appear late, such as WireGuard's: keep trying.
StartLimitIntervalSec=0

[Service]
ExecStart=$bin -config $etc/config.yaml
User=$name
StateDirectory=$name
StateDirectoryMode=0700
UMask=0077
Restart=always
RestartSec=10
ProtectSystem=full
ProtectHome=read-only
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --quiet $name
systemctl restart $name
sleep 2
systemctl is-active --quiet $name || die "it did not start; see: journalctl -u $name"
echo "Running. The token is in $etc/config.yaml. Logs: journalctl -u $name"
if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "^Status: active"; then
  echo "ufw is on. Let the devices that need it in, for example:"
  echo "  ufw allow from 192.168.1.0/24 to any port 7780 proto tcp   # with your own network"
fi
