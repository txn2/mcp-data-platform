import type { AnswerPlace, Config } from "@/api/admin/hooks/connectionEditor";
import { HIDDEN } from "../../settingNames";
import { SET_AT_EACH_REQUEST, wrongHeader } from "./checks";

// Signing in for a session: what is sent, where the token is in the answer, and
// what comes along with it (#3471).

export const wrongPlace = (source: string): string => (/^(body|header):\S+/.test(source.trim()) ? "" : "Enter a value that starts with body: or header:, such as body:credentials.token.");

export const wrongSignIn = (address: string): string =>
  /^(https?:\/\/\S+|(?![a-z][a-z0-9+.-]*:)\S+)$/i.test(address.trim()) ? "" : "Enter a full URL or a path, such as /auth/signin.";

export const FORMS = [["", "JSON"], ["application/x-www-form-urlencoded", "Form"], ["application/xml", "XML"]] as const;

const MARK = "{{secret}}";

function isJson(text: string): boolean {
  try {
    JSON.parse(text.split(MARK).join("x"));
    return true;
  } catch {
    return false;
  }
}

export function wrongBody(text: string, form: string): string {
  if (!text.includes(MARK)) return "{{secret}} is missing, so the secret would not be sent.";
  return !form && !isJson(text) ? "This is not valid JSON. Put {{secret}} between quotation marks, as the value of a field." : "";
}

/** The text with the place of the secret put in: into an empty value of JSON, or where the cursor is. */
export function withMark(text: string, at: number, form: string): string {
  if (text.includes(MARK)) return text;
  if (!form && !text.trim()) return `{"password": "${MARK}"}`;
  if (!form && /:\s*""/.test(text)) return text.replace(/:\s*""/, `: "${MARK}"`);
  return text.slice(0, at) + MARK + text.slice(at);
}

export function wrongTokenHeader(name: string): string {
  return wrongHeader(name) || (SET_AT_EACH_REQUEST.test(name.trim()) ? `${name.trim()} is set automatically. Enter another header.` : "");
}

/** What stands in a line in the place of a value that is stored: it is kept while it stands there. */
export const STORED = "(stored, hidden)";

/** "Accept: application/json" in each line, as names and values. */
export const headersOf = (lines: string): Config | undefined => {
  const pairs = lines.split("\n").map((l) => /^([\w-]+):\s*(\S.*)$/.exec(l.trim())).filter((m) => m !== null).map((m) => [m[1], m[2] === STORED ? HIDDEN : m[2]]);
  return pairs.length ? (Object.fromEntries(pairs) as Config) : undefined;
};
export const linesOf = (headers: unknown): string => Object.entries((headers ?? {}) as Config).map(([k, v]) => `${k}: ${v === HIDDEN ? STORED : String(v)}`).join("\n");
export const wrongHeaderLines = (lines: string): string =>
  lines.split("\n").every((l) => !l.trim() || /^[\w-]+:\s*\S/.test(l.trim())) ? "" : "Enter one header per line: a name, a colon and a value.";

export const statusesOf = (text: string): number[] => text.split(/[\s,]+/).filter(Boolean).map(Number);
export const wrongStatuses = (text: string): string => (text.split(/[\s,]+/).filter(Boolean).every((n) => /^[45]\d\d$/.test(n)) ? "" : "Each status code must be between 400 and 599.");

/** The places a token can be in, the likely ones first. A number or a short word is no token. */
export function likelyPlaces(places: AnswerPlace[]): AnswerPlace[] {
  const weight = (p: AnswerPlace) => (/(token|session|jwt|ticket)/i.test(p.source) ? 2 : 0) + ((p.length ?? 0) >= 16 ? 1 : 0);
  return places.filter((p) => p.kind === "text").sort((a, b) => weight(b) - weight(a));
}
