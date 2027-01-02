/**
 * Asks Dozzle Cloud through this server, and once more when the connection dropped or Cloud took too
 * long: after a while unused, the first read is the one that finds out the connection is gone.
 */
export async function readCloud(path: string, signal?: AbortSignal): Promise<Response> {
  const read = () => fetch(withBase(path), { signal });
  try {
    const res = await read();
    if (res.status !== 502 && res.status !== 504) return res;
  } catch (e) {
    if (signal?.aborted) throw e;
  }
  return read();
}
