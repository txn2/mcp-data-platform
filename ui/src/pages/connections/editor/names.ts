import type { ConnectionKind } from "@/api/admin/hooks/connectionList";

const LONGEST = 64;

/** Capitals and spaces can only be meant one way. */
export const tidyName = (text: string): string => text.trim().toLowerCase().replace(/\s+/g, "-");

/** What is wrong with the name of a new connection, or "". */
export function wrongName(name: string): string {
  if (name.length > LONGEST) return "The name can have up to 64 characters.";
  if (!/^[a-z]/.test(name)) return "The name has to start with a small letter, a to z.";
  return /^[a-z0-9_-]+$/.test(name) ? "" : "The name can have small letters, numbers, dashes and underscores. No spaces.";
}

const ADDRESS: Record<ConnectionKind, string> = { trino: "host", appdb: "host", s3: "endpoint", api: "base_url", graphql: "endpoint_url", mcp: "endpoint" };
export const addressKey = (kind: ConnectionKind): string => ADDRESS[kind];

const SAYS_NOTHING = /^(www|api|app|db|sql|s3|mcp|graphql|server|host|localhost|com|net|org|io|dev|co|example|test|internal|local|cloud|\d+)$/;

/** A name from the address: "shop" from https://api.shop.example.com. "" where the address says nothing. */
export function nameFrom(address: string): string {
  const host = address.trim().toLowerCase().replace(/^[a-z][a-z0-9+.:-]*:\/\//, "").replace(/[/:?#].*$/, "");
  const part = host.split(".").map((p) => p.replace(/[^a-z0-9-]/g, "")).find((p) => p && !SAYS_NOTHING.test(p));
  return part && wrongName(part) === "" ? part : "";
}
