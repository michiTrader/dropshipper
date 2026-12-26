#!/usr/bin/env bash
# Connect the existing single-owner Motor in manual-assisted mode.
# No account service, nginx rule, saved credentials or database rows are changed.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 2 && -x "$1" && "$2" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || {
 echo "Uso: sudo bash $0 /ruta/motor https://dominio"; exit 1;
}
bin=$1 origin=$2
service=dropshipper-staging
app=/opt/dropshipper-staging/motor
data=/var/lib/dropshipper-staging
envfile=/etc/dropshipper/private-real-bridge.env
drop=/etc/systemd/system/dropshipper-staging.service.d/99-z-manual-connected.conf
[[ -f "$envfile" && -f "$data/dropshipper.db" && -x "$app" && ! -e "$drop" && ! -L "$drop" ]]
systemctl is-active --quiet "$service"
# This is a real-business deployment. Fail rather than override previously
# enabled automation/tunneling silently. Read only booleans; no keys printed.
python3 - "$data/dropshipper.db" <<'PY'
import sqlite3,json,sys
with sqlite3.connect("file:"+sys.argv[1]+"?mode=ro",uri=True) as c:
    rows=dict(c.execute("SELECT key,value FROM settings WHERE key IN ('negocio','ngrok')"))
    n=json.loads(rows["negocio"])
    ngrok=json.loads(rows.get("ngrok","{}"))
if n.get("autonomia",{}).get("auto_aprobar_pedidos") or n.get("conversacion",{}).get("seguimiento_activo") or ngrok.get("activo"):
    raise SystemExit("Antes de conectar, desactiva aprobación automática, seguimiento y túnel ngrok en el panel.")
print("Configuración inicial manual verificada.")
PY
backup=$(mktemp -d /root/dropshipper-connected-pilot.XXXXXX)
cp -a "$app" "$backup/motor"
stopped=0 changed=0
rollback(){
 rc=$?
 if (( rc != 0 && stopped == 1 )); then
  set +e; trap - EXIT
  echo "No se completó el modo conectado. Restaurando el Motor anterior." >&2
  systemctl stop "$service"
  if (( changed == 1 )); then
   rm -f "$drop"
   cp -a "$backup/motor" "$app"
   systemctl daemon-reload
  fi
  systemctl start "$service"
  echo "Respaldo privado: $backup"
  exit "$rc"
 fi
}
trap rollback EXIT
stopped=1
systemctl stop "$service"
cp -a "$data" "$backup/motor-data"
changed=1
install -o root -g root -m 0755 "$bin" "$app"
install -d -m 0755 "$(dirname "$drop")"
cat > "$drop" <<'CONF'
[Service]
Environment="CLOUD_MANUAL_ASSISTED=1"
# Permit public outbound addresses only. The listener remains bound to loopback.
# This is defense in depth, not a replacement for per-business OS isolation.
IPAddressDeny=
IPAddressAllow=
IPAddressDeny=10.0.0.0/8 100.64.0.0/10 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 fc00::/7 fe80::/10
IPAddressAllow=localhost
CONF
systemctl daemon-reload
systemctl start "$service"
for i in {1..20}; do
 if curl -fsS --max-time 2 http://127.0.0.1:18080/salud >/dev/null 2>&1; then break; fi
 sleep 1
done
systemctl is-active --quiet "$service"
# Verify the running authenticated API reports the runtime safety guard.
python3 - "$envfile" "$origin" <<'PY'
import json,http.client,sys,urllib.parse
from http.cookies import SimpleCookie
env=dict(line.strip().split("=",1) for line in open(sys.argv[1]) if "=" in line)
origin=sys.argv[2]
headers={"Host":urllib.parse.urlsplit(origin).netloc,"X-Forwarded-Proto":"https","Origin":origin}
def req(method,path,h):
    c=http.client.HTTPConnection("127.0.0.1",18080,timeout=10)
    try:
        c.request(method,path,headers=h)
        r=c.getresponse()
        return r.status,r.getheader("Set-Cookie",""),r.read()
    finally:
        c.close()
status,cookie,_=req("POST","/api/acceso/desde-saas",dict(headers,**{"X-Dropshipper-Private-Bridge":env["DS_PRIVATE_BRIDGE_KEY"]}))
assert status==200,"sesión del Motor no disponible"
c=SimpleCookie();c.load(cookie)
status,_,body=req("GET","/api/estado",dict(headers,Cookie="ds_panel_session="+c["ds_panel_session"].value))
assert status==200 and json.loads(body).get("modo_manual_nube") is True,"protección manual no activa"
print("Modo manual asistido confirmado en el Motor real.")
PY
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/api/estado")" = 401
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/saas/")" = 200
systemctl is-active "$service"
systemctl show "$service" -p IPAddressAllow -p IPAddressDeny
trap - EXIT
echo "Conexiones externas preparadas. Verifica WhatsApp e IA en Conexiones del Motor; ninguna credencial fue cargada por este instalador."
echo "Respaldo privado: $backup"
