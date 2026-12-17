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
