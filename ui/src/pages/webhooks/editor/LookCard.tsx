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
  refused: (service) => ({ title: "The mail server rejected the username or the password.", text: service === "gmail" ? "Use an app password instead of the password of the Google account." : "Check both with your mail service. Some services require a separate app password." }),
  down: () => ({ title: "The mail server does not respond.", text: "Check the server name, the port and the encryption." }),
  enter_again: () => ({ title: "Enter the password again.", text: "The stored password is used only with the server and username it was entered for." }),
  waiting: () => ({ title: "The connection was not tested.", text: "The password has not been entered yet." }),
};

/** The name that the mail server signs its check with, when another one is entered. */
function OtherName({ look }: { look: MailboxLook }) {
  const { draft: { config: { imap: m } }, imap } = useSourceEditor();
  const { name, in: seen, of } = look.server_name;
  if (!name || m?.require_auth_pass === false || m?.trusted_authserv_id === name) return null;
  return (
    <div>
      Your mail server uses the name <b className="wrap-anywhere">{name}</b>{look.server_name_certain ? "." : ` in ${seen} of ${of} messages.`} {m?.trusted_authserv_id && `You entered ${m.trusted_authserv_id}.`}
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
      <div className="min-w-0"><b>Connected.</b> {look.more_folders ? `More than ${plural(folders.length, "folder")}` : plural(folders.length, "folder")} found. Choose them under Folders.<OtherName look={look} /></div>
    </div>
  );
}

/** Signs in to the mailbox before the source is saved (#3492). */
export function LookCard({ look, service }: { look: Look; service: MailService }) {
  return (
    <Card title="Test the connection">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p>The portal signs in, lists the folders and reads one message to find the name of your mail server. The mailbox is not changed.</p>
        <div role="status" className="grid gap-2 empty:hidden">
          {look.running && <Loading label="Signing in" />}
          {look.answer && <Answer look={look.answer} service={service} />}
          {look.error && <Note tone="error" title="The connection was not tested.">{look.error.name === "ApiError" ? look.error.message : "Check your network connection."}</Note>}
        </div>
        <div className="grid justify-items-start gap-1">
          <Button type="button" variant="outline" disabled={look.whyNot !== ""} busy={look.running && "Signing in…"} onClick={look.run}>{look.answer || look.error ? "Test again" : "Test the connection"}</Button>
          {look.whyNot && <p className="text-xs text-muted-foreground">{look.whyNot}</p>}
        </div>
      </div>
    </Card>
  );
}
