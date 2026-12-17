#!/usr/bin/env bash
# One-time setup of the private pilot. Never pass the access key in argv.
set -euo pipefail
set +x
if [[ "$(id -u)" != 0 || ! -t 1 || $# != 1 ]]; then
  echo "Ejecuta como administrador en una terminal privada: sudo bash $0 https://dominio" >&2
  exit 1
fi
origin=$1
if [[ ! "$origin" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]]; then
  echo "Origen HTTPS inválido" >&2; exit 1
fi
dir=/etc/dropshipper
dest=$dir/auth.env
if [[ -e "$dest" || -L "$dest" ]]; then
  echo "auth.env ya existe; no se sobrescribirá. Revisa la configuración de forma privada." >&2; exit 1
fi
if [[ ! -d "$dir" ]]; then install -d -m 0755 "$dir"; fi
umask 077
key=$(openssl rand -hex 32)
[[ "$key" =~ ^[0-9a-f]{64}$ ]] || exit 1
digest=$(printf '%s' "$key" | sha256sum | cut -d' ' -f1)
tmp=$(mktemp "$dir/.auth-pilot.XXXXXXXX")
trap 'rm -f -- "$tmp"; unset key digest' EXIT
printf 'SAAS_PUBLIC_ORIGIN=%s\nSAAS_PILOT_KEY_SHA256=%s\n' "$origin" "$digest" > "$tmp"
chmod 0600 "$tmp"
ln -- "$tmp" "$dest" # atomic, fails if configuration already exists
printf '\nConfiguración creada. Guarda esta clave en un gestor de contraseñas.\nNo la envíes por chat ni compartas capturas de esta pantalla.\n\n%s\n\n' "$key"
