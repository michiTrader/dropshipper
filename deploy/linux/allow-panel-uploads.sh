#!/usr/bin/env bash
# Let the panel upload product photos and videos through nginx.
#
# The panel's server block caps every request body at 64 KB, and nginx applies
# that cap before it routes the request, so an upload never reached the Motor
# and the browser showed "Error 413". The server cap becomes 25 MB and every
# route that does not upload files keeps its own 64 KB, so the protection stays
# where it matters; the WhatsApp webhook keeps its own 16 MB.
set -euo pipefail
umask 077
fail() { echo "No se cambió nada: $1" >&2; exit 1; }
[[ "$(id -u)" == 0 ]] || fail "ejecuta este script con sudo"
conf=/etc/nginx/conf.d/dropshipper.conf
service=nginx
panel_limit=25m
tight_limit=64k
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

status=$(python3 - "$conf" "$backup/candidate.conf" "$panel_limit" "$tight_limit" <<'PY'
import re, sys
from pathlib import Path

src, dest, panel_limit, tight_limit = sys.argv[1:5]
s = Path(src).read_text()

opening = re.compile(r"(?m)^([ \t]*)location[ \t]+([^\n{]*)\{[ \t]*$")
webhook = re.compile(r"^=\s+/webhook/whatsapp$")
panel = re.compile(r"^~\s+\^/\(\$\|api/\|media/\|fonts/")
size_line = re.compile(r"(?m)^([ \t]*)client_max_body_size[ \t]+[^;]+;[ \t]*$")

def retune(text, limit):
    return size_line.sub(lambda m: m.group(1) + "client_max_body_size " + limit + ";", text, count=1)

blocks = []
for m in opening.finditer(s):
    indent = m.group(1)
    close = re.search(r"(?m)^" + re.escape(indent) + r"\}[ \t]*$", s[m.end():])
    if not close:
        raise SystemExit("No se pudo delimitar un bloque location; no se cambió nada.")
    blocks.append((m.start(), m.end(), m.end() + close.end(), m.group(2).strip(), indent))

out, pos, server_rewritten = [], 0, 0
for start, body_start, end, header, indent in blocks:
    segment = s[pos:start]
    if size_line.search(segment):
        segment = retune(segment, panel_limit)
        server_rewritten += 1
    out.append(segment)
    head, body = s[start:body_start], s[body_start:end]
    if webhook.match(header):
        pass                      # the WhatsApp webhook keeps its own 16 MB
    else:
        limit = panel_limit if panel.match(header) else tight_limit
        if size_line.search(body):
            body = retune(body, limit)
        else:
            body = body[:1] + indent + "    client_max_body_size " + limit + ";\n" + body[1:]
    out.append(head + body)
    pos = end
tail = s[pos:]
if size_line.search(tail):
    tail = retune(tail, panel_limit)
    server_rewritten += 1
out.append(tail)
if server_rewritten != 1:
    raise SystemExit("No se encontró exactamente un límite de servidor; no se cambió nada.")

new = "".join(out)
if new == s:
    print("ya")
else:
    Path(dest).write_text(new)
    print("nuevo")
PY
)
if [[ "$status" == "ya" ]]; then
  echo "El panel ya permite subir archivos de hasta $panel_limit. No se cambió nada."
  exit 0
fi
changed=1
cat "$backup/candidate.conf" > "$conf"
nginx -t
systemctl reload "$service"

# A 3 MB body must now pass nginx and reach the access rules, which answer 403
# from this machine. HTTP 413 would mean nginx still refuses it.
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
# Every route that does not upload files must still carry its own limit.
[[ "$(grep -c "client_max_body_size $tight_limit;" "$conf")" -ge 5 ]] || {
  echo "Las rutas sin subida perdieron su límite de $tight_limit." >&2
  exit 1
}
grep -Fq 'client_max_body_size 16m;' "$conf" || {
  echo "El webhook de WhatsApp perdió su límite de 16 MB." >&2
  exit 1
}
systemctl is-active --quiet "$service"
success=1
echo "El panel ya puede subir fotos y videos de hasta $panel_limit (HTTP $code en la prueba de este servidor)."
if [[ "$public" == 413 ]]; then
  echo "Aviso: desde el dominio público un archivo de 3 MB todavía se rechaza (HTTP 413). Dímelo para revisar el proxy externo."
else
  echo "Comprobado también desde el dominio público (HTTP $public)."
fi
echo "Las demás rutas siguen con $tight_limit y el webhook de WhatsApp conserva sus 16 MB."
echo "Respaldo privado: $backup"
