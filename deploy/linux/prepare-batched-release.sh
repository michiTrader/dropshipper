#!/usr/bin/env bash
# From a verified checkout: test and build without sudo. Install only on explicit request.
set -euo pipefail
umask 077
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
mode=${1:---build}
[[ "$mode" == --build && $# -le 1 || ( "$mode" == --install || "$mode" == --install-team ) && $# == 2 ]] || {
  echo "Uso: bash $0 [--build | --install https://dominio | --install-team https://dominio]" >&2; exit 1;
}
if (( EUID == 0 )); then echo "Ejecuta como usuario normal, no con sudo." >&2; exit 1; fi
command -v go >/dev/null
cd "$root/motor"
out=$(mktemp -d "$root/.batched-release.XXXXXX")
DS_REQUIRE_UNIX_SOCKET=1 go test ./... -count=1
CGO_ENABLED=0 go build -trimpath -o "$out/motor" ./cmd/motor
CGO_ENABLED=0 go build -trimpath -o "$out/saas-auth" ./cmd/saas-auth
CGO_ENABLED=0 go build -trimpath -o "$out/isolated-real-worker" ./cmd/isolated-real-worker
echo "Binarios preparados: $out"
echo "Worker aislado compilado; no se instala ni se activa automáticamente."
if [[ "$mode" == --install-team ]]; then
  sudo bash "$root/deploy/linux/install-batched-release.sh" "$out/motor" "$out/saas-auth" "$2" "$out/isolated-real-worker" --team
elif [[ "$mode" == --install ]]; then
  sudo bash "$root/deploy/linux/install-batched-release.sh" "$out/motor" "$out/saas-auth" "$2" "$out/isolated-real-worker"
fi
