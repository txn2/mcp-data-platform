// The address of a server, as people paste it: from a browser, from the settings
// of another program, or as one long connection text.

/** What is wrong with the name of a server, or "". */
export function wrongHost(host: string): string {
  const name = host.trim();
  if (/,/.test(name)) return "Enter one host.";
  if (/^[^:]+:\d+$/.test(name)) return "Enter the port in its own field.";
  return /[\s/?#@]/.test(name) ? "Enter a host name without spaces or the characters / ? # @, such as trino.example.com." : "";
}

export interface PastedHost {
  host: string;
  port?: number;
  /** What the address says of encryption: jdbc:trino says nothing. */
  scheme: string;
}

/** The host and port of a pasted address, or null when only a host was typed. */
export function pastedHost(text: string): PastedHost | null {
  const m = /^(?:([a-z][a-z0-9+.:-]*):\/\/)?(?:[^@/?#]*@)?(\[[0-9a-f:]+\]|[^:/?#\s@]+)(?::(\d+))?(?:[/?#].*)?$/i.exec(text.trim());
  if (!m || (!m[1] && !m[3] && m[2] === text.trim())) return null;
  return { host: m[2] ?? "", port: m[3] ? Number(m[3]) : undefined, scheme: (m[1] ?? "").toLowerCase() };
}

export interface PastedDatabase {
  host: string;
  port?: number;
  database?: string;
  user?: string;
  password?: string;
  sslmode?: string;
}

const decoded = (text: string): string => {
  try {
    return decodeURIComponent(text);
  } catch {
    return text;
  }
};
const said = (text?: string | null): string | undefined => (text ? decoded(text) : undefined);

const POSTGRES = /^(?:jdbc:)?postgres(?:ql)?:\/\/(?:([^:@/]*)(?::([^/]*))?@)?([^/:?#\s@]+)(?::(\d+))?(?:\/([^?#]*))?(?:\?(.*))?$/i;

/** The parts of "postgresql://user:password@host:5432/database?sslmode=require", or null for another text. */
export function pastedDatabase(text: string): PastedDatabase | null {
  const m = POSTGRES.exec(text.trim());
  if (!m) return null;
  const query = new URLSearchParams(m[6] ?? "");
  // The user and the password stand before the host or behind the question mark.
  const either = (before: string | undefined, key: string) => said(before) ?? query.get(key) ?? undefined;
  const mode = query.get("sslmode") ?? "";
  const [, user, password, host = "", port, database] = m;
  return {
    host,
    port: port ? Number(port) : undefined,
    database: said(database),
    user: either(user, "user"),
    password: either(password, "password"),
    sslmode: /^(disable|require|verify-ca|verify-full)$/.test(mode) ? mode : undefined,
  };
}
