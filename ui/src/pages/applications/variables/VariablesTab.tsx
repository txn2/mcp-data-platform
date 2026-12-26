import { useState } from "react";
import { Braces, Code, Pencil, Plus, Trash2 } from "lucide-react";

import { useVariables, useVariableWrites, type Variable } from "@/api/applications/variables";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { NotLoaded, Loading, Note, Say } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { plural } from "@/lib/values";
import { firstOf, lastOf, type AppPage } from "../page/asks";
import { OwnerOnly } from "./OwnerOnly";
import { VariableSheet } from "./VariableSheet";
import { VariableValues } from "./VariableValues";
import { goneSecrets, isMissing, linesOf, lineFor } from "./valueParts";

const SEARCH_FROM = 8;
type Open = { is: "new" } | { is: "edit" | "delete"; variable: Variable };

/** What needs somebody: a secret that is gone, and values that are not there. */
function Wrong({ variables, environments }: { variables: Variable[]; environments: string[] }) {
  const missing = variables.filter((v) => isMissing(v, environments));
  const gone = variables.flatMap((v) => goneSecrets(v).map((secret) => ({ secret, name: v.name })));
  const secrets = [...new Set(gone.map((g) => g.secret))];
  return (
    <>
      {secrets.map((secret) => <Note key={secret} tone="error" title={`The secret “${secret}” was deleted.`}>Requests that use {[...new Set(gone.filter((g) => g.secret === secret).map((g) => g.name))].join(", ")} fail. Select another secret.</Note>)}
      {missing.length > 0 && (
        <Note tone="warn" title={`${plural(missing.length, "variable")} ${missing.length === 1 ? "has" : "have"} no value in some environments:`}>
          {missing.slice(0, 3).map((v) => v.name).join(", ")}{missing.length > 3 && ` and ${missing.length - 3} more`}. An automation that reads {missing.length === 1 ? "it" : "them"} there gets no value, or the one written in the automation.
        </Note>
      )}
    </>
  );
}

function Row({ variable, environments, open }: { variable: Variable; environments: string[]; open: (next: Open) => void }) {
  const { name } = variable;
  return (
    <li className="flex items-start gap-2 py-2.5">
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,16rem)_minmax(0,1fr)] gap-x-4 gap-y-1 max-md:grid-cols-[minmax(0,1fr)]">
        <span className="font-mono text-code font-semibold wrap-anywhere">{name}</span>
        <VariableValues lines={linesOf(variable, environments)} several={environments.length > 1} />
      </div>
      <ActionMenu
        label={`More actions for ${name}`}
        groups={[[
          { id: "edit", label: "Edit…", icon: Pencil, onSelect: () => open({ is: "edit", variable }) },
          { id: "copy", label: "Copy the line for automations", icon: Code, onSelect: () => copyText(lineFor(name), "The line") },
        ]]}
        destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => open({ is: "delete", variable }) }]}
      />
    </li>
  );
}

function List({ variables, open, ...page }: AppPage & { variables: Variable[]; open: (next: Open) => void }) {
  const [text, setText] = useState("");
  const [how, setHow] = useState(false);
  const environments = page.detail.application.environments.map((e) => e.name);
  const find = text.trim().toLowerCase();
  const shown = variables.filter((v) => !find || v.name.toLowerCase().includes(find) || (v.values ?? []).some((x) => x.value.toLowerCase().includes(find)));
  return (
    <SectionCard
      title={<>Variables <span className="font-normal text-muted-foreground">{variables.length}</span></>}
      action={<Button type="button" variant="outline" onClick={() => open({ is: "new" })}><Plus aria-hidden />Add a variable…</Button>}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <p className="max-w-[80ch] text-muted-foreground">
          Values that the automations of this application read. Only {page.admin ? "administrators and the owner" : "you and administrators"} can see them.
          {environments.length > 1 && ` Use variables to connect ${firstOf(page.detail).name} to test systems and ${lastOf(page.detail).name} to the real ones.`}{" "}
          <Button type="button" variant="link" size="text" aria-expanded={how} onClick={() => setHow(!how)}>{how ? "Hide how to use one" : "How to use a variable in an automation"}</Button>
        </p>
        {how && <CodeBlock title="Write this line in the automation" text={lineFor(variables[0]!.name)} language="Python" />}
        <Wrong variables={variables} environments={environments} />
        {variables.length > SEARCH_FROM && <SearchInput type="search" className="max-w-80" placeholder="Search names and values" aria-label="Search variables" value={text} maxLength={100} onChange={(e) => setText(e.target.value)} />}
        {shown.length === 0 && <p>No variable matches “{text.trim()}”. <Button type="button" variant="link" size="text" onClick={() => setText("")}>Clear the search</Button></p>}
        <ul aria-label="Variables" className="divide-y">{shown.map((v) => <Row key={v.name} variable={v} environments={environments} open={open} />)}</ul>
      </div>
    </SectionCard>
  );
}

function DeleteVariable({ id, variable, onClose }: { id: string; variable: Variable; onClose: () => void }) {
  const { remove } = useVariableWrites(id);
  const readers = variable.read_by ?? [];
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Delete the variable ${variable.name}?`}
      description="It is deleted in all environments."
      affected={readers.length ? { label: readers.length === 1 ? "One automation reads it and will get no value, or the one written in the automation" : `${readers.length} automations read it and will get no value, or the one written in the automation`, items: readers.map((r) => r.name) } : undefined}
      confirmLabel="Delete variable"
      cancelLabel="Cancel"
      destructive
      onConfirm={async () => { await remove.mutateAsync(variable); onClose(); }}
    />
  );
}

/** The window that is open over the list. */
function Opened({ opened, variables, onClose, ...page }: AppPage & { opened: Open | null; variables: Variable[]; onClose: () => void }) {
  if (!opened) return null;
  if (opened.is === "delete") return <DeleteVariable id={page.id} variable={opened.variable} onClose={onClose} />;
  return <VariableSheet {...page} variables={variables} variable={opened.is === "edit" ? opened.variable : undefined} onClose={onClose} />;
}

/** The values the automations of the application read (#3376). */
export function VariablesTab(page: AppPage) {
  const { data, isError, refetch } = useVariables(page.id, page.mayEdit);
  const [opened, open] = useState<Open | null>(null);
  if (!page.mayEdit) return <OwnerOnly what="variables">Ask the owner if you need to know or change a value.</OwnerOnly>;
  if (!data) return isError ? <NotLoaded what="The variables" still="The automations still use them." onRetry={() => void refetch()} /> : <SectionCard title="Variables"><Loading /></SectionCard>;
  return (
    <>
      {data.length === 0
        ? <Say icon={Braces} title="No variables yet" actions={<Button type="button" onClick={() => open({ is: "new" })}>Add a variable…</Button>}>A variable is a value that the automations read, such as the name of a connection. It can be different in each environment, so dev can use test systems and prod the real ones.</Say>
        : <List {...page} variables={data} open={open} />}
      <Opened {...page} opened={opened} variables={data} onClose={() => open(null)} />
    </>
  );
}

