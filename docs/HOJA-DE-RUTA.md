# Hoja de ruta de Dropshipper

Actualizada el 8 de diciembre de 2026. El primer piloto es Vantora Store en el servidor Linux de DatabaseMart.

## Orden de implementación

### Avance en el Motor

- El panel incorpora un borrador editable de Laia en modo manual. El Motor valida el último mensaje y registra la aprobación antes de enviarlo. Los borradores y su estado quedan en SQLite.
- El comando `motor respaldo` prepara un ZIP local en `data/respaldos` con una copia de SQLite y los medios. Los lanzadores de Windows exigen ese respaldo antes de instalar un binario nuevo. El ZIP contiene datos privados. El respaldo externo cifrado y los ensayos de restauración del VPS siguen en la fase de continuidad.
- **Conexiones → Asistencia** guarda el número que recibe los avisos de traspaso. La llamada depende de habilitación y pruebas del canal. **Conexiones → Transcripción de notas de voz** permite elegir una clave oficial de DeepSeek.
- **Productos → Ficha → IDs de anuncios de Meta** permite asociar la referencia de un anuncio a un SKU. El Motor conserva ese contexto en los mensajes recibidos por Cloud.
- **Conversaciones** permite buscar por nombre, teléfono, texto del historial o transcripción, incluidas las conversaciones archivadas. El detalle carga los mensajes recientes y ofrece cargar páginas anteriores.
- **Pedidos** admite un mínimo unitario en borradores. Sofía puede cotizar cantidades con stock verificado y el Motor comprueba el mínimo y el stock al confirmar y enviar a Dropi. Las referencias con variantes requieren una fuente de inventario específica antes de cotizarlas.
- **Productos → Ofertas y costos** admite combos exactos en precio total o por unidad y tramos «Desde» en precio por unidad. Un combo exacto tiene prioridad y, para las demás cantidades, se aplica el tramo con el mayor umbral que corresponda. Si no existe un tramo aplicable, se usa el precio individual.
- **Inicio** muestra la curva de ventas de 7 o 30 días en hora de Colombia con importe, pedidos y unidades de clientes reales. **Conversaciones → Vaciar contexto** requiere confirmación, preserva los pedidos y el historial y hace que Laia use el contexto nuevo.
- **Conexiones → Asistencia → Probar aviso** envía una prueba al número guardado cuando el operador pulsa el botón. Cada escalamiento conserva un solo aviso abierto por chat. Los mensajes con más de seis horas que WhatsApp Web entregue tras una desconexión quedan guardados para revisión.
- **Productos → Multimedia** admite JPEG, PNG y MP4 con descripción editable. Los videos necesitan descripción para habilitar su selección automática. Las fotos pueden recibir una descripción de la API oficial de DeepSeek. La integración incluye envío Cloud y Web sujeto a prueba real.
- El [despliegue Linux](DESPLIEGUE-LINUX.md) incluye un servicio de arranque automático, configuración del proxy HTTPS y pasos de migración. El VPS, la entrega real de avisos y el piloto en iPhone deben verificarse con las cuentas y el servidor de producción.

| Fase | Entregable | Condición para avanzar |
| --- | --- | --- |
| 0 | Banco de chats, respaldos y actualización recuperable | Restauración comprobada con historial, archivos, estados y mensajes pendientes |
| 1 | Manual asistido, DeepSeek para notas de voz y avisos al dueño | Borradores sin envíos involuntarios, prueba de audio y escalamiento desde ambos canales |
| 2 | Producto correcto desde Meta, cantidades, precios y medios | Pruebas de conversaciones, cotizaciones, pedidos concurrentes y envío de material |
| 3 | Motor permanente en DatabaseMart y PWA para iPhone | Piloto con el PC apagado, recuperación ensayada y flujos móviles comprobados |
| 4 | Piloto comercial | Separación de tiendas verificada y operación medible antes de abrir el servicio |

### Punto de partida en el repositorio

- SQLite ya guarda contactos, mensajes, pedidos, alertas y la bandeja de webhooks de Cloud. El catálogo y la guía de ventas se recargan en vivo. La copia restaurable del conjunto de datos y el proceso de actualización todavía necesitan pruebas de extremo a extremo.
- Ya existe toma de control por chat y un aviso de WhatsApp al dueño. Las notas de voz se pueden reproducir en el panel. La transcripción admite la API oficial de DeepSeek cuando está seleccionada en Conexiones.
- El receptor Cloud conserva el título y texto de la referencia publicitaria como parte del mensaje. El Motor ya tiene catálogo, cotización de fletes y acceso a datos de stock en la integración Dropi. Hay rutas de venta que todavía eligen el pedido abierto más reciente del cliente.
- El panel tiene un manifiesto instalable y un service worker para los recursos estáticos. El piloto en iPhone, los avisos push y el despliegue independiente del PC siguen pendientes.

## 0. Banco de chats y continuidad

- Mantener el historial canónico en la base de datos existente. Crear en el panel **Banco de chats** con búsqueda por cliente, filtros por fecha, producto, anuncio, estado y modo, y acceso a conversaciones archivadas. El detalle conserva mensajes en orden, multimedia, transcripciones, autor, estados de entrega, pedidos relacionados, borradores y traspasos. Usar paginación e índices para buscar sin cargar todo el historial.
- Usar identificadores estables de tienda, cuenta de WhatsApp y contacto. Guardar los identificadores externos de mensajes por canal y cuenta para descartar duplicados. Permitir vincular identidades equivalentes cuando se verifica el número. Así un cambio de conexión puede mantener el historial sin mezclar clientes distintos.
- Separar la carpeta de datos del ejecutable y exigir que el lanzador y el servicio usen la misma ubicación explícita. El respaldo incluye SQLite, medios de chats y productos, configuración y, si corresponde, la sesión del dispositivo vinculado. Cifrar respaldos y guardarlos fuera del equipo principal, con acceso restringido. Mantener las claves, conversaciones y adjuntos fuera de Git. Configurar retención y eliminación desde la operación de la tienda.
- Generar una copia consistente con la API de respaldo de SQLite o `VACUUM INTO`. Usar archivos de medios inmutables y un manifiesto con comprobación de tamaño y hash de los adjuntos referenciados. Crear respaldos periódicos y antes de cada migración. Como objetivo inicial, conservar todo mensaje ya confirmado en una actualización normal y limitar la pérdida ante la caída total del servidor a 15 minutos, sujeto a medir los respaldos. [SQLite Online Backup API](https://sqlite.org/backup.html)
- Ensayar la restauración en una instancia aislada, con envíos desactivados. Validar integridad, recuentos por estado, últimos mensajes de muestra y existencia de los adjuntos. Antes de promover una versión, verificar el nuevo esquema y usar migraciones versionadas. Para revertir, conservar los mensajes recibidos desde el corte. Si el binario anterior no entiende el esquema nuevo, conciliar esos mensajes antes de volver a una copia anterior.
- Persistir entrada y salida. Cloud confirma un webhook después de guardarlo y procesa la cola al reiniciar. Para Web, comprobar con una desconexión real qué eventos puede recuperar la sesión vinculada y señalar en el panel los intervalos sin confirmación. Los reintentos de envío tienen identificador único y estado visible. Un resultado incierto se reconcilia con el canal antes de reenviar.

**Prueba de salida.** Con chats normales y archivados, audios, pedidos, borradores, un mensaje entrante pendiente y un envío incierto, interrumpir el proceso, actualizar, restaurar y abrir el panel de pruebas. Cada elemento debe conservar su identidad y estado. Registrar qué recuperó cada canal durante la desconexión.

## 1. Manual asistido, notas de voz y alertas

### Dos modos de conversación

| Modo | Qué hace Sofía | Qué hace el operador |
| --- | --- | --- |
| Automático | Atiende los mensajes y ejecuta las herramientas autorizadas. Puede pedir ayuda con un motivo concreto. | Puede tomar el chat o retomar uno que espera atención. |
| Manual asistido | Prepara un borrador privado con Laia a partir de una instrucción y del contexto del chat. | Edita el borrador, lo descarta o pulsa **Aceptar y enviar**. Puede elegir **Volver a automático** explícitamente. |

- **Tomar control** y **Pedir asistencia** usan la misma transición persistente. Al entrar en manual, cancelar respuestas automáticas que aún se puedan cancelar. Verificar el modo y la versión del chat inmediatamente antes de entregar un envío. Si ya se entregó al proveedor, mostrar su estado real. Reanudar revisa el último mensaje sin respuesta y evita repetir lo que el operador ya envió.
- En el chat, abrir **Pedir borrador a Laia**. Ejemplo de instrucción: «Respóndele que también tengo otros productos». Laia lee los mensajes recientes, los productos activos y el pedido seleccionado. Devuelve un texto editable y puede proponer un archivo del catálogo. Solo la aprobación humana crea una orden de envío. Si entra un mensaje nuevo mientras se prepara el borrador, mostrar que cambió el contexto y permitir regenerarlo. Registrar quién autorizó el envío y proteger contra dobles toques o reintentos.
- Mantener separadas las instrucciones internas del texto para el cliente. Usar una sola presentación por chat y una respuesta agrupada por turno. Ante un dato faltante, consultar la herramienta aplicable, pedir una aclaración concreta cuando el cliente pueda resolverla o escalar una duda que realmente necesita al dueño.

### DeepSeek para notas de voz

- Elegir en **Conexiones → Transcripción de notas de voz** una credencial asociada a `https://api.deepseek.com`. Usar el servicio oficial de reconocimiento `POST /v1/tools/asr` con el audio en el campo multipart `file`. La documentación admite Ogg Opus y WAV PCM de 16 bits, español, hasta 8 MiB y 120 segundos por archivo. Confirmar disponibilidad y tarifa con una nota de prueba antes de activarlo. [DeepSeek Speech to Text](https://api-docs.deepseek.com/guides/asr/) · [Referencia de la API](https://api-docs.deepseek.com/api/asr/)
- Conservar el original para reproducirlo y la transcripción vinculada para que Sofía responda con el contexto correcto. Guardar estado y referencia de la solicitud. Deduplicar por mensaje y archivo, reintentar errores transitorios con límite y mostrar en el panel cuándo hace falta escuchar una nota manualmente. Para formatos o duraciones fuera de límite, validar conversión o segmentación con orden antes de automatizarla. Sin un resultado usable, responder al texto acompañante si existe o pedir que escriban la duda en una sola frase.
- Mostrar que el audio nuevo se procesa en DeepSeek. El operador habilita el servicio desde el panel. Conservar la opción de escuchar el audio incluso si falta saldo, falla el proveedor o se desactiva la transcripción.

### Pedir asistencia al número personal

- En **Conexiones → Asistencia** guardar un número personal verificado, horario y canales habilitados. Añadir **Probar aviso** y mostrar si la cuenta puede llamar. Un caso urgente queda en el panel y envía una notificación con el motivo y un acceso autenticado al chat. Mantener el contenido del cliente dentro del panel.
- Deduplicar por caso. Mostrar estados de aviso, llamada y toma de control por separado. Si Sofía no puede verificar stock, una especificación que condiciona la compra o una oferta especial, abre un caso y, si corresponde, envía al cliente una respuesta breve. Silenciar avisos repetidos mientras el caso esté abierto y cerrarlo cuando alguien tome el chat.
- **WhatsApp Cloud.** La llamada saliente a tu número personal depende de que la cuenta esté habilitada y el destinatario haya concedido permiso de llamada. Verificar elegibilidad, permiso, costos, señalización y una llamada real con el número de prueba. Usar el aviso del panel y push si la llamada no está disponible o no logra conectarse. [Meta WhatsApp Business Platform](https://developers.facebook.com/documentation/business-messaging/whatsapp/overview) · [Permiso previo para llamadas salientes](https://www.twilio.com/docs/voice/whatsapp-business-calling#business-initiated-call-permission-and-consent)
- **WhatsApp Web.** La dependencia `whatsmeow` que usa el Motor recibe eventos de llamadas, pero la versión instalada carece de una función pública para iniciar una llamada de audio. Entregar la alerta por WhatsApp, panel o push. Evaluar el timbrado desde una integración Cloud separada y elegible si el chat entró por Web. La llamada nativa desde la sesión Web queda sujeta a soporte verificable de la dependencia. [Seguimiento de llamadas en whatsmeow](https://github.com/tulir/whatsmeow/issues/555)

**Prueba de salida.** Recibir mensajes nuevos mientras se aprueba un borrador y alternar modos. Probar un audio Ogg, una nota fuera de límite, un fallo temporal y un cliente que escribe además del audio. Probar un solo aviso por incidente y el comportamiento si la llamada carece de permiso.

## 2. Contexto comercial, cantidades y catálogo de medios

### Lo que hay que configurar en Meta

1. En el anuncio de clic a WhatsApp, verificar que el destino sea el número de negocio conectado al Motor.
2. En la plantilla de inicio del anuncio, configurar un mensaje precargado que mencione el producto. Para la pizarra, usar «Hola, quiero información sobre la pizarra LED». Repetir por cada anuncio de otro producto. Si varios videos y el carrusel anuncian el mismo tablero, asociarlos a la misma referencia.
3. Copiar el ID de cada anuncio desde el Administrador de anuncios y pegarlo en **Productos → Ficha → IDs de anuncios de Meta** del producto correspondiente. Si el cliente cambia el texto precargado, Cloud puede resolver con `referral.source_id` cuando venga en el evento. Validar con un clic real y un mensaje de prueba por producto y por canal.

[Meta Ad Creative Link Data y mensaje precargado](https://developers.facebook.com/docs/marketing-api/reference/ad-creative-link-data) · [Ejemplo de notificación de clic a WhatsApp de Meta](https://www.postman.com/meta/whatsapp-business-platform/request/g7sv9jo/received-message-triggered-by-click-to-whatsapp-ads)

- Guardar la atribución por ingreso y mantener un producto de conversación separado del historial comercial. Prioridad: producto señalado explícitamente por el cliente, identificación comprobada del anuncio, producto del hilo actual y texto precargado inequívoco. Cuando Web no traiga la referencia, usar el texto recibido o el contexto disponible. Si hay dos opciones plausibles, hacer una sola pregunta. «¿Cuánto por 2?» desde el anuncio de pizarra debe devolver la oferta de dos del SKU correcto.
- Para «busco un regalo» sin contexto, buscar entre productos activos con disponibilidad conocida. Ofrecer hasta dos opciones pertinentes con una diferencia útil y una pregunta sobre ocasión, edad de quien lo recibirá o presupuesto, según lo que falte. Usar beneficios verificables y continuar según la respuesta del cliente.

### Descuentos, volumen y varios pedidos por cliente

- **Productos → Ofertas** conserva precios fijos y admite tramos por cantidad. En **Pedidos → Cotización de volumen**, el dueño configura o aprueba un mínimo para ese pedido, con cantidad, producto, origen, flete, total y vigencia. Mostrar claramente el mínimo unitario y el total en COP. Las herramientas de ventas devuelven el precio y el motivo a Sofía. El servidor valida cantidad, precio y oferta al cotizar, confirmar y despachar. El mínimo nunca se expone en el chat. Una excepción por debajo del mínimo requiere autorización explícita y queda auditada.
- Al pedir descuento, presentar la oferta válida más cercana a la necesidad. Para cualquier cantidad entera positiva, consultar stock vigente de la referencia y bodega correspondiente, calcular flete del volumen y comprobar unidades disponibles. Para stock incierto, desactualizado o menor a lo solicitado, pedir asistencia u ofrecer una cantidad comprobada. Revalidar cuando se confirme y cuando se cree el pedido en Dropi. Solo afirmar que hay unidades reservadas si el proveedor lo confirma.
- Usar costos, flete, recaudo y margen configurados para el piso del precio. Si el pedido requiere varios paquetes u orígenes, cotizarlos y presentarlos antes de pedir un sí. Tratar la cotización aprobada como un registro versionado, con total y vencimiento. Si cambian el stock o el precio, pedir confirmación sobre el nuevo total.
- Modelar líneas de pedido con SKU, cantidad, oferta y precio. Un cliente puede tener varios pedidos en paralelo con identificadores propios. La IA usa el pedido que el cliente menciona o el borrador que abrió para esa compra. Si dice «mi pedido» y hay varios posibles, muestra opciones breves para identificarlo. Proteger confirmación, cobro y creación en Dropi con identificadores únicos por pedido.

### Fotos y videos por producto

- Añadir **Productos → Multimedia** para cargar fotos y videos, marcarlos como enviables, definir orden y registrar descripción, finalidad y referencia. En fotos sin descripción, generar un texto cuando el cliente pida un material y haga falta identificarlo. Elegir un modelo con entrada de imagen verificada, guardar la sugerencia como tal y permitir que el operador la corrija. Usar la ficha para las especificaciones. Para videos, usar la descripción manual del operador antes de habilitar selección automática. [DeepSeek, modalidades por modelo](https://api-docs.deepseek.com/api/list-models/)
- La IA elige un archivo del SKU activo que responda a la pregunta, con un texto breve si aporta algo. Para Cloud, subir los archivos al canal y guardar su ID cuando aplique. Para Web, implementar y probar la carga y el envío con la sesión vinculada. Validar formato, tamaño, permisos y estado de entrega. Registrar qué se mandó para evitar reenviarlo por error. [Meta, envío de imágenes](https://www.postman.com/meta/whatsapp-business-platform/http-request/13382743-625ef3a4-06af-4567-9cd4-ccf87f6e60fd) · [Meta, envío de videos](https://www.postman.com/meta/whatsapp-business-platform/request/ynl0zxu/send-video-message-by-id)

**Prueba de salida.** Simular un lead con y sin referencia, cantidades 2 y 20, stock insuficiente, stock que cambia entre cotización y confirmación, solicitud por debajo del mínimo y dos pedidos del mismo cliente. Probar una foto sin descripción, un video con descripción manual y el registro de entrega en Cloud y Web.

### Regresiones que deben bloquear una actualización

| Caso | Resultado esperado |
| --- | --- |
| El cliente retoma el chat o manda varios mensajes cortos | Sofía mantiene la marca correcta, recuerda el producto y contesta el turno agrupado sin volver a presentarse. |
| El cliente pregunta por las medidas y falta la ficha técnica | Sofía indica el dato pendiente con claridad y mantiene el hilo. Si hay medidas, las toma de la referencia que se vende. |
| El cliente pide precio por uno y por dos, con envío gratis | Se muestran el total de cada oferta y el ahorro real. Se verifica la política de pago antes de prometer contraentrega. |
| El cliente dice «yo te aviso» | Sofía aporta un beneficio pertinente si suma algo y espera a que el cliente retome. |
| Se reinicia justo antes de responder o cuando WhatsApp reintenta el evento | Se conserva el mensaje, se reanuda el turno pendiente y se deduplican los eventos y los envíos registrados. |
| El operador toma el chat mientras Sofía prepara una respuesta | Se frena el mensaje automático que sigue en cola. En manual, solo llega al cliente el texto que el operador acepta. |

## 3. PWA en iPhone y servidor DatabaseMart

### Experiencia móvil

- Usar una navegación inferior con **Chats**, **Pedidos**, **Productos** y **Más**. Enfocar la pantalla de chat en mensajes, estado, toma de control y borrador. Inspirarse en convenciones de iOS con controles táctiles amplios, áreas seguras, tipografía clara, buscador, teclado bien manejado, contraste accesible y tema claro/oscuro. Mantener la vista de escritorio cuando hay espacio.
- Completar manifest, iconos y pantalla independiente. El service worker guarda recursos estáticos. Los chats y medios privados se sirven con autenticación y sin caché persistente por defecto. Cuando el iPhone pierde señal, indicar el estado y no presentar un envío como completado hasta recibir confirmación. Añadir Web Push para avisos de asistencia y aprobaciones. En iOS, comprobar la instalación en pantalla de inicio y solicitar permiso desde una acción del operador. [Apple, notificaciones web](https://developer.apple.com/documentation/usernotifications/sending-web-push-notifications-in-web-apps-and-browsers)

### Migración y pruebas

1. Inventariar distribución, arquitectura, espacio, dominio y red del VPS de DatabaseMart. Compilar para Linux y probar rutas de archivos, formatos de medios y versiones de WhatsApp y Dropi en una copia de ensayo. Primero usar un número de prueba o desactivar los envíos.
2. Servir con HTTPS detrás de un proxy inverso. Ejecutar el Motor como servicio `systemd` con usuario dedicado, reinicio automático y directorio persistente. Separar panel autenticado de webhooks externos. Configurar acceso por roles, secretos fuera del binario, salud del servicio, logs sin datos innecesarios y respaldo externo. Usar SQLite en un volumen persistente para la primera tienda. [DatabaseMart, VPS](https://www.databasemart.com/faq/product-questions/vps) · [Política de respaldos del proveedor](https://www.databasemart.com/tos)
3. Ensayar el corte. Verificar el respaldo, transferir datos y archivos, revisar una restauración y poner el Motor de Windows en pausa de forma controlada. Reconciliar la cola y conservar un solo emisor activo por cuenta. Apuntar el webhook Cloud al dominio HTTPS y verificarlo en Meta. En Web, validar el dispositivo vinculado en Linux y volver a vincularlo si la sesión lo exige. Habilitar envíos tras validar el historial y una conversación real de prueba.
4. Instalar la PWA en el iPhone y probar por Wi-Fi y datos móviles. Con el PC apagado, recibir un texto y un audio, usar manual asistido, cerrar y volver a abrir la app, probar un aviso y reiniciar el servicio Linux. Medir mensajes procesados, latencia, alertas y recuperación. Guardar un procedimiento de reversión que conserve los mensajes nuevos de ambos lados del corte.

## 4. Piloto antes de convertirlo en un servicio comercial

- Completar al menos una semana de operación con Vantora Store y registrar respuestas duplicadas, conversaciones sin atender, tiempo de respuesta, precisión de cotizaciones, costo de transcripción y tasa de cierres. Revisar fallas con conversaciones sintéticas o muestras anonimizadas.
- Antes de incorporar otra tienda, aislar cuentas, catálogos, clientes, medios, claves y permisos por tienda. Probar que ninguna tienda lea o mande mensajes de otra, incluso al restaurar una copia. Evaluar PostgreSQL y almacenamiento de archivos separado cuando el volumen o la concurrencia lo justifiquen. Usar Cloud como canal de referencia para evaluar una oferta comercial.
- Abrir el piloto por invitación después de validar altas y bajas de tiendas, exportación y eliminación de datos, respaldo y restauración, soporte, métricas, costos por tienda y requisitos aplicables de los proveedores. Definir el alcance comercial con resultados del piloto.
