#!/usr/bin/env bash
# Install the explicitly selected read-only synthetic pilot. Never touches the
# legacy Motor, its database or nginx. Use only in the private pilot.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 3 && -t 0 && -t 1 ]] || {
  echo "Uso: sudo bash $0 /ruta/saas-auth /ruta/test-motor-worker https://dominio"; exit 1;
}
auth=$1 worker=$2 origin=$3
[[ -x "$auth" && -x "$worker" && "$origin" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]]
service=dropshipper-auth
data=/var/lib/dropshipper-auth
app=/opt/dropshipper-auth
dropdir=/etc/systemd/system/dropshipper-auth.service.d
dropin=$dropdir/90-synthetic-preview.conf
[[ -f "$data/registry.db" && -x "$app/saas-auth" && ! -L "$dropin" ]]
systemctl is-active --quiet "$service"
# No tokens or customer details printed. Only existing businesses owned by
# the private pilot are offered. The operator explicitly chooses their indexes.
if [[ -e "$dropin" ]]; then
  # Reuse only the exact previously generated configuration, never source it.
  ids="$(python3 - "$dropin" <<'PY'
import pathlib,re,sys
p=pathlib.Path(sys.argv[1])
text=p.read_text()
pattern=r'\[Service\]\nEnvironment="SAAS_SYNTHETIC_WORKSPACES=([A-Za-z0-9_-]{43}(?:,[A-Za-z0-9_-]{43}){0,7})"\n(?:Environment="SAAS_SYNTHETIC_AUTO=1"\n)?IPAddressDeny=any\nIPAddressAllow=localhost\nInaccessiblePaths=-/var/lib/dropshipper-staging -/opt/dropshipper-staging\n'
m=re.fullmatch(pattern,text)
if not m:
    raise SystemExit("Configuración previa personalizada; no se sobrescribirá.")
print(m.group(1))
PY
)"
else
ids="$(python3 - "$data/registry.db" <<'PY'
import re, sqlite3, sys
with sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True) as c:
    rows = c.execute("""
      SELECT w.id,w.name FROM workspaces w
      JOIN memberships m ON m.workspace_id=w.id
      JOIN saas_pilot_owner p ON p.user_id=m.user_id
      WHERE m.role='owner' ORDER BY w.created_at,w.id
    """).fetchall()
if not rows:
    raise SystemExit("Crea primero un negocio de pruebas en /saas/.")
print("Selecciona únicamente negocios destinados a pruebas:",file=sys.stderr)
for i,(wid,name) in enumerate(rows,1):
    print(f"{i}. {name!r}",file=sys.stderr)
with open("/dev/tty") as tty:
    print("Números separados por comas (máximo 8; Enter cancela): ",file=sys.stderr,end="",flush=True)
    raw=tty.readline().strip()
if not re.fullmatch(r"[0-9]+(?:,[0-9]+){0,7}",raw):
    raise SystemExit("Selección cancelada o inválida.")
indexes=[int(x) for x in raw.split(",")]
if len(set(indexes))!=len(indexes) or any(not 1<=x<=len(rows) for x in indexes):
    raise SystemExit("Selección inválida.")
ids=[rows[x-1][0] for x in indexes]
if any(not re.fullmatch(r"[A-Za-z0-9_-]{43}",x) for x in ids):
    raise SystemExit("Identificador inválido.")
print(",".join(ids))
PY
)"
fi
backup=$(mktemp -d /root/dropshipper-auth-preview.XXXXXX)
if [[ -e "$dropin" ]]; then cp -a "$dropin" "$backup/preview.conf"; fi
cp -a "$app/saas-auth" "$backup/saas-auth"
if [[ -e "$app/test-motor-worker" ]]; then cp -a "$app/test-motor-worker" "$backup/test-motor-worker"; fi
stopped=0 saved=0 changed=0
rollback() {
  rc=$?
  if (( rc != 0 && stopped == 1 )); then
    trap - EXIT
    set +e
    echo "Error: restaurando servicio SaaS anterior." >&2
    systemctl stop "$service"
    if (( changed == 1 )); then
      if [[ -e "$backup/preview.conf" ]]; then
        cp -a "$backup/preview.conf" "$dropin"
      else rm -f "$dropin"; fi
      cp -a "$backup/saas-auth" "$app/saas-auth"
      if [[ -e "$backup/test-motor-worker" ]]; then
        cp -a "$backup/test-motor-worker" "$app/test-motor-worker"
      else rm -f "$app/test-motor-worker"; fi
      if (( saved == 1 )); then
        # Preserve failed state for diagnosis, never discard it.
        mv "$data" "$backup/failed-state" && cp -a "$backup/registry-state" "$data"
      fi
      systemctl daemon-reload
    fi
    systemctl start "$service"
    echo "Respaldo: $backup" >&2
    exit "$rc"
  fi
}
trap rollback EXIT
stopped=1
systemctl stop "$service"
cp -a "$data" "$backup/registry-state"
saved=1
changed=1
install -o root -g root -m 0755 "$auth" "$app/saas-auth"
install -o root -g root -m 0755 "$worker" "$app/test-motor-worker"
install -d -m 0755 "$dropdir"
cat > "$dropin" <<CONF
[Service]
Environment="SAAS_SYNTHETIC_WORKSPACES=$ids"
Environment="SAAS_SYNTHETIC_AUTO=1"
IPAddressDeny=any
IPAddressAllow=localhost
InaccessiblePaths=-/var/lib/dropshipper-staging -/opt/dropshipper-staging
CONF
systemctl daemon-reload
systemctl start "$service"
for i in {1..15}; do
  if curl -fsS --max-time 3 http://127.0.0.1:18081/salud >/dev/null; then break; fi
  sleep 1
done
systemctl is-active --quiet "$service"
curl -fsS --max-time 10 http://127.0.0.1:18081/salud >/dev/null
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/saas/")" = 200
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/auth/session")" = 401
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/api/estado")" = 401
systemctl is-active dropshipper-staging
trap - EXIT
echo "Vista sintética instalada. Inicia sesión de nuevo en $origin/saas/"
echo "Selecciona el negocio de pruebas o crea uno nuevo desde la interfaz."
echo "Respaldo privado: $backup"
