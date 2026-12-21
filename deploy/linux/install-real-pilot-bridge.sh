#!/usr/bin/env bash
# Connect exactly one existing private-pilot business to the already restored
# Motor. No external network permissions or integration credentials change.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 4 ]] || {
 echo "Uso: sudo bash $0 /ruta/saas-auth /ruta/motor https://dominio 'negocio exacto'"; exit 1;
}
auth=$1 motor=$2 origin=$3 name=$4
[[ -x "$auth" && -x "$motor" && "$origin" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]]
areg=/var/lib/dropshipper-auth
mdata=/var/lib/dropshipper-staging
abin=/opt/dropshipper-auth/saas-auth
mbin=/opt/dropshipper-staging/motor
envfile=/etc/dropshipper/private-real-bridge.env
adrop=/etc/systemd/system/dropshipper-auth.service.d/99-real-pilot.conf
mdrop=/etc/systemd/system/dropshipper-staging.service.d/99-real-pilot.conf
for f in "$envfile" "$adrop" "$mdrop"; do
 [[ ! -e "$f" && ! -L "$f" ]] || { echo "El enlace ya existe o requiere revisión: $f"; exit 1; }
done
[[ -f "$areg/registry.db" && -f "$mdata/dropshipper.db" && -x "$abin" && -x "$mbin" ]]
systemctl is-active --quiet dropshipper-auth
systemctl is-active --quiet dropshipper-staging
# Do not infer the real business from synthetic worker bindings.
workspace=$(python3 - "$areg/registry.db" "$name" <<'PY'
import sqlite3,sys,re
with sqlite3.connect("file:"+sys.argv[1]+"?mode=ro",uri=True) as c:
    rows=c.execute("""SELECT w.id FROM workspaces w
      JOIN memberships m ON m.workspace_id=w.id
      JOIN saas_pilot_owner p ON p.user_id=m.user_id
      WHERE m.role='owner' AND w.name=?""",(sys.argv[2],)).fetchall()
if len(rows)!=1 or not re.fullmatch(r"[A-Za-z0-9_-]{43}",rows[0][0]):
    raise SystemExit("Nombre de negocio no encontrado o ambiguo; no se modificó nada.")
print(rows[0][0])
PY
)
backup=$(mktemp -d /root/dropshipper-real-pilot.XXXXXX)
cp -a "$abin" "$backup/saas-auth"
cp -a "$mbin" "$backup/motor"
stopped=0 changed=0
rollback(){
 rc=$?
 if (( rc != 0 && stopped == 1 )); then
  set +e
  trap - EXIT
  echo "No se completó el enlace: restaurando los binarios anteriores." >&2
  systemctl stop dropshipper-auth dropshipper-staging
  if (( changed == 1 )); then
   rm -f "$adrop" "$mdrop" "$envfile"
   cp -a "$backup/saas-auth" "$abin"
   cp -a "$backup/motor" "$mbin"
   systemctl daemon-reload
  fi
  # Database files are not overwritten; preserve all existing records.
  systemctl start dropshipper-staging
  systemctl start dropshipper-auth
  echo "Respaldo privado: $backup" >&2
  exit "$rc"
 fi
}
trap rollback EXIT
stopped=1
systemctl stop dropshipper-auth dropshipper-staging
cp -a "$areg" "$backup/registry-data"
cp -a "$mdata" "$backup/motor-data"
changed=1
key=$(openssl rand -hex 32)
[[ "$key" =~ ^[a-f0-9]{64}$ ]]
printf 'DS_PRIVATE_BRIDGE_KEY=%s\nSAAS_LEGACY_WORKSPACE=%s\nSAAS_SYNTHETIC_WORKSPACES=\nSAAS_SYNTHETIC_AUTO=\n' "$key" "$workspace" > "$envfile"
chmod 0600 "$envfile"
unset key
for f in "$adrop" "$mdrop"; do
 install -d -m 0755 "$(dirname "$f")"
 printf '[Service]\nEnvironmentFile=%s\n' "$envfile" > "$f"
done
install -o root -g root -m 0755 "$auth" "$abin"
install -o root -g root -m 0755 "$motor" "$mbin"
systemctl daemon-reload
systemctl start dropshipper-staging
systemctl start dropshipper-auth
for port in 18080 18081; do
 for i in {1..20}; do
   if curl -fsS --max-time 2 "http://127.0.0.1:$port/salud" >/dev/null 2>&1; then break; fi
   sleep 1
 done
 curl -fsS --max-time 5 "http://127.0.0.1:$port/salud" >/dev/null
done
# Verify the full real Motor session on loopback without displaying credentials
# or customer data. A public request still needs a valid independent session.
python3 - "$envfile" "$origin" <<'PY'
import http.client,sys,urllib.parse
from http.cookies import SimpleCookie
env=dict(line.strip().split("=",1) for line in open(sys.argv[1]) if "=" in line)
origin=sys.argv[2]
headers={"Host":urllib.parse.urlsplit(origin).netloc,"X-Forwarded-Proto":"https","Origin":origin}
def request(method,path,headers):
    c=http.client.HTTPConnection("127.0.0.1",18080,timeout=10)
    try:
        c.request(method,path,headers=headers)
        r=c.getresponse()
        value=r.getheader("Set-Cookie","")
        r.read()
        return r.status,value
    finally:
        c.close()
status,_=request("POST","/api/acceso/desde-saas",headers)
assert status==404, "Unprotected bridge endpoint"
status,value=request("POST","/api/acceso/desde-saas",dict(headers,**{"X-Dropshipper-Private-Bridge":env["DS_PRIVATE_BRIDGE_KEY"]}))
assert status==200, "Private bridge unavailable"
cookie=SimpleCookie();cookie.load(value)
assert "ds_panel_session" in cookie and cookie["ds_panel_session"]["secure"] and cookie["ds_panel_session"]["httponly"]
status,_=request("GET","/api/contactos",dict(headers,Cookie="ds_panel_session="+cookie["ds_panel_session"].value))
assert status==200,"Restored Motor API unavailable"
print("Motor real: sesión y lectura de conversaciones verificadas.")
PY
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/saas/")" = 200
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/api/estado")" = 401
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/auth/session")" = 401
systemctl is-active dropshipper-auth dropshipper-staging
trap - EXIT
echo "Enlace operativo instalado para: $name"
echo "Abre $origin/saas/ y pulsa Abrir Motor real."
echo "Respaldo privado: $backup"
