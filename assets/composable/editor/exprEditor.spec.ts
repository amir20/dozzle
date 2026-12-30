/**
 * @vitest-environment jsdom
 */
import { acceptCompletion, currentCompletions, insertBracket } from "@codemirror/autocomplete";
import type { Completion } from "@codemirror/autocomplete";
import type { EditorView } from "@codemirror/view";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { createContainerHints, createEventHints, createExprEditor, createLogHints } from "./exprEditor";

function inserted(key: string) {
  const hint = createLogHints([key]).find((h) => h.label === `message.${key}`);
  return hint?.apply ?? hint?.label;
}

describe("createLogHints", () => {
  test.each(["status", "user_id", "_hidden", "http2"])("inserts %s as a plain field", (key) => {
    expect(inserted(key)).toBe(`message.${key}`);
  });

  test.each([
    ["log.level", 'message["log.level"]'],
    ["content-type", 'message["content-type"]'],
    ["@timestamp", 'message["@timestamp"]'],
    ["2xx", 'message["2xx"]'],
    ["user id", 'message["user id"]'],
    ['a"b\\c', 'message["a\\"b\\\\c"]'],
  ])("inserts %s in brackets", (key, expected) => {
    expect(inserted(key)).toBe(expected);
  });
});

describe("completion", () => {
  let view: EditorView | undefined;

  beforeAll(() => {
    // CodeMirror measures the cursor, and jsdom has no layout.
    Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
  });

  afterEach(() => {
    view?.destroy();
    document.body.replaceChildren();
  });

  // One character at a time, with quotes and brackets closing themselves as they do in the browser.
  async function type(text: string, hints: Completion[], initialValue = "", cursor = initialValue.length) {
    const editor = await createExprEditor({
      parent: document.body,
      placeholder: "",
      initialValue,
      getHints: () => hints,
    });
    view = editor;
    editor.dispatch({ selection: { anchor: cursor } });
    for (const char of text) {
      editor.dispatch(
        insertBracket(editor.state, char) ??
          editor.state.update(editor.state.replaceSelection(char), { userEvent: "input.type" }),
      );
    }
    return editor;
  }

  // Accepts the first suggestion, as Enter does.
  async function complete(text: string, hints: Completion[], initialValue?: string, cursor?: number) {
    const editor = await type(text, hints, initialValue, cursor);
    await vi.waitFor(() => expect(acceptCompletion(editor)).toBe(true));
    return editor.state.doc.toString();
  }

  const containerHints = createContainerHints(["web", "my-web-app"], ["ghcr.io/amir20/dozzle:latest"], ["host-1"]);

  test.each([
    ["im", "image"],
    ['name == "', 'name == "running"'],
    ['name == "we', 'name == "web"'],
    ["name != `it's` && im", "name != `it's` && image"],
    ['name == "my-web', 'name == "my-web-app"'],
    ['image == "ghcr.io/amir20/do', 'image == "ghcr.io/amir20/dozzle:latest"'],
    ['name in ["web", "my-w', 'name in ["web", "my-web-app"]'],
  ])("completes %s", async (text, expected) => {
    expect(await complete(text, containerHints)).toBe(expected);
  });

  test("completes a string that has no closing quote yet", async () => {
    expect(await complete("b", containerHints, 'name == "my-we')).toBe('name == "my-web-app"');
  });

  test.each([
    ['name == "my-|app"', "w", 'name == "my-web-app"'],
    ['name == "my-| && image == "web"', "w", 'name == "my-web-app" && image == "web"'],
    ['attributes["exi|Code"] == "1"', "t", 'attributes["exitCode"] == "1"'],
  ])("completes in the middle of %s", async (at, text, expected) => {
    const hints = [...containerHints, ...createEventHints()];
    expect(await complete(text, hints, at.replace("|", ""), at.indexOf("|"))).toBe(expected);
  });

  test("completes a key inside brackets", async () => {
    expect(await complete('attributes["exit', createEventHints())).toBe('attributes["exitCode"]');
  });

  test("completes a level without repeating the condition", async () => {
    expect(await complete('level == "err', createLogHints())).toBe('level == "error"');
  });

  test.each(['name == "my-web-app"', 'name contains "some web'])("offers nothing after %s", async (text) => {
    const editor = await type(text, containerHints);
    // Longer than the delay before the editor asks for suggestions.
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(currentCompletions(editor.state)).toEqual([]);
  });
});
