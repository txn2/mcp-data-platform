import { http, HttpResponse } from "msw";

import type { ListedSource, RefusedLine } from "@/api/admin/hooks/webhookList";
import type { WebhookReread, WebhookSource, WebhookSourceInput, WebhookStatusRange } from "@/api/admin/types";
import { KINDS, outcomeTitle, STATES } from "@/pages/webhooks/words";
import { mockWebhookOverview, mockWebhookStatusOf } from "../data/webhookNumbers";
import { addMockWebhook, ago, findMockWebhook, listedWebhook, mockWebhookStore, nextVersion, refusedLines, removeMockWebhook, tableOf, type MockSource } from "../data/webhookStore";
import { mockList, mockPlace, type MockList } from "../serverList";
import { problem } from "./connectionList";

// The webhook sources of the mock portal (#3490 to #3497).

const ADMIN = "/api/v1/admin";
const NONE = "webhook source not found";
const DAY = 86_400_000;

/** Those somebody has to act on, then those that are failing, silent, receiving and off. */
const STATE_ORDER = ["failing", "silent", "receiving", "off"];
const rank = (s: ListedSource) => (s.problem ? 0 : 1) * 10 + STATE_ORDER.indexOf(s.state);
const byName = (a: ListedSource, b: ListedSource) => a.name.localeCompare(b.name);
const byState = (a: ListedSource, b: ListedSource) => rank(a) - rank(b) || byName(a, b);

const list = (all: ListedSource[]): MockList<ListedSource> => ({
  text: (s) => [s.name, s.what, s.connection, s.table, KINDS[s.kind].label, STATES[s.state].word, s.created_by, ...s.automations.map((a) => a.name), ...s.projects.map((p) => p.name)],
  filters: {
    state: (s) => [s.state],
    kind: (s) => [s.kind],
    attention: (s) => [s.problem ? "yes" : "no"],
    refused: (s) => [s.refused_24h ? "yes" : "no"],
    project: (s) => (s.projects.length ? s.projects.map((p) => p.id) : ["none"]),
  },
  sorts: {
    state: byState,
    name: byName,
    last_event: (a, b) => (a.last_event_at ?? "").localeCompare(b.last_event_at ?? ""),
    accepted: (a, b) => a.accepted_24h - b.accepted_24h,
    refused: (a, b) => a.refused_24h - b.refused_24h,
    answered: (a, b) => (a.answered_ms ?? -1) - (b.answered_ms ?? -1),
    silent_after: (a, b) => (a.silent_after_minutes || Infinity) - (b.silent_after_minutes || Infinity),
    bytes: (a, b) => a.bytes - b.bytes,
  },
  order: byState,
  labels: { project: (v) => all.flatMap((s) => s.projects).find((p) => p.id === v)?.name ?? "No project" },
  id: (s) => s.name,
});

const refusedList: MockList<RefusedLine> = {
  text: (r) => [r.source, r.reason, r.request_hash, ...r.event_ids],
  filters: { outcome: (r) => [r.outcome], source: (r) => [r.source] },
  times: { at: (r) => r.at },
  sorts: { at: (a, b) => a.at.localeCompare(b.at), count: (a, b) => a.count - b.count, source: (a, b) => a.source.localeCompare(b.source) },
  labels: { outcome: outcomeTitle },
};

const rows = () => mockWebhookStore().map(listedWebhook);
const named = (params: Record<string, unknown>) => findMockWebhook(decodeURIComponent(String(params.name)));

function changed(s: MockSource, more: Partial<WebhookSource> = {}): MockSource {
  s.source = { ...s.source, ...more, updated_at: new Date().toISOString(), version: nextVersion() };
  return s;
}

/** All refused in the time and sources asked for, whatever reason is chosen. */
function totalsOf(request: Request): Record<string, number> {
  const asked = new URL(request.url).searchParams;
  const sources = asked.getAll("f.source");
  const at = asked.get("f.at") ?? "";
  const spans: Record<string, number> = { "1h": DAY / 24, "24h": DAY, "7d": 7 * DAY };
  const since = spans[at];
  const out: Record<string, number> = {};
  for (const r of refusedLines()) {
    if (sources.length && !sources.includes(r.source)) continue;
    if (since && Date.now() - Date.parse(r.at) > since) continue;
    out[r.outcome] = (out[r.outcome] ?? 0) + r.count;
  }
  return out;
}

const KEPT = 50;
/** A source keeps the newest lines of each reason. */
function keptLines(): RefusedLine[] {
  const seen: Record<string, number> = {};
  return refusedLines().filter((r) => {
    const key = `${r.source}/${r.outcome}`;
    seen[key] = (seen[key] ?? 0) + 1;
    return seen[key] <= KEPT;
  });
}

const viewOf = ({ auth, ...body }: WebhookSourceInput, was?: WebhookSource): Pick<WebhookSource, "auth" | "config"> => {
  const { secret, ...shown } = auth;
  const kept = was?.auth.secret_set ?? false;
  return {
    auth: { ...shown, secret_set: Boolean(secret) || kept, ...(secret && kept && body.rotation_overlap_seconds ? { previous_secret_until: new Date(Date.now() + body.rotation_overlap_seconds * 1000).toISOString() } : {}) } as WebhookSource["auth"],
    config: body.config,
  };
};

const sourceRoutes = [
  http.post(`${ADMIN}/webhooks/sources`, async ({ request }) => {
    const body = (await request.json()) as WebhookSourceInput;
    const name = body.name ?? "";
    if (findMockWebhook(name)) return problem(409, "a webhook source with that name already exists");
    const now = new Date().toISOString();
    const source: WebhookSource = {
      name, enabled: body.enabled ?? true, connection: body.connection ?? "", path: body.config.input === "http" || !body.config.input ? `/hooks/${name}` : "", table: tableOf(name),
      ...viewOf(body), created_by: "sarah.chen@example.com", created_at: now, updated_at: now, version: nextVersion(),
    };
    addMockWebhook(source);
    return HttpResponse.json(source, { status: 201 });
  }),

  http.get(`${ADMIN}/webhooks/sources/:name`, ({ params }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    const { folders, repair, listener, reread } = s;
    const mailbox = s.source.config.input === "imap" ? { imap: folders ?? [], attachment_repair: repair, reread: reread ?? null } : {};
    return HttpResponse.json({ source: s.source, status: mockWebhookStatusOf(s), postgres: listener, ...mailbox });
  }),

  http.put(`${ADMIN}/webhooks/sources/:name`, async ({ params, request }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    const version = request.headers.get("If-Match")?.replace(/"/g, "");
    if (version && version !== s.source.version) return problem(409, "this webhook source was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "lisa.chang@example.com", changed_at: s.source.updated_at });
    const body = (await request.json()) as WebhookSourceInput;
    const mailbox = (auth: { username?: string }, imap?: { host?: string; port?: number | null }) => `${imap?.host} ${imap?.port ?? 0} ${auth.username}`;
    if (s.source.config.imap && !body.auth.secret && !body.auth.secret_setter && mailbox(body.auth, body.config.imap) !== mailbox(s.source.auth, s.source.config.imap)) {
      return problem(400, "the mail server or the account changed, so enter the password again: the stored one is only used with the server and the account it was entered for");
    }
    return HttpResponse.json(changed(s, { enabled: body.enabled ?? s.source.enabled, ...viewOf(body, s.source) }).source);
  }),

  http.delete(`${ADMIN}/webhooks/sources/:name`, ({ params }) => {
    if (!named(params)) return problem(404, NONE);
    removeMockWebhook(decodeURIComponent(String(params.name)));
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(`${ADMIN}/webhooks/sources/:name/page`, ({ params, request }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    const all = rows();
    return HttpResponse.json({ ...listedWebhook(s), place: mockPlace(request, all, list(all), s.source.name), waiting: s.waiting, waiting_error: s.waitingError, reminded_at: s.remindedAt });
  }),

  http.put(`${ADMIN}/webhooks/sources/:name/enabled`, async ({ params, request }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    const { enabled } = (await request.json()) as { enabled: boolean };
    if (enabled && s.source.auth.secret_setter && !s.source.auth.secret_set) return problem(400, `${s.source.name} has no password. ${s.source.auth.secret_setter} sets it from their Profile page, or an administrator enters it in Edit.`);
    return HttpResponse.json(listedWebhook(changed(s, { enabled })));
  }),

  http.put(`${ADMIN}/webhooks/sources/:name/silence`, async ({ params, request }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    const { minutes } = (await request.json()) as { minutes: number | null };
    if (minutes !== null && minutes !== 0 && (minutes < 5 || minutes > 129_600)) return problem(400, "minutes must be 0 for never, or from 5 to 129600");
    const before = { minutes: s.silent };
    s.silent = minutes;
    return HttpResponse.json({ ...listedWebhook(changed(s)), before });
  }),

  http.post(`${ADMIN}/webhooks/sources/:name/remind`, ({ params }) => {
    const s = named(params);
    const to = s && listedWebhook(s).waits_for;
    if (!s || !to) return problem(s ? 400 : 404, s ? "nobody is waited for" : NONE);
    if (s.remindedAt && Date.now() - Date.parse(s.remindedAt) < DAY / 24) return problem(429, "They were reminded less than an hour ago.");
    s.remindedAt = new Date().toISOString();
    return HttpResponse.json({ to, at: s.remindedAt });
  }),

  http.post(`${ADMIN}/webhooks/sources/:name/sync-partitions`, ({ params }) => (named(params) ? new HttpResponse(null, { status: 204 }) : problem(404, NONE))),
];

const NOTHING_READ = { filed: 0, already_filed: 0, not_allowed: 0, unauthenticated: 0, unreadable: 0 };
const daysSince = (day: string) => Math.max(1, Math.round((Date.now() - Date.parse(day)) / DAY));
const messagesSince = (day: string) => daysSince(day) * 180;

/** A re-read goes on a little each time its source is read. */
function goOn(reread: WebhookReread): WebhookReread {
  if (reread.state !== "waiting" && reread.state !== "running") return reread;
  const read = Math.min(reread.total, reread.read + Math.ceil(reread.total / 4));
  const filed = Math.round(read * 0.3);
  const done = read >= reread.total;
  return { ...reread, state: done ? "finished" : "running", read, counts: { ...NOTHING_READ, filed, already_filed: read - filed }, updated_at: ago(0), ...(done ? { finished_at: ago(0) } : {}) };
}

const rereadRoutes = [
  http.get(`${ADMIN}/webhooks/sources/:name/reread/count`, ({ params, request }) => {
    if (!named(params)) return problem(404, NONE);
    return HttpResponse.json({ messages: messagesSince(new URL(request.url).searchParams.get("since") ?? ""), at_once: 10_000 });
  }),

  http.post(`${ADMIN}/webhooks/sources/:name/reread`, async ({ params, request }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    const { folder, since } = (await request.json()) as { folder: string; since: string };
    if (!s.source.config.imap?.folders.includes(folder)) return problem(400, "folder is one of the folders the source reads");
    if (s.reread?.state === "running" || s.reread?.state === "waiting") return problem(409, "a re-read of this source is under way");
    const all = messagesSince(since);
    const limited = all > 10_000;
    s.reread = { source: s.source.name, folder, since: since.slice(0, 10), started_by: "sarah.chen@example.com", started_at: ago(0), state: "waiting", updated_at: ago(0), read: 0, total: Math.min(all, 10_000), counts: NOTHING_READ, limited, ...(limited ? { continue_from: ago((daysSince(since) - 55) * 1440).slice(0, 10) } : {}) };
    const answer = s.reread;
    const timer = setInterval(() => {
      if (s.reread) s.reread = goOn(s.reread);
      if (s.reread?.state !== "running") clearInterval(timer);
    }, 4000);
    return HttpResponse.json(answer, { status: 202 });
  }),

  http.post(`${ADMIN}/webhooks/sources/:name/reread/stop`, ({ params }) => {
    const s = named(params);
    if (!s) return problem(404, NONE);
    if (s.reread?.state !== "running" && s.reread?.state !== "waiting") return problem(409, "no re-read is under way");
    s.reread = { ...s.reread, state: "stopped", finished_at: ago(0) };
    return HttpResponse.json(s.reread);
  }),
];

const RANGES = ["hour", "day", "week", "custom"];

export const webhookHandlers = [
  http.get(`${ADMIN}/webhooks/list`, ({ request }) => {
    const all = rows();
    return mockList(request, all, list(all), { need_attention: all.filter((s) => s.problem).length });
  }),

  http.get(`${ADMIN}/webhooks/refused`, ({ request }) => mockList(request, keptLines(), refusedList, { totals: totalsOf(request), kept: KEPT })),

  http.get(`${ADMIN}/webhooks/status`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const range = asked.get("range") ?? "hour";
    const source = asked.get("source") ?? "";
    const from = Date.parse(asked.get("from") ?? "");
    const to = asked.get("to") ? Date.parse(asked.get("to") ?? "") : Date.now();
    if (!RANGES.includes(range) || (range === "custom" && !(to > from && to - from <= 31 * DAY))) return problem(400, "range must be hour, day, week or custom");
    if (source && !findMockWebhook(source)) return problem(404, "no webhook source has that name");
    return HttpResponse.json(mockWebhookOverview({ range: range as WebhookStatusRange, from, to }, source));
  }),

  http.get(`${ADMIN}/webhooks/sources`, () => HttpResponse.json({ sources: mockWebhookStore().map((s) => s.source) })),
  ...sourceRoutes,
  ...rereadRoutes,
];
