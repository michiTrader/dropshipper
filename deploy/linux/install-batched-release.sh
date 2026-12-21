#!/usr/bin/env bash
# Upgrade an existing connected private pilot only. No new secrets or network policies.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 3 && -f "$1" && -x "$1" && -f "$2" && -x "$2" && "$3" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || {
  echo "Uso: sudo bash $0 motor saas-auth https://dominio" >&2; exit 1;
}
motor_bin=$(realpath "$1")
auth_bin=$(realpath "$2")
origin=$3
motor=dropshipper-staging
auth=dropshipper-auth
motor_app=/opt/dropshipper-staging/motor
auth_app=/opt/dropshipper-auth/saas-auth
motor_data=/var/lib/dropshipper-staging
auth_data=/var/lib/dropshipper-auth
bridge=/etc/dropshipper/private-real-bridge.env
guard=/etc/systemd/system/dropshipper-staging.service.d/99-z-manual-connected.conf
[[ -x "$motor_app" && -x "$auth_app" && -d "$motor_data" && -d "$auth_data" && -f "$bridge" && -f "$guard" ]]
grep -Fxq 'Environment="CLOUD_MANUAL_ASSISTED=1"' "$guard"
systemctl is-active --quiet "$motor"
systemctl is-active --quiet "$auth"
exec 9>/run/dropshipper-batched-release.lock
flock -n 9
backup=$(mktemp -d /root/dropshipper-batched-release.XXXXXX)
cp -a "$motor_app" "$backup/motor"
cp -a "$auth_app" "$backup/saas-auth"
# Freeze both stores for a consistent, private, recoverable snapshot.
stopped=0
changed=0
success=0
recover() {
  rc=$?
  trap - EXIT
  if (( success == 0 && stopped == 1 )); then
    set +e
    echo "Actualización interrumpida. Restaurando binarios anteriores." >&2
    systemctl stop "$auth" "$motor"
    if (( changed == 1 )); then
      install -m 0755 "$backup/motor" "$motor_app"
      install -m 0755 "$backup/saas-auth" "$auth_app"
    fi
    systemctl start "$motor"
    systemctl start "$auth"
    echo "Respaldo privado (incluye datos previos si se completó la copia): $backup" >&2
  fi
  exit "$rc"
}
trap recover EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
stopped=1
systemctl stop "$auth" "$motor"
cp -a "$motor_data" "$backup/motor-data"
cp -a "$auth_data" "$backup/auth-data"
changed=1
install -o root -g root -m 0755 "$motor_bin" "$motor_app"
install -o root -g root -m 0755 "$auth_bin" "$auth_app"
systemctl start "$motor"
systemctl start "$auth"
for port in 18080 18081; do
  for i in {1..30}; do
    if curl --fail --silent --max-time 2 "http://127.0.0.1:$port/salud" >/dev/null; then break; fi
    sleep 1
  done
  curl --fail --silent --max-time 5 "http://127.0.0.1:$port/salud" >/dev/null
done
systemctl is-active --quiet "$motor"
systemctl is-active --quiet "$auth"
python3 - "$bridge" "$origin" <<'PY'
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
session=dict(headers,Cookie="ds_panel_session="+c["ds_panel_session"].value)
status,_,body=req("GET","/api/estado",session)
assert status==200 and json.loads(body).get("modo_manual_nube") is True,"protección manual no activa"
status,_,_=req("GET","/api/contactos",session)
assert status==200,"lectura autenticada de contactos no disponible"
print("Motor autenticado y modo manual verificados.")
PY
for item in "/saas/ 200" "/api/estado 401" "/auth/session 401"; do
  read -r path code <<< "$item"
  test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin$path")" = "$code"
done
success=1
echo "Actualización completada. Respaldo privado: $backup"
echo "Las conexiones externas requieren verificación desde el panel."
