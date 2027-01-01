import { create } from "zustand";
import { desktopApp, withSession } from "@/lib/desktopApp";
import { forgetDrafts } from "@/lib/forgetDrafts";
import { buildLoginURL } from "@/lib/loginUrl";
import type { PortalAccess } from "@/lib/portalAccess";
import { forgetSearches } from "@/pages/search/lately";

/** User profile returned by GET /api/v1/portal/me. */
export interface UserProfile {
  user_id: string;
  email?: string;
  /**
   * The address the sign-in service stated and has not verified. `email` is then
   * one the platform made for this account alone, which nobody is shown.
   */
  unverified_email?: string;
  roles: string[];
  is_admin: boolean;
  persona?: string;
  /**
   * The persona folders this caller adds to, replaces and deletes in (#2899):
   * each persona they hold whose Resources level is "Own and persona folders".
   * Absent from a server that predates the field, where no persona folder is
   * written.
   */
  write_persona_folders?: string[];
  tools?: string[];
  /**
   * CSRF token bound to the browser session. Present only for cookie-based
   * sessions; API-key auth is exempt and omits it. The SPA echoes it in the
   * X-CSRF-Token header on state-changing requests.
   */
  csrf_token?: string;
  /**
   * The largest file this deployment's managed-resource write routes accept,
   * from resources.managed.max_upload_bytes (#1628). A deployment fact rather
   * than a property of the caller, carried on the payload the app already
   * bootstraps from so the upload dialog states the server's own number
   * instead of holding a second copy of it. Absent from a server that predates
   * the field, where the dialog falls back to the shipped default.
   */
  max_upload_bytes?: number;
  /**
   * What this caller may do in the portal, one setting per area (#2225): their
   * persona's, or every area for an administrator. Absent from a server that
   * predates the field, which showed every area.
   */
  portal?: PortalAccess;
  /**
   * Whether this caller may share what they own, with a person or to a
   * channel (#2241): false when their persona withholds it. Absent from a
   * server that predates the field, which allows it.
   */
  sharing?: boolean;
  /**
   * The https origins an HTML asset may frame and play media from (#2069).
   * The portal's asset frame enforces this list, as the share viewer's policy
   * does. Absent from a server that predates the field, where the frame
   * enforces none.
   */
  embed_hosts?: string[];
}

/** The address to show for the person who is signed in. To tell whose something is, compare with `email`. */
export const shownAddress = (user: Pick<UserProfile, "email" | "unverified_email"> | null): string | undefined => user?.unverified_email || user?.email;

type AuthMethod = "cookie" | "apikey" | null;

/** Why nobody could say who the caller is: nothing answered, or the platform failed. */
export type SessionProblem = "" | "down" | "failed";

/** What looking again for access found. `enter` signs the caller in with it. */
export type LookAgain =
  | { is: "in"; profile: UserProfile; enter: () => void }
  | { is: "denied" }
  | { is: "out" }
  | { is: "unknown" };

interface AuthState {
  /** Authenticated user profile (null = not authenticated). */
  user: UserProfile | null;
  /** How the user is authenticated. */
  authMethod: AuthMethod;
  /** API key stored in sessionStorage (for API-key auth mode). */
  apiKey: string;
  /**
   * CSRF token for the current cookie session (empty in API-key mode). Sent
   * as the X-CSRF-Token header on state-changing cookie-authenticated requests.
   */
  csrfToken: string;
  /** True while the initial session check is in progress. */
  loading: boolean;
  /**
   * True when a previously valid session has expired (401 detected). With a
   * user still set, the page they were on is kept and signing in is asked
   * over it (SignedOut).
   */
  sessionExpired: boolean;
  /**
   * True when the caller authenticated but their roles map to no persona (403
   * from /me). Distinct from being signed out: sending them to the login form
   * would loop them straight back through an identity provider that will
   * happily authenticate them again. The email they are signed in as, when the
   * server reported one.
   */
  accessDenied: boolean;
  deniedEmail: string;
  /**
   * Set when the session could not be checked, so the sign-in page says that
   * instead of asking a person to sign in to something that does not answer.
   */
  problem: SessionProblem;

  /**
   * Check for an existing session cookie by calling GET /api/v1/portal/me
   * with credentials: 'include'. If valid, sets user + authMethod='cookie'.
   * If not, falls back to checking sessionStorage for an API key. A quiet
   * check leaves the page that asked for it on screen.
   */
  checkSession: (opts?: { quiet?: boolean }) => Promise<void>;

  /**
   * Ask once more with the credential in use whether access was given. Nothing
   * changes until the caller enters, except when the session itself is over.
   */
  lookAgain: () => Promise<LookAgain>;

  /**
   * Look whether the person whose page is still open signed in again, in
   * another tab. The page goes on for the same person only: for anyone else
   * it is cleared and loaded anew.
   */
  resume: () => Promise<void>;

  /** Redirect to the OIDC login endpoint. */
  loginOIDC: () => void;

  /** Authenticate with an API key (validates, then stores in sessionStorage). */
  loginApiKey: (key: string) => Promise<void>;

  /** Log out: clear cookie (redirect to /portal/auth/logout) or clear API key. */
  logout: () => void;

  /**
   * Mark the session as expired. A caller by cookie keeps their page, so what
   * they typed is not lost; everyone else is signed out here too.
   */
  expireSession: () => void;

  /** Convenience: true when user is non-null. */
  isAuthenticated: () => boolean;

  /** Convenience: true when user is admin. */
  isAdmin: () => boolean;
  /** Whether this caller may share what they own (#2241). */
  canShare: () => boolean;
}

const API_KEY_STORAGE = "mcp-portal-api-key";

const ME = "/api/v1/portal/me";

/**
 * Read the account named by a 403 from /me, or "" when the body carries none.
 * The server answers the gate with RFC 9457 Problem Details plus an `email`
 * field; a body that is missing, unparseable, or shaped differently just means
 * the refusal is rendered without an address.
 */
async function deniedEmailFrom(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as { email?: unknown };
    return typeof body.email === "string" ? body.email : "";
  } catch {
    return "";
  }
}

type Answer =
  | { is: "in"; profile: UserProfile }
  | { is: "denied"; email: string }
  | { is: "out"; problem: SessionProblem; status?: number };

// What a gateway answers when nothing behind it does.
const NOBODY_HOME = [502, 503, 504];

function problemOf(status: number): SessionProblem {
  if (NOBODY_HOME.includes(status)) return "down";
  return status >= 500 ? "failed" : "";
}

const withKey = (key: string): RequestInit => ({ headers: { "X-API-Key": key } });
const WITH_COOKIE: RequestInit = { credentials: "include" };

/** Asks /me who the caller is with one credential. */
async function askMe(init: RequestInit): Promise<Answer> {
  let res: Response;
  try {
    // A new cookie does nothing for a key that was refused.
    res = init === WITH_COOKIE ? await withSession(() => fetch(ME, init)) : await fetch(ME, init);
  } catch {
    return { is: "out", problem: "down" };
  }
  if (res.status === 403) return { is: "denied", email: await deniedEmailFrom(res) };
  if (!res.ok) return { is: "out", problem: problemOf(res.status), status: res.status };
  try {
    return { is: "in", profile: (await res.json()) as UserProfile };
  } catch {
    return { is: "out", problem: "failed" };
  }
}

const SIGNED_OUT = {
  user: null,
  authMethod: null,
  apiKey: "",
  csrfToken: "",
  loading: false,
  accessDenied: false,
  deniedEmail: "",
  problem: "",
} as const;

/** What is so of every caller who is in. */
const SETTLED = { loading: false, sessionExpired: false, accessDenied: false, deniedEmail: "", problem: "" } as const;

/** The state of a caller who is in, by API key or, with none, by cookie. An API key is exempt from CSRF. */
function signedIn(profile: UserProfile, key: string): Partial<AuthState> {
  if (key) return { ...SETTLED, user: profile, authMethod: "apikey", apiKey: key, csrfToken: "" };
  return { ...SETTLED, user: profile, authMethod: "cookie", csrfToken: profile.csrf_token ?? "" };
}

/** Whether the browser can send this text in a header at all. */
function canBeSent(key: string): boolean {
  try {
    new Headers({ "X-API-Key": key });
    return true;
  } catch {
    return false;
  }
}

/** Who the caller is by the key this tab keeps, or nobody. */
async function byStoredKey(cookieProblem: SessionProblem): Promise<Partial<AuthState>> {
  const key = sessionStorage.getItem(API_KEY_STORAGE) ?? "";
  if (!key) return { ...SIGNED_OUT, problem: cookieProblem };
  const answer = await askMe(withKey(key));
  if (answer.is === "in") return signedIn(answer.profile, key);
  // A key that authenticates but maps to no persona is refused the same way,
  // and is kept rather than cleared: it is a valid credential, so discarding
  // it would misreport the problem as a bad key.
  if (answer.is === "denied") return { ...SIGNED_OUT, authMethod: "apikey", apiKey: key, accessDenied: true, deniedEmail: answer.email };
  sessionStorage.removeItem(API_KEY_STORAGE);
  return { ...SIGNED_OUT, problem: answer.problem || cookieProblem };
}

const KEY_WRONG = "This key is not valid. Check for typing errors or request a new key.";
const KEY_NO_ACCESS = "This key does not have access yet. Contact the person who gave you the key.";
const KEY_NOT_CHECKED = "The portal could not be reached. Try again.";
const KEY_FAILED = "Something went wrong. Try again in a minute.";

/**
 * Why a key was refused, in words of our own. The browser's message for a
 * request it could not make may repeat the key, so it is never shown.
 */
function whyRefused(answer: Exclude<Answer, { is: "in" }>): string {
  if (answer.is === "denied") return KEY_NO_ACCESS;
  if (answer.problem === "down") return KEY_NOT_CHECKED;
  return answer.status === 401 ? KEY_WRONG : KEY_FAILED;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  user: null,
  authMethod: null,
  apiKey: sessionStorage.getItem(API_KEY_STORAGE) ?? "",
  csrfToken: "",
  loading: true,
  sessionExpired: false,
  accessDenied: false,
  deniedEmail: "",
  problem: "",

  checkSession: async ({ quiet = false } = {}) => {
    if (!quiet) set({ loading: true });

    // 1. Try cookie-based session (credentials: 'include' sends cookie).
    const cookie = await askMe(WITH_COOKIE);
    if (cookie.is === "in") {
      set(signedIn(cookie.profile, ""));
      return;
    }
    // 403 means the session is valid but maps to no persona. Stop here: the
    // login form would send them back to an identity provider that will
    // authenticate them again and return them to this same refusal.
    if (cookie.is === "denied") {
      // authMethod stays "cookie" so Sign out still clears the session
      // server-side; isAuthenticated reads user, which is null, so this
      // grants nothing.
      set({ ...SIGNED_OUT, authMethod: "cookie", apiKey: get().apiKey, accessDenied: true, deniedEmail: cookie.email });
      return;
    }

    // 2. Try API key from sessionStorage.
    set(await byStoredKey(cookie.problem));
  },

  lookAgain: async () => {
    const { authMethod, apiKey } = get();
    const key = authMethod === "apikey" ? apiKey : "";
    const answer = await askMe(key ? withKey(key) : WITH_COOKIE);
    if (answer.is === "in") {
      const { profile } = answer;
      return { is: "in", profile, enter: () => set(signedIn(profile, key)) };
    }
    if (answer.is === "denied") return { is: "denied" };
    if (answer.problem) return { is: "unknown" };
    get().expireSession();
    set({ accessDenied: false, deniedEmail: "" });
    return { is: "out" };
  },

  resume: async () => {
    const before = get().user?.user_id;
    const found = await get().lookAgain();
    if (found.is === "out" || found.is === "unknown") return;
    if (found.is === "in" && found.profile.user_id === before) {
      found.enter();
      return;
    }
    // The page is cleared before it is loaded again: nothing of the person
    // before stays on screen, and no form of theirs is left to hold it up by
    // asking whether to leave. The wait lets the page be taken down first.
    set({ ...SIGNED_OUT, loading: true });
    setTimeout(() => window.location.reload(), 0);
  },

  loginOIDC: () => {
    // The app signs in through the person's own browser (#3720).
    const app = desktopApp();
    if (app) {
      app.signIn();
      return;
    }
    // Carry the current in-app location through the OIDC round-trip so an
    // unauthenticated user who opened a deep link lands back on it after login
    // instead of the default page. When the SPA renders the login form at a
    // protected deep link, window.location is that deep link (#710).
    window.location.href = buildLoginURL();
  },

  loginApiKey: async (key: string) => {
    if (!canBeSent(key)) throw new Error(KEY_WRONG);
    const answer = await askMe(withKey(key));
    if (answer.is !== "in") throw new Error(whyRefused(answer));
    sessionStorage.setItem(API_KEY_STORAGE, key);
    set(signedIn(answer.profile, key));
  },

  logout: () => {
    const method = get().authMethod;
    sessionStorage.removeItem(API_KEY_STORAGE);
    forgetSearches();
    forgetDrafts();

    if (method === "cookie") {
      // Navigate to the server-side logout, which clears the cookie and
      // redirects to the OIDC end_session_endpoint. The signed-in state is
      // left as it is: clearing it would redraw the app as LoginForm, whose
      // login_redirect effect calls location.replace(login URL), and that
      // navigation replaces this one, so the IdP signs the user straight
      // back in (#2499). The page unloads, so the state goes with it.
      window.location.href = "/portal/auth/logout";
      return;
    }

    set(SIGNED_OUT);
  },

  expireSession: () => {
    sessionStorage.removeItem(API_KEY_STORAGE);
    if (get().user && get().authMethod === "cookie") {
      set({ sessionExpired: true });
      return;
    }
    set({
      user: null,
      authMethod: null,
      apiKey: "",
      csrfToken: "",
      loading: false,
      sessionExpired: true,
    });
  },

  isAuthenticated: () => get().user !== null,
  isAdmin: () => get().user?.is_admin === true,
  canShare: () => get().user?.sharing !== false,
}));
