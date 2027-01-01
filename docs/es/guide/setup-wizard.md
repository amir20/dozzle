---
title: Asistente de configuración
description: Cómo el asistente de configuración de Dozzle activa el inicio de sesión y las acciones sobre contenedores, y conecta Dozzle Cloud en una instalación nueva de Docker.
sourceHash: bd90f1a9b66d
---

# Asistente de configuración

<Badge type="warning" text="Docker Only" />

Una instalación nueva de Dozzle se abre con un breve asistente de configuración: una sola pantalla con las pocas cosas que casi todo el mundo cambia justo después de instalar. Puede exigir inicio de sesión, permitir acciones sobre contenedores y conectar Dozzle Cloud. Todo lo que guarda también se puede definir con flags o variables de entorno, así que el asistente es opcional. Todo lo que hace también está en Configuración: **Seguridad** para el inicio de sesión y las acciones, y **Dozzle Cloud**.

El asistente solo aparece en una instalación nueva en modo servidor. Los despliegues de Swarm y Kubernetes nunca lo muestran. Sus ajustes muestran el inicio de sesión, las acciones, la shell y los hosts en solo lectura. Puedes volver a ejecutar el asistente cuando quieras desde **Configuración → Acerca de**.

En entornos desechables que se crean y se destruyen a menudo, define `DOZZLE_DISABLE_SETUP_WIZARD=true` para que el asistente nunca se abra solo. Aún se puede ejecutar desde **Configuración → Acerca de**.

## <Icon icon="mdi:format-list-checks" inline /> Qué pregunta

- **Exigir inicio de sesión** crea un único usuario con nombre de usuario y contraseña. Dozzle escribe `/data/users.yml` y define `authProvider: simple`. Consulta [Autenticación simple](/es/guide/authentication/simple) para añadir más usuarios o roles más adelante. Para usar un proxy como Authelia o Cloudflare Access, u OpenID Connect, sigue la [guía de autenticación](/es/guide/authentication).
- **Iniciar, detener y reiniciar contenedores** activa las [acciones sobre contenedores](/es/guide/actions) (`enableActions`).
- **Dozzle Cloud** vincula esta instancia con [Dozzle Cloud](/es/guide/dozzle-cloud). **Conectar** guarda primero lo que elegiste, y el asistente sigue ahí cuando vuelves. Solo aparece si tienes permiso para vincular esta instancia.

**Guardar y abrir mis logs** guarda lo que elegiste. Si hace falta un reinicio, Dozzle se reinicia una sola vez, espera a volver e inicia sesión con la cuenta que acabas de crear. Si no elegiste nada, solo cierra el asistente. Cerrar el asistente no guarda nada, y no vuelve a abrirse solo.

Si un ajuste ya está fijado por un flag o una variable de entorno, es de solo lectura y lo indica.

Si Dozzle no puede reiniciarse solo (por ejemplo, cuando no encuentra su propio contenedor), el asistente muestra en su lugar las variables de entorno que puedes añadir a tu archivo compose. Configuración muestra lo mismo en cada página mientras haya cambios esperando: un aviso que los cuenta, con **Reiniciar Dozzle** o esas líneas.

### Mantén `/data` en un volumen

Los ajustes y los usuarios se guardan en `/data`, y sin un volumen desaparecerían la próxima vez que se recree el contenedor. Hasta que `/data` esté en un volumen, el asistente es de solo lectura y muestra cómo montarlo.

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_data:/data
    ports:
      - 8080:8080
volumes:
  dozzle_data:
```

### Todo lo demás

Esto está en Configuración:

- **Configuración → Seguridad** tiene el [acceso a la shell](/es/guide/shell) y las opciones de inicio de sesión con un proxy y con OpenID Connect.
- **Configuración → Hosts** añade otras máquinas mediante [agentes](/es/guide/agent).
- **Configuración → Actualizaciones** mantiene Dozzle y tus contenedores [al día de forma programada](/es/guide/updates#auto-updating-containers).

## <Icon icon="mdi:file-cog-outline" inline /> Dónde se guardan los ajustes {#dozzle-yml}

El asistente guarda lo que eliges en `/data/dozzle.yml`. Dozzle lee este archivo una sola vez al arrancar, por eso los cambios necesitan un reinicio. Dozzle se reinicia solo desde el asistente, así que no tienes que hacerlo a mano. Las claves de actualización automática son la excepción: Dozzle las vuelve a leer cada minuto, así que se aplican sin reiniciar. `remoteAgents` es la otra excepción: los hosts se conectan en cuanto se añaden.

```yaml [/data/dozzle.yml]
authProvider: simple
enableActions: true
enableShell: false
autoUpdate: weekly
autoUpdateTime: "03:00"
updateContainers: labelled
remoteAgents:
  - 10.0.0.5:7007|nas
privateAgents:
  - 10.0.0.5:7007|nas
```

| Clave              | Valores                                                                                                           | Equivale a                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------- | -------------------------- |
| `authProvider`     | `none`, `simple`, `forward-proxy`                                                                                 | `DOZZLE_AUTH_PROVIDER`     |
| `enableActions`    | `true`, `false`                                                                                                   | `DOZZLE_ENABLE_ACTIONS`    |
| `enableShell`      | `true`, `false`                                                                                                   | `DOZZLE_ENABLE_SHELL`      |
| `autoUpdate`       | `off`, `daily`, `weekly`                                                                                          | `DOZZLE_AUTO_UPDATE`       |
| `autoUpdateTime`   | `HH:MM`, hora local del servidor                                                                                  | `DOZZLE_AUTO_UPDATE_TIME`  |
| `updateContainers` | `off` (solo Dozzle), `labelled`, `all`. Qué contenedores actualiza la programación. Si falta, `labelled`          | `DOZZLE_UPDATE_CONTAINERS` |
| `autoUpdateDelay`  | `0` a `30`, en días. Cuánto espera una imagen más reciente antes de que la programación la instale. Si falta, `0` | `DOZZLE_AUTO_UPDATE_DELAY` |
| `remoteAgents`     | lista de direcciones de agentes                                                                                   | `DOZZLE_REMOTE_AGENT`      |
| `privateAgents`    | agentes de `remoteAgents` que usan el [certificado privado](/es/guide/agent#private-certificate)                  | ninguna                    |

Los flags y las variables de entorno siempre tienen prioridad sobre el archivo. Si `DOZZLE_ENABLE_ACTIONS` está definida, el valor de `dozzle.yml` se ignora y el asistente muestra el interruptor bloqueado. Para volver a gestionar un ajuste desde el asistente, quita la variable de tu archivo compose. `remoteAgents` funciona distinto: los agentes del archivo se suman a los de `DOZZLE_REMOTE_AGENT` en lugar de ser reemplazados por ellos.

## <Icon icon="mdi:update" inline /> Cómo se actualiza Dozzle a sí mismo {#self-update}

Dozzle se actualiza con la acción `Update` sobre su propio contenedor o con la programación de actualización automática. Las dos hacen lo mismo:

1. Dozzle descarga el tag de imagen que está ejecutando. Si el tag sigue apuntando a la imagen en uso, se detiene ahí e informa de que está al día.
2. Dozzle arranca, a partir de la nueva imagen, un contenedor auxiliar de corta duración con acceso al mismo socket de Docker. Unos segundos después Dozzle desaparece.
3. El contenedor auxiliar renombra el contenedor antiguo y crea un reemplazo con el nombre original y la misma configuración, redes y volúmenes. Solo entonces detiene el contenedor antiguo y arranca el reemplazo. Los volúmenes anónimos también se conservan, así que los datos de `/data` sobreviven aunque no haya un volumen con nombre.
4. El contenedor auxiliar espera a que el reemplazo siga en marcha (y sano, si tiene healthcheck). Si lo consigue, se elimina el contenedor antiguo sin tocar sus volúmenes, y la imagen anterior a la previa se [limpia](/es/guide/updates#cleaning-up-old-images) como tras cualquier otra actualización. Si no, se elimina el reemplazo y el contenedor antiguo recupera su nombre y vuelve a arrancar.

Los contenedores arrancados con `--rm` se actualizan igual. El contenedor antiguo se borra solo al detenerse, pero para entonces el reemplazo ya tiene sus volúmenes, así que se conservan. Si la actualización tiene que volver atrás, el contenedor auxiliar recrea el contenedor antiguo a partir de su configuración guardada.

Los logs del contenedor auxiliar son el único registro de una actualización. Se elimina solo al terminar, así que para seguir una, observa el contenedor `dozzle-self-update-*` mientras se ejecuta.

Algunas instalaciones no pueden actualizarse de esta forma:

- **Las acciones tienen que estar activadas.** La autoactualización necesita `DOZZLE_ENABLE_ACTIONS`, y la acción `Update` necesita el rol de acciones cuando el inicio de sesión está activo.
- **En modo servidor, también como servicio de Swarm.** Cuando Dozzle se ejecuta como tarea de un servicio de Swarm, no hay contenedor auxiliar: Dozzle pide al manager de Swarm que pase el servicio a la nueva imagen, y se aplican los ajustes de actualización y rollback de Swarm. Para eso Dozzle tiene que ejecutarse en un nodo manager. Con varias réplicas, solo la primera ejecuta la programación. Kubernetes y los agentes de Dozzle no se actualizan solos.
- **Los tags de versión fijos nunca se actualizan.** Descargar `amir20/dozzle:v8.12.0` siempre devuelve la misma imagen, así que la actualización automática no está disponible y una actualización manual informa de que está al día. Usa `latest` o cambia el tag tú mismo.

## <Icon icon="mdi:shield-lock-outline" inline /> Seguridad

- **El inicio de sesión se guarda primero y se aplica con el mismo reinicio.** Si otra elección no se puede guardar, el inicio de sesión se guarda igualmente.
- **Solo un usuario con sesión iniciada puede cambiar las acciones, la shell y la actualización automática, añadir o quitar hosts, o reiniciar Dozzle.** El usuario necesita todos los roles. Configuración sigue las mismas reglas e indica por qué un valor es de solo lectura.
- **Sin inicio de sesión, solo una instalación nueva tiene una ventana de 15 minutos.** Cuando `authProvider` es `none`, estos ajustes solo se pueden cambiar durante los 15 minutos siguientes al primer arranque de una instalación nueva, es decir, una cuyo `/data` estaba vacío. Una instalación que ya tiene datos de arranques anteriores nunca tiene la ventana, así que un reinicio del host o una actualización de la imagen no pueden abrirla. Fuera de la ventana, usa variables de entorno o activa el inicio de sesión.
- **Las rutas se siguen decidiendo al arrancar.** El asistente solo escribe en `dozzle.yml`. Los endpoints de acciones y shell se registran cuando Dozzle arranca, igual que con las variables de entorno, así que no se activa nada hasta que Dozzle se reinicia.
