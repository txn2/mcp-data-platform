import { ApiError } from "@/api/admin/client";
import type { Draft } from "./draft";

export interface Refusal {
  title: string;
  text: string;
  /** What the server or the other system said, word for word. */
  said?: string;
}

const TITLE = "It was not saved.";
const STAYS = "Everything you typed is still here.";

interface Known {
  when: RegExp;
  say: (draft: Draft) => string;
  /** What was said adds something that somebody needs. */
  said?: boolean;
}

// Where a sentence of the server says which part is wrong, the page says what to do about it.
const KNOWN: Known[] = [
  { when: /ENCRYPTION_KEY/, say: () => "The portal has no key to encrypt secrets with. Whoever runs the server has to set ENCRYPTION_KEY." },
  { when: /already exists|already registered/, say: (d) => `There is already a source or a table with the name “${d.name}”. Choose another name.` },
  { when: /password again/, say: () => "The mail server or the user changed. The stored password is only used with the server and the user it was entered for. Enter it again." },
  { when: /did not accept the username|refused the user|authentication failed/i, say: () => "The mail server refused the user or the password.", said: true },
  { when: /folder/i, say: () => "The mailbox does not have a folder that is entered here. Let the portal sign in and choose from the list.", said: true },
  { when: /channels .* could not|database could not be read \(channels/, say: () => "The portal could not listen to the database. A connection through PgBouncer in transaction mode cannot do this.", said: true },
  { when: /database could not be read/, say: (d) => `The portal could not read ${d.config.postgres?.table || "the table"}. The user of the connection has to be allowed to read and delete rows in it.`, said: true },
  { when: /connection cannot hold|register_partition|scratch/, say: (d) => `The connection ${d.connection} cannot store events. Whoever runs Trino can put it right.`, said: true },
];

/** Why a source was not saved, and what to do. */
export function sayRefusal(error: unknown, draft: Draft): Refusal {
  if (!(error instanceof ApiError)) return { title: TITLE, text: `Your network connection dropped. ${STAYS}` };
  const known = KNOWN.find((k) => k.when.test(error.detail));
  if (!known) return { title: TITLE, text: `${STAYS} The portal said:`, said: error.detail };
  return { title: TITLE, text: known.say(draft), said: known.said ? error.detail : undefined };
}
