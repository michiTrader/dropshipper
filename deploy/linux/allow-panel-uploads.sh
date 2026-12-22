#!/usr/bin/env bash
# Let the panel upload product photos and videos through nginx.
#
# nginx reads the body cap of the http context before it routes a request, so
# a larger limit in the server or in one route changed nothing: a 3 MB upload
# was refused with HTTP 413 while a 1 KB request reached the access rules. The
# cap is raised where nginx reads it, and the panel's own route allows the
# upload; every other route keeps the server's 64 KB and the WhatsApp webhook
# keeps its 16 MB.
set -euo pipefail
umask 077
fail() { echo "No se cambió nada: $1" >&2; exit 1; }
[[ "$(id -u)" == 0 ]] || fail "ejecuta este script con sudo"
conf=/etc/nginx/conf.d/dropshipper.conf
body_conf=/etc/nginx/conf.d/zz-dropshipper-body-size.conf
service=nginx
panel_limit=25m
[[ -f "$conf" && ! -L "$conf" ]] || fail "no existe $conf"
[[ "$(stat -c %u "$conf")" == 0 ]] || fail "$conf no pertenece a root"
systemctl is-active --quiet "$service" || fail "nginx no está activo"
domain=$(sed -n 's/^[[:space:]]*server_name[[:space:]]\+\([^;]*\);.*/\1/p' "$conf" | head -n 1)
addr=$(sed -n 's/^[[:space:]]*listen[[:space:]]\+\([0-9.]*\):18082;.*/\1/p' "$conf" | head -n 1)
[[ "$domain" =~ ^[A-Za-z0-9.-]+$ ]] || fail "no se encontró el dominio del panel en $conf"
[[ "$addr" =~ ^[0-9.]+$ ]] || fail "no se encontró la dirección de escucha en $conf"
grep -Fq 'location ~ ^/($|api/|media/|fonts/' "$conf" || fail "$conf no tiene el bloque que atiende el panel"
# The cap must come from a file nginx includes inside the http context.
nginx -T 2>/dev/null | grep -Eq 'include[[:space:]]+/etc/nginx/conf\.d/\*\.conf;' ||
  fail "nginx no incluye /etc/nginx/conf.d/*.conf en el contexto http"
exec 9>/run/dropshipper-batched-release.lock
flock -n 9 || fail "hay otra instalación en curso (/run/dropshipper-batched-release.lock)"
nginx -t
backup=$(mktemp -d /root/dropshipper-panel-uploads.XXXXXX)
cp -a "$conf" "$backup/dropshipper.conf"
if [[ -f "$body_conf" ]]; then cp -a "$body_conf" "$backup/zz-dropshipper-body-size.conf"; fi
changed=0
success=0
rollback() {
  rc=$?
  trap - EXIT
  if (( success == 0 && changed == 1 )); then
    set +e
    echo "No se completó el ajuste. Restaurando la configuración anterior." >&2
    cp -a "$backup/dropshipper.conf" "$conf"
    if [[ -f "$backup/zz-dropshipper-body-size.conf" ]]; then
      cp -a "$backup/zz-dropshipper-body-size.conf" "$body_conf"
    else
      rm -f "$body_conf"
    fi
    nginx -t && systemctl reload "$service"
    echo "Respaldo privado: $backup" >&2
  fi
  exit "$rc"
}
trap rollback EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

status=$(python3 - "$conf" "$backup/candidate.conf" "$panel_limit" <<'PY'
import re, sys
from pathlib import Path

src, dest, limit = sys.argv[1], sys.argv[2], sys.argv[3]
s = Path(src).read_text()
opening = re.compile(r"(?m)^([ \t]*)location[ \t]+~\s+\^/\(\$\|api/\|media/\|fonts/\|[^\n]*\)[ \t]*\{[ \t]*$")
size_line = re.compile(r"(?m)^([ \t]*)client_max_body_size[ \t]+[^;]+;[ \t]*$")
if len(opening.findall(s)) != 1:
    raise SystemExit("No se encontró exactamente un bloque de panel; no se cambió nada.")
m = opening.search(s)
indent = m.group(1)
close = re.search(r"(?m)^" + re.escape(indent) + r"\}[ \t]*$", s[m.end():])
if not close:
    raise SystemExit("No se pudo delimitar el bloque de panel; no se cambió nada.")
head, body = s[m.start():m.end()], s[m.end():m.end() + close.end()]
if size_line.search(body):
    body = size_line.sub(lambda x: x.group(1) + "client_max_body_size " + limit + ";", body, count=1)
else:
    body = body[:1] + indent + "    client_max_body_size " + limit + ";\n" + body[1:]
new = s[:m.start()] + head + body + s[m.end() + close.end():]
if new == s:
    print("ya")
else:
    Path(dest).write_text(new)
    print("nuevo")
PY
)
body_ready=0
if [[ -f "$body_conf" ]] && grep -Fxq "client_max_body_size $panel_limit;" "$body_conf"; then body_ready=1; fi
if [[ "$status" == "ya" && "$body_ready" == 1 ]]; then
  echo "El panel ya permite subir archivos de hasta $panel_limit. No se cambió nada."
  exit 0
fi
changed=1
if [[ "$status" == "nuevo" ]]; then cat "$backup/candidate.conf" > "$conf"; fi
cat > "$body_conf" <<EOF
# Dropshipper: nginx reads this cap before it routes a request, so uploads of
# product photos and videos were refused with HTTP 413 even with a larger
# limit in the panel's own route. The panel routes keep their own limits in
# dropshipper.conf.
client_max_body_size $panel_limit;
EOF
chmod 0644 "$body_conf"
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
grep -Fq 'client_max_body_size 16m;' "$conf" || {
  echo "El webhook de WhatsApp perdió su límite de 16 MB." >&2
  exit 1
}
grep -Eq '^[[:space:]]*client_max_body_size[[:space:]]+64k;' "$conf" || {
  echo "El límite de 64 KB del servidor desapareció." >&2
  exit 1
}
[[ "$(nginx -T 2>/dev/null | grep -c "client_max_body_size $panel_limit;")" -ge 2 ]] || {
  echo "El límite de $panel_limit no quedó en vigor." >&2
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
echo "Las demás rutas siguen con 64 KB y el webhook de WhatsApp conserva sus 16 MB."
echo "Respaldo privado: $backup"
