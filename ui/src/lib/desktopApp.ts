// What Plexara Desktop gives the portal's page (#3720). The contract and its
// version are in docs/server/desktop-app.md. A later version of the app adds to
// it and changes nothing that is here.

/** One notification of the operating system. */
export interface DesktopAlert {
  /** Tells two alerts apart. A second one with the same id takes the place of the first. */
  id: string;
  title: string;
  body: string;
  /** The page a click opens, such as "/portal/inbox". */
  path: string;
}

/** `window.plexaraDesktop`, which exists only in the app. */
export interface PlexaraDesktop {
  /** The version of this interface: 1. */
  readonly version: number;
  /** Gets a new session cookie. False when this computer is signed out. */
  renewSession: () => Promise<boolean>;
  /** Opens the sign-in in the person's own browser. */
  signIn: () => void;
  /** The number on the tab and on the app's icon. 0 takes it away. */
  setUnread: (count: number) => void;
  notify: (alert: DesktopAlert) => void;
  /** Called with the path of a notification that was clicked. A second callback takes the place of the first. */
  onOpen: (callback: (path: string) => void) => void;
}

declare global {
  interface Window {
    plexaraDesktop?: PlexaraDesktop;
  }
}

/** The app this page runs in, or nothing in an ordinary browser. */
export const desktopApp = (): PlexaraDesktop | undefined => window.plexaraDesktop;

let renewal: Promise<boolean> | undefined;

/** Asks the app for a new session cookie. Requests refused at the same moment share one renewal. */
export function renewSession(): Promise<boolean> {
  const app = desktopApp();
  if (!app) return Promise.resolve(false);
  renewal ??= app
    .renewSession()
    .catch(() => false)
    .finally(() => {
      renewal = undefined;
    });
  return renewal;
}

/**
 * Sends a request, and once more when the session cookie had ended and the app
 * got a new one. In an ordinary browser it is sent once. `send` is called again
 * for the second time, so it must not hand over a body that can be read once.
 */
export async function withSession(send: () => Promise<Response>): Promise<Response> {
  const res = await send();
  return res.status === 401 && (await renewSession()) ? send() : res;
}
