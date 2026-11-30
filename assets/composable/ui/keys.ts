import { isMac } from "@/composable/ui/media";

/** `mod` is the platform's command key: ⌘ on a Mac, Ctrl everywhere else. Handlers
 *  accept either (`e.metaKey || e.ctrlKey`), so this names the one people reach for. */
export type KeyModifier = "mod" | "alt" | "shift";

export type Shortcut = { key: string; modifiers?: KeyModifier[] };

// Apple writes ⌥⇧⌘K. Windows and Linux write Ctrl+Alt+Shift+K.
const ORDER: KeyModifier[] = isMac ? ["alt", "shift", "mod"] : ["mod", "alt", "shift"];
const NAMES: Record<KeyModifier, string> = isMac
  ? { mod: "⌘", alt: "⌥", shift: "⇧" }
  : { mod: "Ctrl", alt: "Alt", shift: "Shift" };

/** Each key of a chord as this platform labels it, modifiers first. */
export function shortcutKeys({ key, modifiers = [] }: Shortcut): string[] {
  return [
    ...ORDER.filter((m) => modifiers.includes(m)).map((m) => NAMES[m]),
    key.length === 1 ? key.toUpperCase() : key,
  ];
}

/** A chord as one string, for places that cannot hold markup such as a `title`. */
export function shortcutLabel(shortcut: Shortcut): string {
  return shortcutKeys(shortcut).join(isMac ? "" : "+");
}
