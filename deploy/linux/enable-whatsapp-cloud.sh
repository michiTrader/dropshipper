#!/usr/bin/env bash
# Install the fail-closed webhook Motor and publish only the WhatsApp route.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 1 && -x "$1" ]] || { echo "Uso: sudo bash $0 motor-compilado" >&2; exit 1; }
bin=$(realpath "$1")
conf=/etc/nginx/conf.d/dropshipper.conf
domain=dropshipperexamplecom.dbm.shared-servers.com
app=/opt/dropshipper-staging/motor
svc=dropshipper-staging
[[ -f "$conf" && ! -L "$conf" && "$(stat -c %u "$conf")" == 0 && -x "$app" ]]
grep -Fxq 'DS_TEAM_ACCESS=1' /etc/dropshipper/private-real-bridge.env
grep -Eq '^Environment="CLOUD_MANUAL_ASSISTED=(0|1)"$' /etc/systemd/system/dropshipper-staging.service.d/99-z-manual-connected.conf
for unit in nginx "$svc" dropshipper-auth; do systemctl is-active --quiet "$unit"; done
exec 9>/run/dropshipper-batched-release.lock
flock -n 9
nginx -t
backup=$(mktemp -d /root/dropshipper-whatsapp.XXXXXX)
cp -a "$conf" "$backup/dropshipper.conf"
cp -a "$app" "$backup/motor"
# Refuse unexpected configuration; retain the already configured OAuth routes.
python3 - "$conf" "$backup/candidate.conf" "$domain" <<'PY'
from pathlib import Path
import re, sys
src, dest, domain = sys.argv[1:]
s = Path(src).read_text()
anchor = re.compile(r"(?m)^([ \t]*server_name[ \t]+" + re.escape(domain) + r"[ \t]*;[ \t]*)$")
if len(anchor.findall(s)) != 1 or not re.search(r"(?m)^\s*listen\s+192\.168\.122\.31:18082\s*;", s):
    raise SystemExit("Configuración distinta: no se modificó el servidor.")
if re.search(r"(?m)^\s*location\s+=\s+/webhook/whatsapp\s*\{", s):
    raise SystemExit("La ruta ya existe; revisar antes de modificar.")
block = f"""
    location = /webhook/whatsapp {{
        allow 192.168.122.1;
        deny all;
        if ($http_x_forwarded_proto != "https") {{ return 403; }}
        if ($host != "{domain}") {{ return 403; }}
        limit_except GET POST {{ deny all; }}
        client_max_body_size 16m;
        access_log off;
        proxy_set_header Host {domain};
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Dropshipper-Private-Bridge "";
        proxy_set_header Authorization "";
        proxy_pass http://127.0.0.1:18080;
    }}
"""
Path(dest).write_text(anchor.sub(lambda m: m.group(1) + "\n" + block, s, count=1))
PY
motor_changed=0
nginx_changed=0
success=0
cleanup() {
  local rc=$?
  trap - EXIT
  if (( ! success )); then
    set +e
    if (( nginx_changed )); then
      cp -a "$backup/dropshipper.conf" "$conf"
      nginx -t && systemctl reload nginx
    fi
    if (( motor_changed )); then
      systemctl stop "$svc"
      install -o root -g root -m0755 "$backup/motor" "$app"
      systemctl start "$svc"
    fi
    echo "Actualización cancelada; respaldo privado: $backup" >&2
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
motor_changed=1
systemctl stop "$svc"
install -o root -g root -m0755 "$bin" "$app"
systemctl start "$svc"
for i in {1..30}; do
  if curl -fsS --max-time 2 http://127.0.0.1:18080/salud >/dev/null; then break; fi
  sleep 1
done
curl -fsS --max-time 5 http://127.0.0.1:18080/salud >/dev/null
local_code() { curl -sS --max-time 10 -o /dev/null -w '%{http_code}' -H "Host: $domain" -H 'X-Forwarded-Proto: https' "$@"; }
[[ "$(local_code http://127.0.0.1:18080/webhook/whatsapp)" == 403 ]]
[[ "$(local_code -X POST -H 'Content-Type: application/json' --data '{}' http://127.0.0.1:18080/webhook/whatsapp)" == 401 ]]
[[ "$(local_code http://127.0.0.1:18080/api/estado)" == 401 ]]
nginx_changed=1
cat "$backup/candidate.conf" > "$conf"
nginx -t
systemctl reload nginx
for pair in '/webhook/whatsapp 403' '/dropi/callback 401' '/dropkiller/callback 401' '/api/estado 401' '/saas/ 200'; do
  read -r path expected <<< "$pair"
  code=$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "https://$domain$path")
  echo "$path: HTTP $code (esperado $expected)"
  [[ "$code" == "$expected" ]]
done
code=$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' --data '{}' "https://$domain/webhook/whatsapp")
echo "Evento sin firma: HTTP $code (esperado 401)"
[[ "$code" == 401 ]]
success=1
echo "Webhook WhatsApp habilitado. Pulsa Conectar automáticamente en Dropshia."
echo "Respaldo privado: $backup"
