export function getDeep(obj: Record<string, any>, path: string[]) {
  return path.reduce((acc, key) => acc?.[key], obj);
}

export function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function flattenJSON(obj: Record<string, any>, path: string[] = []) {
  const map = flattenJSONToMap(obj);
  const result = {} as Record<string, any>;
  for (const [key, value] of map) {
    // defineProperty, not assignment: a log field named "__proto__" would hit
    // the prototype setter, so the field vanished from the line, and an object
    // value replaced the result's prototype instead.
    Object.defineProperty(result, key.join("."), { value, enumerable: true, writable: true, configurable: true });
  }
  return result;
}

export function flattenJSONToMap(obj: Record<string, any>, path: string[] = []): Map<string[], any> {
  const result = new Map<string[], any>();
  for (const key of Object.keys(obj)) {
    const value = obj[key];
    const newPath = path.concat(key);
    // An empty object is a leaf, like an empty array: recursing into it would
    // drop the field from the line and from the details field list entirely.
    if (isObject(value) && Object.keys(value).length > 0) {
      for (const [k, v] of flattenJSONToMap(value, newPath)) {
        result.set(k, v);
      }
    } else {
      result.set(newPath, value);
    }
  }

  return result;
}

export function arrayEquals(a: string[], b: string[]): boolean {
  return Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((val, index) => val === b[index]);
}
