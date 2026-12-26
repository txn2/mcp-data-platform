import { ApiError } from "@/api/admin/client";
import type { Draft } from "./draft";

export interface Refusal {
  title: string;
  text: string;
  /** What the server or the other system said, word for word. */
  said?: string;
}

const TITLE = "The source could not be saved.";
const STAYS = "Your changes are still on this page.";

interface Known {
  when: RegExp;
  say: (draft: Draft) => string;
  /** What was said adds something that somebody needs. */
  said?: boolean;
}

// Where a sentence of the server says which part is wrong, the page says what to do about it.
const KNOWN: Known[] = [
  { when: /ENCRYPTION_KEY/, say: () => "The server has no encryption key. Ask the server administrator to set ENCRYPTION_KEY." },
  { when: /already exists|already registered/, say: (d) => `A source or table named “${d.name}” already exists. Choose another name.` },
  { when: /password again/, say: () => "The mail server or the username was changed. Enter the password again." },
  { when: /did not accept the username|refused the user|authentication failed/i, say: () => "The mail server rejected the username or the password.", said: true },
  { when: /folder/i, say: () => "A folder does not exist in the mailbox. Test the connection and choose the folders from the list.", said: true },
  { when: /channels .* could not|database could not be read \(channels/, say: () => "The portal could not subscribe to database notifications. Connections through PgBouncer in transaction mode do not support notifications.", said: true },
  { when: /database could not be read/, say: (d) => `The portal could not read ${d.config.postgres?.table || "the table"}. The database user of the connection needs permission to read and delete rows in this table.`, said: true },
  { when: /connection cannot hold|register_partition|scratch/, say: (d) => `The connection ${d.connection} cannot store events. Contact the administrator of Trino.`, said: true },
];

/** Why a source was not saved, and what to do. */
export function sayRefusal(error: unknown, draft: Draft): Refusal {
  if (!(error instanceof ApiError)) return { title: TITLE, text: `Check your network connection. ${STAYS}` };
  const known = KNOWN.find((k) => k.when.test(error.detail));
  if (!known) return { title: TITLE, text: `${STAYS} Details:`, said: error.detail };
  return { title: TITLE, text: known.say(draft), said: known.said ? error.detail : undefined };
}
