import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { parse } from "yaml";
import { createI18n } from "vue-i18n";
import { describe, expect, it } from "vitest";
import { arabicPluralIndex } from "./arabicPlural";

describe("arabicPluralIndex", () => {
  it.each([
    [0, 0],
    [1, 1],
    [2, 2],
    [3, 3],
    [10, 3],
    [11, 4],
    [99, 4],
    [100, 5],
    [102, 5],
    [103, 3],
    [111, 4],
    [1.5, 5],
  ])("maps %s to form %s", (count, form) => {
    expect(arabicPluralIndex(count)).toBe(form);
  });
});

describe("ar locale plurals", () => {
  const ar = parse(readFileSync(resolve(__dirname, "../../locales/ar.yml"), "utf8"));
  const i18n = createI18n({
    legacy: false,
    locale: "ar",
    fallbackLocale: "en",
    pluralRules: { ar: arabicPluralIndex },
    messages: { ar: { plural: "zero | one | two | few | many | other" } },
  });

  it("picks the right form through vue-i18n", () => {
    const t = i18n.global.t;
    expect([0, 1, 2, 3, 11, 100].map((n) => t("plural", n))).toEqual(["zero", "one", "two", "few", "many", "other"]);
  });

  it("every plural message in ar.yml has all six forms", () => {
    const walk = (node: unknown): string[] =>
      node && typeof node === "object"
        ? Object.values(node).flatMap(walk)
        : typeof node === "string" && node.includes(" | ")
          ? [node]
          : [];
    const plurals = walk(ar);
    expect(plurals.length).toBeGreaterThan(40);
    for (const message of plurals) {
      expect(message.split(" | "), message).toHaveLength(6);
    }
  });
});
