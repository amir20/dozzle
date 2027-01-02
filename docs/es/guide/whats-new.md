---
title: Lo que llega en la v12
description: Dozzle v12 da a cada aplicación una página y un log que se mantienen tras las actualizaciones, y muestra primero las aplicaciones que requieren atención.
sourceHash: 489f3df53736
---

# <Icon icon="mdi:party-popper" inline /> Lo que llega en la v12

La v12 gira en torno a tus aplicaciones y no a sus contenedores. Una aplicación es un servicio de Compose, un servicio de Swarm, un workload de Kubernetes o un contenedor iniciado por separado. Tiene una fila, una página y un log, y siguen siendo los mismos cuando una actualización o un redespliegue reemplaza el contenedor.

## Una página y un log por aplicación

- **La página continúa tras una actualización.** Cuando se reemplaza un contenedor, la página de la aplicación sigue abierta y las líneas del contenedor nuevo siguen a las del antiguo. Una línea en el log marca el punto: la actualización con sus versiones, o **Contenedor reemplazado** con cómo terminó el antiguo.
- **Las copias, juntas.** Un servicio con tres copias es una fila con ×3 y un log con las líneas de las tres. Abre el menú del nombre para ocultar copias, ver solo una o reiniciar una.
- **Un enlace que dura.** La dirección nombra la aplicación, por ejemplo `/app/<host>/<project>/<service>`, y no un ID de contenedor. Sigue funcionando después del próximo redespliegue.

Docker borra el log de un contenedor junto con el contenedor. Para volver atrás hasta contenedores ya borrados hace falta [Dozzle Cloud](/es/guide/dozzle-cloud), que conserva sus líneas.

## Encontrar el momento exacto

- **Volumen de logs.** Una franja encima del log muestra cuánto se registró y cuándo, con los errores en rojo y una marca por cada actualización. Haz clic o arrastra para ir a ese momento. Se oculta en **⋮ > Visualización > Volumen de logs**.
- **Ir a una hora.** Elige **Ir a una hora** en el menú de tiempo e indica el día y la hora.
- **Inicio del contenedor.** En el mismo menú, **Inicio del contenedor** va a la primera línea del contenedor que estás leyendo y después al anterior. Más atrás, **Último inicio** vuelve al más reciente.
- **Nuevo desde tu última visita.** Si has estado fuera una hora o más, una línea en el log muestra dónde lo dejaste, y un botón arriba te lleva allí.
- **Buscar en este log.** La lupa de la parte superior del log abre la búsqueda. En la paleta de comandos (⌘K o Ctrl+K), escribe una palabra y elige **Buscar en este log**.

## La página de inicio empieza por lo importante

- **Requiere atención** muestra las aplicaciones en mal estado, las que se reinician una y otra vez o terminaron con un error, y los discos casi llenos.
- **Actualizaciones pendientes** muestra las aplicaciones con una imagen más reciente. Con las [acciones](/es/guide/actions) activadas, puedes actualizar una o todas desde ahí.
- **Aplicaciones** tiene una fila por aplicación en lugar de una por contenedor.

Con Dozzle Cloud vinculado, **Requiere atención** muestra también lo que ha encontrado en tus logs, y cada aplicación tiene una línea de memoria de las últimas 24 horas.

## En todo lo demás

- **Barra lateral y búsqueda por aplicación.** Ambas muestran cada aplicación una sola vez, tenga las copias que tenga. Lo que se fija es la aplicación.
- **Alertas que siguen a la aplicación.** Con **⋮ > Avisarme sobre** una aplicación configuras alertas para un fallo, una comprobación de estado fallida o un error en el log. Incluyen todas las copias y siguen funcionando tras una actualización. Consulta [Alertas](/es/guide/alerts-and-webhooks#alert-for-one-app).
- **Stacks, grupos, namespaces y hosts** se abren en la misma vista de logs, con el volumen de logs, el salto a una hora y la búsqueda.
- **Configuración en una sola pantalla.** Consulta el [Asistente de configuración](/es/guide/setup-wizard).

## Actualizar a la v12

No hay nada que migrar. Los ajustes, los elementos fijados, los usuarios y las reglas de alerta de `/data` se conservan, y no ha cambiado ninguna variable de entorno ni etiqueta.

**Los enlaces antiguos siguen funcionando:**

- `/container/<id>` abre la página de la aplicación. Si la aplicación tiene varias copias, abre esa copia.
- `/container/<id>/time/<datetime>` abre la página de la aplicación en ese momento.
- `/service/<name>` y `/owner/<name>` abren la aplicación. Si el nombre coincide con más de una, las muestran todas.
- `/show?name=<name>` abre la aplicación, y ahora también acepta el nombre de un servicio de Compose.
- `/stack/`, `/group/`, `/namespace/`, `/host/`, `/host-group/` y `/merged/` no han cambiado.

Dozzle recuerda en `/data/app-links.json` qué contenedor pertenecía a qué aplicación, así que un enlace a un contenedor ya reemplazado sigue abriendo la aplicación. Sin `/data` en un volumen, esos enlaces dejan de funcionar cuando se recrea Dozzle. Los enlaces a contenedores que ya no existían antes de actualizar no se pueden asociar a una aplicación.

**Lo que puede sorprenderte:**

- **El menú ⋮ actúa sobre todas las copias.** En la página de una aplicación con varias copias, detener y reiniciar se aplican a todas. Para actuar sobre una sola, usa el menú del nombre.
- **Seguir contenedores recreados** ya no está en los ajustes. La página siempre sigue a la aplicación.
- **Contenedores en ejecución** en la barra lateral ahora se llama **Aplicaciones**.
- **El aviso de actualización ha cambiado de sitio**: del punto en el menú ⋮ a un botón junto a la versión, en la parte superior de la página.
- **Los agentes de la v11 siguen funcionando.** Actualízalos también: un agente antiguo puede no indicar cómo terminó un contenedor detenido.

## Novedades de la v11.6

Lo principal de la v11.6 es lo que pasa cuando un contenedor ya no está. Un contenedor eliminado se queda ahora en la barra lateral y, si Dozzle Cloud tiene sus líneas, puedes seguir leyendo sus logs. Dozzle Cloud para iPhone y iPad también está ya en el App Store.

### Los contenedores eliminados conservan sus logs

Hasta ahora, un `docker rm` o un redespliegue se llevaba los logs del contenedor. El fallo que querías revisar ya no estaba cuando abrías Dozzle.

- **Los contenedores eliminados se quedan en la barra lateral.** Con **Mostrar contenedores parados** activado, un contenedor eliminado en las últimas 24 horas aparece como una fila atenuada dentro de su grupo (proyecto de compose, stack, namespace), con su icono de aplicación y un distintivo de papelera. Pasa el ratón por encima para ver cuándo se eliminó. El filtro de la barra lateral también los encuentra.
- **Ábrelo y lee sus logs.** Con Dozzle Cloud enlazado, la fila abre los logs guardados del contenedor, en solo lectura, en la misma URL que tenía el contenedor. Un enlace que alguien te envió antes de que se eliminara el contenedor sigue funcionando. La barra de título dice cómo terminó: el código de salida, o que se quedó sin memoria. Desplázate hacia arriba para ver líneas más antiguas, hasta el principio de lo que Cloud guardó.
- **Descargar y copiar.** El menú tiene Descargar, Copiar registros y Copiar enlace permanente, hasta 20.000 líneas.
- **Sobrevive a un reinicio.** Cuando Dozzle se reinicia, pregunta a Cloud qué contenedores tienen logs guardados y lista los que ya no existen, incluidos los contenedores eliminados mientras Dozzle estaba caído.
- **Los redespliegues no dejan fantasmas.** Cuando vuelve el mismo servicio o contenedor de compose, la fila eliminada desaparece y el enlace te lleva al nuevo.
- **De la búsqueda al contexto.** Un resultado de búsqueda de Cloud en un contenedor eliminado tiene **Ver en contexto**, que abre sus logs en esa línea.

Sin Cloud, un contenedor eliminado sigue apareciendo en la barra lateral con cómo terminó, y su página lo explica en una línea. Se guardan logs de los contenedores que envían a Cloud, que por defecto son todos. Un contenedor con la etiqueta `dev.dozzle.cloud.min_level=disabled` no envía nada, así que no hay nada que mostrar de él. Consulta [Tus datos](/es/guide/dozzle-cloud/your-data) y [Vincular tu instancia](/es/guide/dozzle-cloud/connecting).

**Mostrar contenedores parados** se aplica ahora también en los stacks, servicios y grupos de Swarm, así que las tareas detenidas aparecen ahí cuando está activado.

### Dozzle Cloud para iPhone, ahora en el App Store

La app está en el App Store para iPhone y iPad. Abre [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) en tu iPhone y te lleva directamente allí. Es gratis con cualquier cuenta de Dozzle Cloud.

- **Alertas push con las que puedes actuar.** Mantén pulsada una alerta para hacer **Restart** del contenedor o **Mute** de ese tipo de alerta, sin abrir la app.
- **Logs en vivo** de cualquier contenedor, con las líneas guardadas más antiguas cargándose al desplazarte hacia arriba.
- **Hallazgos, alertas y actualizaciones**, incluido **Roll Back** para una actualización que salió mal.
- **Pregunta a Dozzle Cloud** por tus contenedores desde cualquier sitio, con gráficos en las respuestas.
- **Un widget para la pantalla de inicio** con tus hallazgos abiertos, inicio de sesión con Apple, compatibilidad con iPad y la app en siete idiomas.

Consulta [App de iPhone](/es/guide/dozzle-cloud/channels#iphone-app-beta) para configurarla.

### Logs

- **Estilo de línea legible.** Activa **Configuración > Logs > Estilo de línea > Legible** y una línea JSON empieza con su mensaje en negrita y su error en rojo. Una petición se lee como `POST /api/orders 201 35ms`, con el estado coloreado. El resto de campos va después, en su orden original. Las líneas de texto plano no cambian.
- **Agrupar líneas repetidas.** Con **Agrupar líneas repetidas** activado, las líneas seguidas del mismo contenedor que dicen lo mismo aparecen una sola vez con ×N. Haz clic en ×N para desplegar la serie.
- Los campos `level` y `time` propios de una línea JSON se atenúan, porque la fila ya muestra los dos.
- Se reconocen los niveles numéricos de Monolog.
- Al desplazarte hacia atrás por historiales largos se conserva tu posición y se siguen cargando líneas más antiguas, agrupadas o no.

### En todo lo demás

- **Filtra la barra lateral.** La lupa de la cabecera de la barra lateral filtra contenedores, servicios y namespaces sin salir de ella. Un grupo que coincide conserva todos sus contenedores.
- **Escala un servicio de Swarm** desde su vista combinada: **⋮ > Escalar servicio** fija el número de réplicas, como `docker service scale`. Funciona desde cualquier nodo, siempre que Dozzle se ejecute al menos en un manager.
- **Un único carril de iconos en escritorio.** Las novedades, las reglas de notificación, la configuración y tu cuenta pasaron al carril derecho, así que las vistas de logs las tienen a un clic.
- **OIDC se salta la página de inicio de sesión** y va directamente a tu proveedor. `/login?direct=1` sigue llevando a la página.
- El panel de chat de Dozzle Cloud dibuja gráficos de tráfico de red y de uso del host.
- Las indicaciones de atajos muestran Ctrl en lugar de ⌘ cuando no estás en un Mac.
- Los menús que se abren al pasar el ratón siguen abiertos tras un toque en pantallas táctiles.
- Traducción al hindi y más iconos de aplicaciones.

### Correcciones y refuerzo

- Guardar la configuración de notificaciones ya no pierde reglas ni webhooks, y un webhook que no pasa la validación se conserva en lugar de descartarse.
- Los flujos del agente se reabren cuando se caen, y Swarm descarta los peers que salieron del servicio.
- Las estadísticas, las listas de contenedores y los envíos de notificaciones se mantienen acotados bajo carga.
- Las rutas de escritura exigen JSON, `pprof` queda detrás del inicio de sesión y la protección de webhooks bloquea más rangos de direcciones internas.
- Podman: un límite `--cpus` y el nivel de SELinux sobreviven a una actualización, y los contenedores dentro de un pod no se actualizan.

### Actualización

- **Sin autenticación en un dominio público se pierde la shell.** Sin un proveedor de autenticación, attach y exec solo responden ya en una IP, `localhost`, un nombre de una sola etiqueta (`nas`) o un nombre bajo `.local`, `.lan`, `.home.arpa`, `.internal` o `.localhost`. Una instalación a la que se llega por algo como `logs.example.com`, con la autenticación hecha solo en un proxy inverso, necesita la [autenticación](/es/guide/authentication) propia de Dozzle para recuperar la shell. Consulta [Seguridad](/es/guide/shell#seguridad).
- **Los scripts que hacen POST a Dozzle necesitan una cabecera JSON.** Un `curl -X POST` sin más a una ruta de acción recibe ahora un 415. Añade `-H 'Content-Type: application/json'`. Una pestaña del navegador que se quedó abierta durante la actualización necesita recargarse antes de que funcionen sus botones de acción.
- **OIDC va directamente al proveedor.** Usa `/login?direct=1` si necesitas la propia página de inicio de sesión.
- Con `--base`, el perfilador de depuración pasa de `/debug/pprof` a `<base>/debug/pprof`.
