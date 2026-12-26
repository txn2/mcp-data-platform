import { sayPerson } from "./person";
import { plural, sayCount } from "./values";

// The words that people, personas, keys and secrets share.

export interface NamedPerson {
  email: string;
  address?: string;
  first_name?: string;
  last_name?: string;
}

/** The name of a person, or the address when nobody gave one. */
export const nameOf = (p: NamedPerson): string => sayPerson([p.first_name, p.last_name].filter(Boolean).join(" "), p.address || p.email);

const LONG_NAME = 60;
/** A name in a sentence or a title, cut when it would fill it. */
export const quoted = (name: string, most = LONG_NAME): string => `“${name.length > most ? `${name.slice(0, most - 1).trimEnd()}…` : name}”`;

/** "a, b and c" */
export const listed = (names: string[]): string => (names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`);

/** "a, b, c and 4 more" */
export const firstOf = (names: string[], most = 3): string => (names.length > most ? `${names.slice(0, most).join(", ")} and ${sayCount(names.length - most)} more` : listed(names));

/** "Dana, Sam, Ben and 4 more", where only the first of all are known by name. */
export const andMore = (first: string[], all: number, most = 3): string => {
  const names = first.slice(0, most);
  return all > names.length ? `${names.join(", ")} and ${sayCount(all - names.length)} more` : listed(names);
};

export interface Counted {
  tools: number;
  tools_total: number;
  connections: number;
  connections_total: number;
}

/** "9 of 13 tools, 4 of 9 connections" */
export const sayUse = (use: Counted): string => `${sayCount(use.tools)} of ${plural(use.tools_total, "tool")}, ${sayCount(use.connections)} of ${plural(use.connections_total, "connection")}`;

/** The page with the calls of one key, one secret or one connection, of the last 7 days. */
export const callsOf = (filter: "key" | "secret" | "con", value: string): string => `/admin/audit/events?${new URLSearchParams({ [`f.${filter}`]: value, "f.at": "7d" })}`;

/** What somebody did in the last 7 days. */
export const callsByPerson = (email: string): string => `/admin/calls?${new URLSearchParams({ "f.person": email, "f.at": "7d" })}`;

export const userPage = (email: string): string => `/admin/users/${encodeURIComponent(email)}`;
export const personaPage = (name: string, tab = ""): string => `/admin/personas/${encodeURIComponent(name)}${tab && `/${tab}`}`;
