#!/usr/bin/env bash
# Run AFTER installing the release with private Google login.
set -euo pipefail
set +x
umask 077
if [[ "$(id -u)" != 0 || ! -t 0 || ! -t 1 || $# -gt 1 || ( $# == 1 && "$1" != --google-only ) ]]; then
  echo "Uso: sudo bash $0 [--google-only]" >&2
  exit 1
fi
envfile=/etc/dropshipper/auth.env
unit=dropshipper-auth
[[ -f "$envfile" && ! -L "$envfile" && "$(stat -c '%u:%a:%h' "$envfile")" == 0:600:1 ]] || {
  echo "auth.env debe ser un archivo privado regular, propiedad de root (0600)." >&2; exit 1
}
systemctl is-active --quiet "$unit"
exec 9>/run/dropshipper-batched-release.lock
flock -n 9
backup=$(mktemp -d /root/dropshipper-google.XXXXXX)
install -m600 "$envfile" "$backup/auth.env"
tmp=$(mktemp /etc/dropshipper/.auth-google.XXXXXX)
changed=0
success=0
cleanup() {
  rc=$?
  trap - EXIT
  rm -f "$tmp"
  if (( changed && !success )); then
    install -m600 "$backup/auth.env" "$tmp"
    mv -f "$tmp" "$envfile"
    systemctl restart "$unit" || :
    echo "Configuración anterior restaurada. Respaldo privado: $backup" >&2
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
origin=$(python3 - "$envfile" "$tmp" "${1:-}" <<'PY'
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
        tty.write("Correo Gmail autorizado: ");tty.flush()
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
changed=1
mv -f "$tmp" "$envfile"
systemctl restart "$unit"
expected=google_pilot
if [[ "${1:-}" == --google-only ]]; then expected=google; fi
for i in {1..25}; do
  result=$(curl -fsS --max-time 2 -H "Host: $host" -H 'X-Forwarded-Proto: https' http://127.0.0.1:18081/auth/method 2>/dev/null || :)
  if [[ "$result" == *"\"metodo\":\"$expected\""* ]] && systemctl is-active --quiet "$unit"; then success=1; break; fi
  sleep 2
done
(( success )) || { echo "El acceso Google no arrancó. Se restaurará el modo anterior." >&2; exit 1; }
echo "Configuración privada habilitada. Abre $origin/saas/ y prueba Google."
echo "Respaldo privado: $backup"
echo "El resultado solo confirma el arranque. Comprueba el inicio de sesión real en dos dispositivos."
