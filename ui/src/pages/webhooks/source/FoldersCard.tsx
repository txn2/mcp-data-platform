import type { WebhookIMAPFolder, WebhookSourceDetail } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Status } from "@/components/ui/status";
import { Count, When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { Few } from "@/pages/connections/parts";
import { Part, Soft } from "./parts";

const FEW = 6;

/** Every folder of the source: one that was not looked at yet has no numbers. */
export function foldersOf({ source, imap = [] }: WebhookSourceDetail): WebhookIMAPFolder[] {
  const asked = source.config.imap?.folders ?? [];
  const missing = asked.filter((f) => !imap.some((seen) => seen.folder === f));
  return [...imap, ...missing.map((folder) => ({ folder, uid_validity: 0, last_uid: 0, stored: 0, hidden_not_allowed: 0, hidden_unauthenticated: 0 }))];
}

const Trouble = ({ error }: { error?: string }) => (error ? <><Status tone="bad" word="Cannot be read" /><span className="block text-xs text-muted-foreground wrap-anywhere">{error}</span></> : null);
const Looked = ({ at }: { at?: string }) => (at ? <When at={at} /> : <>Not yet</>);

const Rows = ({ folders }: { folders: WebhookIMAPFolder[] }) => (
  <Few items={folders} few={FEW} label="Folders" idOf={(f) => f.folder}>
    {(f) => (
      <li className="border-b py-2 last:border-b-0">
        <b className="wrap-anywhere">{f.folder}</b>
        <div className="text-muted-foreground">{sayCount(f.stored)} stored, {sayCount(f.hidden_not_allowed)} from senders that are not allowed, {sayCount(f.hidden_unauthenticated)} possibly forged. Last checked: <Looked at={f.last_polled_at} /></div>
        <Trouble error={f.last_error} />
      </li>
    )}
  </Few>
);

function Wide({ folders }: { folders: WebhookIMAPFolder[] }) {
  return (
    <Table>
      <TableHeader><TableRow><TableHead>Folder</TableHead><TableHead className="text-right">Stored</TableHead><TableHead className="text-right">Sender not allowed</TableHead><TableHead className="text-right">Possibly forged</TableHead><TableHead>Last checked</TableHead></TableRow></TableHeader>
      <TableBody>
        {folders.map((f) => (
          <TableRow key={f.folder}>
            <TableCell className="whitespace-normal wrap-anywhere"><b>{f.folder}</b><Trouble error={f.last_error} /></TableCell>
            <TableCell className="text-right"><Count n={f.stored} /></TableCell>
            <TableCell className="text-right"><Count n={f.hidden_not_allowed} /></TableCell>
            <TableCell className="text-right"><Count n={f.hidden_unauthenticated} /></TableCell>
            <TableCell><Looked at={f.last_polled_at} /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** What was stored from each folder, and what was left out and why. */
export function FoldersCard({ detail, reason, onAgain }: { detail: WebhookSourceDetail; /** Why no folder can be read again now. */ reason?: string; onAgain: () => void }) {
  const folders = foldersOf(detail);
  return (
    <Part title="Folders" action={<Button type="button" variant="outline" reason={reason} onClick={onAgain}>Import from a folder again</Button>}>
      <div className="md:hidden"><Rows folders={folders} /></div>
      <div className="max-md:hidden">{folders.length > FEW ? <Rows folders={folders} /> : <Wide folders={folders} />}</div>
      <Soft>For messages that are not stored, only the number is kept. The messages stay in the mailbox. If you allow a sender later, import from the folder again to get older messages.</Soft>
    </Part>
  );
}
