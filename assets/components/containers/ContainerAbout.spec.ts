/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { containerFixture } from "@/testing/containerFixture";
import ContainerAbout from "./ContainerAbout.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: {
    base: "",
    hosts: [{ id: "h1", type: "local" }],
    imageCheckMode: "automatic",
    enableActions: true,
    enableUpdates: true,
  },
  withBase: (path: string) => path,
}));

const messages = {
  en: {
    toolbar: { "update-to": "Update to {version}", "update-available": "Update available", update: "Update" },
    "app-trouble": { unhealthy: "Unhealthy", failed: "Exit code {code}", restarting: "Restarting" },
    "container-status": { up: "Up {duration}", exited: "Exited {time}" },
  },
};

let id = 0;
async function render(check: object, container = {}, historical = false) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => Response.json({ image: "acme/api", checkedAt: new Date().toISOString(), ...check })),
  );
  const wrapper = mount(ContainerAbout, {
    props: {
      // Checks are kept per container, so each test needs its own.
      container: containerFixture({ id: `c${id++}`, host: "h1", image: "acme/api:2.8", ...container }),
      historical,
    },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages })],
      stubs: {
        Popover: { template: "<div><slot name='trigger' /><slot :open='true' :close='() => {}' /></div>" },
        MultiContainerStat: true,
      },
    },
  });
  await flushPromises();
  return wrapper;
}

const about = (w: Awaited<ReturnType<typeof render>>) => w.get("[data-testid=container-about]").text();
const chip = (w: Awaited<ReturnType<typeof render>>) => w.find("[data-testid=update-chip]");

describe("ContainerAbout", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.stubGlobal(
      "EventSource",
      class {
        addEventListener() {}
        close() {}
      },
    );
  });

  test("says what runs and for how long, and nothing about updates without one", async () => {
    const wrapper = await render({ status: "up-to-date" });
    expect(about(wrapper)).toMatch(/^2\.8 · Up /);
    expect(chip(wrapper).exists()).toBe(false);
    expect(wrapper.find(".btn-warning").exists()).toBe(false);
  });

  test("says what is wrong first, but not in a log of the past", async () => {
    const trouble = async (container: object, historical = false) =>
      (await render({ status: "pinned" }, container, historical)).find("[data-testid=trouble]");
    expect((await trouble({})).exists()).toBe(false);
    expect((await trouble({ health: "unhealthy" })).text()).toBe("Unhealthy");
    expect((await trouble({ state: "exited", exitCode: 1 })).text()).toBe("Exit code 1");
    expect((await trouble({ health: "unhealthy" }, true)).exists()).toBe(false);

    const restarting = { state: "restarting", finishedAt: new Date() };
    expect(about(await render({ status: "pinned" }, restarting))).toMatch(/^Restarting\s*2\.8$/);
  });

  test("names the version waiting, and updates only from the card", async () => {
    const waiting = { status: "update-available", remoteDigest: "sha256:a", currentVersion: "2.8.1" };
    const wrapper = await render({ ...waiting, latestVersion: "2.9.0" });
    expect(about(wrapper)).toContain("2.8.1");
    expect(chip(wrapper).text()).toContain("Update to 2.9.0");
    // Orange on its own pale tint can't be read in light mode, and a narrow title gets the short label.
    expect(chip(wrapper).classes()).not.toContain("text-warning");
    expect(
      chip(wrapper)
        .findAll("span")
        .map((s) => [s.text(), s.classes()]),
    ).toEqual([
      ["Update to 2.9.0", ["hidden", "@lg:inline"]],
      ["Update", ["@lg:hidden"]],
    ]);
    // Never narrower than the chip, or a long app name pushes it over CPU and MEM.
    expect(wrapper.get("[data-testid=container-about]").element.parentElement!.className).toContain("min-w-min");
    expect(wrapper.get(".btn-warning").text()).toBe("Update to 2.9.0");
    expect(wrapper.get("[data-testid=container-about]").find(".btn-warning").exists()).toBe(false);

    // Rebuilt under the same version there is no newer one to name.
    const rebuilt = await render({ ...waiting, remoteDigest: "sha256:b", latestVersion: "2.8.1" });
    expect(chip(rebuilt).text()).toContain("Update available");
  });

  // Plain containers have no guard on the server: a second press would pull and recreate twice.
  test("cannot be updated twice at once", async () => {
    const wrapper = await render({ status: "update-available", remoteDigest: "sha256:d", latestVersion: "2.9.0" });
    vi.mocked(fetch).mockReturnValue(new Promise(() => {}));
    await wrapper.get(".btn-warning").trigger("click");
    expect(wrapper.get(".btn-warning").attributes("disabled")).toBeDefined();
  });

  test.each([
    ["acme/api:2.8", "2.8"],
    ["reg:5000/acme/api", "latest"],
    [`acme/api:2.8@sha256:${"ab".repeat(32)}`, "2.8"],
    [`reg:5000/acme/api@sha256:${"ab".repeat(32)}`, "abababababab"],
    [`sha256:${"cd".repeat(32)}`, "cdcdcdcdcdcd"],
  ])("names %s by %s", async (image, version) => {
    expect(about(await render({ status: "pinned" }, { image }))).toMatch(new RegExp(`^${version} · Up `));
  });

  test("a log of the past offers no update", async () => {
    const waiting = { status: "update-available", remoteDigest: "sha256:c" };
    const fresh = await render(waiting, {}, true);
    expect(chip(fresh).exists()).toBe(false);
    expect(fetch).not.toHaveBeenCalled();

    // Not even one the live page already knows of.
    expect(chip(await render(waiting, { id: "seen" })).exists()).toBe(true);
    const past = await render(waiting, { id: "seen" }, true);
    expect(chip(past).exists()).toBe(false);
    expect(past.find(".btn-warning").exists()).toBe(false);
  });
});
