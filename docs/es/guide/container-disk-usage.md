---
title: Uso de disco por contenedor
description: Cómo mide Dozzle el disco que ocupa cada contenedor Docker y sus volúmenes, qué deja fuera y cómo limpiar imágenes, volúmenes y caché de compilación sin usar.
sourceHash: 108315543cae
---

# Uso de disco por contenedor

La columna **Disco** de la lista de aplicaciones de la página de inicio muestra cuánto disco ocupa cada aplicación, tanto si está en marcha como si está parada. Suma dos cosas que Docker puede medir: lo que los contenedores de la aplicación han escrito en su propio sistema de ficheros y los volúmenes de Docker que montan. Las copias de una aplicación se suman. Pasa el ratón por encima del valor para ver cada parte.

Los tamaños están en unidades binarias, así que el `20.5kB` de Docker aparece aquí como `20 KB`.

## Qué cuenta

- **La capa escribible**: cualquier fichero que un contenedor crea o modifica fuera de sus montajes, como ficheros temporales, cachés o paquetes instalados después de arrancar. Es el primer valor de la columna `SIZE` de `docker ps -s`.
- **Los volúmenes**, con nombre o anónimos, que monta el contenedor. Son los tamaños que lista `docker system df -v`. Un volumen que comparten copias de la misma aplicación cuenta una vez. Uno que comparten aplicaciones distintas cuenta en cada una de ellas, y el tooltip indica que es compartido.

No cuenta:

- **Los bind mounts**, como `./data:/var/lib/postgresql/data`
- **La imagen** que ejecuta el contenedor, que comparten todos los contenedores de esa imagen
- **El fichero de log de Docker** para el contenedor
- **Los volúmenes que ningún contenedor usa**, ya que no tienen una fila en la que aparecer. En su lugar cuentan en el [espacio recuperable](#espacio-recuperable) del host.

## Bind mounts

Docker no sabe nada del contenido de una carpeta del host montada como bind mount, y medirla significa recorrer cada fichero que contiene, y Dozzle no lo hace. Una base de datos que guarda sus datos en un bind mount muestra aquí unos pocos KB aunque contenga muchos GB. Para medir uno, ejecuta esto en el host:

```sh
du -sh /data/postgres
```

Para vigilar el disco en el que están esas carpetas, móntalo en la tarjeta del host como se describe en [Métricas del host](/es/guide/host-metrics#mas-unidades).

## Espacio recuperable

La tarjeta del host muestra **Recuperable** junto a su indicador de disco: el espacio que ocupan las cosas que ningún contenedor usa, el mismo total que la columna `RECLAIMABLE` de `docker system df`. Pasa el ratón por encima para ver cuánto hay en imágenes sin usar, volúmenes sin usar, contenedores parados y caché de build. Se actualiza junto con los volúmenes, así que como mucho cada 20 minutos.

### Limpiar

Con las [acciones](/es/guide/actions) activadas, la misma ventana puede borrar lo que muestra. Marca los tipos que quieres eliminar y pulsa **Limpiar**. Dozzle muestra exactamente lo que se va a borrar y pide confirmación antes de eliminar nada, y luego vuelve a medir el host para que las cifras se actualicen al momento.

Cada tipo ejecuta el prune correspondiente:

- **Imágenes sin usar**: `docker image prune -a`. Un stack parado vuelve a descargar sus imágenes en su próximo inicio.
- **Volúmenes sin usar**: `docker volume prune -a`, que también borra los volúmenes con nombre. Empiezan sin marcar y piden una segunda confirmación, porque un volumen que ningún contenedor usa ahora mismo puede guardar la base de datos de un contenedor que solo se eliminó para un redespliegue.
- **Contenedores parados**: `docker container prune`, salvo los contenedores con la etiqueta `dev.dozzle.keep=true`
- **Caché de build**: `docker builder prune -a`

Un [agente](/es/guide/agent) más antiguo que el Dozzle al que informa no puede limpiar, y la ventana lo indica.

### Programado

En **Limpiar automáticamente**, al final de la misma ventana, elige diario o semanal (domingo) y una hora en la zona horaria del servidor. Viene desactivado. Marca qué tipos eliminar en cada host conectado cuando se ejecute el programa: imágenes sin usar, contenedores detenidos y caché de build. Los volúmenes sin usar no forman parte del programa; elimínalos en la ventana de espacio recuperable de arriba cuando haga falta. Por defecto los tres tipos están activados. El mismo programa está en **Ajustes → Actualizaciones**. La ventana muestra cuánto liberó la última ejecución.

Un contenedor que mantienes parado a propósito, por ejemplo uno que solo arrancas a una hora fija, se borraría si incluyes contenedores detenidos. Ponle la etiqueta `dev.dozzle.keep=true` y ninguna limpieza lo eliminará, ni manual ni programada. Su imagen también se conserva, ya que el contenedor todavía la usa, y ninguno de los dos cuenta en el espacio recuperable.

```yaml
services:
  backup:
    image: restic/restic
    labels:
      dev.dozzle.keep: "true"
```

La programación y los tipos que elimina se guardan en `dozzle.yml` junto a los ajustes de [actualización automática](/es/guide/updates#auto-updating-containers) y se aplican sin reiniciar:

```yaml
autoPrune: weekly
autoPruneTime: "04:00"
autoPruneKinds:
  images: true
  buildCache: true
  containers: true
```

Un tipo que no aparezca en `autoPruneKinds` sigue activado. Ponlo en `false` para dejarlo fuera de la limpieza. Si hay un nombre que Dozzle no conoce, como `container`, la programación no elimina nada hasta que lo corrijas.

La programación solo funciona en modo servidor, y primero espera a que termine cualquier actualización de contenedor en curso. Si defines `DOZZLE_AUTO_CLEANUP` o `DOZZLE_AUTO_CLEANUP_TIME`, el modo y la hora del programa quedan fijados en la interfaz; la ventana solo los muestra, incluidos los tipos que se eliminarán. Cambia los tipos en `autoPruneKinds` dentro de `dozzle.yml`.

## Cuándo se actualiza

Docker no guarda estos valores en ningún sitio. Los calcula recorriendo los ficheros cada vez que se le pregunta, así que Dozzle pregunta poco.

La capa escribible se mide:

- una vez por cada contenedor, poco después de que Dozzle arranque
- una vez más cuando un contenedor se para, ya que su capa no puede cambiar después
- en un contenedor en marcha, después de que haya escrito unos 100 MB, o cada 5 minutos si ha escrito algo

Los volúmenes se miden justo después de esa primera pasada y luego como mucho cada 20 minutos. Docker solo puede medir todos los volúmenes a la vez, así que cada actualización recorre todos los volúmenes del host. Un contenedor creado entre medias muestra sus volúmenes en la siguiente actualización.

Todo lo que viene después de la primera pasada solo ocurre mientras alguien tiene Dozzle abierto. Un contenedor muestra `–` hasta su primera medición.

## Limitaciones

- En Kubernetes la columna necesita el permiso `nodes/stats`, consulta [Red y disco](/es/guide/k8s#red-y-disco).
- Los volúmenes de un driver de plugin normalmente no pueden informar de su tamaño y se omiten.
- Un [agente](/es/guide/agent) mide sus propios contenedores. Uno más antiguo que el Dozzle al que informa no envía tamaños, y sus contenedores muestran `–`.
