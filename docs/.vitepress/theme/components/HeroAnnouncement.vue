<script lang="ts" setup>
import { computed } from "vue";
import { useRoute, withBase } from "vitepress";
import { data as version } from "../../version.data";

// The release notes worth interrupting the hero for, newest product news first.
// Copy lives here rather than in index.md so the pills do not have to be
// repeated, and re-translated, in five home pages.
const IOS_URL = "https://cloud.dozzle.dev/ios?from=dozzle_docs";
const IOS_ICON = "/ios/icon.png";
const COPY = {
  en: [
    { badge: "v12 soon", label: "One page and one log for every app", href: "/guide/whats-new", icon: "/logo.svg" },
    { badge: "New", label: "Dozzle Cloud for iPhone, now on the App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  de: [
    {
      badge: "v12 bald",
      label: "Eine Seite und ein Log für jede App",
      href: "/de/guide/whats-new",
      icon: "/logo.svg",
    },
    { badge: "Neu", label: "Dozzle Cloud fürs iPhone, jetzt im App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  fr: [
    {
      badge: "v12 bientôt",
      label: "Une page et un log pour chaque application",
      href: "/fr/guide/whats-new",
      icon: "/logo.svg",
    },
    { badge: "Nouveau", label: "Dozzle Cloud pour iPhone, sur l'App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  es: [
    {
      badge: "v12 pronto",
      label: "Una página y un log para cada aplicación",
      href: "/es/guide/whats-new",
      icon: "/logo.svg",
    },
    { badge: "Nuevo", label: "Dozzle Cloud para iPhone, ya en el App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  zh: [
    { badge: "v12 即将发布", label: "每个应用一个页面、一份日志", href: "/zh/guide/whats-new", icon: "/logo.svg" },
    { badge: "新", label: "Dozzle Cloud iPhone 版，已上架 App Store", href: IOS_URL, icon: IOS_ICON },
  ],
} as const;

type Locale = keyof typeof COPY;

const route = useRoute();
const items = computed(() => {
  const segment = route.path.split("/")[1] as Locale;
  return COPY[segment] ?? COPY.en;
});
</script>

<template>
  <div class="mb-5 flex flex-wrap gap-2">
    <a
      v-for="item in items"
      :key="item.href"
      class="inline-flex max-w-full items-center gap-2 rounded-full border border-(--vp-c-divider) bg-(--vp-c-bg-soft) py-1 pr-3 pl-1 text-left text-xs font-medium text-(--vp-c-text-2) no-underline! transition-colors hover:border-(--vp-c-brand-1) hover:text-(--vp-c-text-1) sm:text-sm"
      :href="item.href.startsWith('/') ? withBase(item.href) : item.href"
    >
      <img :src="withBase(item.icon)" alt="" class="size-6 shrink-0 rounded-[22%]" />
      <span
        class="rounded-full bg-(--vp-c-brand-soft) px-2 py-0.5 text-xs font-semibold whitespace-nowrap text-(--vp-c-brand-1)"
      >
        {{ version.startsWith("11.") ? item.badge : item.badge.split(" ")[0] }}
      </span>
      <span class="min-w-0">{{ item.label }}</span>
      <Icon icon="mdi:arrow-right" class="size-4 shrink-0 opacity-60" />
    </a>
  </div>
</template>
