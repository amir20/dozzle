import type { Completion, CompletionContext, CompletionSource } from "@codemirror/autocomplete";
import type { StringStream } from "@codemirror/language";
import { createEditorTheme, createHighlightStyle } from "./editorTheme";

export interface ExprEditorOptions {
  parent: HTMLElement;
  placeholder: string;
  initialValue: string;
  getHints: () => Completion[];
  onChange?: (value: string) => void;
}

// Common operators for expr language
const exprOperators: Completion[] = [
  { label: "==", detail: "equals", type: "operator" },
  { label: "!=", detail: "not equals", type: "operator" },
  { label: "contains", detail: "string contains", type: "keyword" },
  { label: "startsWith", detail: "string starts with", type: "keyword" },
  { label: "endsWith", detail: "string ends with", type: "keyword" },
  { label: "matches", detail: "regex match", type: "keyword" },
  { label: "&&", detail: "logical AND", type: "operator" },
  { label: "||", detail: "logical OR", type: "operator" },
  { label: "!", detail: "logical NOT", type: "operator" },
  { label: "in", detail: "membership test", type: "keyword" },
  { label: "not in", detail: "negative membership", type: "keyword" },
];

export function createContainerHints(
  containerNames: string[],
  imageNames: string[],
  hostNames: string[],
): Completion[] {
  return [
    { label: "name", detail: "container name", type: "property" },
    { label: "id", detail: "container ID", type: "property" },
    { label: "image", detail: "container image", type: "property" },
    { label: "state", detail: "running, exited, etc.", type: "property" },
    { label: "health", detail: "healthy, unhealthy, none", type: "property" },
    { label: "host", detail: "docker host", type: "property" },
    { label: "labels", detail: "container labels map", type: "property" },
    ...exprOperators,
    { label: '"running"', detail: "state value", type: "string" },
    { label: '"exited"', detail: "state value", type: "string" },
    { label: '"created"', detail: "state value", type: "string" },
    { label: '"paused"', detail: "state value", type: "string" },
    { label: '"healthy"', detail: "health value", type: "string" },
    { label: '"unhealthy"', detail: "health value", type: "string" },
    { label: '"none"', detail: "health value", type: "string" },
    ...containerNames.map((name): Completion => ({ label: `"${name}"`, detail: "container name", type: "string" })),
    ...imageNames.map((image): Completion => ({ label: `"${image}"`, detail: "image name", type: "string" })),
    ...hostNames.map((host): Completion => ({ label: `"${host}"`, detail: "host name", type: "string" })),
  ];
}

/** expr only reads a plain identifier after the dot; `log.level` or `content-type` need brackets. */
function messageField(key: string): string {
  return /^[A-Za-z_][A-Za-z0-9_]*$/.test(key) ? `message.${key}` : `message[${JSON.stringify(key)}]`;
}

export function createLogHints(messageKeys?: string[]): Completion[] {
  return [
    { label: "message", detail: "log message content", type: "property" },
    { label: "level", detail: "log level", type: "property" },
    { label: "stream", detail: "stdout or stderr", type: "property" },
    { label: "type", detail: "log type", type: "property" },
    { label: "timestamp", detail: "unix timestamp", type: "property" },
    { label: "id", detail: "log entry ID", type: "property" },
    ...(messageKeys ?? []).map((key): Completion => ({
      label: `message.${key}`,
      apply: messageField(key),
      detail: "message field",
      type: "property",
    })),
    ...exprOperators,
    { label: '"error"', detail: "level value", type: "string" },
    { label: '"warn"', detail: "level value", type: "string" },
    { label: '"info"', detail: "level value", type: "string" },
    { label: '"debug"', detail: "level value", type: "string" },
    { label: '"trace"', detail: "level value", type: "string" },
    { label: '"stdout"', detail: "stream value", type: "string" },
    { label: '"stderr"', detail: "stream value", type: "string" },
    { label: 'level == "error"', detail: "match error logs", type: "text", boost: 10 },
    { label: 'message contains ""', detail: "search in message", type: "text", boost: 10 },
    { label: 'stream == "stderr"', detail: "match stderr", type: "text", boost: 10 },
  ];
}

export function createMetricHints(): Completion[] {
  return [
    { label: "cpu", detail: "CPU usage percent", type: "property" },
    { label: "memory", detail: "memory usage percent", type: "property" },
    { label: "memoryUsage", detail: "memory usage bytes", type: "property" },
    { label: "mounts", detail: "list of container mounts with free-space info", type: "property" },
    { label: ".usedPercent", detail: "mount field: % of mount used", type: "property" },
    { label: ".availableBytes", detail: "mount field: free bytes on mount", type: "property" },
    { label: ".destination", detail: "mount field: in-container mount path", type: "property" },
    { label: "any(mounts, ...)", detail: "true if any mount matches the predicate", type: "keyword" },
    ...exprOperators,
    { label: ">", detail: "greater than", type: "operator" },
    { label: "<", detail: "less than", type: "operator" },
    { label: ">=", detail: "greater or equal", type: "operator" },
    { label: "<=", detail: "less or equal", type: "operator" },
    { label: "cpu > 80", detail: "CPU over 80%", type: "text", boost: 10 },
    { label: "memory > 90", detail: "memory over 90%", type: "text", boost: 10 },
    { label: "cpu > 80 || memory > 90", detail: "CPU or memory high", type: "text", boost: 10 },
    {
      label: "any(mounts, .usedPercent >= 85)",
      detail: "alert when any mount is over 85% full",
      type: "text",
      boost: 10,
    },
  ];
}

export function createEventHints(): Completion[] {
  return [
    { label: "name", detail: "event name", type: "property" },
    { label: "attributes", detail: "event attributes map", type: "property" },
    { label: 'attributes["healthStatus"]', detail: "healthy or unhealthy (health_status events)", type: "property" },
    { label: 'attributes["exitCode"]', detail: "exit code (die events)", type: "property" },
    { label: 'attributes["signal"]', detail: "signal name (kill events)", type: "property" },
    {
      label: 'attributes["source"]',
      detail: "schedule, dozzle, cloud or rollback (update events)",
      type: "property",
    },
    {
      label: 'attributes["rolledBack"]',
      detail: '"true" when the new container failed (update events)',
      type: "property",
    },
    { label: 'attributes["image"]', detail: "image reference (update and update_available events)", type: "property" },
    {
      label: 'attributes["currentVersion"]',
      detail: "running image version, may be empty (update_available events)",
      type: "property",
    },
    {
      label: 'attributes["latestVersion"]',
      detail: "newer image version, may be empty (update_available events)",
      type: "property",
    },
    ...exprOperators,
    { label: '"start"', detail: "container started", type: "string" },
    { label: '"stop"', detail: "container stopped", type: "string" },
    { label: '"die"', detail: "container died", type: "string" },
    { label: '"restart"', detail: "container restarted", type: "string" },
    { label: '"kill"', detail: "container killed by signal", type: "string" },
    { label: '"oom"', detail: "container out of memory", type: "string" },
    { label: '"destroy"', detail: "container removed", type: "string" },
    { label: '"health_status"', detail: "health check changed", type: "string" },
    { label: '"update"', detail: "Dozzle updated the container to a new image", type: "string" },
    { label: '"update_available"', detail: "a newer image is available upstream", type: "string" },
    { label: 'name == "die"', detail: "match container death", type: "text", boost: 10 },
    { label: 'name == "health_status"', detail: "match health changes", type: "text", boost: 10 },
    {
      label: 'name == "health_status" && attributes["healthStatus"] == "unhealthy"',
      detail: "match unhealthy containers",
      type: "text",
      boost: 10,
    },
    { label: 'name in ["stop", "die"]', detail: "match stop or death", type: "text", boost: 10 },
    { label: 'name == "update"', detail: "match container updates", type: "text", boost: 10 },
    { label: 'name == "update_available"', detail: "match available image updates", type: "text", boost: 10 },
  ];
}

/** Where the string literal that `text` ends inside of starts, or -1 when it ends outside one. */
function openStringStart(text: string): number {
  let start = -1;
  for (let i = 0; i < text.length; i++) {
    if (start === -1) {
      if (/["'`]/.test(text[i])) start = i;
    } else if (text[i] === "\\" && text[start] !== "`") {
      i++;
    } else if (text[i] === text[start]) {
      start = -1;
    }
  }
  return start;
}

function createAutocomplete(getHints: () => Completion[]): CompletionSource {
  return (context: CompletionContext) => {
    const before = context.state.sliceDoc(0, context.pos);
    const quoteAt = openStringStart(before);
    if (quoteAt !== -1) {
      // The hint brings its own quotes, and `attributes["exitCode"]` its brackets too, so it
      // replaces the whole literal, including what the editor closed on its own. A space
      // means the quote further on belongs to another string.
      const key = before.slice(0, quoteAt).match(/\w+\[$/)?.[0] ?? "";
      const from = quoteAt - key.length;
      const typed = before.slice(from).toLowerCase();
      const rest = context.state.sliceDoc(context.pos).match(key ? /^[\w./:@-]*["']\]?/ : /^[\w./:@-]*["']/)?.[0] ?? "";
      return {
        from,
        to: context.pos + rest.length,
        options: getHints().filter((h) => h.label.toLowerCase().startsWith(typed)),
        // CodeMirror would match against the text after the cursor too, and finds nothing for `""`.
        filter: false,
      };
    }

    const word = context.matchBefore(/[\w=!&|.]+/);
    if (!word && !context.explicit) return null;

    const currentWord = word ? word.text.toLowerCase() : "";
    const hints = getHints();
    const filtered = currentWord ? hints.filter((h) => h.label.toLowerCase().includes(currentWord)) : hints;

    return { from: word ? word.from : context.pos, options: filtered };
  };
}

// Keywords and operator words of the expr language (https://expr-lang.org). Symbol operators
// are tokenized separately below.
const exprKeywords = new Set([
  "contains",
  "startsWith",
  "endsWith",
  "matches",
  "in",
  "not",
  "and",
  "or",
  "any",
  "all",
  "none",
  "one",
  "filter",
  "map",
  "count",
  "len",
  "nil",
]);

const exprBooleans = new Set(["true", "false"]);

/**
 * Minimal tokenizer for expr expressions. Without a language attached, CodeMirror never
 * assigns highlight tags, so the editor renders as flat unstyled text — this is what makes
 * `exprHighlightStyle` below actually do something.
 */
function tokenizeExpr(stream: StringStream): string | null {
  if (stream.eatSpace()) return null;

  const char = stream.peek();
  if (char === undefined) {
    stream.next();
    return null;
  }

  // Strings — both quote styles, with escapes.
  if (char === '"' || char === "'") {
    const quote = stream.next();
    let escaped = false;
    let ch: string | void;
    while ((ch = stream.next()) !== undefined) {
      if (ch === quote && !escaped) break;
      escaped = !escaped && ch === "\\";
    }
    return "string";
  }

  if (stream.match(/^\d+(\.\d+)?/)) return "number";

  // Identifiers, keywords and booleans. A leading dot covers the `.usedPercent` form used
  // inside `any(mounts, ...)` predicates.
  if (stream.match(/^\.?[A-Za-z_][\w]*/)) {
    const word = stream.current().replace(/^\./, "");
    if (exprBooleans.has(word)) return "bool";
    if (exprKeywords.has(word)) return "keyword";
    return "propertyName";
  }

  if (stream.match(/^(==|!=|>=|<=|&&|\|\||[<>!+\-*/%?:])/)) return "operator";

  stream.next();
  return null;
}

export async function createExprEditor(options: ExprEditorOptions) {
  const [
    { EditorView, keymap, placeholder, drawSelection },
    { EditorState, Prec },
    { autocompletion, completionKeymap, closeBrackets, closeBracketsKeymap },
    { HighlightStyle, syntaxHighlighting, StreamLanguage },
    { history, historyKeymap, defaultKeymap },
    { tags },
  ] = await Promise.all([
    import("@codemirror/view"),
    import("@codemirror/state"),
    import("@codemirror/autocomplete"),
    import("@codemirror/language"),
    import("@codemirror/commands"),
    import("@lezer/highlight"),
  ]);

  const exprLanguage = StreamLanguage.define({
    name: "expr",
    token: tokenizeExpr,
    languageData: {
      closeBrackets: { brackets: ["(", "[", '"', "'"] },
    },
  });

  const editorTheme = createEditorTheme(EditorView);
  const highlightStyle = createHighlightStyle(HighlightStyle, tags);

  const state = EditorState.create({
    doc: options.initialValue,
    extensions: [
      EditorView.lineWrapping,
      exprLanguage,
      history(),
      drawSelection(),
      closeBrackets(),
      placeholder(options.placeholder),
      autocompletion({
        override: [createAutocomplete(options.getHints)],
        activateOnTyping: true,
        icons: false,
      }),
      // Expressions are single-line: swallow Enter unless it is picking a completion,
      // which completionKeymap handles first. Higher precedence than the default keymap's
      // insertNewlineAndIndent.
      Prec.high(
        keymap.of([
          {
            key: "Enter",
            run: () => true,
          },
        ]),
      ),
      keymap.of([...closeBracketsKeymap, ...completionKeymap, ...historyKeymap, ...defaultKeymap]),
      editorTheme,
      syntaxHighlighting(highlightStyle),
      // Pasting a wrapped expression out of the docs would otherwise leave a multi-line
      // document that can never compile. Flatten it instead of rejecting the paste.
      EditorView.domEventHandlers({
        paste(event, view) {
          const text = event.clipboardData?.getData("text/plain");
          if (!text || !/[\r\n]/.test(text)) return false;
          event.preventDefault();
          view.dispatch(view.state.replaceSelection(text.replace(/\s*[\r\n]+\s*/g, " ").trim()));
          return true;
        },
      }),
      EditorView.updateListener.of((update) => {
        if (update.docChanged && options.onChange) {
          options.onChange(update.view.state.doc.toString());
        }
      }),
    ],
  });

  return new EditorView({ state, parent: options.parent });
}
