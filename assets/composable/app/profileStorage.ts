import { Profile } from "@/stores/config";

interface SerializerTransformer<T, U> {
  from: (raw: U) => T;
  to: (value: T) => U;
}

function localSavedAt(savedKey: string, user: string): number {
  try {
    const saved = JSON.parse(localStorage.getItem(savedKey) ?? "null");
    return saved?.user === user ? saved.at : 0;
  } catch {
    return 0;
  }
}

/** Storage can be blocked, such as in an iframe. The server then stays the only copy. */
function markSaved(savedKey: string, user: string, at: number) {
  try {
    localStorage.setItem(savedKey, JSON.stringify({ user, at }));
  } catch (e) {
    console.error(`Failed to write ${savedKey} to storage`, e);
  }
}

export function useProfileStorage<K extends keyof Profile>(
  key: K,
  defaultValue: NonNullable<Profile[K]>,
  transformer?: SerializerTransformer<NonNullable<Profile[K]>, any>,
) {
  const storageKey = "DOZZLE_" + key.toUpperCase();
  const storage = useStorage<NonNullable<Profile[K]>>(storageKey, defaultValue, undefined, {
    writeDefaults: false,
    mergeDefaults: true,
    serializer: transformer
      ? {
          read: (raw) => transformer.from(JSON.parse(raw)),
          write: (value) => JSON.stringify(transformer.to(value)),
        }
      : undefined,
    onError: (e) => {
      console.error(`Failed to read ${storageKey} from storage`, e);
    },
  });

  // Each swarm node saves the profile in its own /data, so the one that serves this
  // page may hold an older copy than this browser. The user is in there because the
  // next one to sign in on this browser has settings of their own.
  const savedKey = `${storageKey}_SAVED`;
  const user = config.user?.username ?? "";
  const serverSavedAt = config.profile?.savedAt?.[key] ?? 0;
  const keepLocal = config.mode === "swarm" && localSavedAt(savedKey, user) > serverSavedAt;

  if (config.profile?.[key] && !keepLocal) {
    if (transformer) {
      storage.value = transformer.from(config.profile[key]);
    } else if (storage.value instanceof Set && config.profile[key] instanceof Array) {
      storage.value = new Set(config.profile[key] as Iterable<any>) as unknown as NonNullable<Profile[K]>;
    } else if (config.profile[key] instanceof Array) {
      storage.value = config.profile[key] as NonNullable<Profile[K]>;
    } else if (config.profile[key] instanceof Object) {
      Object.assign(storage.value, config.profile[key]);
    } else {
      storage.value = config.profile[key] as NonNullable<Profile[K]>;
    }
  }

  if (config.mode === "swarm" && !keepLocal) {
    markSaved(savedKey, user, serverSavedAt);
  }

  if (config.user || config.authProvider === "none") {
    watch(
      storage,
      (value) => {
        const transformedValue = transformer ? transformer.to(value) : value;
        const at = Date.now();
        if (config.mode === "swarm") markSaved(savedKey, user, at);

        fetch(withBase("/api/profile"), {
          method: "PATCH",
          body: JSON.stringify({ [key]: transformedValue, savedAt: { [key]: at } }, (_, value) => {
            if (value instanceof Set) {
              return Array.from(value);
            } else if (value instanceof Map) {
              return Array.from(value.entries());
            } else {
              return value;
            }
          }),
        }).catch((e) => {
          console.error(`Failed to sync ${key} to profile`, e);
        });
      },
      { deep: true },
    );
  }

  return storage;
}
