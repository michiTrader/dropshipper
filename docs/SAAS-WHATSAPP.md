# WhatsApp por negocio — registro inicial

En `/saas/`, selecciona el negocio y el módulo **WhatsApp**. Cada negocio
puede registrar más de un número internacional, darle un nombre y elegir
API oficial o WhatsApp Web. Los propietarios pueden registrar, renombrar
o desactivar; los miembros solamente consultar. El listado tiene paginación.

Un registro **pendiente de vincular** no implica que el número sea propio,
esté conectado al proveedor o pueda enviar/recibir mensajes. Esta etapa
no conecta WhatsApp, no muestra un QR, no guarda tokens y no inicia workers.
La desactivación es idempotente, conserva el registro y no afecta otros números.
No existe reactivación ni cambio del teléfono/método en esta primera etapa.

## Seguridad y datos

- Migración aditiva `whatsapp_v4.sql` en el registro SaaS independiente,
  sin tocar el Motor legado. Cada conexión tiene su propio identificador y
  clave compuesta con `workspace_id`. Cada lectura y escritura verifica sesión,
  membresía, negocio y rol en el servidor; escritura limitada al propietario.
- El número canónico se valida como + y 8–15 dígitos, sin adivinar país.
  No se repite en un mismo negocio, incluso desactivado. Un registro pendiente
  no reserva un teléfono en otros negocios: eso permitiría bloquear a un
  tercero sin demostrar propiedad. La activación real deberá verificar la
  identidad con el proveedor y aplicar unicidad global solamente a identidades
  activas verificadas, de forma transaccional.
- El cliente no puede enviar tokens, sesiones, estados activos ni propiedades
  desconocidas por la API. Listados, formularios y respuestas asíncronas se
  limpian/descartan al cambiar negocio o cerrar sesión.
- API: GET/POST `/api/workspaces/{id}/whatsapp-connections`;
  GET/PUT/DELETE `/api/workspaces/{id}/whatsapp-connections/{connection}`.
  Entrada `nombre,telefono,canal`; estados `pending,disabled`. PUT solo
  modifica el nombre y exige el teléfono y método originales. DELETE desactiva.

## Siguiente fase: runtime real

1. Definir verificación de titularidad y conectores separados para API oficial
   y sesiones Web compatibles; usar un almacén de secretos cifrado por contexto
   negocio/conexión, sin exponer tokens al frontend. Evitar duplicar sesiones
   activas y asociar una sola identidad verificada a un negocio.
2. Enrutar eventos autenticados por identidad de proveedor y conexión a un
   único workspace, deduplicar mensajes y crear conversaciones independientes.
3. Workers persistentes por conexión, límites, estados reales, reconexión,
   apagado y recuperación. Aplicar separación de clientes, catálogo y asistente
   y prohibir envío de más de un worker para la misma identidad.
4. Probar dos negocios con datos sintéticos, después vincular con autorización
   y realizar transición controlada del Motor legado de Vantora Store.

Pruebas: `go test ./internal/tenancy ./internal/saasauth` y las pruebas
opcionales de interfaz documentadas en SAAS-CLIENTES-PEDIDOS.md.

## Fase v5: verificación de API y almacén cifrado

La fase inicial descrita arriba se amplía con una verificación previa al
runtime. El propietario puede verificar una conexión pendiente de tipo
`cloud_api` en la interfaz del negocio. El endpoint
`PUT /api/workspaces/{id}/whatsapp-connections/{connection}/cloud`
acepta únicamente `phone_number_id` y `access_token`. Se comprueba por
HTTPS con Graph (GET de id y display_phone_number), sin mutaciones en Meta.
La identidad devuelta debe coincidir con el ID y número internacional.
Se conserva el estado pending, con información separada de la verificación;
no se garantiza que el token continúe vigente o permita enviar mensajes.

La migración v5 añade credenciales cifradas con AES-256-GCM, nonces aleatorios
y AAD ligado al negocio, conexión e identidad. Sólo una identidad verificada
por ID o teléfono puede estar reservada globalmente. Desactivar libera esa
reserva y borra la credencial local en la misma transacción (no revoca el
token del proveedor ni elimina posibles copias históricas). Un nuevo token
para el mismo ID exige una nueva verificación. No se devuelve el token a
clientes y los errores del proveedor son genéricos.

Configuración opcional del servicio: `SAAS_WHATSAPP_KEY` (32 bytes aleatorios
codificados en Base64) y `SAAS_WHATSAPP_GRAPH_VERSION` (versión de Graph
soportada y explícita). Ambas ausentes deshabilitan la verificación; si sólo
una existe, el arranque falla. Mantener la clave estable en un almacén seguro,
separado de las copias de la base de datos, con permisos limitados. No introducir
credenciales reales en chats, logs ni Git. La rotación de clave automática no
está implementada; perderla impide recuperar tokens anteriores.

No se ha conectado Meta en vivo. Pruebas con proveedor simulado:
`go test ./internal/tenancy ./internal/saascloud ./internal/saasauth`.
Pendientes: QR/Web, webhooks autenticados, deduplicación, cola y workers,
límites, envío y recepción, pruebas reales autorizadas y despliegue.

## Fases v6/v7: recepción autenticada y configuración de asistente

El nuevo endpoint **exacto** `/webhooks/whatsapp` (plural; no es el
webhook legado) admite el desafío GET y los POST firmados por la misma
app de Meta. Todavía no se ha conectado Meta. Para habilitarlo se requieren
la configuración Cloud anterior y, además, SAAS_WHATSAPP_APP_SECRET y
SAAS_WHATSAPP_VERIFY_TOKEN; ambos deshabilitados por defecto. En un proxy
HTTPS verificado, enrutar únicamente ese endpoint al listener privado
18081. Deshabilitar el registro de URLs/query strings del desafío en todos
los proxies y el gateway, porque el token viaja en el query del desafío.
No activar si no se puede asegurar esta condición. Ejemplo conceptual
para Nginx (ajustar headers/origen y acceso al gateway a la configuración
privada real, no ejecutar como sustituto de la configuración existente):

```nginx
location = /webhooks/whatsapp {
    access_log off;
    client_max_body_size 1m;
    proxy_set_header Host dropshipper.example.com;
    proxy_set_header X-Forwarded-Proto https;
    proxy_pass http://127.0.0.1:18081;
}
```

Reemplazar el host de ejemplo por el origen HTTPS configurado (sin esquema).
No modificar el webhook del Motor legado. Los POST están exentos del control
Origin de navegador únicamente en el endpoint exacto: se verifica HMAC-SHA256
sobre los bytes originales, límite de 1 MiB, antes de analizar JSON. El desafío
compara token sin exponerlo; el resto de rutas mantiene sesión y Origin.
El app secret es de una única app Meta configurada para el SaaS.

Se guarda texto entrante (otros formatos sólo como marcador, sin archivos
ni URLs), se resuelve el negocio desde una identidad de proveedor previamente
verificada, no desde datos del remitente, y se agrupa por conexión y remitente.
Se descartan eventos anteriores o del mismo segundo de la primera verificación
para evitar importar historial de una identidad reasignada. La renovación de
token no cambia ese límite. La deduplicación duradera usa IDs de proveedor y
recibos hash sin contenido; los eventos desconocidos/desactivados no se
enrutan. El historial persiste aun al desactivar el número. No se incluye
política definitiva de retención ni borrado de datos personales: necesaria
antes de habilitar recepción real. En caso de fallo de almacenamiento, se
devuelve error para permitir reintento, sin duplicar lo ya almacenado.

La pantalla Conversaciones y las rutas GET paginadas de conversaciones y
mensajes verifican la sesión y membresía del negocio. Sólo lectura: no hay
envío, importación de histórico legado, entrega de multimedia, IA ni workers
de salida. En Asistente, cada negocio tiene nombre, tono e instrucciones
configurables (manual o desactivado); sin generación real, sin envío ni
aprobación de pedidos. Sólo propietarios pueden modificar.

## Vinculación QR: controlador de prueba, no conexión real

Se implementó un controlador de intentos efímeros, con autorización por
negocio y número, expiración, cancelación, limpieza y proveedor inyectable.
La UI y API permiten mostrar un QR temporal únicamente cuando se configura
un proveedor interno. El binario no instala ningún proveedor Web real, por
lo que la opción sigue deshabilitada. Incluso un resultado de identidad
verificada no implica sesión persistente ni número conectado.

El adaptador legado no se reutiliza tal cual: usa un almacén persistente
sin este aislamiento/cifrado y puede iniciar recepción. Antes de incorporar
un adaptador autorizado, implementar almacenamiento cifrado del dispositivo,
reclamación global de identidad común a Cloud/Web, revocación, restauración
probada, y diligencia sobre compatibilidad y autorización del proveedor.
No guardar QR ni credenciales en logs y no escanear QR de prueba.

Validación: ejecutar go test y go vet de internal/tenancy, internal/saascloud,
internal/saasweb e internal/saasauth; utilizar exclusivamente eventos, QR y
sesiones simulados. No desplegar ni fusionar todavía; comprobar primero
HTTPS independiente, backups y restauración, manejo de datos y proveedor.
