---
title: Actualizaciones de contenedores
description: Cómo Dozzle comprueba si tus contenedores de Docker tienen imágenes más nuevas y los actualiza a mano o según una programación, con reversión automática y limpieza de imágenes antiguas.
sourceHash: ab12e5c1e7cc
---

# Actualizaciones de contenedores

Dozzle comprueba si tus contenedores tienen imágenes más nuevas y los actualiza: uno a uno desde la página de la aplicación, varios a la vez desde la página de inicio o según una programación. La comprobación funciona sin configurar nada. Para actualizar hay que activar las [acciones](/es/guide/actions).

Cada actualización se vigila, y el contenedor antiguo vuelve si el nuevo no se mantiene en marcha. ¿Vienes de Watchtower? Consulta [Pasar de Watchtower a Dozzle](/es/guide/moving-from-watchtower).

## Cómo funciona una actualización {#how-an-update-works}

El contenedor antiguo se conserva, renombrado, hasta que el nuevo lleva 10 segundos en marcha sin reiniciarse y, si su imagen tiene healthcheck, se ha declarado sano. Si el nuevo contenedor no arranca, termina, se reinicia o pasa a no sano, Dozzle lo elimina y vuelve a poner el antiguo, y la actualización indica **revertido** con el motivo. El nuevo contenedor lleva la etiqueta `dev.dozzle.previous-image` con el id de la imagen que reemplazó, y `dev.dozzle.previous-ref` con el digest `repo@sha256:…` de esa imagen (no existe para imágenes construidas localmente). Un contenedor detenido nunca se actualiza, porque puede estar detenido a propósito. Se sigue mostrando que hay una imagen más reciente, pero no se ofrece **Actualizar**, la programación lo omite, y una actualización pedida de todos modos, por ejemplo desde Dozzle Cloud, se rechaza con «Inicia primero el contenedor». Cuando se inicia, ya se puede actualizar.

### Contenedores que tardan en arrancar {#slow-starting-containers}

Dozzle espera a un healthcheck tanto como el propio healthcheck necesita para decidir: su `start_period`, luego `retries + 1` comprobaciones de `interval` más `timeout` cada una, nunca menos de 3 minutos ni más de 10. Con los valores por defecto de Docker son 4 minutos. Un contenedor que tarda en arrancar debería definir `start_period`, así Docker no lo marca como unhealthy mientras aún carga, y Dozzle espera lo mismo.

Para elegir tú la espera, o esperar más de 10 minutos, pon al contenedor la etiqueta `dev.dozzle.update.health-timeout` con una duración como `15m`. La etiqueta solo cuenta si está definida en el contenedor. Si viene de la imagen, se ignora. Los rollbacks esperan igual, y también los [agentes remotos](/es/guide/agent) a partir de esta versión.

```yaml
services:
  ollama:
    image: ollama/ollama
    healthcheck:
      test: ["CMD", "ollama", "list"]
      start_period: 10m
    labels:
      dev.dozzle.update.health-timeout: 15m
```

## Comprobación de actualizaciones {#update-checking}

Dozzle comprueba si la imagen que está ejecutando un contenedor sigue siendo la que sirve su registro. Cuando no coinciden, la página de la aplicación lo indica junto a la versión, y la página de inicio muestra la aplicación en **Actualizaciones pendientes**.

La comprobación pide al registro el digest de la etiqueta con la que se creó el contenedor y lo compara con el digest que el contenedor está ejecutando de verdad. Lo hace con una petición `HEAD` al manifiesto de la imagen, así que no se descarga ninguna capa ni cuenta para los límites de descargas de Docker Hub. Las respuestas se guardan en caché seis horas, y una misma imagen se consulta una sola vez por muchos contenedores o hosts que la usen.

Como la comparación es contra lo que el contenedor está _ejecutando_, un contenedor sigue desactualizado hasta que se recrea, aunque ya se haya descargado una imagen más nueva en el host.

### Qué tag se sigue {#which-tag-is-followed}

Dozzle solo sigue el tag exacto de la referencia de imagen del contenedor, igual que Watchtower. Nunca mira otros tags ni compara números de versión, así que una actualización siempre significa «este tag apunta ahora a otra imagen», y actualizar vuelve a descargar ese mismo tag. Hasta dónde puede avanzar un contenedor lo decide el tag que elijas:

| Referencia de imagen                         | Qué trae una actualización                                                        |
| -------------------------------------------- | --------------------------------------------------------------------------------- |
| `nginx:latest`                               | Lo que quien publica la imagen llame latest, incluida una nueva versión mayor     |
| `postgres:18`                                | Nuevas versiones 18.x, si quien la publica sigue moviendo el tag `18`             |
| `postgres:18.1`                              | Parches y reconstrucciones de 18.1, si quien la publica mueve ese tag             |
| `linuxserver/speedtest-tracker:1.15.0`       | Solo reconstrucciones de 1.15.0 (por ejemplo, de `1.15.0-ls175` a `1.15.0-ls176`) |
| `linuxserver/speedtest-tracker:1.15.0-ls176` | Nada, salvo que quien la publica vuelva a subir ese tag exacto                    |
| `postgres:18@sha256:…`                       | Nada. Una imagen fijada a un digest [no se comprueba](#what-cannot-be-checked)    |

Para quedarte en una versión menor, quien publica la imagen tiene que publicar un tag para ella. Si solo publica versiones completas, fija una y cámbiala tú cuando quieras avanzar. Un tag también puede reconstruirse en el sitio, a menudo por una imagen base con parches, así que una actualización puede traer el mismo número de versión que ya tenía.

La comprobación es independiente de las acciones. Saber que un contenedor está desactualizado es útil tanto si Dozzle puede hacer algo al respecto como si no, así que el aviso aparece incluso con `DOZZLE_ENABLE_ACTIONS` desactivado. Solo el botón `Update` necesita las acciones.

### Actualizar a una versión {#updating-to-a-version}

**Actualizar a una versión**, en el menú de un contenedor, lo pasa a otro tag de la misma imagen, más nuevo o más antiguo. La ventana empieza con el tag actual y muestra los del registro, que se filtran mientras escribes. Al cambiarlo, Dozzle descarga ese tag y sustituye el contenedor [igual que en cualquier actualización](#how-an-update-works), y recupera el anterior si el nuevo no se mantiene en marcha. A partir de ahí el contenedor sigue el tag nuevo. Con Dozzle Cloud vinculado, también puedes pedirlo en su chat.

Dozzle no edita el archivo con el que se creó el contenedor. Cambia el tag también ahí, o el próximo `docker compose up` volverá al anterior. En Swarm cambia el servicio entero, con todas sus réplicas, y Swarm lo despliega según la configuración de actualización del propio servicio; un `docker stack deploy` posterior vuelve al tag del archivo de stack. Dozzle y sus agentes también se pueden pasar a otro tag de esta forma, pero una versión anterior quizá no se pueda volver a cambiar desde Dozzle, solo en el servidor. Kubernetes no lo admite, tampoco un Dozzle que se ejecuta en Podman para su propio contenedor, y un [agente remoto](/es/guide/agent) tiene que ejecutar una versión que lo admita.

### Notas de la versión {#release-notes}

Cuando hay una actualización disponible, Dozzle enlaza a las notas de la versión de la imagen para que puedas revisar si hay cambios incompatibles antes de actualizar. El enlace sale de las etiquetas que la imagen ya trae: un repositorio de GitHub en `org.opencontainers.image.source` (o en el antiguo `org.label-schema.vcs-url`) lleva a la página de releases de ese repositorio. Muchas imágenes publicadas la definen, pero la mayoría de las imágenes oficiales de Docker Hub como `nginx` y `postgres` no, y algunas apuntan a un repositorio de empaquetado en lugar de a la aplicación.

Para definir o corregir el enlace, añade al contenedor una etiqueta con cualquier URL `http` o `https`:

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18
    labels:
      dev.dozzle.releases: https://www.postgresql.org/docs/release/
```

### Cómo desactivarlo

`DOZZLE_IMAGE_CHECK_MODE` controla si Dozzle contacta con los registros.

| Valor       | Comportamiento                                                                     |
| ----------- | ---------------------------------------------------------------------------------- |
| `automatic` | Comprueba en segundo plano al abrir un contenedor.                                 |
| `manual`    | Nunca comprueba por su cuenta. El menú ofrece la acción «Buscar actualizaciones».  |
| `off`       | La función desaparece. No se registra ningún endpoint ni se hace ninguna petición. |

Por defecto toma el valor de `DOZZLE_RELEASE_CHECK_MODE`, así que si ya le has dicho a Dozzle que no busque versiones automáticamente, tampoco comprobará imágenes de forma automática.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOZZLE_IMAGE_CHECK_MODE: off
```

Para dejar de comprobar un contenedor concreto, por ejemplo uno fijado a una versión a propósito, ponle esta etiqueta. También lo saca de la [actualización automática programada](#auto-updating-containers).

```yaml [docker-compose.yml]
services:
  database:
    image: postgres:18-alpine
    labels:
      dev.dozzle.update: off
```

También se puede mostrar una notificación cuando hay una actualización. Viene desactivada y está en Configuración.

### Lo que no se puede comprobar {#what-cannot-be-checked}

Algunos contenedores no tienen nada con lo que comparar, y Dozzle se calla en vez de adivinar:

- Imágenes construidas en local, que no llevan digest de registro
- Referencias fijadas a un digest, que no pueden cambiar. Swarm añade un digest a cada imagen que despliega, así que un servicio desplegado como `nginx:latest` sigue su tag. Un digest en el propio archivo del stack cuenta como fijado.
- Registros privados para los que Dozzle no tiene [credenciales](#private-registries). En Kubernetes esto incluye las imágenes descargadas con `imagePullSecrets`, mientras no se monte el mismo secret.

### Kubernetes

En el modo Kubernetes, la comprobación compara el digest que registra el estado del pod con el del registro, así que funciona en clústeres con containerd como k3s, EKS y GKE sin permisos adicionales. El aviso es solo informativo y nunca trae un botón `Update`, porque la imagen de un pod pertenece a su workload. Para una etiqueta que cambia como `:latest` con `imagePullPolicy: Always`, un [reinicio progresivo](/es/guide/k8s#rollout-restart) obtiene la imagen nueva. Cualquier otra cosa es un cambio en la spec del workload. **Actualizaciones pendientes** y el panel de actualizaciones no se muestran en el modo Kubernetes.

### Actualizar el propio Dozzle

La acción `Update` sobre el propio contenedor de Dozzle actualiza Dozzle en el sitio. Descarga la nueva imagen y deja el cambio en manos de un contenedor auxiliar de corta duración, así que Dozzle desaparece unos segundos y vuelve con la nueva versión, la misma configuración y los mismos volúmenes. También puede ejecutarse de forma programada. Consulta [Cómo se actualiza Dozzle a sí mismo](/es/guide/setup-wizard#self-update) para ver qué se conserva y qué instalaciones no están soportadas. Ejecutar Dozzle como servicio de Swarm lo actualiza a través del orquestador. Los agentes de Dozzle en otros hosts son contenedores normales y se actualizan como cualquier otro.

## Registros privados {#private-registries}

Dozzle comprueba y actualiza imágenes de registros privados con las credenciales de un `config.json` de Docker, el archivo que escribe `docker login` y que lee Watchtower. No basta con haber iniciado sesión en el host. Dozzle se ejecuta en un contenedor y el daemon de Docker no lee ese archivo, así que hay que montarlo:

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    environment:
      DOCKER_CONFIG: /docker
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ~/.docker:/docker:ro
```

`DOCKER_CONFIG` indica el directorio que contiene `config.json`. Sin esta variable, Dozzle busca `/config.json`, por lo que un montaje de Watchtower `~/.docker/config.json:/config.json` también funciona. Es mejor montar el directorio: `docker login` reemplaza el archivo, y el montaje de un solo archivo sigue mostrando el anterior. Los cambios se aplican sin reiniciar.

Para separar estas credenciales de las tuyas, escribe un archivo solo para Dozzle, idealmente con un token de acceso de solo lectura. Para Docker Hub, la clave es `https://index.docker.io/v1/`. El valor de `auth` se obtiene así:

```json [config.json]
{
  "auths": {
    "registry.example.com": { "auth": "dXNlcm5hbWU6cGFzc3dvcmQ=" }
  }
}
```

```sh
printf '%s' 'username:password' | base64 | tr -d '\n'
```

Las credenciales solo se envían al registro bajo el que figuran. Si el registro las rechaza, Dozzle vuelve a intentarlo sin ellas, de modo que unas credenciales caducadas no afectan a las imágenes públicas. Los servicios de Swarm son la excepción, ver más abajo.

### Dónde va el archivo

El archivo se lee donde ocurren la comprobación y el pull, así que con [agentes](/es/guide/agent) cada agente necesita su propia copia, montada de la misma forma. Con [hosts remotos](/es/guide/remote-hosts), Dozzle lee su propia copia y envía las credenciales al daemon remoto al hacer el pull.

En [modo Swarm](/es/guide/swarm-mode), un secret llega a todos los nodos. Créalo con `docker secret create registry_login ~/.docker/config.json`. Las actualizaciones de servicio pasan las credenciales al manager, como `docker service update --with-registry-auth`. Los nodos descargan la imagen con ellas y no reintentan sin ellas, así que unas credenciales rechazadas hacen fallar la actualización incluso de una imagen pública: elimina una entrada caducada en vez de dejarla. Un secret no se puede modificar, así que unas credenciales nuevas requieren un secret nuevo y volver a desplegar.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    secrets:
      - source: registry_login
        target: /config.json

secrets:
  registry_login:
    external: true
```

En [Kubernetes](/es/guide/k8s), monta el secret que ya usan tus `imagePullSecrets`. Tiene que estar en el namespace de Dozzle, así que cópialo allí si tus aplicaciones corren en otro. Dozzle solo lo lee para la comprobación y no necesita permisos adicionales:

```yaml
env:
  - name: DOCKER_CONFIG
    value: /docker
volumeMounts:
  - name: registry-login
    mountPath: /docker
    readOnly: true
volumes:
  - name: registry-login
    secret:
      secretName: regcred
      items:
        - key: .dockerconfigjson
          path: config.json
```

### Qué no se admite

- Los credential helpers (`credsStore` y `credHelpers`), incluido el llavero de Docker Desktop. La imagen de Dozzle no incluye ninguno y registra una advertencia cuando una configuración depende de uno. Escribe en su lugar un archivo con una entrada `auth`.
- Credenciales que caducan por sí solas, como los tokens de Amazon ECR, ya que nada las renueva.
- Identity tokens (`identitytoken` en `config.json`).
- `REPO_USER` y `REPO_PASS` de Watchtower, que enviarían las mismas credenciales a todos los registros.

## Actualizar varios contenedores a la vez

La página de inicio comprueba todos los contenedores de una sola pasada. Las aplicaciones con una imagen más reciente aparecen en **Actualizaciones pendientes**, con la versión que ejecutan y la nueva. También muestran un pequeño anillo junto a su nombre en la lista de aplicaciones. Con las acciones activadas, **Actualizar** junto a una aplicación actualiza todas sus copias. **Actualizar todo** y el anillo abren el panel de actualizaciones, que lista todos los contenedores con una imagen más reciente, todos seleccionados. Desmarca lo que quieras dejar como está y pulsa **Actualizar**.

Los hosts se actualizan en paralelo, y cada host actualiza un contenedor cada vez, así que ningún daemon tiene que descargar una docena de imágenes a la vez. El panel muestra cómo cada contenedor pasa por descargando, recreando y actualizado, y un fallo en un contenedor no detiene al resto. La actualización se ejecuta en el servidor, así que cerrar la pestaña no la interrumpe. Si vuelves a abrir el panel, retoma el punto en el que está.

Si el propio contenedor de Dozzle está en la lista, siempre va el último, porque actualizarlo reinicia Dozzle.

Con `DOZZLE_IMAGE_CHECK_MODE=manual`, no se lista nada hasta que pulsas **Buscar actualizaciones** encima de la lista de aplicaciones. Con las acciones desactivadas, la página de inicio sigue mostrando las actualizaciones, sin los botones para instalarlas.

## Actualizar contenedores automáticamente {#auto-updating-containers}

Dozzle puede actualizar contenedores de forma programada. Se configura en **Configuración → Actualizaciones**:

- **Cuándo:** desactivada, a diario o cada semana el domingo, a una hora del día. Igual que `DOZZLE_AUTO_UPDATE` y `DOZZLE_AUTO_UPDATE_TIME`.
- **Qué contenedores:** **Solo Dozzle**, **Contenedores con etiqueta** (por defecto) o **Todo**. Dozzle sigue la programación en los tres casos. Igual que `DOZZLE_UPDATE_CONTAINERS` (`off`, `labelled` o `all`).
- **Esperar antes de actualizar:** desactivado (por defecto), 3 días o 7 días. Consulta [esperar antes de actualizar](#waiting-before-updating). Igual que `DOZZLE_AUTO_UPDATE_DELAY`, en días.

Una etiqueta en el contenedor decide el resto:

| `dev.dozzle.update` | Qué pasa                                                                                                                       |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `auto`              | Se actualiza según la programación, salvo que **Qué contenedores** sea **Solo Dozzle**                                         |
| _(sin etiqueta)_    | Se actualiza según la programación con **Todo**. Si no, se comprueba y se muestra como actualización, que aplicas tú           |
| `check`             | Se comprueba y se muestra como actualización, pero Dozzle nunca lo actualiza. Actualízalo tú, por ejemplo con `docker compose` |
| `off`               | Nunca se comprueba ni se actualiza                                                                                             |

```yaml
services:
  app:
    image: ghcr.io/example/app:latest
    labels:
      dev.dozzle.update: auto
```

Las etiquetas antiguas siguen funcionando: `dev.dozzle.auto-update=true` cuenta como `auto`, y `dev.dozzle.update-check=false` como `off`.

A la hora programada, Dozzle compara cada contenedor de la programación con su registro y actualiza solo los que tienen una imagen más reciente, el propio Dozzle el último. Cada actualización es el intercambio seguro descrito arriba: si el contenedor nuevo no se mantiene en marcha, vuelve el anterior. Se omiten los contenedores detenidos o que no están sanos, los que Dozzle [no puede comprobar](#lo-que-no-se-puede-comprobar) y los que se [revirtieron](#rolling-back) desde la imagen que se ofrece. **Configuración → Actualizaciones** muestra los contenedores que actualizará la próxima ejecución.

Con **Todo**, una base de datos con un tag flotante como `postgres:latest` puede saltar a una versión mayor cuyos archivos de datos no sabe leer. Al elegir **Todo** se muestran los contenedores que guardan datos en volúmenes con nombre. Ponles la etiqueta `dev.dozzle.update: off` para dejarlos fuera.

**Qué contenedores** se guarda en [`dozzle.yml`](/es/guide/setup-wizard#dozzle-yml) como `updateContainers`, así que cambiarlo desde la interfaz requiere `/data` en un volumen. La actualización automática funciona en modo servidor, también para los contenedores de [agentes remotos](/es/guide/agent), y requiere las acciones activadas. ¿Vienes de Watchtower? Consulta [Pasar de Watchtower a Dozzle](/es/guide/moving-from-watchtower).

### Esperar antes de actualizar {#waiting-before-updating}

Una versión defectuosa suele detectarse y retirarse en pocos días. Con **Esperar antes de actualizar** configurado, la programación no toca una imagen más reciente hasta que Dozzle la conoce desde hace ese número de días. **Configuración → Actualizaciones** muestra cuánto le queda por esperar a cada contenedor. La actualización del propio Dozzle también espera.

- La espera empieza cuando una ejecución programada, el panel o **Configuración → Actualizaciones** encuentra la imagen por primera vez. La fecha de compilación que figura en la imagen no cuenta, porque la pone quien la construyó. Mientras la espera está desactivada, no se cuenta nada.
- Una imagen más reciente inicia su propia espera. Un tag que se reconstruye a diario nunca supera una espera de 3 días, así que deja la espera desactivada o actualiza tú ese contenedor.
- Con una programación semanal, la actualización se instala el primer domingo después de que termine su espera.
- Actualizar a mano nunca espera, así que una corrección de seguridad puede aplicarse enseguida.

Dozzle lleva el registro en `auto-update-seen.json`, en `/data`. Sin un volumen ahí, todas las esperas vuelven a empezar cuando se recrea Dozzle.

## Limpiar imágenes antiguas {#cleaning-up-old-images}

Cada actualización deja en el host la imagen que reemplazó, así que Dozzle elimina las imágenes antiguas después de una actualización, como el `--cleanup` de Watchtower. Siempre se hace, en todas las actualizaciones: programadas, desde la acción `Update` de un contenedor o desde el panel de actualizaciones. No hay nada que activar.

Dozzle conserva la imagen con la que funcionaba el contenedor hasta ahora, para que aún pueda volver a ella, y elimina la anterior. Una actualización de 1.4.1 a 1.4.2 elimina 1.4.0 y conserva 1.4.1, así que cada contenedor guarda como mucho una imagen de reserva. Una imagen que aún tiene su propio tag nunca se elimina, así que [cambiar de versión](#updating-to-a-version) deja las anteriores en el disco. Dozzle lee qué imagen eliminar de la etiqueta `dev.dozzle.previous-image` del contenedor antiguo, por lo que la primera actualización de un contenedor no elimina nada.

La limpieza solo se hace cuando la actualización se ha completado y el contenedor antiguo ya no existe. Una actualización revertida no elimina nada. Dozzle solo elimina una imagen sin tag que ningún contenedor use: una imagen que aún tiene un tag, como una que descargaste o construiste tú, se conserva, y la eliminación no se fuerza, así que Docker se niega mientras otro contenedor, en marcha o detenido, la siga usando. Una negativa nunca hace fallar la actualización.

Los contenedores en [agentes remotos](/es/guide/agent) se limpian de la misma forma, y también el propio contenedor de Dozzle: el contenedor auxiliar de la [autoactualización](/es/guide/setup-wizard#self-update) elimina la imagen anterior a la previa en cuanto el nuevo Dozzle sigue en marcha. Los servicios de Swarm, incluido Dozzle cuando se ejecuta como uno, no se limpian, porque cada nodo guarda sus propias imágenes y Swarm poda su propio historial de tareas.

## Revertir una actualización <CloudBadge /> {#rolling-back}

Revertir una actualización es una función de [Dozzle Cloud](/es/guide/dozzle-cloud). Dozzle Cloud vigila cada actualización que hace la programación y, cuando la nueva versión empieza a fallar, ofrece revertirla. Dozzle vuelve entonces a poner el contenedor en la imagen que ejecutaba antes, la que indica su etiqueta `dev.dozzle.previous-image`, igual que en una actualización: el contenedor actual se conserva hasta que la imagen anterior se mantiene en marcha, y vuelve a ponerse si no. La configuración y los volúmenes no cambian. No se descarga nada: si la imagen anterior ya no está en el host, la reversión falla y el contenedor queda como estaba.

El contenedor revertido lleva la etiqueta `dev.dozzle.rolled-back-from` con la imagen que dejó, y la actualización automática programada lo deja en paz hasta que su tag apunte a una imagen más reciente. Cuando la reversión se mantiene estable, la imagen que se dejó se [limpia](#cleaning-up-old-images) como cualquier imagen antigua, así que solo se elimina cuando ya ningún tag apunta a ella.

La reversión funciona con contenedores independientes, también los de [agentes remotos](/es/guide/agent). No está disponible para servicios de Swarm, Kubernetes ni el propio contenedor de Dozzle.

## Actualizaciones en la vista de logs

El log de una aplicación continúa cuando se reemplaza su contenedor, y una marca muestra dónde empieza el nuevo. Si la actualización la hizo Dozzle, según la programación, desde la interfaz de Dozzle o desde Dozzle Cloud, la marca indica la imagen de origen y de destino y qué la inició, y la franja de volumen de logs encima del log tiene una marca en ese mismo momento. También se marca una actualización deshecha. Dozzle guarda sus actualizaciones recientes en memoria, así que la marca desaparece cuando Dozzle se reinicia. Si el contenedor se reemplaza de otra forma, por ejemplo con `docker compose up`, aparece **Contenedor reemplazado** en su lugar.

<CloudBadge /> Con Dozzle Cloud vinculado, la marca muestra además lo que Dozzle Cloud opina de la actualización, con un enlace a ella. También se marcan las reversiones, y las marcas de las actualizaciones programadas y de las reversiones vuelven después de un reinicio.
