import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

// Hold the branding payload the mocked hook returns, so each test can vary it.
const { branding } = vi.hoisted(() => ({
  branding: { value: null as unknown, loading: false, refetch: async () => {} },
}));
vi.mock("@/api/portal/hooks", () => ({
  useBranding: () => ({ data: branding.value, isLoading: branding.loading, refetch: branding.refetch }),
}));

import { LoginForm } from "./LoginForm";
import { useAuthStore } from "@/stores/auth";

const ACCOUNT = "Sign in with your work account";
const keyField = () => screen.queryByLabelText("Access key");

// jsdom has no matchMedia; LoginForm reads it for theme detection.
beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }) as unknown as typeof window.matchMedia;
});

describe("LoginForm OIDC button label", () => {
  beforeEach(() => {
    branding.value = null;
  });

  it("shows the default label when no override is configured", () => {
    branding.value = { oidc_enabled: true };
    render(<LoginForm />);
    expect(screen.getByText(ACCOUNT)).toBeInTheDocument();
  });

  it("shows the configured override label instead of the default", () => {
    branding.value = { oidc_enabled: true, oidc_button_label: "Sign in with ACME Keycloak" };
    render(<LoginForm />);
    expect(screen.getByText("Sign in with ACME Keycloak")).toBeInTheDocument();
    expect(screen.queryByText(ACCOUNT)).not.toBeInTheDocument();
  });
});

// #2242: portal.login_redirect sends a signed-out visitor straight to the
// identity provider, except after the provider refused the sign-in and where
// ?login=api_key asks for the key form.
describe("LoginForm login redirect", () => {
  const originalLocation = window.location;
  let replace: ReturnType<typeof vi.fn>;

  // jsdom's window.location is mostly read-only; replace it with a stand-in
  // that records the navigation instead of performing it.
  function visit(pathname: string, search = "") {
    replace = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { pathname, search, hash: "", replace, href: pathname + search },
    });
  }

  beforeEach(() => {
    branding.loading = false;
    // As a browser does, replacing the URL changes what location reports.
    vi.spyOn(window.history, "replaceState").mockImplementation((_s, _t, url) => {
      const next = new URL(String(url), "http://portal.test");
      Object.assign(window.location, { pathname: next.pathname, search: next.search });
    });
  });

  afterEach(() => {
    Object.defineProperty(window, "location", { configurable: true, value: originalLocation });
    vi.restoreAllMocks();
  });

  it("goes to the identity provider with the page opened as return_to, drawing no login screen", () => {
    branding.value = { oidc_enabled: true, login_redirect: true, allow_api_key_login: true };
    visit("/portal/assets/a1");
    render(<LoginForm />);
    expect(replace).toHaveBeenCalledWith(
      "/portal/auth/login?return_to=" + encodeURIComponent("/portal/assets/a1"),
    );
    expect(keyField()).not.toBeInTheDocument();
    expect(screen.queryByText(ACCOUNT)).not.toBeInTheDocument();
  });

  it("says it opens an approval request, and signs in back to it (#3174)", () => {
    branding.value = { oidc_enabled: true, login_redirect: false, portal_tagline: "Acme data" };
    visit("/portal/approvals/apr_7f2c");
    render(<LoginForm />);
    expect(screen.getByText("After that the approval request opens.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: ACCOUNT }));
    expect(window.location.href).toBe("/portal/auth/login?return_to=" + encodeURIComponent("/portal/approvals/apr_7f2c"));
  });

  it("keeps the deployment's tagline on every other page", () => {
    branding.value = { oidc_enabled: true, login_redirect: false, portal_tagline: "Acme data" };
    visit("/portal/approvals");
    render(<LoginForm />);
    expect(screen.getByText("Acme data")).toBeInTheDocument();
  });

  it("shows the provider's refusal and a try-again button, and redirects only when it is pressed", () => {
    branding.value = { oidc_enabled: true, login_redirect: true, allow_api_key_login: true };
    visit("/portal/", "?error=access_denied");
    render(<LoginForm />);
    expect(replace).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("You were not signed in. Your organization’s sign-in stopped before the end.");
    expect(keyField()).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(window.location.href).toBe("/portal/auth/login?return_to=" + encodeURIComponent("/portal/"));
    expect(replace).not.toHaveBeenCalled();
  });

  it("offers the API key form at ?login=api_key", () => {
    branding.value = { oidc_enabled: true, login_redirect: true, allow_api_key_login: true };
    visit("/portal/", "?login=api_key");
    render(<LoginForm />);
    expect(replace).not.toHaveBeenCalled();
    expect(keyField()).toBeInTheDocument();
    expect(screen.getByText(ACCOUNT)).toBeInTheDocument();
  });

  it("ignores ?login=api_key when the key form is turned off", () => {
    branding.value = { oidc_enabled: true, login_redirect: true, allow_api_key_login: false };
    visit("/portal/", "?login=api_key");
    render(<LoginForm />);
    expect(replace).toHaveBeenCalledTimes(1);
    expect(keyField()).not.toBeInTheDocument();
  });

  it("leaves the login screen unchanged with the setting off", () => {
    branding.value = { oidc_enabled: true, login_redirect: false, allow_api_key_login: true };
    visit("/portal/assets/a1");
    render(<LoginForm />);
    expect(replace).not.toHaveBeenCalled();
    expect(screen.getByText(ACCOUNT)).toBeInTheDocument();
    expect(screen.getByText("I have an access key")).toBeInTheDocument();
    expect(keyField()).toBeInTheDocument();
  });

  it("draws nothing to sign in with until branding has answered", () => {
    branding.value = undefined;
    branding.loading = true;
    visit("/portal/");
    render(<LoginForm />);
    expect(replace).not.toHaveBeenCalled();
    expect(keyField()).not.toBeInTheDocument();
  });

  it("does not trust the code in the address for its words", () => {
    branding.value = { oidc_enabled: true };
    visit("/portal/", "?error=constructor");
    render(<LoginForm />);
    expect(screen.getByRole("alert")).toHaveTextContent("Something went wrong on the way back from your organization.");
    expect(document.body).not.toHaveTextContent("constructor");
    expect(window.location.search).toBe("");
  });

  it("neither asks for a sign-in nor redirects while the portal does not answer", () => {
    branding.value = { oidc_enabled: true, login_redirect: true };
    visit("/portal/");
    useAuthStore.setState({ problem: "down" });
    render(<LoginForm />);
    expect(replace).not.toHaveBeenCalled();
    expect(screen.getByRole("heading")).toHaveTextContent("cannot be reached just now");
    expect(screen.queryByText(ACCOUNT)).not.toBeInTheDocument();
    useAuthStore.setState({ problem: "" });
  });

  it("says that a try again came to nothing", async () => {
    branding.value = null;
    visit("/portal/");
    const checkSession = vi.fn(async () => {});
    const before = useAuthStore.getState().checkSession;
    useAuthStore.setState({ problem: "failed", checkSession });
    render(<LoginForm />);
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Still not. Try again in a few minutes.")).toBeInTheDocument();
    expect(checkSession).toHaveBeenCalledWith({ quiet: true });
    useAuthStore.setState({ problem: "", checkSession: before });
  });
});

describe("LoginForm access key", () => {
  const before = useAuthStore.getState().loginApiKey;
  beforeEach(() => {
    branding.value = { oidc_enabled: false };
    branding.loading = false;
  });
  afterEach(() => useAuthStore.setState({ loginApiKey: before }));

  const type = (text: string) => fireEvent.change(keyField()!, { target: { value: text } });
  const send = () => fireEvent.click(screen.getByRole("button", { name: "Sign in with the key" }));

  it("asks for a key before it sends anything", () => {
    const loginApiKey = vi.fn();
    useAuthStore.setState({ loginApiKey });
    render(<LoginForm />);
    type("   ");
    send();
    expect(loginApiKey).not.toHaveBeenCalled();
    expect(screen.getAllByText("Type or paste the key first.").length).toBeGreaterThan(0);
  });

  it("keeps a refused key, says why, and takes the reason away when the key changes", async () => {
    const loginApiKey = vi.fn(async () => { throw new Error("This key does not work."); });
    useAuthStore.setState({ loginApiKey });
    render(<LoginForm />);
    type("  secret-1  ");
    send();
    expect((await screen.findAllByText("This key does not work.")).length).toBeGreaterThan(0);
    expect(loginApiKey).toHaveBeenCalledWith("secret-1");
    expect(keyField()).toHaveValue("  secret-1  ");
    expect(keyField()).toHaveFocus();
    type("secret-2");
    expect(screen.queryByText("This key does not work.")).not.toBeInTheDocument();
  });

  it("gives the field no name, so no address or form can carry the key", () => {
    render(<LoginForm />);
    expect(keyField()).not.toHaveAttribute("name");
    expect(keyField()).toHaveAttribute("autocomplete", "off");
  });
});
