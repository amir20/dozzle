<template>
  <Popover
    v-if="container"
    hover
    placement="right-start"
    class="absolute -left-2 z-10 md:-left-8"
    panel-class="rounded-box bg-base-200 border-base-content/20 w-52 border p-1 font-sans text-sm shadow-sm"
  >
    <template #trigger>
      <router-link
        v-if="isFiltered"
        @click="resetSearch()"
        class="btn btn-square btn-xs border-base-content/20 bg-base-100 pointer-events-auto! opacity-0 shadow-sm group-hover/entry:opacity-90"
        :to="momentRoute"
      >
        <material-symbols:eye-tracking />
      </router-link>
      <button
        type="button"
        class="btn btn-square btn-xs border-base-content/20 bg-base-100 border opacity-0 shadow-sm group-hover/entry:opacity-90"
        :title="$t('action.copy-log')"
        @click="copyLogMessage()"
        v-else
      >
        <mdi:content-copy />
      </button>
    </template>
    <!-- Grouped by what the line is for: looking at it, taking it elsewhere, acting on it. -->
    <ul v-if="menu" class="menu w-full gap-0.5 p-0 [&_svg]:size-4 [&_svg]:opacity-60">
      <template v-if="isFiltered || isComplex || similar">
        <li v-if="isFiltered">
          <router-link @click="resetSearch()" :to="momentRoute">
            <material-symbols:eye-tracking />
            {{ $t("action.see-in-context") }}
          </router-link>
        </li>
        <li v-if="similar">
          <a @click="searchSimilar()">
            <mdi:magnify />
            {{ $t("action.search-similar") }}
          </a>
        </li>
        <li v-if="isComplex">
          <a @click="showDrawer(LogDetails, { entry: logEntry })">
            <material-symbols:code-blocks-rounded />
            {{ $t("action.show-details") }}
          </a>
        </li>
        <li class="mx-2 my-1 self-stretch" aria-hidden="true"></li>
      </template>
      <li>
        <a @click="copyLogMessage()">
          <mdi:content-copy />
          {{ $t("action.copy-log") }}
        </a>
      </li>
      <li>
        <a @click="copyPermalink()">
          <mdi:link-variant />
          {{ $t("action.copy-link") }}
        </a>
      </li>
      <li class="mx-2 my-1 self-stretch" aria-hidden="true"></li>
      <li>
        <a @click="createAlert()">
          <mdi:bell />
          {{ $t("action.create-alert") }}
        </a>
      </li>
      <li v-if="hasCloudChat">
        <a @click="askAboutLine(toViewLogLine(logEntry))">
          <mdi:cloud-outline class="text-info opacity-100!" />
          {{ $t("action.ask-about-log") }}
        </a>
      </li>
      <!-- Unlinked, only on an error: that is a line someone needs explained. -->
      <li v-else-if="canLinkCloud && isError">
        <a data-testid="ask-cloud-log" @click="linkToAskAboutLine()">
          <mdi:cloud-outline class="text-info opacity-100!" />
          {{ $t("cloud.ask.log-link") }}
        </a>
      </li>
    </ul>
  </Popover>
</template>

<script lang="ts" setup>
import stripAnsi from "strip-ansi";
import { htmlToText } from "@/utils/format";
import { Container } from "@/models/Container";
import { LogEntry, SimpleLogEntry, ComplexLogEntry, GroupedLogEntry, type LogMessage } from "@/models/LogEntry";
import { toViewLogLine } from "@/composable/logs/viewContext";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import { similarSearch, similarSource } from "@/composable/logs/similarSearch";
// Both only ever open in the drawer, so they load when it does.
const LogDetails = defineAsyncComponent(() => import("./LogDetails.vue"));
const AlertForm = defineAsyncComponent(() => import("@/components/notifications/AlertForm.vue"));

const { logEntry, container } = defineProps<{
  logEntry: LogEntry<LogMessage>;
  container: Container;
  /** Draw what is in the menu, not just the button that opens it. */
  menu: boolean;
}>();

const showDrawer = useDrawer();
const { t } = useI18n();
const { showToast } = useToast();
// Cloud owns the answer, so without a linked account the row says so and links first.
const { linked: hasCloudChat, canLink: canLinkCloud } = useCloudSurface();
const { askAboutLine } = useCloudChat();
const { hrefFor } = useLogJump();
const moment = () => ({ containerId: container.id, date: logEntry.date, logId: logEntry.id });
const momentRoute = computed(() => logMomentRoute(moment()));
const { isSearching, resetSearch, searchQueryFilter, inverseFilter, showSearch } = useSearchFilter();
const { levels } = useLoggingContext();

// Show "see in context" whenever the stream is narrowed, either by a text search
// or by a log-level filter, so the entry can be inspected in the full log stream.
const isFiltered = computed(() => isSearching.value || allLevels.some((level) => !levels.value.has(level)));

const isComplex = computed(() => logEntry instanceof ComplexLogEntry);

// With Cloud indexing logs the search runs across every container and back 14
// days; without it, the stream on screen is all there is to search.
const { cloudConfig } = useCloudConfig();
const cloudSearch = computed(() => !!cloudConfig.value?.linked && !!cloudConfig.value?.streamLogs);
const similar = computed(() => {
  const source = similarSource(logEntry);
  return source && similarSearch(source.text, source.whole);
});
const router = useRouter();

const isError = computed(() => logEntry.level === "error" || logEntry.level === "fatal");
async function linkToAskAboutLine() {
  try {
    await linkToAsk("log", { container, question: t("cloud.ask.log-question"), line: toViewLogLine(logEntry) });
  } catch {
    showToast({ type: "error", message: t("error.something-went-wrong") });
  }
}

function searchSimilar() {
  if (!similar.value) return;
  if (cloudSearch.value) {
    router.push({ path: "/cloud/search", query: { q: similar.value.phrase } });
  } else {
    searchQueryFilter.value = similar.value.regex;
    inverseFilter.value = false;
    showSearch.value = true;
  }
}

const { copy } = useCopy();

async function copyLogMessage() {
  if (logEntry instanceof ComplexLogEntry) {
    await copy(stripAnsi(logEntry.rawMessage));
  } else if (logEntry instanceof SimpleLogEntry) {
    await copy(stripAnsi(logEntry.rawMessage));
  } else if (logEntry instanceof GroupedLogEntry) {
    await copy(stripAnsi(logEntry.message.map(htmlToText).join("\n")));
  }
}

async function copyPermalink() {
  await copy(hrefFor(moment()));
}

function createAlert() {
  const target = alertTargetFor(container);
  let logExpr = "";
  if (logEntry.level && logEntry.level !== "unknown") {
    logExpr = `level == "${logEntry.level}"`;
  }

  const nameParts = [target.name];
  if (logEntry.level && logEntry.level !== "unknown") {
    nameParts.push(logEntry.level);
  }
  const name = nameParts.join(" ");

  showDrawer(AlertForm, { prefill: { name, containerExpression: target.expression, logExpression: logExpr } }, "lg");
}
</script>
