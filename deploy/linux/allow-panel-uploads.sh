#!/usr/bin/env bash
# Let the panel upload product photos and videos through nginx.
#
# The panel's server block caps every request body at 64 KB on purpose, so an
# upload never reached the Motor and the browser showed "Error 413". Only the
# location that serves the panel and the API is raised; every other route keeps
# its limit, and the WhatsApp webhook keeps its own 16 MB.
set -euo pipefail
umask 077
fail() { echo "No se cambió nada: $1" >&2; exit 1; }
[[ "$(id -u)" == 0 ]] || fail "ejecuta este script con sudo"
conf=/etc/nginx/conf.d/dropshipper.conf
service=nginx
limit=25m
[[ -f "$conf" && ! -L "$conf" ]] || fail "no existe $conf"
[[ "$(stat -c %u "$conf")" == 0 ]] || fail "$conf no pertenece a root"
systemctl is-active --quiet "$service" || fail "nginx no está activo"
domain=$(sed -n 's/^[[:space:]]*server_name[[:space:]]\+\([^;]*\);.*/\1/p' "$conf" | head -n 1)
addr=$(sed -n 's/^[[:space:]]*listen[[:space:]]\+\([0-9.]*\):18082;.*/\1/p' "$conf" | head -n 1)
[[ "$domain" =~ ^[A-Za-z0-9.-]+$ ]] || fail "no se encontró el dominio del panel en $conf"
[[ "$addr" =~ ^[0-9.]+$ ]] || fail "no se encontró la dirección de escucha en $conf"
grep -Fq 'location ~ ^/($|api/|media/|fonts/' "$conf" || fail "$conf no tiene el bloque que atiende el panel"
exec 9>/run/dropshipper-batched-release.lock
flock -n 9 || fail "hay otra instalación en curso (/run/dropshipper-batched-release.lock)"
nginx -t
backup=$(mktemp -d /root/dropshipper-panel-uploads.XXXXXX)
cp -a "$conf" "$backup/dropshipper.conf"
changed=0
success=0
rollback() {
  rc=$?
  trap - EXIT
  if (( success == 0 && changed == 1 )); then
    set +e
    echo "No se completó el ajuste. Restaurando la configuración anterior." >&2
    cp -a "$backup/dropshipper.conf" "$conf"
    nginx -t && systemctl reload "$service"
    echo "Respaldo privado: $backup" >&2
  fi
  exit "$rc"
}
trap rollback EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

status=$(python3 - "$conf" "$backup/candidate.conf" "$limit" <<'PY'
import re, sys
from pathlib import Path

src, dest, limit = sys.argv[1], sys.argv[2], sys.argv[3]
s = Path(src).read_text()

# The location that serves the panel and the API: uploads go to /api/...
anchor = re.compile(r"(?m)^([ \t]*)location[ \t]+~[ \t]+\^/\(\$\|api/\|media/\|fonts/\|[^\n]*\)[ \t]*\{[ \t]*$")
found = anchor.findall(s)
if len(found) != 1:
    raise SystemExit("No se encontró exactamente un bloque de panel en la configuración; no se cambió nada.")
m = anchor.search(s)
indent = m.group(1)
rest = s[m.end():]
close = re.search(r"(?m)^" + re.escape(indent) + r"\}[ \t]*$", rest)
block = rest[:close.start()] if close else rest

def size(parts):
    unit = {"": 1, "k": 1024, "m": 1024 ** 2, "g": 1024 ** 3}[parts[1].lower()]
    return int(parts[0]) * unit

wanted = size(re.match(r"([0-9]+)([kmg]?)", limit).groups())
current = re.search(r"client_max_body_size[ \t]+([0-9]+)([kmg]?);", block)
if current and size(current.groups()) >= wanted:
    print("ya")
elif current:
    out = s[:m.end() + current.start()] + "client_max_body_size " + limit + ";" + s[m.end() + current.end():]
    Path(dest).write_text(out)
    print("nuevo")
else:
    out = s[:m.end()] + "\n" + indent + "    client_max_body_size " + limit + ";" + s[m.end():]
    Path(dest).write_text(out)
    print("nuevo")
PY
)
if [[ "$status" == "ya" ]]; then
  echo "El panel ya permite subir archivos de hasta $limit. No se cambió nada."
  exit 0
fi
changed=1
cat "$backup/candidate.conf" > "$conf"
nginx -t
systemctl reload "$service"

# A 3 MB body must now reach the Motor, which answers 401 or 403 without a
# session. HTTP 413 would mean nginx still refuses it.
head -c 3000000 /dev/urandom > "$backup/grande.bin"
code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 25 -X POST \
  -H "Host: $domain" -H "X-Forwarded-Proto: https" -H "Content-Type: application/json" \
  --data-binary @"$backup/grande.bin" "http://$addr:18082/api/materiales-producto/PRUEBA")
if [[ "$code" == 413 ]]; then
  rm -f "$backup/grande.bin"
  echo "La subida sigue rechazada por tamaño (HTTP $code)." >&2
  exit 1
fi
# The public address may add its own proxy. It is only reported: this server
# is already fixed, and the owner decides what to do about the other one.
public=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 25 -X POST -H "Content-Type: application/json" \
  --data-binary @"$backup/grande.bin" "https://$domain/api/materiales-producto/PRUEBA" 2>/dev/null || echo 000)
rm -f "$backup/grande.bin"
systemctl is-active --quiet "$service"
success=1
echo "El panel ya puede subir fotos y videos de hasta $limit (HTTP $code en la prueba de este servidor)."
if [[ "$public" == 413 ]]; then
  echo "Aviso: desde el dominio público un archivo de 3 MB todavía se rechaza (HTTP 413). Dímelo para revisar el proxy externo."
else
  echo "Comprobado también desde el dominio público (HTTP $public)."
fi
echo "Las demás rutas siguen con su límite y el webhook de WhatsApp conserva sus 16 MB."
echo "Respaldo privado: $backup"
