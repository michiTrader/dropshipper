#!/usr/bin/env bash
# Upgrade an existing connected private pilot only. No new secrets or network policies.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && ( $# == 4 || ( $# == 5 && "$5" == --team ) ) && -f "$4" && -x "$4" && -f "$1" && -x "$1" && -f "$2" && -x "$2" && "$3" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || {
  echo "Uso: sudo bash $0 motor saas-auth https://dominio worker [--team]" >&2; exit 1;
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
grep -Eq '^Environment="CLOUD_MANUAL_ASSISTED=(0|1)"$' "$guard"
manual_mode=1
if grep -Fxq 'Environment="CLOUD_MANUAL_ASSISTED=0"' "$guard"; then manual_mode=0; fi
systemctl is-active --quiet "$motor"
systemctl is-active --quiet "$auth"
exec 9>/run/dropshipper-batched-release.lock
flock -n 9
# Validate disposable isolated workers before stopping either live service.
bash "$(dirname "${BASH_SOURCE[0]}")/check-isolated-workers.sh" "$(realpath "$4")"
team=0
if [[ "${5:-}" == --team ]]; then
  grep -qE '^SAAS_PILOT_GOOGLE_EMAIL=[a-z0-9.]+@gmail\.com$' /etc/dropshipper/auth.env || {
    echo "Primero habilita el acceso privado con Google." >&2; exit 1
  }
  [[ ! -L "$bridge" && "$(stat -c '%u:%a:%h' "$bridge")" == 0:600:1 ]]
  # No new authentication gate before the bootstrap Google identity has
  # actually completed OAuth at least once on this server.
  python3 - "$auth_data/registry.db" /etc/dropshipper/auth.env <<'CHECK'
import sqlite3,sys
from contextlib import closing
from pathlib import Path
config=dict(line.split("=",1) for line in Path(sys.argv[2]).read_text().splitlines() if "=" in line and not line.lstrip().startswith("#"))
with closing(sqlite3.connect(Path(sys.argv[1]).as_uri()+"?mode=ro",uri=True)) as db:
    n=db.execute("""SELECT count(*) FROM saas_pilot_owner p JOIN auth_identities a ON a.user_id=p.user_id WHERE a.provider='google' AND lower(a.email)=?""",(config["SAAS_PILOT_GOOGLE_EMAIL"].lower(),)).fetchone()[0]
    if n!=1: raise SystemExit("Entra una vez con Google antes de activar el equipo. No se modificó el servidor.")
CHECK
  if grep -q '^DS_TEAM_ACCESS=' "$bridge"; then grep -Fxq 'DS_TEAM_ACCESS=1' "$bridge"; fi
  team=1
elif grep -Fxq 'DS_TEAM_ACCESS=1' "$bridge"; then
  team=1
fi
backup=$(mktemp -d /root/dropshipper-batched-release.XXXXXX)
cp -a "$motor_app" "$backup/motor"
cp -a "$auth_app" "$backup/saas-auth"
cp -a "$bridge" "$backup/bridge.env"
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
      # Never downgrade into the old independent-session mode after a
      # collaborator has been enrolled during an initial activation.
      if (( team )) && ! grep -Fxq 'DS_TEAM_ACCESS=1' "$backup/bridge.env"; then
        safe=$(python3 - "$auth_data/registry.db" <<'CHECK'
import sqlite3,sys
from contextlib import closing
from pathlib import Path
try:
    with closing(sqlite3.connect(Path(sys.argv[1]).as_uri()+"?mode=ro",uri=True)) as db:
        exists=db.execute("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='private_team_users'").fetchone()[0]
        n=db.execute("SELECT count(*) FROM private_team_users").fetchone()[0] if exists else 0
        print("yes" if n==0 else "no")
except Exception:
    print("no")
CHECK
)
        if [[ "$safe" != yes ]]; then
          echo "No se permite volver al acceso anterior tras incorporar colaboradores. Se conserva la versión nueva; revisa el servicio. Respaldo: $backup" >&2
          systemctl start "$motor" "$auth"
          exit "$rc"
        fi
      fi
      install -m 0755 "$backup/motor" "$motor_app"
      install -m 0755 "$backup/saas-auth" "$auth_app"
      install -o root -g root -m0600 "$backup/bridge.env" "$bridge"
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
if (( team )) && ! grep -Fxq 'DS_TEAM_ACCESS=1' "$bridge"; then
  printf '\nDS_TEAM_ACCESS=1\n' >> "$bridge"
fi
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
python3 - "$bridge" "$origin" "$team" "$manual_mode" <<'PY'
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
if sys.argv[3]=="1":
    session=dict(headers,**{"X-Dropshipper-Private-Bridge":env["DS_PRIVATE_BRIDGE_KEY"]})
    status,_,_=req("GET","/api/estado",dict(headers,Cookie="ds_panel_session=old"))
    assert status==401,"La sesión anterior no debe autorizar el panel"
    status,_,_=req("POST","/api/acceso/desde-saas",session)
    assert status==404,"El acceso independiente anterior debe quedar deshabilitado"
    c=http.client.HTTPConnection("127.0.0.1",18081,timeout=10)
    try:
        c.request("GET","/auth/internal/legacy-access",headers=session)
        response=c.getresponse();response.read()
        assert response.status==401,"El registro debe exigir una sesión Google"
    finally:
        c.close()
else:
    status,cookie,_=req("POST","/api/acceso/desde-saas",dict(headers,**{"X-Dropshipper-Private-Bridge":env["DS_PRIVATE_BRIDGE_KEY"]}))
    assert status==200,"sesión del Motor no disponible"
    c=SimpleCookie();c.load(cookie)
    session=dict(headers,Cookie="ds_panel_session="+c["ds_panel_session"].value)
status,_,body=req("GET","/api/estado",session)
assert status==200 and json.loads(body).get("modo_manual_nube") is (sys.argv[4]=="1"),"el modo de respuesta del panel no coincide con el servidor"
status,_,_=req("GET","/api/contactos",session)
assert status==200,"lectura autenticada de contactos no disponible"
print("Panel protegido y modo de respuesta verificados.")
PY
for item in "/saas/ 200" "/api/estado 401" "/auth/session 401"; do
  read -r path code <<< "$item"
  test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin$path")" = "$code"
done
if (( team )); then
  test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/auth/team/invitations")" = 401
  test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/api/workspaces/invalid/team")" = 401
fi
success=1
echo "Actualización completada. Respaldo privado: $backup"
if (( team )); then echo "Equipo privado activado. Vuelve a iniciar sesión con Google; las sesiones antiguas no abren el panel."; fi
echo "Las conexiones externas requieren verificación desde el panel."
