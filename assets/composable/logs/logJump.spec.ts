/**
 * @vitest-environment jsdom
 */
import EventSource from "@/testing/eventSourceMock";
import { mount } from "@vue/test-utils";
import { ref } from "vue";
import { createRouter, createWebHistory } from "vue-router";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test } from "vitest";
import { containerFixture } from "@/testing/containerFixture";
import { logMomentRoute, repeatedJumps, useGoToMoment } from "./logJump";

describe("logMomentRoute", () => {
  const date = new Date("2026-09-09T14:02:44.123Z");
  beforeEach(() => {
    global.EventSource = EventSource;
    setActivePinia(createPinia());
  });

  test("opens the app's page when the container is known", () => {
    useContainerStore().containers = [containerFixture({ id: "abc123", name: "web", host: "h1" })];
    expect(logMomentRoute({ containerId: "abc123", date, logId: 42, query: "boom" })).toEqual({
      path: "/app/h1/web",
      query: { logId: "42", q: "boom", at: "2026-09-09T14:02:44.123Z" },
    });
  });

  test("targets the container itself when its app is not known", () => {
    expect(logMomentRoute({ containerId: "abc123", date })).toEqual({
      name: "/container/[id].time.[datetime]",
      params: { id: "abc123", datetime: "2026-09-09T14:02:44.123Z" },
      query: {},
    });
  });

  test("carries a log id so the view scrolls to the exact line", () => {
    const route = logMomentRoute({ containerId: "abc123", date, logId: 42 });
    expect(route).toMatchObject({ query: { logId: "42" } });
  });

  test("drops a zero log id, which means the alert was never anchored to a line", () => {
    // Metric and event alerts carry no log line, and Cloud sends 0 for them.
    // Passing it through would target a line that does not exist.
    expect(logMomentRoute({ containerId: "abc123", date, logId: 0 })).toMatchObject({ query: {} });
    expect(logMomentRoute({ containerId: "abc123", date, logId: "0" })).toMatchObject({ query: {} });
  });

  test("pre-fills the search box when the caller has a term", () => {
    const route = logMomentRoute({ containerId: "abc123", date, logId: 7, query: "connection refused" });
    expect(route).toMatchObject({ query: { logId: "7", q: "connection refused" } });
  });

  test("omits an empty search term rather than sending a blank filter", () => {
    expect(logMomentRoute({ containerId: "abc123", date, query: "" })).toMatchObject({ query: {} });
  });
});

describe("useGoToMoment", () => {
  const seen = new Date("2026-12-24T08:00:00.000Z");
  const other = new Date("2026-12-25T08:00:00.000Z");

  // The real router: it writes over the address of the page being left.
  async function setup() {
    const router = createRouter({
      history: createWebHistory("/dozzle/"),
      routes: [{ path: "/app/:path(.*)", component: { template: "<i />" } }],
    });
    await router.push("/app/h/web?q=boom");
    let goTo!: ReturnType<typeof useGoToMoment>;
    mount(
      { setup: () => ((goTo = useGoToMoment()), () => null) },
      {
        global: {
          plugins: [router],
          provide: { [scrollContextKey as symbol]: { paused: ref(true), visible: ref({ from: seen, to: seen }) } },
        },
      },
    );
    return { router, goTo };
  }

  test("Back returns to the lines that were on screen", async () => {
    const { router, goTo } = await setup();
    await goTo(other);
    expect(router.currentRoute.value.query).toEqual({ q: "boom", at: other.toISOString() });
    const back = new Promise<void>((done) => router.afterEach(() => done()));
    router.back();
    await back;
    expect(router.currentRoute.value.query).toEqual({ q: "boom", at: seen.toISOString() });
  });

  test("going to where the page already is opens it again, and leaves the address alone", async () => {
    const { router, goTo } = await setup();
    const jumps = repeatedJumps.value;
    await goTo();
    expect(repeatedJumps.value).toBe(jumps + 1);
    expect(window.location.search).toBe("?q=boom");
    expect(router.currentRoute.value.query).toEqual({ q: "boom" });
  });
});
