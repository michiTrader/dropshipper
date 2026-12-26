#!/usr/bin/env bash
# Test and prepare the auth-only update. One sudo invocation; no Motor restart.
set -euo pipefail
umask 077
[[ "$#" == 0 && "$(id -u)" != 0 ]] || { echo "Ejecuta como usuario normal: bash $0" >&2; exit 1; }
command -v go >/dev/null
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
out=$(mktemp -d "$root/.google-release.XXXXXX")
cd "$root/motor"
DS_REQUIRE_UNIX_SOCKET=1 go test ./internal/tenancy ./internal/saasauth ./internal/realworker ./internal/motorpreview ./cmd/saas-auth -count=1
CGO_ENABLED=0 go build -trimpath -o "$out/saas-auth" ./cmd/saas-auth
cd "$root"
python3 deploy/linux/test_private_google_config.py
echo "Binario de acceso preparado. El Motor original no se reiniciará."
sudo bash deploy/linux/configure-private-google.sh --install-binary "$out/saas-auth"
