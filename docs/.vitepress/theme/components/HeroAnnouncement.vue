<script lang="ts" setup>
import { computed } from "vue";
import { useRoute, withBase } from "vitepress";

// The release notes worth interrupting the hero for, newest product news first.
// Copy lives here rather than in index.md so the pills do not have to be
// repeated, and re-translated, in five home pages.
const IOS_URL = "https://cloud.dozzle.dev/ios?from=dozzle_docs";
const IOS_ICON = "/ios/icon.png";
const COPY = {
  en: [
    { badge: "v11.6", label: "Removed containers keep their logs", href: "/guide/whats-new", icon: "/logo.svg" },
    { badge: "New", label: "Dozzle Cloud for iPhone, now on the App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  de: [
    {
      badge: "v11.6",
      label: "Entfernte Container behalten ihre Logs",
      href: "/de/guide/whats-new",
      icon: "/logo.svg",
    },
    { badge: "Neu", label: "Dozzle Cloud fürs iPhone, jetzt im App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  fr: [
    {
      badge: "v11.6",
      label: "Les conteneurs supprimés gardent leurs logs",
      href: "/fr/guide/whats-new",
      icon: "/logo.svg",
    },
    { badge: "Nouveau", label: "Dozzle Cloud pour iPhone, sur l'App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  es: [
    {
      badge: "v11.6",
      label: "Los contenedores eliminados conservan sus logs",
      href: "/es/guide/whats-new",
      icon: "/logo.svg",
    },
    { badge: "Nuevo", label: "Dozzle Cloud para iPhone, ya en el App Store", href: IOS_URL, icon: IOS_ICON },
  ],
  zh: [
    { badge: "v11.6", label: "已删除的容器保留日志", href: "/zh/guide/whats-new", icon: "/logo.svg" },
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
      <span class="rounded-full bg-(--vp-c-brand-soft) px-2 py-0.5 text-xs font-semibold text-(--vp-c-brand-1)">
        {{ item.badge }}
      </span>
      <span class="min-w-0">{{ item.label }}</span>
      <Icon icon="mdi:arrow-right" class="size-4 shrink-0 opacity-60" />
    </a>
  </div>
</template>
