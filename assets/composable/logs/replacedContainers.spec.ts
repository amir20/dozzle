/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import { DeployLogEntry, ReplacedLogEntry, SimpleLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import type { Container } from "@/models/Container";
import type { App } from "@/models/appKey";
import { markReplaced } from "./replacedContainers";

const container = (id: string, created: number, image = "shop:1") =>
  ({ id, created: new Date(created), image }) as Container;
const line = (id: string, ms: number) =>
  new SimpleLogEntry(`${id}${ms}`, id, ms, new Date(ms), "info", "stdout", `${id}${ms}`);
const app = (copies: Container[], past: Container[]) => ({ copies, all: [...past, ...copies] }) as App;
const show = (list: LogEntry<LogMessage>[]) =>
  list.map((m) => (m instanceof ReplacedLogEntry ? `${m.from}>${m.to}` : m.message));

describe("markReplaced", () => {
  const one = container("a", 1, "shop:1");
  const two = container("b", 20, "shop:2");
  const three = container("c", 40, "shop:2");

  test("marks each change of container, with the versions", () => {
    const lines = [line("a", 2), line("a", 3), line("b", 21), line("b", 22), line("c", 41)];
    const rows = markReplaced(lines, app([three], [one, two]));
    expect(show(rows)).toEqual(["a2", "a3", "1>2", "b21", "b22", "2>2", "c41"]);
    expect(new Set(rows.map((r) => r.id)).size).toBe(rows.length);
  });

  test("marks nothing until lines of the old container are above", () => {
    const lines = [line("b", 21), line("b", 22)];
    expect(show(markReplaced(lines, app([two], [one])))).toEqual(["b21", "b22"]);
  });

  test("copies running side by side are not replacements of each other", () => {
    const lines = [line("a", 2), line("b", 21), line("a", 22)];
    expect(markReplaced(lines, app([one, two], []))).toBe(lines);
  });

  test("marks once when the old one still writes as the new one starts", () => {
    const lines = [line("a", 19), line("b", 21), line("a", 22), line("b", 23)];
    expect(show(markReplaced(lines, app([two], [one])))).toEqual(["a19", "1>2", "b21", "a22", "b23"]);
  });

  test("leaves it to the update marker when there is one", () => {
    const marker = new DeployLogEntry({ newId: "b" } as ContainerUpdate, new Date(20));
    const lines = [line("a", 2), marker, line("b", 21)];
    expect(markReplaced(lines, app([two], [one]))).toEqual(lines);
  });
});
