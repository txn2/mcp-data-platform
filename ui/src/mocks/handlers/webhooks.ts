import { http, HttpResponse } from "msw";
import type { MailboxPasswordCard } from "@/api/portal/hooks/mailboxPasswords";
import type { WebhookSource, WebhookSourceInput, WebhookStatusRange } from "@/api/admin/types";
import { mockWebhookFolders, mockWebhookOverview, mockWebhookSources, mockWebhookStatus } from "../data/webhooks";

// Webhook source admin routes (#1870, #1979):
//   GET    /webhooks/status           (every source's status, volume, rejections)
//   GET    /webhooks/sources          (list)
//   POST   /webhooks/sources          (create)
//   GET    /webhooks/sources/:name    (source and status)
//   PUT    /webhooks/sources/:name    (update)
//   DELETE /webhooks/sources/:name    (delete)
//   POST   /webhooks/sources/:name/reread (re-read a mailbox folder, #3096)
//   GET    /portal/mailbox-passwords, PUT .../:name (the Profile card, #3129)

const ADMIN_BASE = "/api/v1/admin";
const sources = [...mockWebhookSources];

const notFound = () =>
  HttpResponse.json({ type: "about:blank", title: "Not Found", status: 404, detail: "webhook source not found" }, { status: 404 });

export const webhookHandlers = [
  http.get(`${ADMIN_BASE}/webhooks/status`, ({ request }) => {
    const params = new URL(request.url).searchParams;
    const range = params.get("range") ?? "hour";
    const source = params.get("source") ?? "";
    const badRange = () =>
      HttpResponse.json(
        { type: "about:blank", title: "Bad Request", status: 400, detail: "range must be hour, day, week or custom" },
        { status: 400 },
      );
    if (!["hour", "day", "week", "custom"].includes(range)) return badRange();
    let custom: { from: number; to: number } | undefined;
    if (range === "custom") {
      const from = Date.parse(params.get("from") ?? "");
      const to = params.get("to") ? Date.parse(params.get("to") ?? "") : Date.now();
      if (Number.isNaN(from) || Number.isNaN(to) || to <= from || to - from > 31 * 24 * 3600_000) return badRange();
      custom = { from, to };
    }
    if (source && !sources.some((s) => s.name === source)) {
      return HttpResponse.json(
        { type: "about:blank", title: "Not Found", status: 404, detail: "no webhook source has that name" },
        { status: 404 },
      );
    }
    if (params.get("view") === "sources") {
      // Each source's health alone (#3098): no series.
      const full = mockWebhookOverview(sources, "hour", source);
      return HttpResponse.json({
        sources: full.sources.map((s) => ({
          name: s.name,
          enabled: s.enabled,
          health: s.health,
          failing: s.failing,
          last_event_at: s.last_event_at,
        })),
      });
    }
    return HttpResponse.json(mockWebhookOverview(sources, range as WebhookStatusRange, source, custom));
  }),

  http.get(`${ADMIN_BASE}/webhooks/sources`, () => HttpResponse.json({ sources })),

  http.post(`${ADMIN_BASE}/webhooks/sources`, async ({ request }) => {
    const body = (await request.json()) as WebhookSourceInput;
    const name = body.name ?? "";
    if (sources.some((s) => s.name === name)) {
      return HttpResponse.json(
        { type: "about:blank", title: "Conflict", status: 409, detail: "a webhook source with that name already exists" },
        { status: 409 },
      );
    }
    const now = new Date().toISOString();
    const created: WebhookSource = {
      name,
      enabled: body.enabled ?? true,
      connection: body.connection ?? "",
      path: body.config.input === "imap" ? "" : `/hooks/${name}`,
      table: `webhook_${name.replace(/-/g, "_")}`,
      auth: { ...body.auth, secret: undefined, secret_set: true } as WebhookSource["auth"],
      config: { raw_retention_days: 1, compacted_retention_days: 400, ...body.config },
      created_by: "admin@example.com",
      created_at: now,
      updated_at: now,
    };
    sources.push(created);
    mockWebhookStatus[name] = {
      segments_open_window: 0,
      segments_per_window_p95: 0,
      last_hour: {},
      last_day: {},
      last_segment_at: null,
      last_compacted_window: null,
      pending: 0,
      failing: 0,
      oldest_window: null,
      ack_last_hour: { count: 0, p50_ms: 0, p99_ms: 0, max_ms: 0, slowest: null },
      ack_last_day: { count: 0, p50_ms: 0, p99_ms: 0, max_ms: 0, slowest: null },
      rejections: [],
    };
    return HttpResponse.json(created, { status: 201 });
  }),

  http.get(`${ADMIN_BASE}/webhooks/sources/:name`, ({ params }) => {
    const source = sources.find((s) => s.name === params.name);
    if (!source) return notFound();
    const imap = source.config.input === "imap" ? { imap: mockWebhookFolders[source.name] ?? [] } : {};
    return HttpResponse.json({ source, status: mockWebhookStatus[source.name], ...imap });
  }),

  http.put(`${ADMIN_BASE}/webhooks/sources/:name`, async ({ params, request }) => {
    const i = sources.findIndex((s) => s.name === params.name);
    if (i < 0) return notFound();
    const body = (await request.json()) as WebhookSourceInput;
    const cur = sources[i]!;
    const next: WebhookSource = {
      ...cur,
      enabled: body.enabled ?? cur.enabled,
      auth: { ...body.auth, secret: undefined, secret_set: true } as WebhookSource["auth"],
      config: { ...body.config, persona: cur.config.persona },
      updated_at: new Date().toISOString(),
    };
    sources[i] = next;
    return HttpResponse.json(next);
  }),

  http.post(`${ADMIN_BASE}/webhooks/sources/:name/sync-partitions`, ({ params }) => {
    if (!sources.some((s) => s.name === params.name)) return notFound();
    return new HttpResponse(null, { status: 204 });
  }),

  http.post(`${ADMIN_BASE}/webhooks/sources/:name/reread`, async ({ params, request }) => {
    const src = sources.find((s) => s.name === params.name);
    if (!src) return notFound();
    const body = (await request.json()) as { folder: string; since: string };
    if (src.config.input !== "imap" || !(src.config.imap?.folders ?? []).includes(body.folder)) {
      return HttpResponse.json(
        { type: "about:blank", title: "Bad Request", status: 400, detail: "folder is one of the folders the source reads" },
        { status: 400 },
      );
    }
    const now = new Date().toISOString();
    return HttpResponse.json(
      {
        source: src.name,
        folder: body.folder,
        since: body.since.slice(0, 10),
        started_by: "admin@example.com",
        started_at: now,
        state: "waiting",
        updated_at: now,
        read: 0,
        counts: { filed: 0, already_filed: 0, not_allowed: 0, unauthenticated: 0, unreadable: 0 },
        limited: false,
      },
      { status: 202 },
    );
  }),

  http.delete(`${ADMIN_BASE}/webhooks/sources/:name`, ({ params }) => {
    const i = sources.findIndex((s) => s.name === params.name);
    if (i < 0) return notFound();
    sources.splice(i, 1);
    return new HttpResponse(null, { status: 204 });
  }),

  // The mailbox sources the signed-in person sets the password for (#3129).
  http.get(`/api/v1/portal/mailbox-passwords`, () => HttpResponse.json({ cards: mailboxCards })),

  http.put(`/api/v1/portal/mailbox-passwords/:name`, async ({ params, request }) => {
    const card = mailboxCards.find((c) => c.source === params.name);
    if (!card) {
      return HttpResponse.json(
        { detail: `You are no longer the person who sets the password for ${String(params.name)}. Ask an administrator.` },
        { status: 403 },
      );
    }
    const body = (await request.json()) as { password?: string };
    if (!body.password) return HttpResponse.json({ detail: "a password is required" }, { status: 400 });
    Object.assign(card, { set: true, set_by: "admin@example.com", set_at: new Date().toISOString() });
    return HttpResponse.json(card);
  }),
];

/** mailboxCards is the one mailbox source the mock signed-in person sets the password for. */
const mailboxCards: MailboxPasswordCard[] = [
  { source: "team-inbox", username: "inbox@example.com", host: "imap.example.com", enabled: false, set: false },
];
