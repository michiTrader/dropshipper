#!/usr/bin/env bash
# Configure Google on an installed compatible release, or install only the new auth binary.
# The original Motor remains active throughout.
set -euo pipefail
set +x
umask 077
if [[ "$(id -u)" != 0 || ! -t 0 || ! -t 1 ]]; then
  echo "Ejecuta en una terminal privada de administrador." >&2; exit 1
fi
mode=""
new_binary=""
case "$#" in
  0) ;;
  1) [[ "$1" == --google-only ]] || exit 1; mode=--google-only ;;
  2) [[ "$1" == --install-binary && -f "$2" && -x "$2" && ! -L "$2" ]] || exit 1
     new_binary=$(realpath "$2") ;;
  *) echo "Uso: sudo bash $0 [--google-only | --install-binary binario]" >&2; exit 1 ;;
esac
envfile=/etc/dropshipper/auth.env
unit=dropshipper-auth
app=/opt/dropshipper-auth/saas-auth
data=/var/lib/dropshipper-auth
network_dir=/etc/systemd/system/dropshipper-auth.service.d
network_conf="$network_dir/99-z-google-egress.conf"
[[ -f "$envfile" && ! -L "$envfile" && "$(stat -c '%u:%a:%h' "$envfile")" == 0:600:1 ]] || {
  echo "auth.env debe ser un archivo privado regular, propiedad de root (0600)." >&2; exit 1
}
systemctl is-active --quiet "$unit"
[[ -z "$new_binary" || ( -f "$app" && ! -L "$app" && -x "$app" && -d "$data" ) ]]
exec 9>/run/dropshipper-batched-release.lock
flock -n 9
backup=$(mktemp -d /root/dropshipper-google.XXXXXX)
install -m600 "$envfile" "$backup/auth.env"
tmp=$(mktemp /etc/dropshipper/.auth-google.XXXXXX)
network_tmp=$(mktemp /etc/dropshipper/.auth-network.XXXXXX)
changed=0
network_changed=0
binary_changed=0
stopped=0
success=0
cleanup() {
  rc=$?
  trap - EXIT
  rm -f "$tmp" "$network_tmp"
  if (( !success && (changed || stopped || binary_changed || network_changed) )); then
    set +e
    systemctl stop "$unit"
    if (( binary_changed )); then
      install -o root -g root -m0755 "$backup/saas-auth" "$app" || echo "No se pudo restaurar el binario." >&2
    fi
    if (( changed )); then
      install -m600 "$backup/auth.env" "$tmp" && mv -f "$tmp" "$envfile" || echo "No se pudo restaurar auth.env." >&2
    fi
    if (( network_changed )); then
      rm -f "$network_conf"
      systemctl daemon-reload || echo "No se pudo recargar la configuración anterior." >&2
    fi
    if systemctl start "$unit"; then
      echo "Se intentó recuperar el acceso anterior. Respaldo privado: $backup" >&2
    else
      echo "No se pudo iniciar el acceso anterior. Respaldo privado: $backup" >&2
    fi
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
origin=$(python3 - "$envfile" "$tmp" "$mode" <<'PY'
import getpass, pathlib, re, sys, warnings
from urllib.parse import urlsplit
source, target, mode = sys.argv[1:]
keys = ["SAAS_GOOGLE_CLIENT_ID","SAAS_GOOGLE_CLIENT_SECRET","SAAS_PILOT_GOOGLE_EMAIL","SAAS_PILOT_GOOGLE_ONLY"]
lines=pathlib.Path(source).read_text().splitlines()
values={}
for line in lines:
    m=re.match(r'^\s*([A-Z][A-Z0-9_]*)=(.*)$',line)
    if not m:
        if line.strip() and not line.lstrip().startswith("#"): raise SystemExit("Formato de auth.env no compatible; no se cambió.")
        continue
    k,v=m.groups()
    if k in values: raise SystemExit("Variable duplicada; no se cambió auth.env.")
    values[k]=v
origin=values.get("SAAS_PUBLIC_ORIGIN","")
url=urlsplit(origin)
if url.scheme!="https" or not re.fullmatch(r"[A-Za-z0-9.-]+(?::[0-9]+)?",url.netloc) or url.path or url.query or url.fragment:
    raise SystemExit("Origen HTTPS inválido.")
if not re.fullmatch(r"[0-9a-f]{64}",values.get("SAAS_PILOT_KEY_SHA256","")):
    raise SystemExit("No se encontró el piloto privado existente.")
with open("/dev/tty","r") as tty_in, open("/dev/tty","w") as tty:
    if mode=="--google-only":
        if values.get(keys[3])!="0":
            raise SystemExit("Primero habilita Google con recuperación y comprueba el acceso.")
        tty.write("Desactivar la clave SaaS después de verificar Google en dos dispositivos? Escribe SI: ");tty.flush()
        if tty_in.readline().strip()!="SI":raise SystemExit("Cancelado.")
        data={k:values.get(k,"") for k in keys}
        data[keys[3]]="1"
    else:
        tty.write("Correo Gmail autorizado (propietario de los negocios existentes): ");tty.flush()
        email=tty_in.readline().strip().lower()
        tty.write("Google OAuth Client ID: ");tty.flush()
        client=tty_in.readline().strip()
        with warnings.catch_warnings():
            warnings.simplefilter("error",getpass.GetPassWarning)
            secret=getpass.getpass("Google OAuth Client Secret (oculto): ",stream=tty).strip()
        data=dict(zip(keys,[client,secret,email,"0"]))
if not re.fullmatch(r"[0-9]+-[A-Za-z0-9_-]+\.apps\.googleusercontent\.com",data[keys[0]]) or not re.fullmatch(r"[A-Za-z0-9_-]{8,256}",data[keys[1]]) or not re.fullmatch(r"[a-z0-9][a-z0-9.]{0,63}@gmail\.com",data[keys[2]]):
    raise SystemExit("Datos de Google incompletos o inválidos. No se cambió auth.env.")
out=[line for line in lines if not any(re.match(r"^\s*"+k+"=",line) for k in keys)]
out.extend(k+"="+data[k] for k in keys)
pathlib.Path(target).write_text("\n".join(out)+"\n")
print(origin)
PY
)
host=${origin#https://}
# The former synthetic preview blocked all non-loopback traffic. Google OIDC
# requires public DNS/HTTPS access. Preserve private-network isolation and the
# existing filesystem restrictions. The HTTP listener remains loopback-only.
cat > "$network_tmp" <<'EGRESS'
[Service]
IPAddressAllow=
IPAddressDeny=
IPAddressAllow=localhost
IPAddressDeny=0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 198.18.0.0/15 224.0.0.0/4 240.0.0.0/4 fc00::/7 fe80::/10 ff00::/8
EGRESS
# Refuse to overwrite a locally administered policy. An identical policy is
# retained on later upgrades, including switching off recovery-key login.
if [[ -e "$network_conf" || -L "$network_conf" ]]; then
  [[ -f "$network_conf" && ! -L "$network_conf" && "$(stat -c '%u:%a:%h' "$network_conf")" == 0:644:1 ]] && cmp -s "$network_tmp" "$network_conf" || {
    echo "Ya existe una política de red diferente; no se modificará." >&2; exit 1
  }
  network_needed=0
else
  # Only replace the known synthetic-preview loopback restriction. If
  # the unit was not restricted, no extra egress policy is needed.
  denied=$(systemctl show "$unit" -p IPAddressDeny --value)
  allowed=$(systemctl show "$unit" -p IPAddressAllow --value)
  case "$denied" in
    "") network_needed=0 ;;
    "0.0.0.0/0 ::/0"|"::/0 0.0.0.0/0")
      [[ "$allowed" == "::1/128 127.0.0.0/8" || "$allowed" == "127.0.0.0/8 ::1/128" ]] &&
        [[ -f "$network_dir/90-synthetic-preview.conf" && ! -L "$network_dir" ]] || {
          echo "Restricción de red no reconocida; no se modificará." >&2; exit 1
        }
      network_needed=1 ;;
    *) echo "Política de red personalizada; no se modificará." >&2; exit 1 ;;
  esac
fi
# Preflight outside the unit. The authenticated startup below also tests
# discovery from inside the unit with the effective network policy.
curl -fsS --max-time 15 -o /dev/null https://accounts.google.com/.well-known/openid-configuration || {
  echo "El VPS no alcanza Google por HTTPS. No se modificó el servicio." >&2; exit 1
}
# Back up the stopped registry for a consistent SQLite copy, including WAL.
# The legacy Motor and its database are never stopped or modified.
if [[ -n "$new_binary" ]]; then
  cp -a "$app" "$backup/saas-auth"
  stopped=1
  systemctl stop "$unit"
  cp -a "$data" "$backup/auth-data"
  binary_changed=1
  install -o root -g root -m0755 "$new_binary" "$app"
fi
if (( network_needed )); then
  stopped=1
  systemctl stop "$unit"
  [[ -d "$network_dir" && ! -L "$network_dir" ]]
  [[ "$(stat -c %u "$network_dir")" == 0 ]]
  network_changed=1
  install -o root -g root -m0644 "$network_tmp" "$network_conf"
  systemd-analyze verify "$unit.service"
  systemctl daemon-reload
fi
changed=1
mv -f "$tmp" "$envfile"
systemctl restart "$unit"
expected=google_pilot
if [[ "$mode" == --google-only ]]; then expected=google; fi
for i in {1..25}; do
  result=$(curl -fsS --max-time 2 -H "Host: $host" -H 'X-Forwarded-Proto: https' http://127.0.0.1:18081/auth/method 2>/dev/null || :)
  if [[ "$result" == *"\"metodo\":\"$expected\""* ]] && systemctl is-active --quiet "$unit"; then break; fi
  sleep 2
done
[[ "$result" == *"\"metodo\":\"$expected\""* ]] && systemctl is-active --quiet "$unit" || {
  echo "El acceso Google no arrancó. Se restaurará el modo anterior." >&2; exit 1
}
# Verify the same public endpoint through HTTPS and that private data stays protected.
public=$(curl -fsS --max-time 15 "$origin/auth/method")
[[ "$public" == *"\"metodo\":\"$expected\""* ]]
[[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 15 "$origin/auth/session")" == 401 ]]
[[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 15 "$origin/saas/")" == 200 ]]
success=1
if (( network_changed )); then echo "Política de red del acceso actualizada."; fi
echo "El Motor original no se reinició."
echo "Configuración privada habilitada. Abre $origin/saas/ y prueba Google."
echo "Respaldo privado: $backup"
echo "El resultado solo confirma el arranque. Comprueba el inicio de sesión real en dos dispositivos."
