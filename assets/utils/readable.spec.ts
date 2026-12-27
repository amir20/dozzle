import { describe, expect, it } from "vitest";
import { LoggedNumber } from "./json";
import { formatDuration, readFields, repeatKey } from "./readable";

describe("readFields", () => {
  it("leads with the message and leaves everything else alone", () => {
    const r = readFields({ time: "x", level: "info", msg: "order processed", order_id: 1 });
    expect(r.title).toBe("order processed");
    expect([...r.used]).toEqual(["msg"]);
  });

  it("reads a request: method, path, status and duration in ms", () => {
    const r = readFields({
      "http.request.method": "POST",
      "url.path": "/api/feedback",
      "http.response.status_code": 201,
      "event.duration": 5039703,
      "client.ip": "1.2.3.4",
    });
    expect([r.method, r.path, r.status]).toEqual(["POST", "/api/feedback", 201]);
    expect(r.durationMs).toBeCloseTo(5.04, 2);
    expect(r.used.has("client.ip")).toBe(false);
  });

  it("reads a duration above 2^53, which parses to a LoggedNumber", () => {
    expect(readFields({ status: 200, duration_ns: new LoggedNumber("9007199254740993") }).durationMs).toBeCloseTo(
      9007199254.74,
      1,
    );
  });

  it("leaves path and duration as fields on a line that isn't a request", () => {
    const r = readFields({ message: "retro review done", path: "/x", took: 2923 });
    expect(r.path).toBeUndefined();
    expect(r.durationMs).toBeUndefined();
    expect([...r.used]).toEqual(["message"]);
  });

  it("notices a message that only restates the request", () => {
    const r = readFields({
      msg: "POST /api/events ⇒ HTTP 400 (472ms)",
      method: "POST",
      path: "/api/events",
      status: 400,
      duration_ms: 472,
    });
    expect(r.titleRepeatsRequest).toBe(true);
    // A duration only the message carries is real content.
    expect(
      readFields({ msg: "GET /api/orders 200 35ms", method: "GET", path: "/api/orders", status: 200 })
        .titleRepeatsRequest,
    ).toBe(false);
    // Anything more than the request is real content and stays.
    expect(
      readFields({ msg: "rate limited on /api/orders, retry in 30s", method: "POST", path: "/api/orders", status: 429 })
        .titleRepeatsRequest,
    ).toBe(false);
    expect(
      readFields({ msg: "upstream http://auth:8080/token timed out", method: "GET", path: "/", status: 502 })
        .titleRepeatsRequest,
    ).toBe(false);
    expect(readFields({ msg: "order created", method: "POST", path: "/api/orders" }).titleRepeatsRequest).toBe(false);
  });

  it("recognizes a repeated request when the duration matches the status code", () => {
    const request = { msg: "GET /orders 200 (200ms)", method: "GET", path: "/orders", status: 200 };
    expect(readFields({ ...request, duration_ms: 200 }).titleRepeatsRequest).toBe(true);
    expect(readFields(request).titleRepeatsRequest).toBe(false);
    // "HTTP200" without a space still says nothing new.
    expect(readFields({ ...request, msg: "GET /orders HTTP200" }).titleRepeatsRequest).toBe(true);
  });

  it("reads Caddy's duration as seconds", () => {
    const caddy = { logger: "http.log.access.log0", msg: "handled request", duration: 1.5, status: 200 };
    expect(readFields(caddy).durationMs).toBe(1500);
    expect(readFields({ ...caddy, logger: "http.log.access" }).durationMs).toBe(1500);
    expect(readFields({ ...caddy, logger: "http.log.error.log0" }).durationMs).toBe(1500);
    // A search match in the logger's name.
    expect(readFields({ ...caddy, logger: "http.log.<mark>access</mark>.log0" }).durationMs).toBe(1500);
    // Any other line's bare duration is still milliseconds.
    expect(readFields({ ...caddy, logger: "api" }).durationMs).toBe(1.5);
    expect(readFields({ ...caddy, logger: "http.log.access", duration_ms: 35 }).durationMs).toBe(35);
  });

  it("lifts the error", () => {
    expect(readFields({ msg: "payment failed", error: "card declined" }).error).toBe("card declined");
  });
});

describe("repeatKey", () => {
  it("is the same for lines that say the same thing whatever their other fields", () => {
    expect(repeatKey({ msg: "order processed", order_id: 1 })).toBe(repeatKey({ msg: "order processed", order_id: 2 }));
  });

  it("keeps a failing request apart from successful ones with the same message", () => {
    expect(repeatKey({ msg: "request completed", status: 200 })).not.toBe(
      repeatKey({ msg: "request completed", status: 500 }),
    );
  });

  it("is undefined for a line with no message or error, so it never folds", () => {
    expect(repeatKey({ method: "GET", path: "/" })).toBeUndefined();
  });
});

describe("formatDuration", () => {
  it("picks a readable unit", () => {
    expect(formatDuration(3.4)).toBe("3.4ms");
    expect(formatDuration(42.4)).toBe("42ms");
    expect(formatDuration(1532)).toBe("1.5s");
  });
});
