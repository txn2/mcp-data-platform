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
    about: "Tables that people and assistants query with SQL.", need: "You need its address and a user.", check: "A query",
    // What is left out is left out, and not taken from the default connection.
    start: { ssl: true, read_only: true, standalone: true },
  },
  s3: { about: "Files in buckets, at Amazon S3 or a store that works like it.", need: "You need an access key, unless the server of the portal has access already.", check: "A list of buckets", start: {} },
  api: { about: "A web API. Assistants and automations call its operations.", need: "You need its address, and a key or a sign-in.", check: "A request", start: {} },
  graphql: { about: "A web API that is asked with queries in GraphQL.", need: "You need its address, and a key or a sign-in.", check: "A request", start: {} },
  mcp: { about: "Another server that has tools for assistants.", need: "You need its address, and a key if it asks for one.", check: "A list of tools", start: {} },
  appdb: { about: "The PostgreSQL database of one application. Its automations and endpoints use it.", need: "You need its address, the database, a user, and usually a password.", check: "A sign-in", start: {} },
};
