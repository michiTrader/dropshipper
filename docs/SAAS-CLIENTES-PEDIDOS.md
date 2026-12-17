# Clientes y pedidos en borrador: piloto SaaS

Este módulo amplía la base de registro SaaS independiente mediante tres tablas
nuevas: `saas_customers`, `saas_orders` y `saas_order_lines`. No abre,
modifica ni migra la base de datos del Motor legado. La migración es aditiva.
No conecta con WhatsApp, Dropi, pagos ni automatización.

## API
Todas las rutas se montan bajo `/api/workspaces/{id}`. Solo usuarios con una
sesión vigente y membresía en el negocio pueden consultar. Solo el propietario
puede escribir; las escrituras requieren el origen HTTPS exacto.

| Método | Ruta relativa | Acción |
|---|---|---|
| GET | /customers?limit=50&offset=0 | Clientes activos |
| POST | /customers | Crear cliente |
| GET | /customers/{customer} | Detalle |
| PUT | /customers/{customer} | Editar cliente activo |
| DELETE | /customers/{customer} | Archivar cliente, sin borrarlo |
| GET | /orders?limit=50&offset=0 | Borradores |
| POST | /orders | Crear borrador |
| GET | /orders/{order} | Detalle con artículos y precios históricos |

Cliente ficticio:
```json
{"nombre":"Cliente de prueba","correo":"cliente@example.test","telefono":"+573001112233"}
```
Nombre requerido, correo y teléfono opcionales. Si se aporta teléfono debe
estar en formato internacional (+ y dígitos, 8–15 dígitos). No se inventa
prefijo, dirección ni identidad. No guardar información real mientras el
piloto no tenga políticas de privacidad, retención, exportación y eliminación.

Pedido ficticio:
```json
{"solicitud_id":"draft-request-000001","cliente_id":"ID_DEL_CLIENTE","articulos":[{"articulo_id":"ID_DEL_ARTICULO","cantidad":2}]}
```

- `solicitud_id` (16–128 caracteres ASCII seguros) identifica un intento de
  creación. Repetir exactamente el mismo intento devuelve el borrador previo;
  reutilizar la clave con datos diferentes devuelve 409. No usar claves
  predecibles en la futura UI; generar una por intento y conservarla al reintentar.
- El servidor obtiene los precios y moneda de su propio catálogo. No acepta
  precios, totales, estados ni IDs de negocio del cliente HTTP.
- Los artículos y el cliente deben estar activos y pertenecer al mismo negocio.
  Las claves foráneas compuestas también impiden referencias cruzadas entre
  negocios. Límites: 1–50 artículos sin repeticiones, 1–1000 unidades por
  artículo, total entero en unidades monetarias menores hasta 10^15.
- Guarda una instantánea de nombre, tipo y precio unitario del artículo en el
  pedido. Los cambios posteriores al catálogo no alteran el borrador guardado.
- El estado es siempre `draft`. No se reserva inventario, no hay envío,
  aprobación, pago, mensajes, descuentos ni impuestos. No usarlo como flujo
  real de venta todavía. Archivado no equivale a eliminación de datos personales.

## Validación y pendientes
```sh
cd motor
go test ./internal/tenancy ./internal/saasauth
go vet ./internal/tenancy ./internal/saasauth
go build ./cmd/saas-auth
```

Pruebas de membresía, aislamiento entre negocios y cuentas, claves foráneas,
errores de validación, reintentos, persistencia de la instantánea y no
modificación de inventario. Pendiente UI de clientes y borradores, edición y
aprobación del pedido, separación del historial de conversaciones, lógica de
migración y privacidad, y compatibilidad con el Motor legado. No desplegar
en producción sin las verificaciones de infraestructura, TLS, autenticación
y la integración sobre main actualizado.

## Interfaz de operación (/saas/)

- En cada negocio se puede elegir Catálogo, Clientes y Pedidos. Los propietarios
  crean, editan y archivan clientes; los miembros consultan. El teléfono opcional
  exige formato internacional; no se envían comunicaciones.
- Pedidos lista los borradores con cliente, fecha y total. El detalle conserva
  los nombres y precios unitarios de los artículos guardados. El nombre de
  cliente es el actual (incluye identificación de clientes archivados en el
  detalle), no una instantánea histórica. Las listas tienen paginación.
- El editor permite elegir cliente activo y artículos del catálogo (incluye
  servicios), añadir hasta 50 líneas distintas y cantidades de 1 a 1000.
  Los selectores cargan páginas de hasta 100 opciones. El total de pantalla es
  estimado; el servidor recalcula y guarda los importes.
- Si una respuesta de creación de pedido se pierde, se congela la solicitud y
  se reintenta con la misma clave de idempotencia durante esa sesión. Si se
  abandona el formulario, se avisa de revisar la lista antes de crear otro.
  No se persisten datos personales ni claves en el almacenamiento del navegador.
  No se reserva inventario ni se envía a Dropi, WhatsApp o pagos.
- Al cambiar de negocio se limpian los datos de los formularios, listas y
  detalles; las respuestas asíncronas antiguas no pueden mostrarse en otro
  negocio. El cierre de sesión limpia el contenido. Los permisos de escritura
  siguen siendo verificados en el servidor.

Pruebas de interfaz con servidor HTTPS local y registro temporal de prueba,
sin Google real:
- Con Playwright y Chromium disponibles, `DS_BROWSER_TEST=1 go test -v ./internal/saasauth -run TestWorkspaceBrowser`.
- Alternativa de integración DOM y API real, sin motor gráfico: instalar
  `jsdom` en el entorno de pruebas y ejecutar
  `DS_DOM_TEST=1 go test -v ./internal/saasauth -run TestWorkspaceBrowser`.
  Cubre alta/edición/archivo de clientes, creación de borrador, respuesta
  perdida/reintento idempotente, separación entre negocios, historial
  archivado y cierre de sesión. No sustituye las pruebas visuales.
