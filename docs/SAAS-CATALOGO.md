# Catálogo del piloto SaaS

Este módulo añade un catálogo aislado al servicio de identidad `saas-auth`.
No comparte datos con el Motor legado ni modifica su interfaz/PWA. La migración
aditiva crea `saas_catalog_items` en la base de registro independiente. No modifica
las tablas del Motor ni importa productos existentes. Debe integrarse y probarse
contra el main actualizado antes del despliegue.

## API autenticada

| Método | Ruta | Resultado |
|---|---|---|
| GET | /api/workspaces/{id}/catalog?limit=50&offset=0 | Artículos activos |
| POST | /api/workspaces/{id}/catalog | Crear (201) |
| GET | /api/workspaces/{id}/catalog/{item} | Ver, incluso archivado |
| PUT | /api/workspaces/{id}/catalog/{item} | Actualizar (200) |
| DELETE | /api/workspaces/{id}/catalog/{item} | Archivar (204), sin borrar |

Ejemplo de producto de prueba, COP 69.000, expresado en unidades monetarias
menores (centésimos en COP; el cliente debe convertir según la moneda):
```json
{"tipo":"product","nombre":"Pizarra LED","descripcion":"Producto de prueba","precio_unidades_menores":6900000,"existencias":10}
```

Para un servicio no se indica inventario:
```json
{"tipo":"service","nombre":"Diseño web","precio_unidades_menores":5000}
```

El servidor asigna el ID y la moneda; no acepta un propietario o ID de
negocio en el JSON. El precio es requerido, entero y no negativo; cero permite
una oferta gratuita. Inventario opcional para productos, prohibido para
servicios. No hay conversión de monedas ni cálculo de impuestos. Un negocio
de productos no puede crear servicios y viceversa; uno mixto admite ambos.
Tipo y moneda de un artículo no cambian: archivar y crear uno nuevo.

La identidad viene de una sesión de servidor válida. Todas las consultas y
modificaciones verifican membresía dentro de la misma transacción y
restringen por negocio. Los propietarios escriben; los miembros consultan.
Las operaciones de escritura exigen el origen HTTPS configurado, y las
respuestas no se almacenan en caché. No hay exposición pública de este
servicio sin verificar HTTPS y configurar Google OIDC.

## Verificación
```sh
cd motor
go test ./internal/tenancy ./internal/saasauth
go vet ./internal/tenancy ./internal/saasauth
go build ./cmd/saas-auth
```

Pendientes: selector visual integrado en la PWA, recuperación de archivados en
la interfaz, catálogo de variantes, fotos, pedidos e inventario transaccional,
integración con IA y migración de Vantora Store, límites de consumo y
suscripciones. No conecta WhatsApp ni crea pedidos.
