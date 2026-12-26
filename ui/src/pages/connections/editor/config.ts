import type { Config } from "@/api/admin/hooks/connectionEditor";
import { HIDDEN } from "../settingNames";

// The settings of a connection as the editor holds them: the same keys and
// values that are saved. A setting the editor does not know stays as it is.

export const textOf = (config: Config, key: string): string => {
  const value = config[key];
  return typeof value === "string" ? value : typeof value === "number" ? String(value) : "";
};

const isEmpty = (value: unknown) => value === undefined || value === null || value === "";

/** The settings with some of them changed. An empty one is left out. */
export function withValues(config: Config, part: Config): Config {
  return Object.fromEntries(Object.entries({ ...config, ...part }).filter(([, v]) => !isEmpty(v)));
}

export const without = (config: Config, keys: readonly string[]): Config => Object.fromEntries(Object.entries(config).filter(([k]) => !keys.includes(k)));

const UNITS: Record<string, number> = { ms: 0.001, s: 1, m: 60, h: 3600 };

/** "1h30m", "30s" or a number of seconds. */
export function secondsOf(value: unknown): number | null {
  if (typeof value === "number") return value;
  if (typeof value !== "string" || value.trim() === "") return null;
  if (/^\d+(\.\d+)?$/.test(value.trim())) return Number(value);
  const parts = value.match(/\d+(?:\.\d+)?(?:ms|s|m|h)/g);
  if (!parts || parts.join("") !== value.trim()) return null;
  return parts.reduce((sum, p) => sum + Number.parseFloat(p) * (UNITS[p.replace(/[\d.]+/, "")] ?? 0), 0);
}

export const lengthOf = (seconds: number | null): string | undefined => (seconds === null ? undefined : `${seconds}s`);

/** The settings in one order, so that two of them can be compared. */
export function asText(value: unknown): string {
  return JSON.stringify(value, (_, v: unknown) =>
    v && typeof v === "object" && !Array.isArray(v) ? Object.fromEntries(Object.entries(v).sort(([a], [b]) => (a < b ? -1 : 1))) : v);
}

/** A secret by its place in the settings: "password", or "static_headers.X-Key" for one of several. */
export function secretAt(config: Config, path: string): string {
  const [key = "", ...rest] = path.split(".");
  if (rest.length === 0) return textOf(config, key);
  const several = config[key];
  return several && typeof several === "object" ? textOf(several as Config, rest.join(".")) : "";
}

export function withSecret(config: Config, path: string, value: string | undefined): Config {
  const [key = "", ...rest] = path.split(".");
  if (rest.length === 0) return withValues(config, { [key]: value });
  // An empty one keeps its name: it is a header whose value is still missing.
  return { ...config, [key]: { ...(config[key] as Config | undefined), [rest.join(".")]: value ?? "" } };
}

export const isKept = (config: Config, path: string): boolean => secretAt(config, path) === HIDDEN;

const NAMED = /\{\{secret:([\w.-]+)\}\}/g;

/** The stored secrets that the settings name, wherever they stand. */
export function secretsNamed(config: Config): string[] {
  const found = [...JSON.stringify(config).matchAll(NAMED)].map((m) => m[1] ?? "");
  const google = textOf(config, "google_service_account_secret");
  return [...new Set(google ? [...found, google] : found)];
}

export const refTo = (name: string): string => `{{secret:${name}}}`;
export type Headers = Record<string, string>;
