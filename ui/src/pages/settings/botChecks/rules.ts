import type { BotCheck, BotCheckInput, BotCheckProvider } from "@/api/admin/types";
import { plural } from "@/lib/values";
import { MINUTE } from "../section/say";

// Bot checks (#3521): how hard one is, in words and in waiting time.

export const KINDS: Record<BotCheckProvider, { name: string; help: string }> = {
  pow: { name: "Proof of work", help: "Visitors see nothing. Before a form is sent, their browser solves a small calculation. This slows programs down, and does not stop them. Needs no account." },
  turnstile: { name: "Cloudflare Turnstile", help: "Visitors see a small box of Cloudflare. A program without a browser cannot send the form. Needs an account at Cloudflare." },
  hcaptcha: { name: "hCaptcha", help: "Visitors see a small box of hCaptcha. A program without a browser cannot send the form. Needs an account at hCaptcha." },
};

export const LEVELS = { easy: 14, normal: 16, hard: 19 };
export type LevelChoice = keyof typeof LEVELS | "own";
export const LEAST = 8;
export const MOST = 28;

/** What an ordinary computer tries in a second. */
const TRIES = 250_000;
export const secondsOf = (level: number) => 2 ** level / TRIES;
const NOTICED = 0.1;

export const sayLevel = (level: number) => ({ 14: "Easy", 16: "Normal", 19: "Hard" })[level] ?? `Level ${level}`;

function saySeconds(s: number): string {
  if (s < 0.4) return "about a quarter of a second";
  if (s < 0.8) return "about half a second";
  return `about ${s < 90 ? plural(Math.round(s), "second") : plural(Math.round(s / 60), "minute")}`;
}

/** "a visitor waits about 2 seconds" */
export const sayWait = (level: number, then = "") => (secondsOf(level) < NOTICED ? "a visitor notices no wait" : `a visitor ${then}waits ${saySeconds(secondsOf(level))}`);
export const waitSentence = (level: number | null, then = "") => (level !== null && level >= LEAST && level <= MOST ? `A${sayWait(level, then).slice(1)}.` : "");

export interface CheckForm {
  kind: BotCheckProvider;
  name: string;
  how: LevelChoice;
  level: number | null;
  rate: number | null;
  hardest: number | null;
  ttl: number | null;
  siteKey: string;
  /** A new secret is stored with the check, or one that is stored already is used. */
  keyFrom: "new" | "stored";
  stored: string | null;
  /** The secret key as it is typed. It goes to the store of secrets alone. */
  typed: string;
  secretName: string;
}

export const newCheck = (kind: BotCheckProvider): CheckForm => ({ kind, name: "", how: "normal", level: LEVELS.normal, rate: 30, hardest: 22, ttl: 5 * MINUTE, siteKey: "", keyFrom: "new", stored: null, typed: "", secretName: "" });

const howOf = (level: number): LevelChoice => (Object.keys(LEVELS) as (keyof typeof LEVELS)[]).find((k) => LEVELS[k] === level) ?? "own";

export const formOf = (c: BotCheck): CheckForm => ({
  ...newCheck(c.provider),
  name: c.name,
  how: howOf(c.difficulty),
  level: c.difficulty,
  rate: c.rate_threshold,
  hardest: c.max_difficulty,
  ttl: c.challenge_ttl_seconds,
  siteKey: c.site_key,
  keyFrom: c.secret_name ? "stored" : "new",
  stored: c.secret_name || null,
});

export const levelOf = (f: CheckForm): number | null => (f.how === "own" ? f.level : LEVELS[f.how]);

/** `secret` is the name of the stored secret, once it is there. */
export function inputOf(f: CheckForm, secret: string): BotCheckInput {
  const own = f.kind === "pow" ? { site_key: "", secret_name: "" } : { site_key: f.siteKey.trim(), secret_name: secret };
  return { provider: f.kind, ...own, difficulty: levelOf(f) ?? LEVELS.normal, max_difficulty: f.hardest ?? 22, rate_threshold: f.rate ?? 30, challenge_ttl_seconds: f.ttl ?? 5 * MINUTE };
}

/** A name as the server takes one: small letters, numbers, - and _. */
export const tidyName = (text: string) => text.trim().toLowerCase().replace(/[^a-z0-9_-]+/g, "-").replace(/^[-_]+/, "").slice(0, 63);

export function nameProblem(text: string, taken: string[]): string {
  if (!/^[a-z0-9]/.test(tidyName(text))) return "The name has to start with a letter or a number.";
  return taken.includes(tidyName(text)) ? "There is a bot check with this name already." : "";
}

export const siteKeyProblem = (text: string) => (/\s/.test(text.trim()) ? "A site key has no spaces." : "");

export function secretProblem(typed: string, siteKey: string): string {
  if (typed.trim().length < 6) return "A secret key has at least 6 characters.";
  return typed.trim() === siteKey.trim() ? "This is the site key. The secret key is the other one." : "";
}

/** What uses a check: a form, or an endpoint of an automation. */
export interface CheckUse {
  kind: string;
  /** The name of its endpoint. */
  id: string;
  name: string;
}

export const sayForms = (n: number) => plural(n, "form or endpoint", "forms and endpoints");
