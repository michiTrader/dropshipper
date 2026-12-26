#!/usr/bin/env bash
# Let the panel upload product photos and videos through nginx.
#
# A 1 KB request reached the access rules while a 3 MB one was refused with
# HTTP 413, so nginx reads a body cap before it routes the request. The cap is
# raised in the server block, in the panel's own route and, only when nothing
# else declares one, in the http context; every route that does not upload
# files keeps 64 KB and the WhatsApp webhook keeps its 16 MB.
#
# Earlier runs raised the cap correctly and still reported 413: the probe ran
# right after the reload, while the workers being replaced were still
# answering with the previous limits. The probe now waits for those workers to
# disappear and repeats itself before it gives up.
set -euo pipefail
umask 077
fail() { echo "No se cambió nada: $1" >&2; exit 1; }
[[ "$(id -u)" == 0 ]] || fail "ejecuta este script con sudo"
conf=/etc/nginx/conf.d/dropshipper.conf
body_conf=/etc/nginx/conf.d/zz-dropshipper-body-size.conf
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

status=$(python3 - "$conf" "$backup/candidate.conf" "$panel_limit" "$tight_limit" <<'PY'
import re, sys
from pathlib import Path

src, dest, panel_limit, tight_limit = sys.argv[1:5]
lines = Path(src).read_text().split("\n")

size_re = re.compile(r"^([ \t]*)client_max_body_size[ \t]+[^;]+;[ \t]*$")
loc_re = re.compile(r"^([ \t]*)location[ \t]+([^\n{]*?)[ \t]*\{[ \t]*$")
panel_re = re.compile(r"^~\s+\^/\(\$\|api/\|media/\|fonts/")
webhook_re = re.compile(r"^=\s+/webhook/whatsapp$")


def delta(line):
    """Net braces on a line, ignoring quoted strings and # comments."""
    d, quote, i = 0, None, 0
    while i < len(line):
        c = line[i]
        if quote:
            if c == "\\":
                i += 2
                continue
            if c == quote:
                quote = None
        elif c in "\"'":
            quote = c
        elif c == "#":
            break
        elif c == "{":
            d += 1
        elif c == "}":
            d -= 1
        i += 1
    return d


depth, stack, where, locations = 0, [], {}, []
for idx, line in enumerate(lines):
    start = depth
    enclosing = next((e["header"] for e in reversed(stack) if e["kind"] == "location"), None)
    if size_re.match(line):
        where[idx] = (start, enclosing)
        for e in stack:
            if e["kind"] == "location":
                e["has"] = True
    lm = loc_re.match(line)
    d = delta(line)
    if d > 0:
        if lm:
            entry = {"kind": "location", "header": lm.group(2).strip(), "open": idx,
                     "indent": lm.group(1), "has": False}
            stack.append(entry)
            locations.append(entry)
            d -= 1
        for _ in range(d):
            stack.append({"kind": "other", "header": "", "open": idx, "indent": "", "has": False})
    elif d < 0:
        for _ in range(-d):
            if stack:
                stack.pop()
    depth = start + delta(line)

server_level = [i for i, (d, enc) in where.items() if enc is None and d == 1]
panels = [e for e in locations if panel_re.match(e["header"])]
if len(server_level) != 1:
    raise SystemExit("No se encontró exactamente un límite en el bloque del servidor; no se cambió nada.")
if len(panels) != 1:
    raise SystemExit("No se encontró exactamente un bloque de panel; no se cambió nada.")

out = list(lines)
for idx, (d, enc) in where.items():
    indent = size_re.match(lines[idx]).group(1)
    if enc is None and d == 1:
        out[idx] = indent + "client_max_body_size " + panel_limit + ";"
    elif enc is not None and webhook_re.match(enc):
        continue
    elif enc is not None and panel_re.match(enc):
        out[idx] = indent + "client_max_body_size " + panel_limit + ";"
    elif enc is not None:
        out[idx] = indent + "client_max_body_size " + tight_limit + ";"

inserts = []
for e in locations:
    if webhook_re.match(e["header"]):
        continue
    limit = panel_limit if panel_re.match(e["header"]) else tight_limit
    if not e["has"]:
        inserts.append((e["open"] + 1, e["indent"] + "    client_max_body_size " + limit + ";"))
for at, text in sorted(inserts, reverse=True):
    out.insert(at, text)

new = "\n".join(out)
if new == "\n".join(lines):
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

# The http context is only touched when no other file declares a cap there, so
# nginx never sees the same directive twice.
conf_count=$(grep -c "client_max_body_size" "$conf" || true)
dump_count=$(nginx -T 2>/dev/null | grep -c "client_max_body_size" || true)
if [[ "$dump_count" -le "$conf_count" ]]; then
  cat > "$body_conf" <<EOF
# Dropshipper: nginx reads this cap before it routes a request, so uploads of
# product photos and videos were refused with HTTP 413. The panel routes keep
# their own limits in dropshipper.conf.
client_max_body_size $panel_limit;
EOF
  chmod 0644 "$body_conf"
else
  echo "Aviso: ya hay límites declarados fuera del panel; no se agrega el límite general." >&2
fi
nginx -t
old_workers=$(pgrep -f 'nginx: worker process' | sort -u | tr '\n' ' ' || true)
systemctl reload "$service"
# A reload is asynchronous: the workers being replaced keep answering until
# they finish, so the probe has to wait for them or it measures the old limits.
for _ in $(seq 1 40); do
  sleep 0.5
  pending=0
  for pid in $old_workers; do
    kill -0 "$pid" 2>/dev/null && pending=1
  done
  (( pending == 0 )) && break
done

# A 3 MB body must now pass nginx and reach the access rules, which answer 403
# from this machine. HTTP 413 would mean nginx still refuses it.
head -c 3000000 /dev/urandom > "$backup/grande.bin"
code=000
for _ in 1 2 3; do
  code=$(curl -sS -o /dev/null -D "$backup/headers.txt" -w '%{http_code}' --max-time 25 -X POST \
    -H "Host: $domain" -H "X-Forwarded-Proto: https" -H "Content-Type: application/json" \
    --data-binary @"$backup/grande.bin" "http://$addr:18082/api/materiales-producto/PRUEBA" || echo 000)
  [[ "$code" == 413 || "$code" == 000 ]] || break
  sleep 2
done
if [[ "$code" == 413 || "$code" == 000 ]]; then
  rm -f "$backup/grande.bin"
  echo "La subida sigue sin pasar (HTTP $code)." >&2
  echo "Procesos de nginx en este momento:" >&2
  ps -eo pid,lstart,cmd | grep -E "[n]ginx" >&2 || true
  echo "Rutas y límites que nginx tiene en su configuración:" >&2
  nginx -T 2>/dev/null | grep -E "^# configuration file|client_max_body_size|listen|server_name|location" >&2 || true
  echo "Encabezados de la respuesta rechazada:" >&2
  cat "$backup/headers.txt" >&2 || true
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
[[ "$(grep -c "client_max_body_size $tight_limit;" "$conf")" -ge 5 ]] || {
  echo "Las rutas sin subida perdieron su límite de $tight_limit." >&2
  exit 1
}
grep -Eq "^[[:space:]]{4}client_max_body_size[[:space:]]+$panel_limit;" "$conf" || {
  echo "El bloque del servidor no quedó en $panel_limit." >&2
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
