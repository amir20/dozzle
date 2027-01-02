<template>
  <div v-if="version.startsWith('11.') && page.relativePath.includes('guide/')" class="info custom-block mb-8!">
    <p class="custom-block-title">{{ text.title }}</p>
    <p>
      {{ text.body }} <code>amir20/dozzle:main</code>{{ localeIndex === "zh" ? "。" : "." }}
      <a v-if="!page.relativePath.endsWith('whats-new.md')" :href="text.href">{{ text.link }}</a>
    </p>
  </div>
</template>

<script setup lang="ts">
// Gone by itself once package.json is on v12. Then this file can be deleted,
// and the "What's Coming in v12" titles (guide/whats-new.md and locales/*.ts) go back to "What's New in v12".
import { computed } from "vue";
import { useData } from "vitepress";
import { version } from "../../../../package.json";

const { page, localeIndex } = useData();

const texts = {
  root: {
    title: "v12 is not released yet",
    body: `The latest release is v${version}. This guide already describes v12, so some things may look different for you. To try v12 early, use the image`,
    link: "What's coming in v12",
    href: "/guide/whats-new",
  },
  de: {
    title: "v12 ist noch nicht erschienen",
    body: `Die aktuelle Version ist v${version}. Diese Anleitung beschreibt schon v12, deshalb kann bei dir manches anders aussehen. Zum Ausprobieren von v12 gibt es das Image`,
    link: "Was in v12 kommt",
    href: "/de/guide/whats-new",
  },
  fr: {
    title: "La v12 n'est pas encore sortie",
    body: `La dernière version est la v${version}. Ce guide décrit déjà la v12, certaines choses peuvent donc être différentes chez vous. Pour essayer la v12 en avance, utilisez l'image`,
    link: "Ce qui arrive dans la v12",
    href: "/fr/guide/whats-new",
  },
  es: {
    title: "La v12 aún no se ha publicado",
    body: `La última versión es la v${version}. Esta guía ya describe la v12, así que algunas cosas pueden verse distintas. Para probar la v12 antes, usa la imagen`,
    link: "Lo que llega en la v12",
    href: "/es/guide/whats-new",
  },
  zh: {
    title: "v12 尚未发布",
    body: `当前最新版本是 v${version}。本指南已按 v12 编写，因此部分内容可能与你看到的不同。想提前试用 v12，请使用镜像`,
    link: "v12 即将带来的变化",
    href: "/zh/guide/whats-new",
  },
};
const text = computed(() => texts[localeIndex.value as keyof typeof texts] ?? texts.root);
</script>
