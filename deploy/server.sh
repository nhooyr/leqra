#!/bin/sh
set -eu

usage() {
	printf 'Usage: %s [--test-email | --help | --fish-completions]\n' "${0##*/}"
	printf 'Deploy the server. Run --test-email on the server or from macOS to send a test alert using the installed service settings.\n'
}

if [ "$#" -eq 1 ]; then
	case "$1" in
	--test-email)
		set -- sudo systemd-run --wait --pipe --collect \
			--uid=leqra --gid=leqra --working-directory=/opt/leqra \
			--property=EnvironmentFile=-/etc/leqra/leqra.env \
			--property=EnvironmentFile=-/etc/leqra/alerts.env \
			/opt/leqra/leqra-server --test-email
		if [ "$(uname -s)" = Darwin ]; then
			exec ssh -t leqra "$@"
		fi
		exec "$@"
		;;
	-h | --help)
		usage
		exit 0
		;;
	--fish-completions)
		printf '%s\n' \
			"complete -c server.sh -s h -l help -d 'Show usage'" \
			"complete -c server.sh -l test-email -d 'Send a test alert from the server'" \
			"complete -c server.sh -l fish-completions -d 'Print Fish completions'"
		exit 0
		;;
	esac
fi
if [ "$#" -ne 0 ]; then
	usage >&2
	exit 1
fi

cd "$(dirname "$0")/.."

go run ./src -check-assets

build_dir=$(mktemp -d "${TMPDIR:-/tmp}/leqra-deploy.XXXXXX")
trap 'rm -rf "$build_dir"' 0
trap 'exit 1' HUP INT TERM

env -iS "$(cat ./deploy/leqra.env)" >"$build_dir/leqra.env"
chmod 600 "$build_dir/leqra.env"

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
