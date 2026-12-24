import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { useAuthStore } from "./auth";

describe("loginOIDC return_to capture (#710)", () => {
  const originalLocation = window.location;

  // jsdom's window.location is mostly read-only; replace it with a
  // controllable stand-in so we can capture the assigned href without an
  // actual navigation tearing down the test.
  function mockLocation(pathname: string, search = "", hash = ""): { get href(): string } {
    let href = "";
    Object.defineProperty(window, "location", {
      configurable: true,
      value: {
        pathname,
        search,
        hash,
        set href(v: string) {
          href = v;
        },
      },
    });
    return {
      get href() {
        return href;
      },
    };
  }

  afterEach(() => {
    Object.defineProperty(window, "location", {
      configurable: true,
      value: originalLocation,
    });
    vi.restoreAllMocks();
  });

  it("redirects to the login endpoint carrying the current path as return_to", () => {
    const loc = mockLocation("/assets/asset-001");
    useAuthStore.getState().loginOIDC();
    expect(loc.href).toBe(
      "/portal/auth/login?return_to=" + encodeURIComponent("/assets/asset-001"),
    );
  });

  it("includes query and hash in the captured return_to", () => {
    const loc = mockLocation("/knowledge", "?tab=pages", "#section-2");
    useAuthStore.getState().loginOIDC();
    expect(loc.href).toBe(
      "/portal/auth/login?return_to=" +
        encodeURIComponent("/knowledge?tab=pages#section-2"),
    );
  });
});

describe("checkSession access denial (403)", () => {
  afterEach(() => {
    useAuthStore.setState({
      user: null,
      authMethod: null,
      apiKey: "",
      csrfToken: "",
      loading: true,
      sessionExpired: false,
      accessDenied: false,
      deniedEmail: "",
    });
    sessionStorage.clear();
    vi.restoreAllMocks();
  });

  function respond(status: number, body: unknown): Response {
    return {
      ok: status >= 200 && status < 300,
      status,
      json: async () => body,
    } as Response;
  }

  // The state the persona gate produces: a valid session for an account no
  // persona claims. It must not fall through to the signed-out state, which
  // would show a sign-in button that loops back to this same refusal.
  it("records access denial instead of signing the caller out", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      respond(403, { status: 403, detail: "no persona", email: "nobody@example.com" }),
    );

    await useAuthStore.getState().checkSession();

    const s = useAuthStore.getState();
    expect(s.accessDenied).toBe(true);
    expect(s.deniedEmail).toBe("nobody@example.com");
    expect(s.user).toBeNull();
    expect(s.loading).toBe(false);
    // authMethod stays "cookie" so Sign out can still clear the session.
    expect(s.authMethod).toBe("cookie");
  });

  it("renders the denial without an address when the body carries none", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(respond(403, { status: 403 }));

    await useAuthStore.getState().checkSession();

    expect(useAuthStore.getState().accessDenied).toBe(true);
    expect(useAuthStore.getState().deniedEmail).toBe("");
  });

  // A 401 is "who are you", not "you are refused": it must still reach the
  // signed-out state so the login form is offered.
  it("leaves accessDenied false on 401", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(respond(401, {}));

    await useAuthStore.getState().checkSession();

    const s = useAuthStore.getState();
    expect(s.accessDenied).toBe(false);
    expect(s.user).toBeNull();
  });

  it("clears a previous denial once the caller is granted access", async () => {
    useAuthStore.setState({ accessDenied: true, deniedEmail: "nobody@example.com" });
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      respond(200, { user_id: "u1", email: "a@example.com", roles: ["dp_analyst"], is_admin: false }),
    );

    await useAuthStore.getState().checkSession();

    const s = useAuthStore.getState();
    expect(s.accessDenied).toBe(false);
    expect(s.deniedEmail).toBe("");
    expect(s.user?.user_id).toBe("u1");
  });

  // An API key that authenticates but maps to no persona is a valid credential,
  // so the message must not blame the key.
  it("reports missing access, not a bad key, when loginApiKey gets 403", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(respond(403, {}));

    await expect(useAuthStore.getState().loginApiKey("k")).rejects.toThrow(/^The key is right, but nobody has given it access yet/);
  });

  it("keeps a stored key that authenticates but maps to no persona", async () => {
    sessionStorage.setItem("mcp-portal-api-key", "stored-key");
    const fetchMock = vi.spyOn(globalThis, "fetch");
    // Cookie attempt: unauthenticated. Stored-key attempt: authenticated but unmapped.
    fetchMock.mockResolvedValueOnce(respond(401, {}));
    fetchMock.mockResolvedValueOnce(respond(403, { email: "key@example.com" }));

    await useAuthStore.getState().checkSession();

    const s = useAuthStore.getState();
    expect(s.accessDenied).toBe(true);
    expect(s.deniedEmail).toBe("key@example.com");
    expect(sessionStorage.getItem("mcp-portal-api-key")).toBe("stored-key");
  });
});

describe("logout (#2499)", () => {
  const originalLocation = window.location;

  afterEach(() => {
    Object.defineProperty(window, "location", {
      configurable: true,
      value: originalLocation,
    });
    useAuthStore.setState({ user: null, authMethod: null, apiKey: "" });
  });

  function captureHref(): { href: string; userAtNavigation: unknown } {
    const seen = { href: "", userAtNavigation: undefined as unknown };
    Object.defineProperty(window, "location", {
      configurable: true,
      value: {
        pathname: "/",
        search: "",
        hash: "",
        set href(v: string) {
          seen.href = v;
          seen.userAtNavigation = useAuthStore.getState().user;
        },
      },
    });
    return seen;
  }

  const user = { user_id: "u1", email: "a@example.com", roles: [], is_admin: false };

  it("navigates to the server logout without clearing the session state that drives LoginForm", () => {
    useAuthStore.setState({ user: user as never, authMethod: "cookie" });
    const seen = captureHref();
    useAuthStore.getState().logout();
    expect(seen.href).toBe("/portal/auth/logout");
    // Clearing user would render LoginForm, whose login_redirect effect
    // replaces this navigation with the login URL.
    expect(seen.userAtNavigation).not.toBeNull();
    expect(useAuthStore.getState().user).not.toBeNull();
  });

  it("clears an API key session in place without navigating", () => {
    sessionStorage.setItem("mcp-portal-api-key", "k");
    useAuthStore.setState({ user: user as never, authMethod: "apikey", apiKey: "k" });
    const seen = captureHref();
    useAuthStore.getState().logout();
    expect(seen.href).toBe("");
    expect(useAuthStore.getState().user).toBeNull();
    expect(useAuthStore.getState().apiKey).toBe("");
    expect(sessionStorage.getItem("mcp-portal-api-key")).toBeNull();
  });

  it("forgets what was searched lately in this browser", () => {
    localStorage.setItem("portal-searched", JSON.stringify({ who: "u1", words: ["salaries"] }));
    useAuthStore.setState({ user: user as never, authMethod: "apikey", apiKey: "k" });
    captureHref();
    useAuthStore.getState().logout();
    expect(localStorage.getItem("portal-searched")).toBeNull();
  });
});

describe("a session that ends while a page is open (#3290)", () => {
  const user = { user_id: "u1", email: "a@example.com", roles: [], is_admin: false, csrf_token: "new" };
  const originalLocation = window.location;
  let reload: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    reload = vi.fn();
    Object.defineProperty(window, "location", { configurable: true, value: { pathname: "/", search: "", hash: "", reload } });
    useAuthStore.setState({ user, authMethod: "cookie", csrfToken: "old", loading: false, sessionExpired: false });
  });
  afterEach(() => {
    Object.defineProperty(window, "location", { configurable: true, value: originalLocation });
    useAuthStore.setState({ user: null, authMethod: null, apiKey: "", csrfToken: "", loading: true, sessionExpired: false, accessDenied: false, deniedEmail: "" });
    sessionStorage.clear();
    vi.restoreAllMocks();
  });

  const me = (status: number, body: unknown = {}) => vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify(body), { status }));

  it("keeps the person of a cookie session, and drops the one of an API key", () => {
    useAuthStore.getState().expireSession();
    expect(useAuthStore.getState()).toMatchObject({ user, sessionExpired: true, loading: false });

    sessionStorage.setItem("mcp-portal-api-key", "k");
    useAuthStore.setState({ authMethod: "apikey", apiKey: "k", sessionExpired: false });
    useAuthStore.getState().expireSession();
    expect(useAuthStore.getState()).toMatchObject({ user: null, apiKey: "", sessionExpired: true });
    expect(sessionStorage.getItem("mcp-portal-api-key")).toBeNull();
  });

  it("goes on for the same person, with the new session's token", async () => {
    useAuthStore.getState().expireSession();
    me(200, user);
    await useAuthStore.getState().resume();
    expect(useAuthStore.getState()).toMatchObject({ user: { user_id: "u1" }, sessionExpired: false, csrfToken: "new" });
    expect(reload).not.toHaveBeenCalled();
  });

  it.each([
    ["another person", 200, { ...user, user_id: "u2" }],
    ["an account without access", 403, { email: "b@example.com" }],
  ])("clears the page at once and loads it again for %s", async (_, status, body) => {
    useAuthStore.getState().expireSession();
    me(status, body);
    await useAuthStore.getState().resume();
    expect(useAuthStore.getState()).toMatchObject({ user: null, csrfToken: "", loading: true });
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
  });

  it("waits, without `loading`, while they are still signed out or nobody answers", async () => {
    useAuthStore.getState().expireSession();
    const seen: boolean[] = [];
    const stop = useAuthStore.subscribe((s) => seen.push(s.loading));
    const fetched = me(401);
    await useAuthStore.getState().resume();
    fetched.mockRejectedValue(new TypeError("Failed to fetch"));
    await useAuthStore.getState().resume();
    stop();
    expect(seen).not.toContain(true);
    expect(useAuthStore.getState()).toMatchObject({ user, sessionExpired: true });
    expect(reload).not.toHaveBeenCalled();
  });
});

describe("a check that got no answer about the caller", () => {
  afterEach(() => {
    useAuthStore.setState({ user: null, authMethod: null, loading: true, problem: "" });
    sessionStorage.clear();
    vi.restoreAllMocks();
  });

  it.each([[502, "down"], [503, "down"], [500, "failed"], [401, ""]])("says %i is %j", async (status, problem) => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response("", { status }));
    await useAuthStore.getState().checkSession();
    expect(useAuthStore.getState().problem).toBe(problem);
  });

  it("says a portal that cannot be reached is down", async () => {
    vi.spyOn(globalThis, "fetch").mockRejectedValue(new TypeError("Failed to fetch"));
    await useAuthStore.getState().checkSession();
    expect(useAuthStore.getState().problem).toBe("down");
  });

  it("never repeats a typed key in its reason, nor sends one that no header can hold", async () => {
    const fetched = vi.spyOn(globalThis, "fetch").mockRejectedValue(new TypeError("bad header value: secret-key"));
    const reasons: string[] = [];
    for (const key of ["secret-key", "secret\nkey", "secret-\u6f22"]) {
      await useAuthStore.getState().loginApiKey(key).catch((e: Error) => reasons.push(e.message));
    }
    expect(reasons).toHaveLength(3);
    expect(reasons.join(" ")).not.toContain("secret");
    expect(fetched).toHaveBeenCalledTimes(1);
    expect(sessionStorage.length).toBe(0);
  });
});
