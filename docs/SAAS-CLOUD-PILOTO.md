# Dropshipper: primer piloto de nube (P0)

Base revisada: `e8b21a0b9187f1d80d74d96f5d55fe387e558bd0` (main). El PR #19
de PWA está abierto y queda intacto. Este PR no cambia HTML, CSS ni JS. No
habilita el SaaS comercial ni migra datos de clientes. Incluye un servicio
OAuth separado del Motor, sin acceso a datos legados.

## Preparación en Database Mart

El VPS compartido publica sitios mediante un gateway del proveedor, no con un
IP dedicado. Antes de modificar nada, entrar a Virtual Servers → Manage →
Networking. Confirmar IP privada, puerto SSH asignado, huella del host SSH,
mapeos de dominios existentes, opciones de certificados y si hay consola
administrativa. No reasignar puertos que ya estén en uso ni exponer SQLite.

Documentación oficial:
- https://www.databasemart.com/kb/website-management-with-shared-ip
- https://www.databasemart.com/kb/port-mapping-management-with-shared-ip

La web pública debe ir primero al gateway HTTPS y luego a un proxy local que
escuche en la IP privada del VPS en un puerto dedicado. El Motor seguirá
en loopback. Confirmar con el proveedor de qué IPs vienen las solicitudes,
si conserva Host, si redirige HTTP antes de reenviar y cómo señala HTTPS.
Configurar el firewall del VPS para aceptar tráfico al proxy únicamente del
gateway verificado, y que el proxy elimine encabezados reenviados por el
cliente, preserve el Host público aprobado y establezca X-Forwarded-Proto
según el protocolo autenticado por el gateway. No asumir que la conexión
interna es confiable antes de verificarla. No exponer un puerto TCP directo
del Motor. La opción de URL temporal y SSL del panel puede servir en una
prueba; comprobar que el certificado y el dominio concreto funcionan.

## Fase 1: staging privado, sin datos reales

1. Revisar el VPS desde un cliente SSH autorizado y verificar la huella de
   host por un canal independiente. Rotar cualquier contraseña compartida
   anteriormente; usar clave SSH de un administrador autorizado.
2. Ejecutar `bash deploy/linux/preflight.sh` en un entorno Linux autorizado.
   Es de solo lectura. Confirmar arquitectura, capacidad, puertos y servicios.
3. En un entorno de compilación con Go compatible con motor/go.mod, conservar
   el estado de pruebas de main y probar los cambios:

   ~~~sh
   cd motor
   go version
   go mod verify
   go test ./internal/api -run '^TestCloudPanel'
   go test ./...
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o motor ./cmd/motor
   ~~~

   Cambiar GOARCH solamente según el inventario (amd64 o arm64). Guardar la
   suma SHA-256 del binario y comprobarla en destino. No usar gofmt o go
   pertenecientes a programas no relacionados con el compilador de Go.
4. Preparar una cuenta de servicio sin acceso interactivo
   `dropshipper-staging`, distinta de producción. Copiar únicamente el binario
   revisado, negocio.yaml de referencia y knowledge/ de Git a
   /opt/dropshipper-staging, propiedad de root, sin .env ni datos locales.
   Revisar en particular que no se incluya información comercial sensible.
5. Copiar staging.env.example a /etc/dropshipper/staging.env (root:root,
   permisos 0600), con un token aleatorio de 32 bytes o más; por ejemplo,
   generar con `openssl rand -hex 32` en el servidor, sin registrarlo en
   historial ni compartirlo en el chat. ADMIN_TOKEN es semilla inicial;
   si la BD ya existe, manda el valor de la BD.
6. Revisar e instalar dropshipper-staging.service. Usa un directorio de
   estado propio, escucha TCP 18080 solo en loopback y limita egress a
   loopback. Validar que el VPS soporta el filtro IP de systemd (BPF y cgroups);
   de no ser así, no confiar en el filtro ni conectar integraciones. Nunca
   cargar tokens, sesiones WhatsApp ni copias de producción en staging.
   No habilitar el servicio al arranque durante la primera prueba.
7. Verificar el servicio antes de iniciarlo:

   ~~~sh
   sudo systemd-analyze verify /etc/systemd/system/dropshipper-staging.service
   sudo systemctl daemon-reload
   sudo systemctl start dropshipper-staging
   sudo systemctl status dropshipper-staging --no-pager
   curl --fail http://127.0.0.1:18080/salud
   ~~~

   Revisar logs sin copiar información sensible. Para el primer smoke test,
   usar un túnel SSH autorizado y abrir la dirección local; no crear un
   mapeo público aún. Simular una conversación con datos ficticios, reiniciar,
   comprobar persistencia y confirmar que no hubo mensajes ni pedidos reales.
8. Para ensayar HTTPS público después de validar el gateway, configurar
   CLOUD_PANEL_ORIGIN al origen HTTPS exacto (sin / final) y reiniciar. El
   Motor deniega acceso local gratuito, tokens en query, orígenes incorrectos,
   proxy HTTPS falsificado desde fuera de loopback y tokens débiles en el
   modo nube. La cookie es Secure y HttpOnly por el origen HTTPS. Confirmar:
   /salud responde, /api/contactos anónimo devuelve 401, login por token
   funciona, cookie se utiliza para multimedia/SSE y el cierre de sesión
   elimina la cookie. No habilitar registro de visitantes ni publicar datos
   reales: este modo sigue siendo de propietario único.

## Respaldo y recuperación

El Motor ya dispone de `motor respaldo`, que utiliza VACUUM INTO para las
bases SQLite y copia archivos de media. El verificador adicional no altera
la fuente ni imprime datos:

~~~sh
python3 deploy/linux/verify_backup.py /ruta/privada/copia.zip
~~~

Comprueba integridad ZIP/CRC, nombres de archivos, límites de tamaño y
`PRAGMA quick_check` de cada SQLite, no una restauración funcional. El ZIP
contiene datos personales y potencialmente credenciales/sesiones: mantenerlo
cifrado fuera del VPS y con acceso mínimo. El respaldo en vivo no garantiza
consistencia entre base y archivos media si hay escrituras concurrentes;
para el corte final detener el emisor local y tomar una copia nueva. No
importar una BD real a staging con integraciones activas.

Mantener producción separada, con un solo emisor por cuenta WhatsApp.
Realizar restauración aislada y medir filas/archivos, continuidad de
pendientes y medios, antes de mover webhooks o reconectar sesiones. No
cancelar el entorno anterior hasta confirmar el corte. Al revertir,
preservar también los datos nuevos producidos durante el piloto.

## Servicio inicial de autenticación Google y registro de negocios

El esquema `motor/internal/tenancy/registry_v1.sql` define cuentas, identidad
Google, negocios, membresías y sesiones revocables en una base de registro
separada. Se usa únicamente desde el servicio independiente saas-auth, no desde el
Motor legado; no concede permisos sobre ningún dato comercial existente.
No añade columnas a las tablas legadas.

La razón: el Motor mantiene un único Store, Hub, Engine, Catalog y Settings
en memoria. No basta con añadir una columna workspace_id a contactos; la IA,
las credenciales, los trabajos, media y los webhooks deben aislarse juntos.

Propuesta para piloto: registro central y directorio de datos SQLite distinto
por negocio (ID generado y validado en servidor), con un runtime aislado por
negocio, límites de activación y consumo. Resolver membresía antes de
seleccionar el runtime. Los webhooks deben seleccionar la integración por
identidad verificada, nunca por workspace proporcionado sin autenticar.
Medir memoria, concurrencia y latencia con 2 vCPU/4 GB antes de decidir
número de negocios y migrar a otro modelo de persistencia si corresponde.

Login implementado en el servicio aislado: biblioteca OIDC mantenida y Authorization Code con PKCE,
state y nonce de un solo uso, validando firma, issuer, audience, expiración,
nonce y correo verificado conforme a Google. Identifica por provider+sub,
nunca vincula por correo automáticamente. El registro crea usuario e
identidad en una transacción; una solicitud autenticada posterior crea
negocio y membresía de propietario en otra transacción. Cookie opaca de alta entropía,
digest en BD y expiración/revocación. No aceptar un usuario Google como admin
del Motor único. Solo vincular la tienda existente tras verificar propiedad;
sin permisos autorizados no asignar ningún dato existente a la cuenta.

### Ensayo del servicio separado (sin panel visual todavía)

El binario `saas-auth` escucha exclusivamente en 127.0.0.1:18081. Crear
usuario Linux dedicado, /opt/dropshipper-auth (propiedad de root) y usar
dropshipper-auth.service, que mantiene la BD en /var/lib/dropshipper-auth.
No copiar secretos ni datos del Motor. Configurar auth.env.example como
/etc/dropshipper/auth.env, root-only 0600. El origen debe ser distinto del
Motor legado en esta etapa, mediante un proxy HTTPS validado. Registrar el
cliente OAuth de tipo aplicación web en Google Cloud con URI exacta
`https://<dominio-confirmado>/auth/google/callback`. Restringir el Google
OAuth a usuarios de prueba durante el piloto; no publicar un login abierto.
No inventar el dominio, el client ID ni el secreto.

~~~sh
cd motor
go test ./internal/saasauth ./internal/tenancy -count=1
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o saas-auth ./cmd/saas-auth
~~~

- GET /auth/google/start: redirige a Google.
- GET /auth/google/callback: verifica la identidad, crea sesión; retorna a
  /auth/session. El estado de login de diez minutos es de un solo uso; si
  reinicia el servicio en ese intervalo, el usuario debe volver a iniciar.
- GET /auth/session: devuelve la identidad autenticada.
- DELETE /auth/session: revoca sesión (Origin requerido).
- GET /api/workspaces: lista exclusivamente los negocios de la cuenta.
- POST /api/workspaces: JSON con nombre, tipo (products/services/mixed) y
  moneda; el servidor obtiene el usuario de su cookie, no del JSON.
- GET /api/workspaces/{id}: verifica membresía, responde 404 si no pertenece.

Pruebas automatizadas con proveedor simulado y OIDC firmado localmente:
firma falsa, issuer y audience erróneos, nonce incorrecto, correo no
verificado, expiración, PKCE, estado de un solo uso y cancelación, revocación,
múltiples negocios y acceso cruzado. La cuenta real de Google, el callback
público, Safari/iOS PWA, Android y la integración de la interfaz requieren
validación posterior. Aún no hay catálogo ni runtime operativo por negocio,
invitaciones, límites de registro/consumo, auditoría comercial o suscripciones.
El registro no ofrece un inicio de sesión alternativo al panel legado.

Referencia: https://developers.google.com/identity/openid-connect/openid-connect

No iniciar cobros, activar registro público ni ofrecer el SaaS a terceros
hasta las pruebas de aislamiento (clientes, pedidos, archivos, IA, catálogo,
webhooks, trabajos y estadísticas). Las suscripciones y la administración
de plataforma son posteriores a este límite de seguridad.
