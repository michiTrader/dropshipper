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
