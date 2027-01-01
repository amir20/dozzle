---
title: Grupos de contenedores
description: Cómo agrupa Dozzle los contenedores Docker por stack o servicio de Swarm, y cómo crear grupos propios con la etiqueta dev.dozzle.group, también en Kubernetes.
sourceHash: 37ee8e4365a3
---

# Grupos de contenedores

Dozzle agrupa automáticamente los contenedores según su nombre de stack o de servicio. También puedes crear grupos propios mediante etiquetas.

## Aplicaciones {#apps}

Las copias de un servicio son una sola aplicación. Una aplicación tiene una fila en la barra lateral y en la página de inicio, una página con las líneas de todas sus copias y una dirección que no cambia cuando se reemplaza un contenedor.

| Aplicación             | Dirección                         |
| ---------------------- | --------------------------------- |
| Servicio de Compose    | `/app/<host>/<project>/<service>` |
| Contenedor sin Compose | `/app/<host>/<container>`         |
| Servicio de Swarm      | `/app/swarm/<stack>/<service>`    |
| Workload de Kubernetes | `/app/k8s/<namespace>/<workload>` |

`<host>` es el nombre del host, o su ID cuando dos hosts tienen el mismo nombre. Un servicio de Swarm sin stack está en `/app/swarm/<service>`. En un pod con varios contenedores, cada uno es una aplicación, y el nombre del contenedor se añade a la dirección.

## Grupos por defecto

En modo host, los contenedores se agrupan por defecto según su nombre de stack. Si existe la etiqueta `com.docker.swarm.service.name`, Dozzle activa automáticamente un «modo Swarm» en el que todos los contenedores con el mismo nombre de servicio se unen.

## Grupos personalizados

Además, puedes crear grupos personalizados añadiendo una etiqueta a tu contenedor. La etiqueta es `dev.dozzle.group` y su valor es el nombre del grupo. Todos los contenedores con el mismo nombre de grupo aparecerán juntos en la interfaz. Por ejemplo, con un grupo llamado `myapp`, todos los contenedores con la etiqueta `dev.dozzle.group=myapp` se agruparán.

Aquí tienes un ejemplo con Docker Compose o la CLI de Docker:

::: code-group

```sh
docker run --label dev.dozzle.group=myapp hello-world
```

```yaml [docker-compose.yml]
services:
  dozzle:
    image: hello-world
    labels:
      - dev.dozzle.group=myapp
```

:::

## Kubernetes

En el modo Kubernetes, la barra lateral agrupa los pods por namespace y propietario. Una etiqueta o anotación `dev.dozzle.group` en la plantilla del pod además añade todos los contenedores del pod a un grupo personalizado. Una etiqueta y una anotación funcionan igual, así que usa una anotación si el nombre del grupo tiene espacios. Si defines ambas, gana la anotación.

```yaml [deployment.yaml]
spec:
  template:
    metadata:
      labels:
        dev.dozzle.group: myapp
```
