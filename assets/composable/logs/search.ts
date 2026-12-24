const searchQueryFilter = ref<string>("");
const debouncedSearchFilter = refDebounced(searchQueryFilter);
const showSearch = ref(false);
const inverseFilter = ref(false);

const searchParams = new URLSearchParams(window.location.search);
if (searchParams.get("search") !== null && searchParams.get("search") !== "") {
  searchQueryFilter.value = searchParams.get("search") || "";
  showSearch.value = true;
}
function resetSearch() {
  searchQueryFilter.value = "";
  showSearch.value = false;
  inverseFilter.value = false;
  appliedSearchFilter.value = "";
}

function toggleInverse() {
  inverseFilter.value = !inverseFilter.value;
}

// Escapes and character classes, where `(?=` and the like are literal text.
const LITERALS =
  /\\Q.*?(?:\\E|$)|\\[1-7][0-7]|\\(?:[^1-9A-Za-z]|[ABDSWabdfnrstvwz]|[Pp][{CLMNPSZclmnpsz]|x(?:\{|[\dA-Fa-f]{2}))|\[\^?(?:\\.|[^\]\\])*\]/gs;
// Any letter escape left is one RE2 does not know, like the `\U` in `C:\Users`.
const UNSUPPORTED = /\(\?<?[=!]|\\[1-9A-Za-z]/;
const INLINE_FLAGS = /\(\?(?:[imsU]+(?:-[imsU]+)?|-[imsU]+)([:)])/g;

// The server compiles the pattern with Go's regexp (RE2). It has no lookaround or
// backreferences, and it takes inline flags like `(?i)` that RegExp cannot parse.
// shortcut: other RE2 differences are not caught, extend this if users hit one.
function parses(query: string) {
  if (UNSUPPORTED.test(query.replace(LITERALS, "_"))) return false;
  try {
    new RegExp(query.replace(INLINE_FLAGS, (_, end) => (end === ":" ? "(?:" : "")));
    return true;
  } catch {
    return false;
  }
}

/**
 * The pattern the stream is actually filtered by. Half of a regex is still a keystroke on
 * the way to a whole one: `(` and `[` are what anyone types first, and the backend answers
 * a pattern it cannot compile with a 400, which tore the stream down and left the view
 * empty until the query closed. The last pattern that parsed stays applied instead, so the
 * matches on screen only ever move when the new one is something the server can run.
 */
const appliedSearchFilter = ref("");
watchEffect(() => {
  if (!showSearch.value) {
    appliedSearchFilter.value = "";
  } else if (parses(debouncedSearchFilter.value)) {
    appliedSearchFilter.value = debouncedSearchFilter.value;
  }
});

// Counted when a search starts. Refining it applies each debounced prefix ("e", "err",
// "error"), so counting every applied pattern would count one query several times.
watch(appliedSearchFilter, (value, previous) => {
  if (value && !previous) trackUsage("logs.search");
});

const isSearching = computed(() => showSearch.value && appliedSearchFilter.value !== "");

// The warning on the box tracks what is in the box, not what the stream is running, so it
// appears on the keystroke that breaks the pattern rather than a debounce later.
const isValidQuery = computed(() => parses(searchQueryFilter.value));

/**
 * Room the floating find box needs at the top of a log view so it does not open on the
 * first rows, which are the ones a search just put there. Zero once the box has been
 * dragged somewhere of the user's choosing, and zero while it is closed.
 */
const searchOverlayHeight = ref(0);

/**
 * Hands the find query to Cloud search. Only for a query Cloud would run the same way:
 * an inverse filter means the opposite search there, and a broken pattern is not what
 * the stream is actually filtering by.
 */
export function useFindInCloud() {
  const cloudSearch = useCloudSearchHandoff();
  const canOpen = computed(
    () => cloudSearch.available.value && !!searchQueryFilter.value.trim() && isValidQuery.value && !inverseFilter.value,
  );
  function open() {
    if (canOpen.value) cloudSearch.open(searchQueryFilter.value, { regex: true });
  }
  return { canOpen, open };
}

export function useSearchFilter() {
  return {
    searchQueryFilter,
    isValidQuery,
    debouncedSearchFilter,
    appliedSearchFilter,
    searchOverlayHeight,
    showSearch,
    resetSearch,
    isSearching,
    inverseFilter,
    toggleInverse,
  };
}
