import type { Access } from "@/api/automations/endpoints";
import type { HandlerSettings, HandlersOf, OfHandler } from "@/api/automations/of";
import { EVERYONE, slugOf } from "../../endpoints/endpointWords";
import { originOf } from "./addressRules";

// What the form of an endpoint, or of a form that people fill in, holds (#3411).

export const MB = 1024 * 1024;
export const GB = 1024 * MB;

export interface AddressDraft {
  name: string;
  answers: "api" | "page";
  methods: string[];
  access: Access;
  /** Of people who are signed in: everyone, or only some. */
  who: "all" | "some";
  callers: string[];
  audiences: string[];
  check: string;
  checked: "all" | "some";
  checkedMethods: string[];
  /** Where the answers of a form are kept. */
  connection: string | null;
  readers: string[];
  websites: string[];
  cdns: string[];
  frames: string[];
  connects: string[];
  forms: string[];
  path: string;
  seconds: number | null;
  body: number | null;
  memory: number | null;
  perMinute: number | null;
  perCaller: number | null;
  perAddress: number | null;
}

const START: AddressDraft = {
  name: "", answers: "api", methods: ["GET"], access: "authenticated", who: "all", callers: [], audiences: [], check: "", checked: "all", checkedMethods: [],
  connection: null, readers: [], websites: [], cdns: [], frames: [], connects: [], forms: [], path: "",
  seconds: 10, body: MB, memory: 64 * MB, perMinute: 600, perCaller: 120, perAddress: null,
};

const newDraft = (form: boolean, { endpoint }: HandlersOf): AddressDraft => {
  const [only, ...more] = endpoint?.form_connections ?? [];
  return { ...START, methods: form ? ["GET", "POST"] : ["GET"], connection: endpoint?.form?.connection ?? (more.length ? null : (only ?? null)) };
};

const listOf = (list?: string[]) => list ?? [];

const whoOf = ({ callers = [] }: OfHandler): Pick<AddressDraft, "who" | "callers"> => (callers.includes(EVERYONE) ? { who: "all", callers: [] } : { who: "some", callers });

const limitsOf = (h: OfHandler): Partial<AddressDraft> => ({
  seconds: h.timeout_seconds ?? START.seconds, body: h.max_body_bytes ?? START.body, memory: h.max_memory_bytes ?? START.memory,
  perMinute: h.rate_limit ?? START.perMinute, perCaller: h.caller_rate_limit ?? START.perCaller, perAddress: h.ip_rate_limit || null,
});

const checkOf = (h: OfHandler): Partial<AddressDraft> => ({ check: h.bot_check ?? "", checked: h.checked_methods?.length ? "some" : "all", checkedMethods: listOf(h.checked_methods) });

const pageOf = (h: OfHandler): Partial<AddressDraft> => ({
  answers: h.response_mode === "page" ? "page" : "api", websites: listOf(h.allowed_origins),
  cdns: listOf(h.page_cdns), frames: listOf(h.page_frame_origins), connects: listOf(h.page_connect_origins), forms: listOf(h.page_form_origins),
});

export function startOf(form: boolean, of: HandlersOf, h?: OfHandler): AddressDraft {
  if (!h) return newDraft(form, of);
  return {
    ...START, name: h.endpoint ?? "", methods: h.methods ?? START.methods, path: h.path ?? "", access: (h.auth_mode as Access | undefined) ?? START.access,
    audiences: listOf(h.token_audiences), connection: h.form?.connection ?? null, readers: listOf(h.decrypt_personas),
    ...whoOf(h), ...checkOf(h), ...pageOf(h), ...limitsOf(h),
  };
}

const accessOf = (d: AddressDraft, form: boolean): HandlerSettings => ({
  auth_mode: d.access,
  ...(d.access === "authenticated" && { callers: d.who === "all" ? [EVERYONE] : d.callers }),
  ...(d.access === "application" && { token_audiences: d.audiences }),
  ...(d.access === "bot_check" && { bot_check: d.check, ...(!form && { checked_methods: d.checked === "some" ? d.checkedMethods : [] }) }),
});

const origins = (list: string[]) => [...new Set(list.map(originOf))];

const pageSettings = (d: AddressDraft): HandlerSettings => ({
  response_mode: d.answers, methods: d.methods, path: d.path.replace(/\/$/, ""),
  ...(d.answers === "page" && { page_cdns: origins(d.cdns), page_frame_origins: origins(d.frames), page_connect_origins: origins(d.connects), page_form_origins: origins(d.forms) }),
});

/** Nobody is asked for the limit of one caller where there are none, and it cannot be over the one for all. */
function limitSettings(d: AddressDraft): HandlerSettings {
  const most = d.perMinute ?? START.perMinute!;
  return {
    timeout_seconds: d.seconds ?? undefined, max_body_bytes: d.body ?? undefined, max_memory_bytes: d.memory ?? undefined,
    rate_limit: most, caller_rate_limit: Math.min(d.perCaller ?? most, most), ip_rate_limit: d.perAddress ?? 0,
  };
}

const formSettings = (d: AddressDraft, isNew: boolean, encrypts: boolean): HandlerSettings => ({
  ...(isNew && d.connection && { connection: d.connection }),
  ...(encrypts && { decrypt_personas: d.readers }),
});

/** What a save sends. */
export const settingsOf = (d: AddressDraft, form: boolean, isNew: boolean, encrypts: boolean): HandlerSettings => ({
  endpoint: slugOf(d.name),
  ...accessOf(d, form),
  allowed_origins: origins(d.websites),
  ...(form ? formSettings(d, isNew, encrypts) : pageSettings(d)),
  ...limitSettings(d),
});

const callerFits = (d: AddressDraft) => d.access !== "authenticated" || (d.perCaller ?? 0) <= (d.perMinute ?? 0);
const canBeOpened = (d: AddressDraft) => d.answers === "api" || d.methods.includes("GET");

/** Whether nothing is wrong that a field says and does not hold back by itself. */
export function isReady(d: AddressDraft, form: boolean, isNew: boolean): boolean {
  const kept = !form || !isNew || d.connection !== null;
  return slugOf(d.name) !== "" && kept && (form || canBeOpened(d)) && callerFits(d) && (d.perAddress ?? 0) <= (d.perMinute ?? 0);
}
