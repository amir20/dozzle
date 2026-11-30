---
title: Novedades de la v11.6
description: Dozzle v11.6 mantiene los contenedores eliminados en la barra lateral y abre sus logs desde Dozzle Cloud, la app de iPhone de Dozzle Cloud está en beta pública y las líneas de log ganan un estilo legible y el agrupado de repeticiones.
sourceHash: 76af35cd7df9
---

# <Icon icon="mdi:party-popper" inline /> Novedades de la v11.6

Lo principal de la v11.6 es lo que pasa cuando un contenedor ya no está. Un contenedor eliminado se queda ahora en la barra lateral y, si Dozzle Cloud tiene sus líneas, puedes seguir leyendo sus logs. Dozzle Cloud para iPhone también está abierto a todo el mundo, como beta pública.

## Los contenedores eliminados conservan sus logs

Hasta ahora, un `docker rm` o un redespliegue se llevaba los logs del contenedor. El fallo que querías revisar ya no estaba cuando abrías Dozzle.

- **Los contenedores eliminados se quedan en la barra lateral.** Con **Mostrar todos los contenedores** activado, un contenedor eliminado en las últimas 24 horas aparece como una fila atenuada dentro de su grupo (proyecto de compose, stack, namespace), con su icono de aplicación y un distintivo de papelera. Pasa el ratón por encima para ver cuándo se eliminó. El filtro de la barra lateral también los encuentra.
- **Ábrelo y lee sus logs.** Con Dozzle Cloud enlazado, la fila abre los logs guardados del contenedor, en solo lectura, en la misma URL que tenía el contenedor. Un enlace que alguien te envió antes de que se eliminara el contenedor sigue funcionando. La barra de título dice cómo terminó: el código de salida, o que se quedó sin memoria. Desplázate hacia arriba para ver líneas más antiguas, hasta el principio de lo que Cloud guardó.
- **Descargar y copiar.** El menú tiene Descargar, Copiar registros y Copiar enlace permanente, hasta 20.000 líneas.
- **Sobrevive a un reinicio.** Cuando Dozzle se reinicia, pregunta a Cloud qué contenedores tienen logs guardados y lista los que ya no existen, incluidos los contenedores eliminados mientras Dozzle estaba caído.
- **Los redespliegues no dejan fantasmas.** Cuando vuelve el mismo servicio o contenedor de compose, la fila eliminada desaparece y el enlace te lleva al nuevo.
- **De la búsqueda al contexto.** Un resultado de búsqueda de Cloud en un contenedor eliminado tiene **Ver en contexto**, que abre sus logs en esa línea.

Sin Cloud, un contenedor eliminado sigue apareciendo en la barra lateral con cómo terminó, y su página lo explica en una línea. Se guardan logs de los contenedores que envían a Cloud, que por defecto son todos. Un contenedor con la etiqueta `dev.dozzle.cloud.min_level=disabled` no envía nada, así que no hay nada que mostrar de él. Consulta [Tus datos](/es/guide/dozzle-cloud/your-data) y [Vincular tu instancia](/es/guide/dozzle-cloud/connecting).

**Mostrar todos los contenedores** se aplica ahora también en los stacks, servicios y grupos de Swarm, así que las tareas detenidas aparecen ahí cuando está activado.

## Dozzle Cloud para iPhone, ahora en beta pública

La app de iPhone está abierta a todo el mundo a través de TestFlight, sin lista de espera. Abre [cloud.dozzle.dev/ios](https://cloud.dozzle.dev/ios?from=dozzle_docs_whats_new) en tu iPhone y te lleva directamente a TestFlight. Es gratis con cualquier cuenta de Dozzle Cloud.

- **Alertas push con las que puedes actuar.** Mantén pulsada una alerta para hacer **Restart** del contenedor o **Mute** de ese tipo de alerta, sin abrir la app.
- **Logs en vivo** de cualquier contenedor, con las líneas guardadas más antiguas cargándose al desplazarte hacia arriba.
- **Hallazgos, alertas y actualizaciones**, incluido **Roll Back** para una actualización que salió mal.
- **Pregunta a Dozzle Cloud** por tus contenedores desde cualquier sitio, con gráficos en las respuestas.
- **Un widget para la pantalla de inicio** con tus hallazgos abiertos, inicio de sesión con Apple, compatibilidad con iPad y la app en siete idiomas.

Consulta [App de iPhone](/es/guide/dozzle-cloud/channels#iphone-app-beta) para configurarla.

## Logs

- **Estilo de línea legible.** Activa **Configuración > Logs > Estilo de línea > Legible** y una línea JSON empieza con su mensaje en negrita y su error en rojo. Una petición se lee como `POST /api/orders 201 35ms`, con el estado coloreado. El resto de campos va después, en su orden original. Las líneas de texto plano no cambian.
- **Agrupar líneas repetidas.** Con **Agrupar líneas repetidas** activado, las líneas seguidas del mismo contenedor que dicen lo mismo aparecen una sola vez con ×N. Haz clic en ×N para desplegar la serie.
- Los campos `level` y `time` propios de una línea JSON se atenúan, porque la fila ya muestra los dos.
- Se reconocen los niveles numéricos de Monolog.
- Al desplazarte hacia atrás por historiales largos se conserva tu posición y se siguen cargando líneas más antiguas, agrupadas o no.

## En todo lo demás

- **Filtra la barra lateral.** La lupa de la cabecera de la barra lateral filtra contenedores, servicios y namespaces sin salir de ella. Un grupo que coincide conserva todos sus contenedores.
- **Escala un servicio de Swarm** desde su vista combinada: **⋮ > Escalar servicio** fija el número de réplicas, como `docker service scale`. Funciona desde cualquier nodo, siempre que Dozzle se ejecute al menos en un manager.
- **Un único carril de iconos en escritorio.** Las novedades, las reglas de notificación, la configuración y tu cuenta pasaron al carril derecho, así que las vistas de logs las tienen a un clic.
- **OIDC se salta la página de inicio de sesión** y va directamente a tu proveedor. `/login?direct=1` sigue llevando a la página.
- El panel de chat de Dozzle Cloud dibuja gráficos de tráfico de red y de uso del host.
- Las indicaciones de atajos muestran Ctrl en lugar de ⌘ cuando no estás en un Mac.
- Los menús que se abren al pasar el ratón siguen abiertos tras un toque en pantallas táctiles.
- Traducción al hindi y más iconos de aplicaciones.

## Correcciones y refuerzo

- Guardar la configuración de notificaciones ya no pierde reglas ni webhooks, y un webhook que no pasa la validación se conserva en lugar de descartarse.
- Los flujos del agente se reabren cuando se caen, y Swarm descarta los peers que salieron del servicio.
- Las estadísticas, las listas de contenedores y los envíos de notificaciones se mantienen acotados bajo carga.
- Las rutas de escritura exigen JSON, `pprof` queda detrás del inicio de sesión y la protección de webhooks bloquea más rangos de direcciones internas.
- Podman: un límite `--cpus` y el nivel de SELinux sobreviven a una actualización, y los contenedores dentro de un pod no se actualizan.

## Actualización

- **Sin autenticación en un dominio público se pierde la shell.** Sin un proveedor de autenticación, attach y exec solo responden ya en una IP, `localhost`, un nombre de una sola etiqueta (`nas`) o un nombre bajo `.local`, `.lan`, `.home.arpa`, `.internal` o `.localhost`. Una instalación a la que se llega por algo como `logs.example.com`, con la autenticación hecha solo en un proxy inverso, necesita la [autenticación](/es/guide/authentication) propia de Dozzle para recuperar la shell. Consulta [Seguridad](/es/guide/shell#seguridad).
- **Los scripts que hacen POST a Dozzle necesitan una cabecera JSON.** Un `curl -X POST` sin más a una ruta de acción recibe ahora un 415. Añade `-H 'Content-Type: application/json'`. Una pestaña del navegador que se quedó abierta durante la actualización necesita recargarse antes de que funcionen sus botones de acción.
- **OIDC va directamente al proveedor.** Usa `/login?direct=1` si necesitas la propia página de inicio de sesión.
- Con `--base`, el perfilador de depuración pasa de `/debug/pprof` a `<base>/debug/pprof`.
