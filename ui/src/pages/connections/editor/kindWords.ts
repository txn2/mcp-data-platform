import type { Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";

interface KindWords {
  about: string;
  /** What the person has to have at hand. */
  need: string;
  /** What the check sends. */
  check: string;
  start: Config;
}

/** In the order they are offered. */
export const KIND_ORDER: ConnectionKind[] = ["trino", "s3", "api", "graphql", "mcp", "appdb"];

export const KIND_WORDS: Record<ConnectionKind, KindWords> = {
  trino: {
    about: "Tables that people and assistants query with SQL.", need: "Required: the host and a username.", check: "Runs a query",
    // What is left out is left out, and not taken from the default connection.
    start: { ssl: true, read_only: true, standalone: true },
  },
  s3: { about: "Files in buckets of Amazon S3 or a compatible service.", need: "Required: an access key, unless the server already has access.", check: "Lists the buckets", start: {} },
  api: { about: "A web API. Assistants and automations call its operations.", need: "Required: the URL, and a key or a sign-in.", check: "Sends a request", start: {} },
  graphql: { about: "A web API that uses GraphQL queries.", need: "Required: the URL, and a key or a sign-in.", check: "Sends a request", start: {} },
  mcp: { about: "Another server that provides tools for assistants.", need: "Required: the URL, and a key if the server needs one.", check: "Lists the tools", start: {} },
  appdb: { about: "The PostgreSQL database of an application, used by its automations and endpoints.", need: "Required: the host, the database, a username and usually a password.", check: "Signs in", start: {} },
};
