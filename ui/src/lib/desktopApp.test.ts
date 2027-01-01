import { afterEach, describe, expect, it, vi } from "vitest";
import { authedFetch } from "@/api/authed";
import { useAuthStore } from "@/stores/auth";
import { renewSession, withSession, type PlexaraDesktop } from "./desktopApp";

const inTheApp = (renew: () => Promise<boolean>) => {
  const app: PlexaraDesktop = { version: 1, renewSession: vi.fn(renew), signIn: vi.fn(), setUnread: vi.fn(), notify: vi.fn(), onOpen: vi.fn() };
  window.plexaraDesktop = app;
  return app;
};

const answers = (...statuses: number[]) => vi.fn(async () => new Response("{}", { status: statuses.shift() ?? 200 }));

afterEach(() => {
  delete window.plexaraDesktop;
  vi.unstubAllGlobals();
});

describe("a request whose session cookie had ended", () => {
  it("is sent again once in the app, with the new cookie", async () => {
    const app = inTheApp(async () => true);
    const send = answers(401, 200);
    expect((await withSession(send)).status).toBe(200);
    expect(app.renewSession).toHaveBeenCalledTimes(1);
    expect(send).toHaveBeenCalledTimes(2);

    const refused = answers(401, 401, 200);
    expect((await withSession(refused)).status).toBe(401);
    expect(refused).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["the computer is signed out", async () => false],
    ["the app cannot say", () => Promise.reject(new Error("no answer"))],
  ])("is not sent again when %s", async (_why, renew) => {
    inTheApp(renew);
    const send = answers(401, 200);
    expect((await withSession(send)).status).toBe(401);
    expect(send).toHaveBeenCalledTimes(1);
  });

  it("is sent once in a browser", async () => {
    const send = answers(401, 200);
    expect((await withSession(send)).status).toBe(401);
    expect(send).toHaveBeenCalledTimes(1);
    expect(await renewSession()).toBe(false);
  });
});

describe("the renewal", () => {
  it("is asked for once by requests refused at the same moment, and again later", async () => {
    const app = inTheApp(() => new Promise((done) => setTimeout(() => done(true), 5)));
    await Promise.all([withSession(answers(401, 200)), withSession(answers(401, 200)), withSession(answers(401, 200))]);
    expect(app.renewSession).toHaveBeenCalledTimes(1);
    await withSession(answers(401, 200));
    expect(app.renewSession).toHaveBeenCalledTimes(2);
  });

  it("is not asked for by any other answer", async () => {
    const app = inTheApp(async () => true);
    for (const status of [200, 403, 404, 500, 503]) await withSession(answers(status));
    await expect(withSession(() => Promise.reject(new TypeError("offline")))).rejects.toThrow("offline");
    expect(app.renewSession).not.toHaveBeenCalled();
  });
});

describe("the portal's requests in the app", () => {
  it("go out again with what they carried", async () => {
    inTheApp(async () => true);
    const fetch = answers(401, 200);
    vi.stubGlobal("fetch", fetch);
    useAuthStore.setState({ authMethod: "cookie", apiKey: "", csrfToken: "t" });
    expect((await authedFetch("/api/v1/portal/notes", { method: "POST", body: "{}" })).status).toBe(200);
    const [first, second] = fetch.mock.calls as unknown as [string, RequestInit][];
    expect(second).toEqual(first);
    expect(second?.[1]).toMatchObject({ method: "POST", body: "{}", credentials: "include", headers: { "X-CSRF-Token": "t" } });
  });

  it("find out who is signed in after the cookie ended", async () => {
    inTheApp(async () => true);
    const user = { user_id: "u1", roles: [], is_admin: false };
    const statuses = [401, 200];
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(user), { status: statuses.shift() })));
    await useAuthStore.getState().checkSession();
    expect(useAuthStore.getState()).toMatchObject({ user, authMethod: "cookie", loading: false });
  });

  it("do not renew for an access key that was refused", async () => {
    const app = inTheApp(async () => true);
    vi.stubGlobal("fetch", answers(401));
    await expect(useAuthStore.getState().loginApiKey("wrong")).rejects.toThrow("This key is not valid.");
    expect(app.renewSession).not.toHaveBeenCalled();
  });
});

describe("signing in from the app", () => {
  it("is done in the person's own browser", () => {
    const app = inTheApp(async () => true);
    const before = window.location.href;
    useAuthStore.getState().loginOIDC();
    expect(app.signIn).toHaveBeenCalledTimes(1);
    expect(window.location.href).toBe(before);
  });
});
