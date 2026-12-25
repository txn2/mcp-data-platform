import { CircleCheck } from "lucide-react";

import type { MailboxLook } from "@/api/admin/hooks/webhookEditor";
import { Button } from "@/components/ui/button";
import { Loading, Note } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { useSourceEditor } from "./context";
import type { MailService } from "./mailbox";
import { Card } from "./parts";
import type { Look } from "./useLook";

const TROUBLE: Record<Exclude<MailboxLook["state"], "works">, (service: MailService) => { title: string; text: string }> = {
  refused: (service) => ({ title: "The mail server refused the user or the password.", text: service === "gmail" ? "Use an app password, not the password of the Google account." : "Compare both with what the mail service says. Some need a password of their own for programs." }),
  down: () => ({ title: "The mail server does not answer.", text: "Check its address, the port and the encryption." }),
  enter_again: () => ({ title: "Enter the password again.", text: "The stored one is only used with the server and the user it was entered for." }),
  waiting: () => ({ title: "It was not tried.", text: "The password is not entered yet." }),
};

/** The name that the mail server signs its check with, when another one is entered. */
function OtherName({ look }: { look: MailboxLook }) {
  const { draft: { config: { imap: m } }, imap } = useSourceEditor();
  const { name, in: seen, of } = look.server_name;
  if (!name || m?.require_auth_pass === false || m?.trusted_authserv_id === name) return null;
  return (
    <div>
      Your mail server signs with <b className="wrap-anywhere">{name}</b>{look.server_name_certain ? "." : ` in ${seen} of ${of} messages.`} {m?.trusted_authserv_id && `You typed ${m.trusted_authserv_id}.`}
      <div><Button type="button" variant="link" wrap className="px-0" onClick={() => imap({ trusted_authserv_id: name })}>Use {name}</Button></div>
    </div>
  );
}

function Answer({ look, service }: { look: MailboxLook; service: MailService }) {
  if (look.state !== "works") {
    const { title, text } = TROUBLE[look.state](service);
    return <Note tone="error" title={title}>{text}{look.message && look.state === "down" && <p className="mt-1 text-xs wrap-anywhere">{look.message}</p>}</Note>;
  }
  const folders = look.folders ?? [];
  return (
    <div className="flex gap-1.5">
      <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" />
      <div className="min-w-0"><b>It works.</b> {look.more_folders ? `More than ${plural(folders.length, "folder")}` : plural(folders.length, "folder")} found. Choose from them under Folders.<OtherName look={look} /></div>
    </div>
  );
}

/** Signs in to the mailbox before the source is saved (#3492). */
export function LookCard({ look, service }: { look: Look; service: MailService }) {
  return (
    <Card title="Sign in and look">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p>The portal signs in and lists the folders. It reads one message to find the name of your mail server. Nothing in the mailbox is changed.</p>
        <div role="status" className="grid gap-2 empty:hidden">
          {look.running && <Loading label="Signing in" />}
          {look.answer && <Answer look={look.answer} service={service} />}
          {look.error && <Note tone="error" title="The portal did not try it.">{look.error.name === "ApiError" ? look.error.message : "Your network connection dropped."}</Note>}
        </div>
        <div className="grid justify-items-start gap-1">
          <Button type="button" variant="outline" disabled={look.whyNot !== ""} busy={look.running && "Signing in…"} onClick={look.run}>{look.answer || look.error ? "Look again" : "Sign in and look"}</Button>
          {look.whyNot && <p className="text-xs text-muted-foreground">{look.whyNot}</p>}
        </div>
      </div>
    </Card>
  );
}
