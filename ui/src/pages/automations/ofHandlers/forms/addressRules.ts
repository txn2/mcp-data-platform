import { plural } from "@/lib/values";

// What the address of an endpoint, and the websites around it, may look like
// (#3411). The server checks them again.

/** What is left of a pasted website: its address without a page. */
export function originOf(text: string): string {
  const typed = text.trim();
  const whole = /^[a-z]+:\/\//i.test(typed) || !/^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)+(\/|$|:)/i.test(typed) ? typed : `https://${typed}`;
  return /^https?:\/\/(?:\*\.)?[^\s/?#]+/i.exec(whole)?.[0].toLowerCase() ?? typed;
}

const HOST = "[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:\\d{1,5})?";
const ONE = new RegExp(`^https?://${HOST}$`);
const SECURE = new RegExp(`^https://${HOST}$`);
const MANY = /^https:\/\/\*\.[a-z0-9-]+(\.[a-z0-9-]+)+(:\d+)?$/;

const NOT_ONE = "This is not the address of a website. It should look like https://www.example.com.";

/** A website that may call it. */
export function websiteProblem(text: string): string {
  const origin = originOf(text);
  if (/^null$/i.test(origin)) return "This cannot be added. A file or an asset of the portal has no website address.";
  if (origin.includes("*")) return "It has to be one website. A * is not possible here.";
  return ONE.test(origin) ? "" : NOT_ONE;
}

/** A website that a page uses. It may stand for all below it. */
export function usedProblem(text: string): string {
  const origin = originOf(text);
  if (origin.includes("*")) return MANY.test(origin) ? "" : "It can start with *. and then needs two parts, such as https://*.example.com.";
  return SECURE.test(origin) ? "" : NOT_ONE;
}

const MOST_PARTS = 8;
const LONGEST_PART = 64;
const NAMED = /^\{([a-z][a-z0-9_]*)(\.\.\.)?\}$/;

function partProblem(part: string, at: number, last: boolean): string {
  if (part.length > LONGEST_PART) return `A part can have up to ${LONGEST_PART} characters. Part ${at + 1} has ${part.length}.`;
  const named = NAMED.exec(part);
  if (named) return named[2] && !last ? `${part} takes everything that follows, so it has to be the last part.` : "";
  if (/[{}]/.test(part)) return "A name stands alone between two /, in { and }, and has small letters, digits and _, such as /{order_number}.";
  return /^[A-Za-z0-9._~-]+$/.test(part) ? "" : `Part ${at + 1} can have letters, digits and . _ ~ -`;
}

/** What is wrong with what follows the address, or "". */
export function pathProblem(path: string): string {
  if (!path) return "";
  if (!path.startsWith("/")) return "It has to start with /, such as /{number}.";
  const parts = path.slice(1).replace(/\/$/, "").split("/");
  if (parts.length > MOST_PARTS) return `It can have up to ${MOST_PARTS} parts. This has ${plural(parts.length, "part")}.`;
  const wrong = parts.map((p, i) => partProblem(p, i, i === parts.length - 1)).find((x) => x !== "");
  if (wrong) return wrong;
  const names = parts.flatMap((p) => NAMED.exec(p)?.[1] ?? []);
  const twice = names.find((n, i) => names.indexOf(n) !== i);
  return twice ? `The name “${twice}” is there twice.` : "";
}

/** The path with values in it. */
export const exampleOf = (path: string): string => path.replace(/\{[a-z0-9_]+\.\.\.\}/g, "2026/december/list").replace(/\{[a-z0-9_]+\}/g, "48210");
