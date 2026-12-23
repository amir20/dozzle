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

// The pattern is compiled by the server with Go's regexp (RE2), not by the browser,
// and the two dialects disagree in both directions. Lookaround and backreferences
// parse here but RE2 rejects them, which is the same 400 a half-typed pattern gets;
// inline flags (`(?i)`, `(?s)`) and `(?P<name>...)` are the reverse, RE2 syntax
// JavaScript cannot parse, and rejecting them would block searches the server runs
// happily. So scan for the constructs only one side accepts: refuse the JavaScript
// ones, translate the RE2 ones into something equivalent enough for the browser to
// check the rest of the pattern's structure, and let RegExp judge what is left.
function parses(query: string) {
  let translated = "";
  let inClass = false;
  // A `]` straight after `[` or `[^` is a member of the class in RE2, not its end
  // (`[]a]` matches `]` or `a`); JavaScript reads it as an empty class, so escape it
  // for the check. That also makes a bare `[]`, which RE2 rejects, fail here.
  let classStart = false;
  for (let i = 0; i < query.length; i++) {
    const char = query[i];
    if (char === "\\") {
      const next = query[i + 1];
      // RE2 has no backreferences, numbered or named.
      if (next !== undefined && ((next >= "1" && next <= "9") || (next === "k" && query[i + 2] === "<"))) {
        return false;
      }
      translated += query.slice(i, i + 2);
      i++;
      classStart = false;
      continue;
    }
    if (inClass) {
      if (char === "]" && classStart) {
        translated += "\\]";
      } else {
        if (char === "]") inClass = false;
        translated += char;
      }
      classStart = false;
      continue;
    }
    if (char === "[") {
      inClass = true;
      classStart = true;
      translated += char;
      if (query[i + 1] === "^") {
        translated += "^";
        i++;
      }
      continue;
    }
    if (char === "(" && query[i + 1] === "?") {
      const rest = query.slice(i);
      // Lookahead and lookbehind, the other constructs RE2 does not have.
      if (/^\(\?[=!]/.test(rest) || /^\(\?<[=!]/.test(rest)) return false;
      // Inline flags, scoped or for the rest of the pattern: drop them for the
      // check, since they change matching, not whether the pattern is well-formed.
      // Only the flags RE2 knows; `(?z)` stays and fails below, as it does there.
      const flags = rest.match(/^\(\?(?:[imsU]+(?:-[imsU]+)?|-[imsU]+)([:)])/);
      if (flags) {
        translated += flags[1] === ":" ? "(?:" : "";
        i += flags[0].length - 1;
        continue;
      }
      if (rest.startsWith("(?P<")) {
        translated += "(?<";
        i += 3;
        continue;
      }
    }
    translated += char;
  }
  try {
    new RegExp(translated);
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
