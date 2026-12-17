# Interfaz inicial SaaS: selector y catálogo

La interfaz independiente vive en `/saas/` del servicio `saas-auth`. La
autenticación Google OIDC existente redirige a esa ruta tras un callback
verificado. El panel legado de Genspark no se modifica.

- En sesión iniciada: crear negocios (productos, servicios o ambos), cambiar de
  negocio, consultar su catálogo paginado y, como propietario, crear, editar
  y archivar artículos. Un miembro solo consulta.
- El precio se introduce como importe decimal sin separadores de miles. COP,
  USD, EUR y MXN utilizan dos unidades decimales en este contrato API; el valor
  se transforma en entero sin redondear. No se convierte entre monedas.
- El frontend no guarda credenciales ni datos del catálogo en localStorage ni
  en caché PWA. Al cerrar sesión borra el estado visual. Cambiar de negocio
  invalida peticiones anteriores para evitar mostrar respuestas de otro negocio.
- La UI requiere HTTPS del origen exacto configurado en el servicio, incluso
  para sus archivos estáticos. El acceso a datos usa la sesión autenticada del
  servidor, con política CSP restrictiva y no-store. No hay login ficticio ni
  bypass de autenticación en producción.

## Despliegue posterior
Cuando se valide el certificado del dominio, configurar el proxy para enrutar
`/saas/`, `/auth/` y `/api/workspaces` (incluida su subruta) hacia el
listener privado de `saas-auth`, dejando el Motor legado en su propio
listener. No publicar el servicio hasta configurar Google OIDC, comprobar
aislamiento y fusionar el parche con main actualizado. El código todavía no
integra los módulos legados de pedidos, chats o WhatsApp ni es una PWA
instalable por sí sola.

## Pruebas

```sh
cd motor
go test ./internal/tenancy ./internal/saasauth
go vet ./internal/tenancy ./internal/saasauth
node --test internal/saasauth/testdata/money.test.cjs
node --check internal/saasauth/ui/app.js
go build ./cmd/saas-auth
```

Prueba opcional de extremo a extremo en navegador, requiere Node, Playwright
y Chromium habilitados:

```sh
DS_BROWSER_TEST=1 go test -v -run TestWorkspaceBrowser ./internal/saasauth
```

Se utiliza un servidor HTTPS de loopback, una sesión ficticia y una base
temporal. La excepción TLS del navegador se aplica exclusivamente a ese
servidor de prueba autogenerado. La prueba crea dos negocios, cambia de
negocio, crea producto y servicio, edita, archiva y cierra sesión. Comprueba
que no haya desbordamiento horizontal en vistas móvil/escritorio. Esta
prueba quedó pendiente de ejecución en el entorno inicial por falta de
Chromium y bloqueo de la descarga; no se afirma validación visual.

## Evolución del piloto: diseño compartido, PWA y borradores

La UI de /saas/ recupera la paleta cálida, acento cobalto, relieve mate,
tipografía Barlow (archivos y licencia copiados del panel propio), icono,
tema claro/oscuro y navegación responsive del rediseño original. No carga
el JS ni las rutas de datos del Motor legado. El tema es la única preferencia
persistida en localStorage, nunca credenciales ni datos comerciales.

Manifest, iconos y service worker acotado a /saas/. No se registra un
service worker global y no se guarda contenido en Cache Storage; navegación
sólo por red y página genérica si no hay conexión. Instalación real en Safari
iOS/Android/PC pendiente; requiere navegador compatible y HTTPS.

Migración v9: borradores privados por negocio y conversación (GET/PUT/DELETE
en /api/workspaces/{id}/conversations/{conversation}/draft), miembros consultan
y propietarios modifican. Guardado explícito del texto, borrado y aislamiento
en el servidor. No hay envío, generación IA ni cola saliente; dos ediciones
simultáneas de la misma conversación conservan la última escritura.
El navegador limpia borradores al cambiar de negocio o cerrar sesión,
sin caché privada. Validación con HTTP y DOM de datos sintéticos.
No migrar ni activar el WhatsApp real. Al actualizar el piloto, el reinicio
revoca la sesión de propietario pero conserva el registro SQLite de negocios.
