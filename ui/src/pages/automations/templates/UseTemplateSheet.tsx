import { useState } from "react";
import { Plug } from "lucide-react";

import { useNameCheck } from "@/api/automations/list";
import { useTemplateCopy, type Template } from "@/api/automations/templates";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { toAutomation } from "../routes";
import { quoted, slugOf, whyNot, type Navigate } from "../words";
import { sayOutside } from "./TemplateSteps";

const NAME_MAX = 200;
const CODE_MAX = 128;

interface Draft {
  name: string;
  /** In code and links. Empty: made of the name. */
  code: string;
  connection: string | null;
}

/** Whether the name that the copy gets is free, said at the field that it comes from. */
function useFree({ name, code }: Draft) {
  const asked = code.trim() || name.trim();
  const { data } = useNameCheck("/scripts/name-available", { name: asked });
  return { inCode: data?.name ?? slugOf(asked), taken: data?.available === false ? (data.reason ?? "This name is taken. Choose another name.") : "" };
}

function Connection({ template: { vendor, choices = [], connections }, value, onChange }: { template: Template; value: string | null; onChange: (name: string | null) => void }) {
  const label = `Connection to ${vendor}`;
  if (choices.length > 1) {
    const items = choices.map((c) => ({ id: c.name, name: c.name, detail: c.description || "No description", icon: Plug }));
    return <PickOneField label={label} required missing="Choose a connection." help="You can choose another one at each run." source={{ word: ["connection", "connections"], placeholder: "Search connections", items }} value={value} onChange={onChange} />;
  }
  const only = choices[0]?.name ?? connections[0];
  return only ? <Facts><Fact label={label}>{only}<span className="block text-xs text-muted-foreground">This is your only connection to {vendor}.</span></Fact></Facts> : null;
}

const hasLetters = (text: string) => (slugOf(text) ? "" : "Use at least one letter or number.");

interface FieldProps {
  d: Draft;
  set: (change: Partial<Draft>) => void;
  free: ReturnType<typeof useFree>;
}

const ownCode = (d: Draft) => d.code.trim() !== "";

function NameField({ d, set, free: { inCode, taken } }: FieldProps) {
  const own = ownCode(d);
  return (
    <div className="grid gap-1.5">
      <TextField label="Name" required missing="Type a name." max={NAME_MAX} help="People see this name in the portal." value={d.name} onChange={(name) => set({ name })} check={hasLetters} error={own ? undefined : taken} />
      {!own && !taken && inCode && <p className="text-xs text-muted-foreground wrap-anywhere">In code and links the name is <code className="font-mono text-code">{inCode}</code>.</p>}
    </div>
  );
}

/** A taken name is said at the field that it was made of. */
const CodeField = ({ d, set, free }: FieldProps) => <TextField label="Name in code and links" code max={CODE_MAX} help="Leave this empty to use the name above." value={d.code} onChange={(code) => set({ code })} check={hasLetters} error={ownCode(d) ? free.taken : undefined} />;

function useCopy({ template: t, onClose, onNavigate }: Props, d: Draft) {
  const copy = useTemplateCopy(t.catalog, t.name);
  const send = () =>
    copy.mutate({ display_name: d.name.trim(), name: d.code.trim() && slugOf(d.code), ...(d.connection && { connection: d.connection }) }, {
      onSuccess: ({ id }) => {
        onClose();
        onNavigate(toAutomation(id));
        toast({ text: `${quoted(d.name.trim())} is created` });
      },
    });
  return { send, busy: copy.isPending, error: copy.error };
}

interface Props {
  template: Template;
  onClose: () => void;
  onNavigate: Navigate;
}

/** Names the copy and chooses its connection. */
export function UseTemplateSheet(props: Props) {
  const { template: t, onClose } = props;
  const [start] = useState<Draft>({ name: t.name, code: "", connection: null });
  const [d, setD] = useState(start);
  const set = (change: Partial<Draft>) => setD((was) => ({ ...was, ...change }));
  const free = useFree(d);
  const { send, busy, error } = useCopy(props, d);
  const chosen = d.connection !== null || (t.choices?.length ?? 0) < 2;
  const outside = sayOutside(t);
  return (
    <Sheet
      open
      kind="small"
      title="Use this template"
      about={t.name}
      onClose={onClose}
      dirty={d !== start}
      busy={busy}
      onSubmit={() => { if (chosen && !free.taken && slugOf(d.name)) send(); }}
      failure={error && <Note tone="error" title="The automation was not created">{whyNot(error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Testing and creating…"}>Create the automation</Button></>}
    >
      {outside && <p className="text-muted-foreground wrap-anywhere">{outside}</p>}
      <NameField d={d} set={set} free={free} />
      <Connection template={t} value={d.connection} onChange={(connection) => set({ connection })} />
      <CodeField d={d} set={set} free={free} />
    </Sheet>
  );
}
