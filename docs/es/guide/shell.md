---
title: Acceso a la shell del contenedor
description: Cómo activar el acceso a la shell en Dozzle para conectarte a contenedores de Docker y Kubernetes o ejecutar comandos en ellos desde el navegador, y cómo protegerlo.
sourceHash: ef2f41ed7ef8
---

# Conectarse y ejecutar comandos de shell

<Badge type="tip" text="Docker" />
<Badge type="tip" text="K8s" />

Dozzle permite conectarse a un contenedor o ejecutar comandos dentro de él. Ofrece una interfaz web para interactuar con los contenedores de Docker, de modo que puedes engancharte a contenedores en ejecución y ejecutar comandos directamente desde el navegador. Es especialmente útil para depurar y resolver problemas en aplicaciones en contenedores. Esta función está **desactivada** por defecto porque puede suponer un riesgo de seguridad. Para activarla, define la variable de entorno `DOZZLE_ENABLE_SHELL` como `true`.

::: code-group

```sh
docker run --volume=/var/run/docker.sock:/var/run/docker.sock -p 8080:8080 amir20/dozzle --enable-shell
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    ports:
      - 8080:8080
    environment:
      DOZZLE_ENABLE_SHELL: true
```

:::

> [!NOTE]
> El acceso a la shell debería funcionar con todos los tipos de contenedor, incluidos Docker, Kubernetes y otras plataformas de orquestación.

## <Icon icon="mdi:shield-lock-outline" inline /> Seguridad

Cualquiera que pueda llegar a la interfaz de Dozzle podrá abrir una shell dentro de tus contenedores, lo que equivale a un `docker exec`. Antes de activar `--enable-shell` en un Dozzle accesible públicamente, ponlo detrás de [autenticación](/es/guide/authentication). Los permisos por rol permiten restringir el acceso a la shell a determinados usuarios.

Sin autenticación, la shell solo funciona si abres Dozzle con un nombre que nadie más puede registrar: una dirección IP, `localhost`, un nombre de una sola palabra como `nas`, o un nombre que termine en `.local`, `.lan`, `.home.arpa`, `.internal` o `.ts.net` (Tailscale) (por ejemplo `http://192.168.1.10:8080` o `http://dozzle.lan:8080`). Con un dominio público como `logs.example.com`, también detrás de un proxy inverso, se rechaza, porque una página web maliciosa puede usar DNS rebinding para llegar a Dozzle con un dominio que le pertenece. Activa la [autenticación](/es/guide/authentication) para usar la shell desde un dominio público, o añade los nombres que te pertenecen a `DOZZLE_SHELL_ALLOWED_HOSTS` (separados por comas, un punto inicial permite todos los nombres por debajo):

```sh
DOZZLE_SHELL_ALLOWED_HOSTS=logs.example.com,.home.example.org
```

Añade solo nombres que controlas, y ten en cuenta que cualquiera que pueda llegar a esos nombres obtiene una shell sin iniciar sesión. Si un dominio público está abierto a Internet sin autenticación delante, activa la autenticación en su lugar.

Estas reglas solo impiden el DNS rebinding. No hacen seguro un Dozzle expuesto: cualquier cosa que lo publique en Internet, como una IP pública o [Tailscale Funnel](https://tailscale.com/kb/1223/funnel), sigue necesitando autenticación antes de activar la shell.

## <Icon icon="mdi:kubernetes" inline /> Kubernetes

En modo k8s, el acceso a la shell usa la API de Kubernetes en lugar de `docker exec`. El pod de destino debe incluir una shell ejecutable (`/bin/sh`, `/bin/bash`, etc.). Las imágenes mínimas construidas `FROM scratch` o las imágenes distroless sin shell no admiten la conexión.
