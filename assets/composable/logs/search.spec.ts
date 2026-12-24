/**
 * @vitest-environment jsdom
 */
import { beforeEach, describe, expect, test, vi } from "vitest";
import { useSearchFilter } from "./search";

describe("useSearchFilter", () => {
  // State is a module-level singleton, so reset before each test.
  beforeEach(() => {
    useSearchFilter().resetSearch();
  });

  test("isValidQuery reflects regex validity", () => {
    const { searchQueryFilter, isValidQuery } = useSearchFilter();
    searchQueryFilter.value = "foo.*";
    expect(isValidQuery.value).toBe(true);

    searchQueryFilter.value = "[";
    expect(isValidQuery.value).toBe(false);
  });

  // The server compiles the pattern with Go's regexp (RE2), which has no lookaround
  // or backreferences: those parse in the browser but come back as a 400 that tears
  // the stream down, so they must read as invalid here instead.
  test("patterns RE2 cannot compile are invalid even though JavaScript accepts them", () => {
    const { searchQueryFilter, isValidQuery } = useSearchFilter();
    for (const pattern of [
      "(?=error)foo",
      "(?!error)foo",
      "(?<=level=)error",
      "(?<!level=)error",
      "(error|warn) \\1",
      "(?<level>error) \\k<level>",
      "(?z)error",
    ]) {
      searchQueryFilter.value = pattern;
      expect(isValidQuery.value, pattern).toBe(false);
    }
  });

  test("letter escapes RE2 does not know are invalid", () => {
    const { searchQueryFilter, isValidQuery } = useSearchFilter();
    for (const pattern of ["C:\\Users\\joe", "C:\\Program Files", "C:\\xampp", "DOMAIN\\jsmith", "\\Qa\\E\\U"]) {
      searchQueryFilter.value = pattern;
      expect(isValidQuery.value, pattern).toBe(false);
    }
  });

  test("letter escapes RE2 knows stay valid", () => {
    const { searchQueryFilter, isValidQuery } = useSearchFilter();
    for (const pattern of [
      ..."ABDSWabdfnrstvwz".split("").map((letter) => `\\${letter}`),
      "\\p{Lu}",
      "\\PN",
      "\\pl",
      "\\x41",
      "\\x{41}",
      "C:\\\\Users",
      "\\QC:\\Users\\E",
      "(\\d?\\x41=)",
      "(\\Qerror\\E?=ok)",
    ]) {
      searchQueryFilter.value = pattern;
      expect(isValidQuery.value, pattern).toBe(true);
    }
  });

  // The other direction: inline flags are RE2 syntax the server runs happily, so the
  // box must not reject them just because JavaScript cannot parse them.
  test("RE2 syntax the server accepts is valid even though JavaScript cannot parse it", () => {
    const { searchQueryFilter, isValidQuery } = useSearchFilter();
    for (const pattern of ["(?i)error", "(?s)error.*timeout", "(?-i)Error", "(?<level>error)", "(?i-m:error)"]) {
      searchQueryFilter.value = pattern;
      expect(isValidQuery.value, pattern).toBe(true);
    }
  });

  test("lookaround spelled literally is still a valid search", () => {
    const { searchQueryFilter, isValidQuery } = useSearchFilter();
    for (const pattern of ["[(?=]", "\\(\\?=error\\)", "\\(?=", "\\\\1", "\\101", "[\\d]"]) {
      searchQueryFilter.value = pattern;
      expect(isValidQuery.value, pattern).toBe(true);
    }
  });

  test("a half-typed pattern never reaches the stream", async () => {
    const { searchQueryFilter, showSearch, appliedSearchFilter, isSearching } = useSearchFilter();
    showSearch.value = true;

    searchQueryFilter.value = "error";
    await vi.waitFor(() => expect(appliedSearchFilter.value).toBe("error"));
    expect(isSearching.value).toBe(true);

    // Typing the opening half of a group leaves the matches on screen alone rather than
    // sending the server a pattern it answers with a 400.
    searchQueryFilter.value = "error|(warn";
    await vi.waitFor(() => expect(searchQueryFilter.value).toBe("error|(warn"));
    expect(appliedSearchFilter.value).toBe("error");
    expect(isSearching.value).toBe(true);

    searchQueryFilter.value = "error|(warn)";
    await vi.waitFor(() => expect(appliedSearchFilter.value).toBe("error|(warn)"));
  });

  test("clearing the query stops filtering", async () => {
    const { searchQueryFilter, showSearch, appliedSearchFilter, isSearching } = useSearchFilter();
    showSearch.value = true;
    searchQueryFilter.value = "error";
    await vi.waitFor(() => expect(isSearching.value).toBe(true));

    searchQueryFilter.value = "";
    await vi.waitFor(() => expect(appliedSearchFilter.value).toBe(""));
    expect(isSearching.value).toBe(false);
  });

  test("closing the box stops filtering even with a query still in it", async () => {
    const { searchQueryFilter, showSearch, appliedSearchFilter, isSearching } = useSearchFilter();
    showSearch.value = true;
    searchQueryFilter.value = "error";
    await vi.waitFor(() => expect(isSearching.value).toBe(true));

    showSearch.value = false;
    await vi.waitFor(() => expect(appliedSearchFilter.value).toBe(""));
    expect(isSearching.value).toBe(false);
  });

  test("toggleInverse flips the inverse flag", () => {
    const { inverseFilter, toggleInverse } = useSearchFilter();
    expect(inverseFilter.value).toBe(false);
    toggleInverse();
    expect(inverseFilter.value).toBe(true);
    toggleInverse();
    expect(inverseFilter.value).toBe(false);
  });

  test("resetSearch clears query, visibility and inverse", () => {
    const { searchQueryFilter, showSearch, inverseFilter, toggleInverse, resetSearch } = useSearchFilter();
    searchQueryFilter.value = "abc";
    showSearch.value = true;
    toggleInverse();

    resetSearch();

    expect(searchQueryFilter.value).toBe("");
    expect(showSearch.value).toBe(false);
    expect(inverseFilter.value).toBe(false);
    expect(useSearchFilter().appliedSearchFilter.value).toBe("");
  });
});
