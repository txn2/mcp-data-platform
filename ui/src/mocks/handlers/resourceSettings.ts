import { http, HttpResponse } from "msw";
import type { ResourceLimit, ResourceLimitName, ResourceSettings, ResourceSettingsResponse } from "@/api/admin/hooks";

// Admin > Settings > Resources (#3153, #3572). The largest upload is set by the
// mock configuration file, the files in an archive are saved here, and the
// rest are the defaults, so the page shows each place a limit comes from.

const PATH = "/api/v1/admin/settings/resources";
const MIB = 2 ** 20;
const GIB = 2 ** 30;

type Terms = Pick<ResourceLimit, "unset_value" | "unset_source" | "min" | "max" | "config_key">;

const TERMS: Record<ResourceLimitName, Terms> = {
  zip_max_bytes: { unset_value: 10 * GIB, unset_source: "default", min: MIB, max: 1024 * GIB },
  max_upload_bytes: { unset_value: GIB, unset_source: "config", min: MIB, max: 50 * GIB, config_key: "resources.managed.max_upload_bytes" },
  extract_max_members: { unset_value: 100_000, unset_source: "default", min: 1, max: 500_000, config_key: "resources.managed.extract.max_members" },
  extract_max_member_bytes: { unset_value: 2 * GIB, unset_source: "default", min: MIB, max: 50 * GIB, config_key: "resources.managed.extract.max_member_bytes" },
  extract_max_total_bytes: { unset_value: 4 * GIB, unset_source: "default", min: MIB, max: 1024 * GIB, config_key: "resources.managed.extract.max_total_bytes" },
};

const NAMES = Object.keys(TERMS) as ResourceLimitName[];

let settings: ResourceSettings = {
  zip_max_bytes: 0,
  max_upload_bytes: 0,
  extract_max_members: 20_000,
  extract_max_member_bytes: 0,
  extract_max_total_bytes: 0,
};
let saved: Pick<ResourceSettingsResponse, "updated_by" | "updated_at"> = {
  updated_by: "sarah.chen@example.com",
  updated_at: "2026-12-21T16:20:00Z",
};

function limitOf(name: ResourceLimitName): ResourceLimit {
  const t = TERMS[name];
  return settings[name] > 0 ? { ...t, value: settings[name], source: "settings" } : { ...t, value: t.unset_value, source: t.unset_source };
}

/** The largest upload in force, which /me tells the upload dialogs. */
export function mockUploadLimit(): number {
  return limitOf("max_upload_bytes").value;
}

function answer(): ResourceSettingsResponse {
  return {
    ...settings,
    ...saved,
    default_zip_max_bytes: 10 * GIB,
    limits: Object.fromEntries(NAMES.map((n) => [n, limitOf(n)])) as ResourceSettingsResponse["limits"],
  };
}

export const resourceSettingsHandlers = [
  http.get(PATH, () => HttpResponse.json(answer())),
  http.put(PATH, async ({ request }) => {
    const body = (await request.json()) as Partial<ResourceSettings>;
    const bad = NAMES.find((n) => {
      const v = body[n];
      return v !== undefined && v !== 0 && (v < TERMS[n].min || v > TERMS[n].max);
    });
    if (bad) return HttpResponse.json({ detail: `${bad} is out of range` }, { status: 400 });
    settings = { ...settings, ...body };
    saved = { updated_by: "sarah.chen@example.com", updated_at: new Date().toISOString() };
    return HttpResponse.json(answer());
  }),
];
