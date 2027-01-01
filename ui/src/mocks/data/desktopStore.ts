import type { AlertSettings, DesktopDevice, DesktopSignIn } from "@/api/portal/hooks/desktop";
import { homeZone } from "@/lib/fieldTime";
import { sayLive } from "@/lib/liveUpdates";
import { mockAgo as ago } from "./access";

// The desktop app on made-up data (#3720). Kept switches, each in localStorage:
// mock-desktop = off | long        the app is turned off here; a long name for the deployment
// mock-devices = none | failed     nobody is signed in to the app; the list cannot be read
// mock-desktop-sign-in = long | refused | failed | over
// mock-live = lost                 live updates do not arrive

export const kept = (key: string): string | null => globalThis.localStorage?.getItem(key) ?? null;

if (kept("mock-live") === "lost") sayLive("lost");

const MINUTE = 1 / 1440;
export const LONG_DEVICE = "FINANCE-AND-OPERATIONS-SHARED-WORKSTATION-04-SECOND-FLOOR-NORTH";
export const LONG_DEPLOYMENT = "Northwest Regional Cooperative for Agricultural Statistics";

const mine = (): DesktopDevice[] => [
  { id: "d-101", name: "Sarah-MacBook-Pro", system: "macOS", signed_in_at: ago(23), last_used_at: ago(4 * MINUTE) },
  { id: "d-102", name: "DESKTOP-7QK2M4", system: "Windows", signed_in_at: ago(61), last_used_at: ago(3) },
  { id: "d-103", name: LONG_DEVICE, system: "Linux", signed_in_at: ago(80), last_used_at: ago(27) },
];

const theirs = (): Record<string, DesktopDevice[]> => ({
  "david.park@example.com": [
    { id: "d-201", name: "david-laptop", system: "Linux", signed_in_at: ago(12), last_used_at: ago(0.1) },
    { id: "d-202", name: "RECEPTION-PC", system: "Windows", signed_in_at: ago(44), last_used_at: ago(19) },
  ],
});

const alerts = (): AlertSettings => ({
  kinds: ["mention", "chat", "assigned", "comment", "approval", "message"],
  quiet: { on: true, from: "19:00", to: "07:30", zone: kept("mock-alert-zone") ?? homeZone() },
  show_message: true,
});

const listed = () => kept("mock-devices") !== "none";

export const mockDesktop = {
  mine: listed() ? mine() : [],
  theirs: listed() ? theirs() : {},
  alerts: alerts(),
};

/** What the deployment says about the app, before anybody signs in. */
export function mockDesktopOffer(name: string) {
  const long = kept("mock-desktop") === "long";
  return {
    ...(long && { portal_title: `${LONG_DEPLOYMENT} Portal`, brand_name: LONG_DEPLOYMENT }),
    desktop: { version: 1, enabled: kept("mock-desktop") !== "off", name: long ? LONG_DEPLOYMENT : name },
  };
}

/** Where the app began: the same address starts the sign-in again. */
const START = "/portal/auth/desktop?state=example-state&code_challenge=example-challenge&device=Sarah-MacBook-Pro";

export function mockSignIn(): DesktopSignIn {
  const is = kept("mock-desktop-sign-in");
  if (is === "over") return { state: "over" };
  if (is === "refused" || is === "failed") return { state: "failed", error: is === "refused" ? "access_denied" : "auth_failed", again: START };
  return { state: "ask", token: "example-token", name: "Sarah Chen", email: "sarah.chen@example.com", device: is === "long" ? LONG_DEVICE : "Sarah-MacBook-Pro", other: `${START}&account=other` };
}
