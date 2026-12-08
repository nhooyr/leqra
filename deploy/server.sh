#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

go run ./src -check-assets

build_dir=$(mktemp -d "${TMPDIR:-/tmp}/leqra-deploy.XXXXXX")
trap 'rm -rf "$build_dir"' 0
trap 'exit 1' HUP INT TERM

# Expand the deployment template into a private environment file.
deploy_env=$(sed '/^[[:space:]]*[#;]/d' ./deploy/leqra.env)
(
	umask 077
	env -i -S "$deploy_env" >"$build_dir/leqra.env"
)
if grep -qx 'LEQRA_SMTP_PASSWORD=' "$build_dir/leqra.env"; then
	printf '%s\n' 'Set LEQRA_SMTP_PASSWORD before deploying.' >&2
	exit 1
fi

GOOS=linux GOARCH=amd64 go build -trimpath -o "$build_dir/leqra" ./src

ssh leqra sh -s <<'EOF'
set -eu
if ! command -v rsync >/dev/null; then
	sudo apt-get update
	sudo apt-get install -y rsync
fi
if ! getent passwd leqra >/dev/null; then
	sudo useradd --system --user-group --home /opt/leqra --shell /usr/sbin/nologin leqra
fi
sudo mkdir -p /opt/leqra /etc/leqra /var/lib/leqra
sudo chown leqra:leqra /opt/leqra /var/lib/leqra
EOF

rsync --rsync-path='sudo rsync' -avz --progress "$build_dir/leqra" leqra:/opt/leqra/leqra-server
rsync --rsync-path='sudo rsync' -avz --progress ./deploy/leqra.service leqra:/etc/systemd/system/leqra.service
rsync --rsync-path='sudo rsync' -avz --progress "$build_dir/leqra.env" leqra:/etc/leqra/leqra.env
ssh leqra sh -s <<'EOF'
set -eu
sudo chown leqra:leqra /opt/leqra/leqra-server
sudo chown root:root /etc/leqra/leqra.env
sudo systemctl daemon-reload
sudo systemctl enable leqra
sudo systemctl restart leqra
sudo systemctl status --no-pager leqra
EOF
