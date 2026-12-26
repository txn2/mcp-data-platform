import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { ItemLink } from "@/components/ui/values";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { HOME, linkTo, toAutomation, type Base } from "../routes";
import { quoted, slugOf, type Navigate } from "../words";
import { COPIES, pathIn, useNewAutomation, useTemplateSource, type CopyOf } from "./newAutomation";

const NAME_MAX = 200;
const TEXT_MAX = 2000;

const known = (item: PickItem | null) => (item ? [item] : []);

type Made = ReturnType<typeof useNewAutomation>;

/** Its name, and under it what it is called in code. */
export function NewName({ made: { draft, set, code, taken, refusedName } }: { made: Made }) {
  const { name } = draft;
  return (
    <div className="grid gap-1.5">
      <TextField
        label="Name"
        required
        missing="Enter a name."
        max={NAME_MAX}
        example="Weekly sales by store"
        value={name}
        onChange={(v) => set({ name: v })}
        error={refusedName}
        check={(v) => (slugOf(v) ? taken : "Use at least one letter or number.")}
      />
      {code && code !== name && !taken && !refusedName && <p className="text-xs text-muted-foreground wrap-anywhere">In code and links the name is <code className="font-mono text-code">{code}</code>.</p>}
    </div>
  );
}

function StartWith({ made: { draft, set }, go }: { made: Made; go: Navigate }) {
  const { start, template, copied, name } = draft;
  const { none, source } = useTemplateSource();
  return (
    <RadioField
      label="Start with"
      value={start}
      onChange={(v) => set({ start: v })}
      options={[
        { value: "empty", label: "An empty script", help: "You write the code yourself. The language, Starlark, is close to Python." },
        { value: "template", label: "A template", help: "A finished script from the vendor of a connected system. You get your own copy.", reason: none ? "No connected system offers a template." : undefined },
        { value: "copy", label: "A copy of an automation", help: "The copy does not start by itself until you add a schedule or another handler." },
      ]}
      under={{
        empty: <p className="text-muted-foreground">You do not write code? Describe the task to your AI assistant. It can write the automation, and it then appears in this list.</p>,
        template: <><PickOneField label="Template" required missing="Select a template." source={source} known={known(template)} value={template?.id ?? null} onChange={(_, item) => set({ template: item, name: name || (item?.name ?? "") })} />{template && <ItemLink name="See what it does, and select its connection" href={linkTo(`${HOME}/templates/${pathIn(template.id)}`)} onOpen={() => go(`${HOME}/templates/${pathIn(template.id)}`)} />}</>,
        copy: <PickOneField label="Automation to copy" required missing="Select an automation." source={COPIES} known={known(copied)} value={copied?.id ?? null} onChange={(_, item) => set({ copied: item })} />,
      }}
    />
  );
}

/** Starts an automation: from nothing, from a vendor's template, or as a copy. */
export function NewAutomationSheet({ copyOf, base, onClose, onNavigate }: {
  /** Set where it is started from the automation to copy. */
  copyOf?: CopyOf;
  base: Base;
  onClose: () => void;
  onNavigate: Navigate;
}) {
  const made = useNewAutomation(copyOf);
  const { draft, set, busy, failure } = made;
  const send = () =>
    made.send((id) => {
      onClose();
      onNavigate(toAutomation(id, "source", base));
      toast({ text: `${quoted(draft.name.trim())} is created` });
    });
  return (
    <Sheet
      open
      onClose={onClose}
      title={copyOf ? "Make a copy" : "New automation"}
      dirty={made.dirty}
      busy={busy}
      onSubmit={send}
      failure={failure && <Note tone="error" title="The automation was not created">{failure}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Creating…"}>Create and open</Button></>}
    >
      <StartWith made={made} go={onNavigate} />
      <NewName made={made} />
      {draft.start !== "template" && <TextAreaField label="Description" help="What the automation does and who uses it." max={TEXT_MAX} rows={2} value={draft.text} onChange={(v) => set({ text: v })} />}
    </Sheet>
  );
}
