import type { Secret, SecretInput, SecretKind } from "@/api/admin/types";
import { sortNames } from "@/lib/sortByName";

// The Secrets editor's form (#2051): what the person typed, the checks the
// server would refuse it for, and the body a save sends. The rules mirror
// internal/secretstore.Validate so a refusal is shown before the round trip.

export interface SecretForm {
  name: string;
  description: string;
  /** kind is a value, or an authenticator seed whose codes are sent (#2065). */
  kind: SecretKind;
  /** value is empty on an edit that keeps the stored value. */
  value: string;
  /** later creates the secret without its value, to be entered on its page (#3199). */
  later: boolean;
  connections: string[];
  personas: string[];
}

export const NAME_PATTERN = /^[a-z0-9][a-z0-9_.-]{0,62}$/;

/** PlatformUse is a use of a secret that is not a connection: the platform
 * reads the secret itself, and a secret is scoped to it by listing the use's
 * reserved name in allow_connections (#2388). */
export interface PlatformUse {
  name: string;
  label: string;
  /** noPersonas is a use the platform refuses a secret naming personas for. */
  noPersonas: boolean;
}

/** PLATFORM_USES are the reserved uses: internal/botcheck.SecretUse and
 * internal/scripttoken.SecretUse. */
export const PLATFORM_USES: PlatformUse[] = [
  { name: "bot_check", label: "Bot checks: a Turnstile or hCaptcha secret key", noPersonas: true },
  { name: "script_token", label: "Script tokens: the key platform.mint_token signs with", noPersonas: false },
];

/** isPlatformUse reports whether a name in allow_connections is a reserved use. */
export function isPlatformUse(name: string): boolean {
  return PLATFORM_USES.some((u) => u.name === name);
}

/** forbidsPersonas reports whether a chosen use refuses personas. */
export function forbidsPersonas(connections: string[]): boolean {
  return PLATFORM_USES.some((u) => u.noPersonas && connections.includes(u.name));
}

export const MIN_VALUE_LENGTH = 6;

/** SEED_EXAMPLE is the shape a seed is typed in. */
export const SEED_EXAMPLE = "otpauth://totp/Vendor:ops@example.com?secret=...";

export const EMPTY_FORM: SecretForm = {
  name: "",
  description: "",
  kind: "value",
  value: "",
  later: false,
  connections: [],
  personas: [],
};

export function fromSecret(s: Secret): SecretForm {
  return {
    name: s.name,
    description: s.description,
    kind: s.kind ?? "value",
    value: "",
    later: false,
    connections: [...s.allow_connections],
    personas: [...s.allow_personas],
  };
}

/** placeholder is how a request references the secret: its value, or the
 * current code of an authenticator seed. */
export function placeholder(name: string, kind: SecretKind = "value"): string {
  return kind === "totp" ? `{{totp:${name}}}` : `{{secret:${name}}}`;
}

/** problems lists what the server would refuse the form for. stored is the
 * kind of the value the secret holds now, when it is being edited and has one. */
export function problems(form: SecretForm, creating: boolean, stored?: SecretKind): string[] {
  const out: string[] = [];
  if (creating && !NAME_PATTERN.test(form.name)) {
    out.push(
      "The name is lower case letters, digits, '.', '_' and '-', starting with a letter or digit.",
    );
  }
  out.push(...valueProblems(form, creating, stored));
  if (form.connections.length === 0)
    out.push("Choose at least one connection or platform use for the secret.");
  if (forbidsPersonas(form.connections) && form.personas.length > 0)
    out.push("A secret bot checks use names no personas.");
  return out;
}

/** The refusal for a value or seed that is required and missing, by kind. */
const MISSING = {
  value: { create: "A new secret needs a value.", change: "Changing to a value needs the value." },
  totp: { create: "A new authenticator seed needs its seed.", change: "Changing to an authenticator seed needs the seed." },
} as const;

/** missingValue is what the form of a secret waiting for its value or seed says
 * when it is saved without one. */
export function missingValue(form: SecretForm): string[] {
  if (form.value !== "") return [];
  return [form.kind === "totp" ? "Enter the seed." : "Enter the value."];
}

/** valueProblems lists what is wrong with the value or seed typed. */
function valueProblems(form: SecretForm, creating: boolean, stored?: SecretKind): string[] {
  if (creating && form.later) return [];
  if (form.value === "") return noValue(form.kind, creating, stored);
  const short = form.kind === "value" && form.value.length < MIN_VALUE_LENGTH;
  return short ? [`The value must be at least ${MIN_VALUE_LENGTH} characters.`] : [];
}

/** noValue is the refusal of a form with no value or seed typed: a new secret
 * needs one, and so does one changing kind; any other keeps what is stored. */
function noValue(kind: SecretKind, creating: boolean, stored?: SecretKind): string[] {
  if (creating) return [MISSING[kind].create];
  return stored !== undefined && stored !== kind ? [MISSING[kind].change] : [];
}

/** toInput is the body a save sends; an empty value on an edit keeps what is stored. */
export function toInput(form: SecretForm): SecretInput {
  const body: SecretInput = {
    description: form.description.trim(),
    kind: form.kind,
    allow_connections: form.connections,
    allow_personas: form.personas,
  };
  if (form.later) body.waiting = true;
  else if (form.value !== "") body.value = form.value;
  return body;
}

/** toggled adds item to list, or removes it when it is there. */
export function toggled(list: string[], item: string): string[] {
  return list.includes(item)
    ? list.filter((x) => x !== item)
    : sortNames([...list, item]);
}

/** choices is the names to offer: the ones known, and any the secret already
 * names that are not among them (a connection since removed), so saving never
 * drops one silently. */
export function choices(known: string[], chosen: string[]): string[] {
  return sortNames(new Set([...known, ...chosen]));
}
