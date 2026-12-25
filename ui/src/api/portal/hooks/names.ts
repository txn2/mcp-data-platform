import { useQueries, useQueryClient } from "@tanstack/react-query";

import { usePortalAccess } from "@/hooks/usePortalAccess";
import { isUnconfirmed, sayPerson } from "@/lib/person";
import { apiFetch } from "../client";

// The names behind email addresses, for everything that stores only the
// address (#3584). Rows ask one by one; what is asked in one moment goes to
// the server together.

const AT_ONCE = 100;
const MINUTES = 60_000;

type Waiting = { email: string; got: (name: string) => void; failed: (e: unknown) => void };

let waiting: Waiting[] = [];

function send() {
  const all = waiting;
  waiting = [];
  for (let i = 0; i < all.length; i += AT_ONCE) {
    const some = all.slice(i, i + AT_ONCE);
    apiFetch<{ names: Record<string, string> }>("/users/names", { method: "POST", body: JSON.stringify({ emails: some.map((w) => w.email) }) })
      .then(({ names }) => some.forEach((w) => w.got(names[w.email] ?? "")), (e) => some.forEach((w) => w.failed(e)));
  }
}

const nameOf = (email: string) =>
  new Promise<string>((got, failed) => {
    if (waiting.length === 0) queueMicrotask(send);
    waiting.push({ email, got, failed });
  });

/** The name of each person who has one, by address in small letters. */
export function useNames(emails: (string | undefined)[]): Record<string, string> {
  // Someone from outside has no directory (#2092): they see the address.
  const { external } = usePortalAccess();
  const asked = [...new Set(emails.filter((e): e is string => Boolean(e?.includes("@"))).map((e) => e.toLowerCase()))];
  const read = useQueries({
    queries: (external ? [] : asked).map((email) => ({ queryKey: ["person-name", email], queryFn: () => nameOf(email), staleTime: 30 * MINUTES, retry: false })),
  });
  return Object.fromEntries(asked.map((email, i) => [email, known(email, read[i]?.data)]).filter(([, name]) => name));
}

const known = (email: string, name = "") => (isUnconfirmed(email) ? sayPerson(name, email) : name);

export const useName = (email: string | undefined): string | undefined => useNames([email])[email?.toLowerCase() ?? ""];

/** Reads the names of many people at once, for a text that is made when it is asked for. */
export function useReadNames(): (emails: string[]) => Promise<Record<string, string>> {
  const qc = useQueryClient();
  return async (emails) => {
    const asked = [...new Set(emails.map((e) => e.toLowerCase()))];
    const names = await Promise.all(asked.map((email) => qc.fetchQuery({ queryKey: ["person-name", email], queryFn: () => nameOf(email), staleTime: 30 * MINUTES }).catch(() => "")));
    return Object.fromEntries(asked.map((email, i) => [email, known(email, names[i])]).filter(([, name]) => name));
  };
}
