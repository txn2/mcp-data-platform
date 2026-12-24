import type { ResourceLimit, ResourceLimitName, ResourceSettings, ResourceSettingsResponse } from "@/api/admin/hooks";
import { formatBytes } from "@/lib/format";

// The limits of Admin > Settings > Resources as the page edits them (#3572):
// each a number in the unit its label names, empty where it is not set here.

const MIB = 2 ** 20;
const GIB = 2 ** 30;

export interface LimitField {
  name: ResourceLimitName;
  label: string;
  /** Bytes in one of the field's unit; 1 for a number of files. */
  unit: number;
  help: string;
}

export interface LimitGroup {
  title: string;
  fields: LimitField[];
}

export const LIMIT_GROUPS: LimitGroup[] = [
  {
    title: "Uploads",
    fields: [
      {
        name: "max_upload_bytes",
        label: "Largest upload (MB)",
        unit: MIB,
        help: "The largest file the portal, an upload link, a form, an export or a mailbox attachment can store. A link already issued keeps its size.",
      },
    ],
  },
  {
    title: "Archives and buckets",
    fields: [
      { name: "extract_max_members", label: "Most files in an archive", unit: 1, help: "An archive or bucket folder with more files is not extracted." },
      { name: "extract_max_member_bytes", label: "Largest extracted file (GB)", unit: GIB, help: "The largest one file may be once extracted." },
      { name: "extract_max_total_bytes", label: "Extracted files in total (GB)", unit: GIB, help: "The most the files of one archive or bucket folder may add up to." },
    ],
  },
  {
    title: "Downloads",
    fields: [
      {
        name: "zip_max_bytes",
        label: "Largest folder zip (GB)",
        unit: GIB,
        help: "A folder's Download or Copy link is refused past this size. The zip is streamed, so its size does not use server memory.",
      },
    ],
  },
];

const FIELDS = LIMIT_GROUPS.flatMap((g) => g.fields);

export type LimitDraft = Record<ResourceLimitName, string>;

/** shown is a saved limit in its field's unit, "" where it is not set here. */
function shown(value: number, unit: number): string {
  return value > 0 ? String(parseFloat((value / unit).toPrecision(6))) : "";
}

/** draftOf is the saved limits as the page edits them. */
export function draftOf(data: ResourceSettings | undefined): LimitDraft | undefined {
  if (!data) return undefined;
  return Object.fromEntries(FIELDS.map((f) => [f.name, shown(data[f.name], f.unit)])) as LimitDraft;
}

/** words is a value of the limit as a person reads it. */
export function words(field: LimitField, value: number): string {
  return field.unit === 1 ? value.toLocaleString("en-US") : formatBytes(value);
}

/** valueOf is a typed limit in the unit it is saved in; empty clears it. */
function valueOf(field: LimitField, typed: string): number {
  return typed.trim() === "" ? 0 : Math.round(Number(typed) * field.unit);
}

/** limitError is why a typed limit cannot be saved, or null. */
export function limitError(field: LimitField, limit: ResourceLimit, typed: string): string | null {
  if (typed.trim() === "") return null;
  const value = valueOf(field, typed);
  const whole = field.unit !== 1 || Number.isInteger(Number(typed));
  if (whole && value >= limit.min && value <= limit.max) return null;
  return `From ${words(field, limit.min)} to ${words(field, limit.max)}.`;
}

/** changesOf is the limits whose typed value differs from the saved one. */
export function changesOf(draft: LimitDraft, saved: LimitDraft): Partial<ResourceSettings> {
  const changed = FIELDS.filter((f) => draft[f.name] !== saved[f.name]);
  return Object.fromEntries(changed.map((f) => [f.name, valueOf(f, draft[f.name])]));
}

/** draftValid is a draft every limit of which can be saved. */
export function draftValid(draft: LimitDraft | undefined, data: ResourceSettingsResponse | undefined): boolean {
  if (!draft || !data) return false;
  return FIELDS.every((f) => limitError(f, data.limits[f.name], draft[f.name]) === null);
}

/** unsetWords is what applies where the limit is not set here. */
function unsetWords(field: LimitField, limit: ResourceLimit): string {
  const value = words(field, limit.unset_value);
  return limit.unset_source === "config" ? `the configuration file's ${value}` : `the default, ${value}`;
}

/** sourceWords says which value applies now and where it comes from. */
export function sourceWords(field: LimitField, limit: ResourceLimit): string {
  const now = words(field, limit.value);
  if (limit.source === "settings") return `In force: ${now}, set here. If cleared: ${unsetWords(field, limit)}.`;
  if (limit.source === "config") return `In force: ${now}, from the configuration file (${limit.config_key}).`;
  return `In force: ${now}, the default.`;
}
