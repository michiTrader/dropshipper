#!/usr/bin/env bash
# Install the automatic-reply Motor for the connected private pilot and leave the
# reply mode to the panel. No credential, nginx rule or database row is changed.
set -euo pipefail
umask 077
fail() { echo "No se cambió nada: $1" >&2; exit 1; }
usage() { echo "Uso: sudo bash $0 motor-compilado" >&2; exit 1; }
[[ "$(id -u)" == 0 ]] || usage
[[ $# == 1 ]] || usage
[[ -x "$1" ]] || usage
bin=$(realpath "$1")
service=dropshipper-staging
app=/opt/dropshipper-staging/motor
data=/var/lib/dropshipper-staging
envfile=/etc/dropshipper/private-real-bridge.env
staging_env=/etc/dropshipper/staging.env
drop=/etc/systemd/system/dropshipper-staging.service.d/99-z-manual-connected.conf
echo "Verificando el servidor antes de cambiar el modo..."
problems=()
[[ -f "$envfile" ]] || problems+=("no existe $envfile")
[[ -f "$data/dropshipper.db" ]] || problems+=("no existe la base de datos $data/dropshipper.db")
[[ -x "$app" ]] || problems+=("no está instalado el Motor en $app")
if [[ -f "$drop" && ! -L "$drop" ]]; then
  [[ "$(stat -c %u "$drop")" == 0 ]] || problems+=("$drop no pertenece a root")
  grep -Eq '^Environment="CLOUD_MANUAL_ASSISTED=(0|1)"$' "$drop" || problems+=("$drop no declara CLOUD_MANUAL_ASSISTED=0 ni =1")
else
  problems+=("no existe el archivo de modo $drop")
fi
systemctl is-active --quiet "$service" || problems+=("el servicio $service no está activo (estado: $(systemctl is-active "$service" || true))")

# The panel address can live in either environment file or in the unit itself:
# when no file declares it, read it from the running Motor.
read_origin() { [[ -f "$1" ]] || return 0; sed -n 's/^CLOUD_PANEL_ORIGIN=//p' "$1" | tail -n 1 || true; }
origin=$(read_origin "$envfile" || true)
[[ -n "$origin" ]] || origin=$(read_origin "$staging_env" || true)
if [[ -z "$origin" ]]; then
  pid=$(systemctl show -p MainPID --value "$service" 2>/dev/null || true)
  if [[ -n "$pid" && "$pid" != 0 && -r "/proc/$pid/environ" ]]; then
    origin=$(tr '\0' '\n' < "/proc/$pid/environ" | sed -n 's/^CLOUD_PANEL_ORIGIN=//p' | tail -n 1 || true)
  fi
fi
origin=${origin//\"/}; origin=${origin//\'/}; origin=${origin// /}; origin=${origin//$'\r'/}
[[ "$origin" =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || problems+=("no se encontró la dirección HTTPS del panel (CLOUD_PANEL_ORIGIN)")

if (( ${#problems[@]} > 0 )); then
  echo "No se cambió nada. Revisa estos puntos:" >&2
  for p in "${problems[@]}"; do echo " - $p" >&2; done
  exit 1
fi
exec 9>/run/dropshipper-batched-release.lock
flock -n 9 || fail "hay otra instalación en curso (/run/dropshipper-batched-release.lock)"
echo "Verificación correcta. Cambiando el modo y reiniciando el Motor..."

# Read-only report: what the automatic mode does as soon as the Motor restarts.
report=$(python3 - "$data/dropshipper.db" <<'PY'
import json, re, sqlite3, sys
from datetime import datetime, timedelta, timezone

# Timestamps come from SQLite and may be RFC 3339 or Go's own layout
# ("2026-12-12 17:24:15 +0000 UTC"). An unreadable value is skipped: this
# count is only a report and must never block the installation.
STAMP = re.compile(r"^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.\d+)?\s*(Z|[+-]\d{2}:?\d{2})?(?:\s+\S+)?$")

def parse(value):
    m = STAMP.match(value.strip())
    if not m:
        return None
    year, month, day, hour, minute, second, zone = m.groups()
    if zone in (None, "Z"):
        tz = timezone.utc
    else:
        sign = 1 if zone[0] == "+" else -1
        digits = zone[1:].replace(":", "")
        tz = timezone(sign * timedelta(hours=int(digits[:2]), minutes=int(digits[2:])))
    return datetime(int(year), int(month), int(day), int(hour), int(minute), int(second), tzinfo=tz)

with sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True) as c:
    rows = dict(c.execute("SELECT key, value FROM settings WHERE key IN ('negocio','ngrok')"))
    n = json.loads(rows["negocio"])
    ng = json.loads(rows.get("ngrok", "{}"))
    if n.get("autonomia", {}).get("auto_aprobar_pedidos") or n.get("conversacion", {}).get("seguimiento_activo") or ng.get("activo"):
        raise SystemExit("La configuración guardada tiene aprobación automática, seguimiento o túnel activos. Desactívalos en el panel antes de cambiar el modo.")
    paused = c.execute("SELECT COUNT(*) FROM contacts WHERE ai_paused = 1 AND simulated = 0 AND archived = 0").fetchone()[0]
    pending = 0
    for (last_inbound,) in c.execute("""SELECT c.last_inbound_at FROM contacts c
        JOIN messages m ON m.id = (SELECT max(id) FROM messages WHERE phone = c.phone AND direction = 'in' AND status <> 'tardio')
        WHERE c.ai_paused = 0 AND c.simulated = 0 AND c.archived = 0
          AND m.id > COALESCE((SELECT MAX(id) FROM messages WHERE phone = c.phone AND kind = 'context_reset'), 0)
          AND m.id > COALESCE((SELECT max(CASE WHEN reply_to_id > 0 THEN reply_to_id ELSE id END) FROM messages WHERE phone = c.phone
            AND ((direction = 'out' AND status IN ('enviado','sent','delivered','read','simulado') AND (sender <> 'sistema' OR reply_to_id > 0))
              OR (direction = 'out' AND kind IN ('video','image') AND status = 'failed' AND wa_id <> '' AND reply_to_id > 0))), 0)"""):
        when = parse(last_inbound) if last_inbound else None
        if when and when > datetime.now(timezone.utc) - timedelta(hours=24):
            pending += 1
print(f"{paused} {pending}")
PY
)
read -r paused pending <<< "$report"

backup=$(mktemp -d /root/dropshipper-auto-replies.XXXXXX)
cp -a "$app" "$backup/motor"
cp -a "$drop" "$backup/99-z-manual-connected.conf"
changed=0
success=0
rollback() {
  rc=$?
  trap - EXIT
  if (( success == 0 && changed == 1 )); then
    set +e
    echo "No se completó el modo automático. Restaurando el modo manual asistido." >&2
    systemctl stop "$service"
    install -o root -g root -m 0755 "$backup/motor" "$app"
    cp -a "$backup/99-z-manual-connected.conf" "$drop"
    systemctl daemon-reload
    systemctl start "$service"
    echo "Respaldo privado: $backup" >&2
  fi
  exit "$rc"
}
trap rollback EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

changed=1
systemctl stop "$service"
install -o root -g root -m 0755 "$bin" "$app"
sed -i 's|^Environment="CLOUD_MANUAL_ASSISTED=1"$|Environment="CLOUD_MANUAL_ASSISTED=0"|' "$drop"
grep -Fxq 'Environment="CLOUD_MANUAL_ASSISTED=0"' "$drop"
systemctl daemon-reload
systemctl start "$service"
for i in {1..30}; do
  if curl -fsS --max-time 2 http://127.0.0.1:18080/salud >/dev/null; then break; fi
  sleep 1
done
curl -fsS --max-time 5 http://127.0.0.1:18080/salud >/dev/null
systemctl is-active --quiet "$service"

# Verify through the authenticated API that the panel now owns the mode, that
# the AI and WhatsApp can answer, and hand the paused chats back to the AI.
result=$(python3 - "$envfile" "$origin" "$paused" <<'PY'
import json, http.client, sys, urllib.parse
from http.cookies import SimpleCookie

env = dict(line.strip().split("=", 1) for line in open(sys.argv[1]) if "=" in line)
origin, paused = sys.argv[2], int(sys.argv[3])
headers = {"Host": urllib.parse.urlsplit(origin).netloc, "X-Forwarded-Proto": "https", "Origin": origin}

def req(method, path, h):
    c = http.client.HTTPConnection("127.0.0.1", 18080, timeout=10)
    try:
        c.request(method, path, headers=h)
        r = c.getresponse()
        return r.status, r.getheader("Set-Cookie", ""), r.read()
    finally:
        c.close()

key_headers = dict(headers, **{"X-Dropshipper-Private-Bridge": env["DS_PRIVATE_BRIDGE_KEY"]})
session = None
team = False
status, cookie, _ = req("POST", "/api/acceso/desde-saas", key_headers)
if status == 200:
    c = SimpleCookie(); c.load(cookie)
    session = dict(headers, Cookie="ds_panel_session=" + c["ds_panel_session"].value)
    status, _, body = req("GET", "/api/estado", session)
else:
    # Team access disables the independent bridge session on purpose; the
    # bridge key still reads the state from loopback.
    team = True
    status, _, body = req("GET", "/api/estado", key_headers)
assert status == 200, "no se pudo leer el estado del Motor (HTTP %d)" % status
state = json.loads(body)
assert state.get("modo_manual_servidor") is False, "el servidor sigue forzando el modo manual"
assert state.get("ia", {}).get("configurada") is True, "la IA no está configurada: Sofía no podría responder"
assert state.get("whatsapp", {}).get("configurado") is True, "WhatsApp no está disponible: Sofía no podría enviar"
automatic = state.get("modo_manual_nube") is False
resumed = 0
if automatic and paused and session is not None:
    status, _, body = req("POST", "/api/contactos/devolver-todos", session)
    assert status == 200, "no se pudieron devolver los chats a la IA (HTTP %d)" % status
    resumed = json.loads(body).get("chats_devueltos", 0)
print("MODO=" + ("automatico" if automatic else "manual"))
print("DEVUELTOS=%d" % resumed)
print("EQUIPO=" + ("si" if team else "no"))
PY
)
mode=$(sed -n 's/^MODO=//p' <<< "$result")
resumed=$(sed -n 's/^DEVUELTOS=//p' <<< "$result")
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/api/estado")" = 401
test "$(curl -sS --max-time 15 -o /dev/null -w '%{http_code}' "$origin/saas/")" = 200
systemctl is-active "$service"
systemctl show "$service" -p IPAddressAllow -p IPAddressDeny
success=1

if [[ "$mode" == automatico ]]; then
  echo "Sofía responde sola a los mensajes de WhatsApp."
  if (( resumed > 0 )); then echo "Chats devueltos a la IA: $resumed."; fi
  if (( paused > resumed )); then
    echo "Quedan $(( paused - resumed )) chats en pausa. En Ajustes → Respuestas de la IA pulsa 'Devolver todos los chats a la IA'."
  fi
  if (( pending > 0 )); then echo "Mensajes sin responder que Sofía atenderá: $pending."; fi
else
  echo "El Motor quedó listo. Elige el modo en Ajustes → Respuestas de la IA."
fi
echo "Los pedidos siguen esperando tu aprobación y el seguimiento automático sigue apagado."
echo "Respaldo privado: $backup"
