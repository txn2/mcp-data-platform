import { http, HttpResponse } from "msw";

import type { AlikeName, AttributeInput, GroupInput } from "@/api/admin/hooks/attributeGroups";
import type { ChannelInput } from "@/api/admin/hooks/channels";
import type { IntegrationChoice } from "@/api/admin/hooks/integrations";
import type { AttributeDefinition, AttributeGroup } from "@/api/portal/hooks/attributes";
import type { BotCheckInput } from "@/api/admin/types";
import { definition, deleteGroup, groups, moveOption, refOf } from "../data/attributeStore";
import { attributeGroups, botCheckList, botChecks, candidates, changed, channels, checkView, codeOf, integrationList, newCheck, routing, versionOf } from "../data/settingsLists";
import { hoursAgo, mockSays } from "../data/settingsStore";

// The entries of the sections of Settings that are lists: channels (#3505),
// attributes (#3519), bot checks (#3521) and integrations (#3522).

const ADMIN = "/api/v1/admin";
const refused = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });

/** The refusal of a save that was based on something older, or nothing. */
function older(request: Request, list: string, key: string, exists: boolean) {
  const sent = request.headers.get("If-Match")?.replace(/"/g, "");
  if (sent === undefined || (sent === (exists ? versionOf(list, key) : "0") && !mockSays("clash"))) return undefined;
  return refused(409, "Somebody changed this since you opened it.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "lisa.chang@example.com", changed_at: hoursAgo(0.05) });
}

const nameOf = (params: Record<string, string | readonly string[] | undefined>, key: string) => String(params[key]);

const channelHandlers = [
  http.get(`${ADMIN}/notification-channels`, () => HttpResponse.json({ channels, kinds: ["slack", "mattermost", "webhook", "email"] })),
  http.put(`${ADMIN}/notification-channels/:name`, async ({ params, request }) => {
    const name = nameOf(params, "name");
    const at = channels.findIndex((c) => c.name === name);
    const no = older(request, "channels", name, at >= 0);
    if (no) return no;
    const saved = { name, ...((await request.json()) as ChannelInput), updated_at: new Date().toISOString() };
    if (at < 0) channels.push(saved);
    else channels[at] = saved;
    changed("channels", name);
    return HttpResponse.json(saved);
  }),
  http.delete(`${ADMIN}/notification-channels/:name`, ({ params }) => {
    channels.splice(channels.findIndex((c) => c.name === params.name), 1);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${ADMIN}/notification-channels/:name/test`, ({ params }) => HttpResponse.json(params.name === "store-ops" ? { delivered: false, detail: "upstream answered HTTP 200: not_in_channel" } : { delivered: true })),
  http.get(`${ADMIN}/settings/channels/chats`, ({ request }) =>
    new URL(request.url).searchParams.get("connection") === "calendar"
      ? refused(503, "The service did not respond.")
      : HttpResponse.json({ chats: [{ id: "C1", name: "store-ops" }, { id: "C2", name: "ops-alerts" }, { id: "C3", name: "management", private: true }] }),
  ),
];

const plain = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, "");
const looksLike = (a: string, b: string) => plain(a).includes(plain(b)) || plain(b).includes(plain(a));
const slug = (label: string) => label.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
const alike = (names: AlikeName[]) => refused(409, "names in use look like this one", { names });
const groupOf = (key: unknown) => groups.find((g) => g.key === String(key));

const likeGroups = (label: string, own?: string): AlikeName[] => attributeGroups().filter((g) => g.key !== own && looksLike(g.label, label)).map((g) => ({ group: g.label, uses: Object.values(g.uses ?? {}).reduce((a, b) => a + b, 0) }));
const likeAttributes = (label: string, own?: string): AlikeName[] =>
  attributeGroups().flatMap((g) => g.attributes.filter((a) => refOf(g.key, a.key) !== own && looksLike(a.label, label)).map((a) => ({ group: g.label, attribute: a.label, type: a.type, uses: a.uses ?? 0 })));

/** Puts a list in the order its keys were dragged to. */
function inOrder<T extends { key: string }>(list: T[], keys: string[]) {
  list.sort((a, b) => keys.indexOf(a.key) - keys.indexOf(b.key));
}

function made({ new: _new, merge: _merge, options, ...rest }: AttributeInput, now?: AttributeDefinition): AttributeDefinition {
  const key = now?.key ?? slug(rest.label);
  return {
    ...rest,
    id: now?.id ?? `atr_${key}`,
    key,
    ...(rest.type === "choice" ? { options: options.map((o) => ({ id: `opt_${o.key ?? slug(o.label)}`, key: o.key ?? slug(o.label), label: o.label, aliases: o.aliases, retired: o.retired })) } : {}),
  };
}

const ONE = `${ADMIN}/attribute-groups/:group`;

const attributeHandlers = [
  http.get(`${ADMIN}/attribute-groups`, () => HttpResponse.json({ groups: attributeGroups() })),
  http.post(`${ADMIN}/attribute-groups`, async ({ request }) => {
    const { new: sure, ...input } = (await request.json()) as GroupInput;
    const names = likeGroups(input.label);
    if (names.length > 0 && !sure) return alike(names);
    const g: AttributeGroup = { id: `agr_${slug(input.label)}`, key: slug(input.label), ...input, attributes: [] };
    groups.push(g);
    return HttpResponse.json(g, { status: 201 });
  }),
  http.put(`${ADMIN}/attribute-groups-order`, async ({ request }) => {
    inOrder(groups, ((await request.json()) as { keys: string[] }).keys);
    return HttpResponse.json({ groups: attributeGroups() });
  }),
  http.put(ONE, async ({ params, request }) => {
    const g = groupOf(params.group);
    if (!g) return refused(404, "There is no such group.");
    const { new: sure, ...input } = (await request.clone().json()) as GroupInput;
    const no = older(request, "attributes", g.key, true);
    if (no) return no;
    const names = input.label === g.label ? [] : likeGroups(input.label, g.key);
    if (names.length > 0 && !sure) return alike(names);
    changed("attributes", g.key);
    return HttpResponse.json(Object.assign(g, input));
  }),
  http.delete(ONE, ({ params }) => {
    const g = groupOf(params.group);
    if (!g) return refused(404, "There is no such group.");
    const no = deleteGroup(g);
    return no ? refused(409, no) : HttpResponse.json({ groups: attributeGroups() });
  }),
  http.put(`${ONE}/attribute-order`, async ({ params, request }) => {
    inOrder(groupOf(params.group)?.attributes ?? [], ((await request.json()) as { keys: string[] }).keys);
    return HttpResponse.json({ groups: attributeGroups() });
  }),
  http.post(`${ONE}/attributes`, async ({ params, request }) => {
    const input = (await request.json()) as AttributeInput;
    const names = likeAttributes(input.label);
    if (names.length > 0 && !input.new) return alike(names);
    const a = made(input);
    groupOf(params.group)?.attributes.push(a);
    changed("attributes", String(params.group));
    return HttpResponse.json(a, { status: 201 });
  }),
  http.put(`${ONE}/attributes/:attribute`, async ({ params, request }) => {
    const g = groupOf(params.group);
    const now = g?.attributes.find((a) => a.key === params.attribute);
    if (!g || !now) return refused(404, "There is no such attribute.");
    const no = older(request, "attributes", g.key, true);
    if (no) return no;
    const input = (await request.json()) as AttributeInput;
    const ref = refOf(g.key, now.key);
    const names = input.label === now.label ? [] : likeAttributes(input.label, ref);
    if (names.length > 0 && !input.new) return alike(names);
    g.attributes[g.attributes.indexOf(now)] = made(input, now);
    for (const m of input.merge ?? []) {
      const into = definition(ref)?.attribute.options?.find((o) => o.key === m.into);
      if (into) moveOption(ref, m.from, into);
    }
    changed("attributes", g.key);
    return HttpResponse.json(definition(ref)!.attribute);
  }),
];

const CHECKS = "bot-checks";

const botCheckHandlers = [
  http.get(`${ADMIN}/bot-checks`, () => HttpResponse.json(botCheckList())),
  http.put(`${ADMIN}/bot-checks/:name`, async ({ params, request }) => {
    const name = nameOf(params, "name");
    const now = botChecks.find((c) => c.name === name);
    const no = older(request, CHECKS, name, now !== undefined);
    if (no) return no;
    const saved = { ...(now ?? newCheck(name)), ...((await request.json()) as BotCheckInput) };
    if (now) Object.assign(now, saved);
    else botChecks.push(saved);
    changed(CHECKS, name);
    return HttpResponse.json(checkView(saved));
  }),
  http.delete(`${ADMIN}/bot-checks/:name`, ({ params }) => {
    const at = botChecks.findIndex((c) => c.name === params.name);
    if (at < 0) return refused(404, "There is no such bot check.");
    if (checkView(botChecks[at]!).used_by.length > 0) return refused(409, "Forms use this bot check. Give them another one first.");
    botChecks.splice(at, 1);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${ADMIN}/settings/bot-checks/try`, async ({ request }) => {
    const { provider } = (await request.json()) as { provider: string };
    if (provider === "pow") return HttpResponse.json({ challenge: { token: "a-puzzle-for-this-browser", difficulty: 8 }, says: "Your browser solves the same challenge as the browser of a visitor. Slow phones can take longer than your device.", answered: [] });
    return HttpResponse.json(mockSays("wrongkey") ? { secret_works: false, says: "The provider rejected the secret key. Check that it is correct.", answered: ["invalid-input-secret"] } : { secret_works: true, says: "The secret key is valid. The site key was not tested because the provider checks it only when the check is shown in a browser.", answered: [] });
  }),
];

const integrationHandlers = [
  http.get(`${ADMIN}/integrations`, () => HttpResponse.json(integrationList())),
  http.get(`${ADMIN}/integrations/:operation/scripts`, ({ request }) => {
    const text = plain(new URL(request.url).searchParams.get("search") ?? "");
    if (mockSays("noautomation")) return HttpResponse.json({ scripts: [], not_fitting: candidates.not_fitting });
    return HttpResponse.json({ scripts: candidates.scripts.filter((s) => plain(s.name).includes(text)), not_fitting: candidates.not_fitting?.filter((s) => plain(s.name).includes(text)) });
  }),
  http.put(`${ADMIN}/integrations/:operation`, async ({ request }) => {
    const no = older(request, "integrations", routing.operation, routing.binding !== undefined && !mockSays("free"));
    if (no) return no;
    const { script_id, interval_seconds, approve, version } = (await request.json()) as IntegrationChoice;
    const chosen = candidates.scripts.find((s) => s.id === script_id);
    if (chosen && approve && mockSays("newer") && version === chosen.version) {
      const latest = chosen.version + 1;
      return refused(409, `${chosen.name} has version ${latest} now, and version ${version} was approved. Read version ${latest} first. Nothing was approved or changed.`, {
        type: "urn:mcp-data-platform:problem:newer-version", version, latest_version: latest, changed_by: "kevin.wilson@example.com", changed_at: hoursAgo(0.05),
      });
    }
    routing.binding = { ...routing.binding, operation: routing.operation, script_id, interval_seconds, current_run_id: "run-901" };
    Object.assign(routing, { script_name: chosen?.name, running_version: chosen?.version });
    changed("integrations", routing.operation);
    return HttpResponse.json(routing.binding);
  }),
  http.get(`${ADMIN}/scripts/:id/versions/:version`, ({ params }) => HttpResponse.json(codeOf(String(params.id), Number(params.version)))),
  http.delete(`${ADMIN}/integrations/:operation`, () => {
    delete routing.binding;
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${ADMIN}/integrations/:operation/retry`, () => {
    if (routing.binding) routing.binding.current_run_id = "run-901";
    return HttpResponse.json({}, { status: 202 });
  }),
];

export const settingsListHandlers = [...channelHandlers, ...attributeHandlers, ...botCheckHandlers, ...integrationHandlers];
