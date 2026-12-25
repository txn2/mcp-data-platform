import { useState } from "react";
import { KeyRound, Trash2 } from "lucide-react";

import { useDeleteAppSecret, useSecretList, type AppSecret } from "@/api/applications/secrets";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { useListAddress } from "@/lib/useListAddress";
import { sayWhen } from "@/lib/values";
import type { AppPage } from "../page/asks";
import { OwnerOnly } from "../variables/OwnerOnly";
import { ReceivingConnections } from "./ReceivingConnections";

type List = ReturnType<typeof useSecretList>;
/** A secret of one person and a shared one can have the same name. */
interface Row extends AppSecret {
  id: string;
}
const withId = (s: AppSecret): Row => ({ ...s, id: `${s.secret} ${s.person}` });

const columnsOf = (nameOf: (email: string) => string): ListColumn<Row>[] => [
  { id: "person", label: "Used for", text: (s) => (s.person ? `Only ${nameOf(s.person)}` : "Everyone"), width: 180 },
  { id: "entered", label: "Entered", text: (s) => sayWhen(new Date(s.set_at)), cell: (s) => <When at={s.set_at} />, width: 130, order: "time" },
  { id: "by", label: "Entered by", text: (s) => nameOf(s.set_by), width: 160 },
];

const filtersOf = ({ choices }: List): ListFilter[] => [
  { id: "for", label: "Used for", options: choices("for", (v) => (v === "person" ? "One person" : "Everyone")) },
  { id: "person", label: "Person", options: choices("person") },
  { id: "entered", label: "Entered", kind: "days", options: choices("entered") },
];

function HowTo({ name }: { name: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      A secret appears here after a person enters one in a form of the application, for example the password of their supplier account.
      <span className="mt-2 block"><Button type="button" variant="link" className="px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the steps" : "How to add such a form"}</Button></span>
      {open && (
        <span className="mt-1 grid gap-1 text-left">
          <span>1. Choose the connections above.</span>
          <span>2. Ask an assistant: “Add a form to {name} where people enter the password of their supplier account.”</span>
          <span>3. Release the application. The secrets that people enter are listed here.</span>
        </span>
      )}
    </>
  );
}

function DeleteSecret({ id, secret, nameOf, onClose }: { id: string; secret: AppSecret; nameOf: (email: string) => string; onClose: () => void }) {
  const remove = useDeleteAppSecret(id);
  const who = secret.person && nameOf(secret.person);
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Delete the secret “${secret.secret}”${who ? ` of ${who}` : ""}?`}
      description={<p>The secret is deleted permanently. {who ? `Automations that use it for ${who} fail until ${who} enters it in the application again.` : "Automations that use it fail until somebody enters it in the application again."}</p>}
      confirmLabel="Delete secret"
      cancelLabel="Keep it"
      destructive
      onConfirm={async () => { await remove.mutateAsync(secret); onClose(); }}
    />
  );
}

/** What people entered in the pages of the application, and where it may be sent (#3377). Nobody can read one here. */
export function SecretsTab({ currentPath, ...page }: AppPage & { currentPath: string }) {
  const { id, mayEdit, go, detail } = page;
  const [state, onState] = useListAddress(currentPath, go);
  const list = useSecretList(id, state, mayEdit);
  const [gone, setGone] = useState<AppSecret | null>(null);
  if (!mayEdit) return <OwnerOnly what="secrets">People enter them in the application itself. Nobody can read them in the portal.</OwnerOnly>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      {list.query.data && <ReceivingConnections {...page} settings={list.query.data} used={(list.all ?? 0) > 0} />}
      <ListPage<Row>
        {...list}
        rows={list.rows.map(withId)}
        within
        title="Secrets"
        nouns={["secret", "secrets"]}
        icon={KeyRound}
        intro="People entered these secrets in a form of the application."
        state={state}
        onState={onState}
        startSort={{ key: "name", dir: "asc" }}
        ranked={false}
        columns={columnsOf(list.nameOf)}
        rowOf={(s) => ({
          id: s.id, name: s.secret, mark: <KeyRound aria-hidden className="size-4 text-muted-foreground" />,
          line: [s.person ? `Used only for ${list.nameOf(s.person)}` : "Used for everyone", `Entered ${sayWhen(new Date(s.set_at))}`],
          destructive: [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setGone(s) }],
        })}
        filters={filtersOf(list)}
        searchLabel="Search secrets"
        empty={<HowTo name={detail.application.name} />}
      />
      {gone && <DeleteSecret id={id} secret={gone} nameOf={list.nameOf} onClose={() => setGone(null)} />}
    </div>
  );
}
