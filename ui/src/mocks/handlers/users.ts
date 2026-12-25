import type { DirectoryUser } from "@/api/admin/types";
import type { DirectoryUsersResponse } from "@/api/portal/types";
import { http, HttpResponse } from "msw";
import { mockDirectoryUsers } from "../data/users";

const PORTAL_BASE = "/api/v1/portal";

// Filter by the optional ?q= search param the hooks send (matches name or
// email, case-insensitive), mirroring the server-side directory search.
// ?confirmed=true narrows to the people who have actually signed in (#1407),
// which is the set a control handing something over offers; the server applies
// it in the store, so the mock applies it before the cap for the same reason.
function searchUsers(url: URL): DirectoryUser[] {
  const q = url.searchParams.get("q")?.trim().toLowerCase();
  const confirmedOnly = url.searchParams.get("confirmed") === "true";
  return mockDirectoryUsers
    .filter((u) => !confirmedOnly || u.confirmed)
    .filter((u) => {
      if (!q) return true;
      const name = `${u.first_name} ${u.last_name}`.toLowerCase();
      return name.includes(q) || u.email.toLowerCase().includes(q);
    });
}

// pageLimit is the page size the directory answers under: the caller's, capped
// at the store's own ceiling, defaulting to what the route defaults to.
function pageLimit(url: URL): number {
  const asked = Number(url.searchParams.get("limit") ?? "");
  if (!Number.isFinite(asked) || asked <= 0) return 50;
  return Math.min(asked, 100);
}

export const userHandlers = [
  // --- Portal: directory for the share picker (#614) ---
  http.get(`${PORTAL_BASE}/users`, ({ request }) => {
    const url = new URL(request.url);
    const matched = searchUsers(url);
    // The server answers a PAGE and the count of everything that matched, which
    // is what lets a picker say its list was cut off rather than presenting
    // part of the directory as the whole of it (#1407).
    const limit = pageLimit(url);
    const users = matched.slice(0, limit).map((u) => ({
      email: u.email,
      first_name: u.first_name,
      last_name: u.last_name,
      confirmed: u.confirmed,
      ...(u.external ? { external: true } : {}),
    }));
    const body: DirectoryUsersResponse = { users, total: matched.length };
    return HttpResponse.json(body);
  }),

  // --- Portal: who may be @-mentioned on a thread target (#627) ---
  //
  // The real endpoint answers with the people who can open the target. The mock
  // stands in the whole directory minus the signed-in user, except for the
  // deliberately-unreachable address the composer's "no access" hint is
  // demonstrated with.
  http.get(`${PORTAL_BASE}/mention-candidates`, ({ request }) => {
    const candidates = searchUsers(new URL(request.url))
      .filter((u) => u.email !== "sarah.chen@example.com" && u.email !== UNREACHABLE_EMAIL)
      .map((u) => ({
        email: u.email,
        first_name: u.first_name,
        last_name: u.last_name,
        confirmed: u.confirmed,
      }));
    return HttpResponse.json({ candidates });
  }),
];

// UNREACHABLE_EMAIL is in the directory but never in an audience, so the
// composer's "does not have access" path is reachable in the mock UI.
const UNREACHABLE_EMAIL = "outside.contractor@example.com";
