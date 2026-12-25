import * as React from "react";

import { useLookIntoMailbox, type MailboxInput } from "@/api/admin/hooks/webhookEditor";
import { useName } from "@/api/portal/hooks/names";
import type { Draft, DraftMailbox } from "./draft";
import { lookInput, sameSignIn, whyNoLook } from "./mailbox";

/** Signing in to the mailbox as it is entered now. The answer goes when the server, the user or the password changes. */
export function useLook(saved: string | undefined, start: Draft, draft: Draft, imap: (part: Partial<DraftMailbox>) => void) {
  const { mutate, data, error, isPending } = useLookIntoMailbox();
  const [sent, setSent] = React.useState<MailboxInput | null>(null);
  const now = lookInput(saved, draft);
  const current = sameSignIn(sent, now);
  const setter = draft.auth.secret_setter ?? "";
  const person = useName(setter) ?? setter;
  const typed = draft.config.imap?.trusted_authserv_id;
  const run = () => {
    setSent(now);
    mutate(now, {
      onSuccess: (found) => {
        // One that somebody typed stays, and the page says that it is another one.
        if (found.state === "works" && found.server_name_certain && !typed) imap({ trusted_authserv_id: found.server_name.name });
      },
    });
  };
  return { run, running: isPending && current, answer: current && !isPending ? data : undefined, error: current && !isPending ? error : null, whyNot: whyNoLook(start, draft, person) };
}

export type Look = ReturnType<typeof useLook>;
