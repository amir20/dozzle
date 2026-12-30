<template>
  <!-- In body: the toolbar sits in a popover, and a dialog under a closed one is never rendered. -->
  <Teleport to="body">
    <dialog ref="dialog" class="modal max-md:modal-bottom" :aria-labelledby="titleId" @close="target = undefined">
      <form v-if="target" class="modal-box flex w-full max-w-md flex-col p-0" @submit.prevent="submit">
        <div class="flex flex-col gap-1 px-6 pt-6">
          <h2 :id="titleId" class="text-2xl font-bold">{{ $t("toolbar.update-to-tag") }}</h2>
          <p class="text-base-content/60 truncate font-mono text-sm">{{ target.name }}</p>
        </div>
        <div class="flex min-h-0 flex-col gap-2 overflow-y-auto px-6 py-5">
          <label class="input w-full font-mono" :class="{ 'input-error': tag && !valid }">
            <span class="text-base-content/60 max-w-3/5 shrink-0 truncate" :title="current.name"
              >{{ current.name }}:</span
            >
            <input
              ref="input"
              v-model.trim="tag"
              :aria-label="$t('toolbar.update-tag-label')"
              :aria-invalid="!valid"
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              data-testid="update-tag"
              role="combobox"
              aria-autocomplete="list"
              :aria-expanded="suggestions.length > 0"
              :aria-controls="listId"
              :aria-activedescendant="active >= 0 ? `${listId}-${active}` : undefined"
              @keydown.down.prevent="move(1)"
              @keydown.up.prevent="move(-1)"
              @keydown.enter="pickActive"
            />
            <span v-if="loading" class="loading loading-spinner loading-xs text-base-content/60"></span>
          </label>
          <!-- One height while loading and filtering, so the buttons stay put. Shrinks when a
               phone's keyboard leaves less room. -->
          <div
            v-if="loading || tags.length"
            class="border-base-content/10 h-48 min-h-20 overflow-y-auto rounded-md border"
          >
            <ul :id="listId" ref="list" role="listbox" :aria-label="$t('toolbar.update-tag-label')" class="p-1">
              <li
                v-for="(suggestion, index) in suggestions"
                :id="`${listId}-${index}`"
                :key="suggestion"
                role="option"
                :aria-selected="index === active"
                class="hover:bg-base-content/5 flex cursor-pointer items-center justify-between gap-2 rounded px-2 py-1 font-mono text-sm"
                :class="{ 'bg-base-content/10': index === active }"
                data-testid="tag-suggestion"
                @mousedown.prevent
                @click="pick(suggestion)"
              >
                <span class="truncate">{{ suggestion }}</span>
                <carbon:checkmark v-if="suggestion === current.tag" class="text-primary size-4 shrink-0" />
              </li>
            </ul>
            <p v-if="!loading && !(complete && suggestions.length)" class="text-base-content/60 px-3 py-2 text-xs">
              {{ complete ? $t("label.no-matches") : $t("toolbar.update-tag-more") }}
            </p>
          </div>
          <p class="text-base-content/60 text-xs">
            {{ $t("toolbar.update-tag-hint", { image: `${current.name}:${current.tag}` }) }}
          </p>
          <p
            v-if="isSelf(target) || current.name.includes('amir20/dozzle')"
            class="text-warning text-xs"
            data-testid="dozzle-warning"
          >
            {{ $t("toolbar.update-tag-dozzle") }}
          </p>
        </div>
        <!-- On a phone the dialog is a bottom sheet, so its buttons clear the home indicator. -->
        <div
          class="border-base-content/10 flex justify-end gap-2 border-t px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))]"
        >
          <button type="button" class="btn btn-sm" @click="dialog?.close()">{{ $t("button.cancel") }}</button>
          <button type="submit" class="btn btn-primary btn-sm" :disabled="!valid">
            <carbon:upgrade class="size-4" />
            {{ $t("toolbar.update") }}
          </button>
        </div>
      </form>
      <form method="dialog" class="modal-backdrop">
        <button>{{ $t("button.cancel") }}</button>
      </form>
    </dialog>
  </Teleport>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import { followedImage, isSelf } from "@/composable/containers/imageUpdate";

const emit = defineEmits<{ confirm: [tag: string, container: Container] }>();

const titleId = useId();
const listId = useId();
const dialog = useTemplateRef<HTMLDialogElement>("dialog");
const input = useTemplateRef<HTMLInputElement>("input");
const list = useTemplateRef<HTMLUListElement>("list");

// Kept from the click: the view can move to another container while this is open.
const target = shallowRef<Container>();
const current = computed(() => splitImageTag(target.value ? followedImage(target.value) : ""));
const tag = ref("");
// What a registry accepts, as imagecheck.WithTag checks it.
const valid = computed(() => /^\w[\w.-]{0,127}$/.test(tag.value));

// What the registry has. Empty when it can't be asked, and the tag is just typed.
const tags = shallowRef<string[]>([]);
const complete = ref(true);
const loading = ref(false);
// Until something is typed the field holds the current tag, which is no search.
const query = computed(() => (tag.value === current.value.tag ? "" : tag.value));
// More than anyone scrolls through; typing narrows it.
const suggestions = computed(() => searchTags(tags.value, query.value).slice(0, 100));
const active = ref(-1);
watch(suggestions, () => (active.value = -1));

async function loadTags(container: Container) {
  tags.value = [];
  loading.value = config.imageCheckMode !== "off";
  if (!loading.value) return;
  let found: { tags: string[]; complete: boolean } = { tags: [], complete: true };
  try {
    const response = await fetch(withBase(`/api/hosts/${container.host}/containers/${container.id}/image/tags`));
    if (response.ok) found = await response.json();
  } catch {
    // No suggestions; any tag can still be typed.
  }
  // Opened for another container meanwhile.
  if (target.value !== container) return;
  tags.value = found.tags;
  complete.value = found.complete;
  loading.value = false;
}

function move(step: number) {
  const count = suggestions.value.length;
  if (!count) return;
  active.value = active.value < 0 && step < 0 ? count - 1 : (active.value + step + count) % count;
  list.value?.children[active.value]?.scrollIntoView({ block: "nearest" });
}

function pick(suggestion: string) {
  tag.value = suggestion;
  active.value = -1;
}

// Enter takes the highlighted tag; the next one updates.
function pickActive(event: KeyboardEvent) {
  const suggestion = suggestions.value[active.value];
  if (!suggestion || event.isComposing) return;
  event.preventDefault();
  pick(suggestion);
}

async function open(container: Container) {
  target.value = container;
  tag.value = current.value.tag;
  void loadTags(container);
  await nextTick();
  dialog.value?.showModal();
  input.value?.select();
}

function submit() {
  const container = target.value;
  if (!container || !valid.value) return;
  dialog.value?.close();
  emit("confirm", tag.value, container);
}

defineExpose({ open });
</script>
