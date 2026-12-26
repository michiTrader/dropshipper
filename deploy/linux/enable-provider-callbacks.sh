#!/usr/bin/env bash
# Publish only the two OAuth return routes on the existing private gateway.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 0 ]] || { echo "Uso: sudo bash $0" >&2; exit 1; }
conf=/etc/nginx/conf.d/dropshipper.conf
domain=dropshipperexamplecom.dbm.shared-servers.com
[[ -f "$conf" && ! -L "$conf" && "$(stat -c %u "$conf")" == 0 ]]
systemctl is-active --quiet nginx
systemctl is-active --quiet dropshipper-staging
systemctl is-active --quiet dropshipper-auth
exec 9>/run/dropshipper-batched-release.lock
flock -n 9
nginx -t
# A cookie-free request must reach the actual Motor but not authorize it.
for path in /dropi/callback /dropkiller/callback; do
  code=$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' -H "Host: $domain" -H 'X-Forwarded-Proto: https' "http://127.0.0.1:18080$path")
  [[ "$code" == 401 ]] || { echo "Motor: $path devolvió $code; no se modifica Nginx." >&2; exit 1; }
done
backup=$(mktemp -d /root/dropshipper-callbacks.XXXXXX)
cp -a "$conf" "$backup/dropshipper.conf"
changed=0
success=0
cleanup() {
  local rc=$?
  trap - EXIT
  if (( changed && ! success )); then
    cp -a "$backup/dropshipper.conf" "$conf"
    nginx -t && systemctl reload nginx || echo "Revisar Nginx; respaldo: $backup" >&2
    echo "Se restauró la configuración anterior: $backup" >&2
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Build the candidate separately. Refuse a different or ambiguous virtual host.
python3 - "$conf" "$backup/candidate.conf" "$domain" <<'PY'
from pathlib import Path
import re, sys
src, dest, domain = sys.argv[1:]
s = Path(src).read_text()
anchor = re.compile(r"(?m)^([ \t]*server_name[ \t]+" + re.escape(domain) + r"[ \t]*;[ \t]*)$")
if len(anchor.findall(s)) != 1 or not re.search(r"(?m)^\s*listen\s+192\.168\.122\.31:18082\s*;", s):
    raise SystemExit("Configuración distinta a la esperada: no se modifica Nginx.")
routes = ("/dropi/callback", "/dropkiller/callback")
present = [bool(re.search(r"(?m)^\s*location\s+=\s+" + re.escape(route) + r"\s*\{", s)) for route in routes]
if any(present):
    raise SystemExit("Ya existe una ruta de retorno explícita; revisar antes de modificar Nginx.")
blocks = []
for route in routes:
    blocks.append(f"""
    location = {route} {{
        allow 192.168.122.1;
        deny all;
        if ($http_x_forwarded_proto != "https") {{ return 403; }}
        if ($host != "{domain}") {{ return 403; }}
        limit_except GET {{ deny all; }}
        access_log off;
        proxy_set_header Host {domain};
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Dropshipper-Private-Bridge "";
        proxy_set_header Authorization "";
        proxy_pass http://127.0.0.1:18080;
    }}
""")
result = anchor.sub(lambda m: m.group(1) + "\n" + "".join(blocks), s, count=1)
Path(dest).write_text(result)
PY
changed=1
cat "$backup/candidate.conf" > "$conf"
nginx -t
systemctl reload nginx
# Verify the public return URLs require an authenticated Dropshia session.
for pair in '/dropi/callback 401' '/dropkiller/callback 401' '/api/estado 401' '/saas/ 200'; do
  read -r path expected <<< "$pair"
  code=$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "https://$domain$path")
  echo "$path: HTTP $code (esperado $expected)"
  [[ "$code" == "$expected" ]]
done
success=1
echo "Rutas de retorno habilitadas. Vuelve a iniciar la autorización desde Dropshia."
echo "Respaldo privado: $backup"
