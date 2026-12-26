#!/usr/bin/env bash
# Disposable systemd acceptance test. Creates only randomly named temporary
# workers, never opens/restores any business database or installs live units.
set -euo pipefail
umask 077
[[ "$(id -u)" == 0 && $# == 1 && -x "$1" ]] || {
  echo "Uso: sudo bash $0 binario-worker" >&2; exit 1;
}
command -v systemctl >/dev/null
command -v python3 >/dev/null
command -v runuser >/dev/null
getent passwd dropshipper-auth >/dev/null
getent group dropshipper-auth >/dev/null
[[ -d /run/systemd/system ]]
src=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# /run may be mounted noexec on the VPS. Use a root-created temporary
# directory on the same executable filesystem as the installed Motor.
# Never stage an executable inside either live application's directory.
[[ -d /opt && ! -L /opt && "$(stat -c '%u' /opt)" == 0 ]]
(( (8#$(stat -c '%a' /opt) & 0022) == 0 ))
work=$(mktemp -d /opt/dropshipper-worker-check.XXXXXX)
ids=()
created=()
success=0
cleanup() {
  rc=$?
  trap - EXIT
  set +e
  failed=0
  if (( success == 0 )); then
    for id in "${created[@]}"; do
      base="dropshipper-real-worker@$id"
      echo "Diagnóstico de la instancia temporal $id:" >&2
      systemctl show "$base.service" -p ActiveState -p SubState -p Result -p ExecMainStatus >&2 || :
      journalctl -u "$base.service" -u "$base.socket" -n 20 --no-pager >&2 || :
    done
  fi
  for id in "${created[@]}"; do
    base="dropshipper-real-worker@$id"
    systemctl stop "$base.socket" "$base.service" >/dev/null 2>&1 || failed=1
    # StateDirectory is generated solely for this unique test instance.
    if [[ -e /var/lib/dropshipper-real-worker-"$id" || -L /var/lib/dropshipper-real-worker-"$id" || -e /var/lib/private/dropshipper-real-worker-"$id" ]]; then
      systemctl clean --what=state "$base.service" >/dev/null 2>&1 || failed=1
    fi
    rm -f "/run/systemd/system/$base.socket" "/run/systemd/system/$base.service"
    systemctl reset-failed "$base.service" "$base.socket" >/dev/null 2>&1 || :
  done
  systemctl daemon-reload >/dev/null 2>&1 || failed=1
  # work is the exclusive mktemp directory, never a live configuration path.
  rm -rf -- "$work"
  if (( failed != 0 )); then
    echo "No se completó la limpieza de una instancia de prueba. No se ha actualizado el Motor activo." >&2
    exit 1
  fi
  if (( success == 0 )); then echo "Validación aislada fallida; no actualizar el Motor activo." >&2; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
chmod 0755 "$work"
install -o root -g root -m 0755 "$1" "$work/worker"
# Exercise exec as an unprivileged user before creating any systemd units.
# The command without arguments exits with usage and never opens a database.
probe_rc=0
probe=$(runuser -u dropshipper-auth -- "$work/worker" 2>&1) || probe_rc=$?
if [[ "$probe_rc" != 1 || "$probe" != *"usage: isolated-real-worker <worker-id>"* ]]; then
  echo "No se pudo ejecutar el worker temporal como usuario sin privilegios (estado $probe_rc)." >&2
  exit 1
fi
for n in 1 2; do
  id=$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')
  [[ "$id" =~ ^[A-Za-z0-9_-]{43}$ ]]
  base="dropshipper-real-worker@$id"
  state="dropshipper-real-worker-$id"
  # Never override an existing unit, socket, state directory or symlink.
  for path in "/run/systemd/system/$base.service" "/run/systemd/system/$base.socket" "/etc/systemd/system/$base.service" "/etc/systemd/system/$base.socket" "/run/$state.sock" "/var/lib/$state" "/var/lib/private/$state"; do
    [[ ! -e "$path" && ! -L "$path" ]]
  done
  ids+=("$id")
  created+=("$id")
  keyfile="$work/$id.key"
  python3 - "$keyfile" <<'PY'
import os, secrets, sys
fd=os.open(sys.argv[1], os.O_CREAT|os.O_EXCL|os.O_WRONLY, 0o600)
with os.fdopen(fd,"w") as f:
    f.write(secrets.token_hex(32)+"\n")
PY
  chown root:dropshipper-auth "$keyfile"
  chmod 0640 "$keyfile"
  # Keep all sandbox controls in the shipped units. Replace only the
  # temporary executable and credential source; production files untouched.
  sed -e "s|^ExecStart=.*|ExecStart=$work/worker %i|" \
      -e "s|^LoadCredential=.*|LoadCredential=ipc.key:$keyfile|" \
    "$src/dropshipper-real-worker@.service" > "/run/systemd/system/$base.service"
  cp "$src/dropshipper-real-worker@.socket" "/run/systemd/system/$base.socket"
  # Explicit instance file copied from a template: %i remains the ID.
  chmod 0644 "/run/systemd/system/$base.service" "/run/systemd/system/$base.socket"
done
systemctl daemon-reload
for id in "${ids[@]}"; do
  systemctl start "dropshipper-real-worker@$id.socket"
done
# Test from the non-root SaaS broker identity. Keys are read from temporary
# files, never printed or passed as arguments.
runuser -u dropshipper-auth -- python3 - "$work" "${ids[@]}" <<'PY'
import http.client, json, pathlib, socket, sys
work=pathlib.Path(sys.argv[1])
a,b=sys.argv[2:]
keys={i:(work/(i+".key")).read_text().strip() for i in (a,b)}
assert keys[a]!=keys[b]
def req(i,key,path="/v1/overview"):
    s=socket.socket(socket.AF_UNIX)
    s.settimeout(15)
    try:
        s.connect("/run/dropshipper-real-worker-"+i+".sock")
        s.sendall(("GET "+path+" HTTP/1.1\r\nHost: worker.internal\r\nAuthorization: Bearer "+key+"\r\nConnection: close\r\n\r\n").encode())
        response=http.client.HTTPResponse(s)
        response.begin()
        return response.status,response.read(65536)
    finally:
        s.close()
for i in (a,b):
    status,body=req(i,keys[i])
    assert status==200 and json.loads(body)["worker"]==i, "worker identity unavailable"
    assert req(i,keys[b if i==a else a])[0]==401, "cross-worker key accepted"
    assert req(i,keys[i],"/v1/unlisted")[0]==404, "unlisted route accepted"
print("Dos identidades aisladas, claves cruzadas rechazadas y rutas acotadas verificadas.")
PY
for id in "${ids[@]}"; do
  systemctl is-active --quiet "dropshipper-real-worker@$id.service"
  state="/var/lib/dropshipper-real-worker-$id"
  [[ -f "$state/.worker-id" && "$(cat "$state/.worker-id")" == "$id" ]]
  [[ -f "$state/dropshipper.db" ]]
done
# Compare underlying private databases, not just the visible symlink paths.
[[ "$(stat -Lc '%d:%i' "/var/lib/dropshipper-real-worker-${ids[0]}/dropshipper.db")" != "$(stat -Lc '%d:%i' "/var/lib/dropshipper-real-worker-${ids[1]}/dropshipper.db")" ]]
success=1
echo "Validación systemd del Motor aislado completada."
