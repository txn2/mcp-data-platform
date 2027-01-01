import { useState } from "react";
import { ArrowRight } from "lucide-react";

import { useAddEnvironment } from "@/api/applications/environments";
import type { ApplicationDetail, ReleasedBy } from "@/api/applications/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { asSchema, checkName, checkSchema } from "../make/draft";
import type { AppPage } from "../page/asks";
import { Buttons, refusal } from "../work/buttons";
import { WhoField } from "./rules";

const FIRST = "";

/** Its code still names the tables of the one environment it has. */
function unpreparedOf({ application: { environments, schema }, prepare }: ApplicationDetail): boolean {
  return environments.length === 1 && schema !== "" && prepare !== undefined && prepare.scripts + prepare.libraries + prepare.migrations > 0;
}

function PrepareFirst({ schema, admin, ask }: { schema: string } & Pick<AppPage, "admin" | "ask">) {
  return <Note tone="warn" title={`The automations and migrations use the schema name “${schema}”.`}>In a second environment, they would change the data of the first one. {admin ? <Button type="button" variant="link" size="text" onClick={() => ask({ is: "prepare" })}>Review the changes…</Button> : "An administrator can remove the name in one step."}</Note>;
}

/** Where it stands among the others, and what that means for a release. The owner adds the first one. */
function Position({ names, name, after, admin, onChange }: { names: string[]; name: string; after: string; admin: boolean; onChange: (after: string) => void }) {
  const before = names.slice(0, -1);
  const at = after ? names.indexOf(after) + 1 : 0;
  const order = [...names.slice(0, at), name || "New one", ...names.slice(at)];
  return (
    <div className="grid gap-2">
      {admin ? <ListField
        label="Position"
        required
        value={after || "first"}
        onChange={(v) => onChange(v === "first" ? FIRST : v)}
        options={[{ value: "first", label: "First, for new releases" }, ...before.map((b) => ({ value: b, label: `After ${b}` }))]}
        help={`${names[names.length - 1]} stays last because people and other systems use it.`}
      /> : <p>New releases go here first. An administrator adds an environment in another place.</p>}
      <ol aria-label="Environment order" className="flex flex-wrap items-center gap-1.5">
        {order.map((n, i) => (
          <li key={i} className="flex min-w-0 items-center gap-1.5">
            {i > 0 && <ArrowRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />}
            <Badge variant={i === at ? "secondary" : "outline"} className="min-w-0 wrap-anywhere">{n}</Badge>
          </li>
        ))}
      </ol>
    </div>
  );
}

/** Another place to run, before the one people use (#3370). */
export function AddEnvironmentSheet({ detail, id, admin, ask, onClose }: AppPage & { onClose: () => void }) {
  const { environments, schema } = detail.application;
  const names = environments.map((e) => e.name);
  const [name, setName] = useState("");
  const [after, setAfter] = useState(admin ? (names[names.length - 2] ?? FIRST) : FIRST);
  const [tables, setTables] = useState("");
  const [who, setWho] = useState<ReleasedBy>("anyone");
  const add = useAddEnvironment(id, admin);
  const unprepared = unpreparedOf(detail);
  const check = (v: string) => checkName(v) || (names.includes(v) ? `This application has an environment called ${v}.` : "");
  return (
    <Sheet
      open
      title="Add environment"
      onClose={onClose}
      dirty={name !== "" || tables !== ""}
      busy={add.isPending}
      onSubmit={() => add.mutate({ name, after, who_may_release: who, released_only: false, ...(schema && tables ? { schema: tables } : {}) }, { onSuccess: onClose })}
      failure={refusal("The environment was not added.", add.error)}
      footer={<Buttons onClose={onClose} act="Add environment" busy={add.isPending} doing="Adding…" again={add.isError} reason={unprepared ? "Prepare the application first." : undefined} />}
    >
      {unprepared && <PrepareFirst schema={schema} admin={admin} ask={ask} />}
      <TextField label="Name" required max={32} example="test" value={name} onChange={(v) => setName(v.toLowerCase().replace(/[\s_]/g, "-"))} check={check} help="Small letters, numbers and dashes." />
      <Position names={names} name={name} after={after} admin={admin} onChange={setAfter} />
      {schema && <TextField label="Database schema" max={63} value={tables} onChange={(v) => setTables(asSchema(v) || v)} check={(v) => (v ? checkSchema(v) : "")} help={`Leave this empty to use the suggested name${asSchema(name) ? `, ${schema}_${asSchema(name)}` : ""}. The tables have the same structure as in ${names[names.length - 1]} and are empty.`} />}
      {admin && <WhoField value={who} onChange={setWho} />}
    </Sheet>
  );
}
