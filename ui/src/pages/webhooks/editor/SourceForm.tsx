import * as React from "react";

import type { WebhookSource } from "@/api/admin/types";
import { OpenFields, SaveBar } from "@/components/patterns/SaveBar";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SwitchField } from "@/components/ui/choice-field";
import { Form, type OpenField } from "@/components/ui/form";
import { Note } from "@/components/ui/say";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useSaveKey } from "@/lib/useSaveKey";
import { CardsOf } from "./CardsOf";
import { SourceEditorContext, useSourceEditor, type SourceEditor } from "./context";
import { kindOf, waitsForPerson, type Draft } from "./draft";
import { readExample } from "./example";
import { ExampleCard } from "./ExampleCard";
import { KindRow } from "./KindPick";
import { LimitsCard } from "./LimitsCard";
import { NameCard } from "./NameCard";
import { exampleOfDatabase } from "./parts";
import type { Refusal } from "./refusal";
import { secretName } from "./sender";
import { SourceSaved } from "./SourceSaved";
import { useSavingSource } from "./useSavingSource";
import { useSourceDraft } from "./useSourceDraft";

interface Props {
  first: Draft;
  saved?: WebhookSource;
  /** The form whose answers these are. */
  form?: string;
  /** The part that somebody came for: "password" or "example". */
  at?: string;
  /** Goes back to the choice of the kind, with the name and the connection. */
  onKind?: (draft: Draft) => void;
  onNavigate: (path: string) => void;
  /** Where Cancel goes. */
  back: string;
}

function Refused({ refusal: { title, text, said } }: { refusal: Refusal }) {
  const box = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => box.current?.focus(), []);
  return <div ref={box} tabIndex={-1} role="alert" className="outline-none"><Note tone="error" title={title}>{text}{said && <p className="mt-1 text-xs wrap-anywhere">{said}</p>}</Note></div>;
}

const OFF: Record<string, string> = {
  http: "While the source is off, requests are answered with status 404. Events sent then are lost, unless the sender sends them again.",
  form: "While the source is off, the form cannot be submitted.",
  imap: "While the source is off, the portal does not check the mailbox. The messages stay there.",
  notify: "While the source is off, notifications are lost.",
  outbox: "While the source is off, rows stay in the table.",
};

function OnCard() {
  const { draft, start, kind, set } = useSourceEditor();
  const waits = waitsForPerson(start, draft);
  return (
    <SectionCard title="Status">
      <SwitchField label="Receive events" help={OFF[kind === "postgres" ? (draft.config.postgres?.mode ?? "outbox") : kind]} reason={waits ? "You can turn on the source after the password is entered." : undefined} value={draft.enabled && !waits} onChange={(enabled) => set({ enabled })} />
    </SectionCard>
  );
}

const Column = ({ children }: { children: React.ReactNode }) => <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">{children}</div>;

/** Goes to the part of the form that a link named. */
function useStartAt(page: React.RefObject<HTMLElement | null>, at?: string) {
  React.useEffect(() => {
    const part = at ? page.current?.querySelector(`[data-part="${CSS.escape(at)}"]`) : null;
    part?.scrollIntoView({ block: "start" });
    part?.querySelector<HTMLElement>("input:not([type=radio]), textarea, button")?.focus({ preventScroll: true });
  }, [page, at]);
}

/** What still stops the save, beside the form where there is room for it. */
function Left({ open }: { open: OpenField[] }) {
  if (open.length === 0) return null;
  return (
    <SectionCard title="Next steps" className="max-lg:hidden">
      <div className="grid gap-3"><OpenFields title="Missing information" fields={open.filter((f) => f.needed)} /><OpenFields title="Needs correction" fields={open.filter((f) => !f.needed)} /></div>
    </SectionCard>
  );
}

const nothing = () => {};
const REFUSED = "All required fields are filled in, but the example request would be rejected.";
const MAKING = "Creating the table and checking that events can be stored.";

/** What is typed, the example that it is tried with, and the save. */
function useSourceForm({ first, saved }: Pick<Props, "first" | "saved">) {
  const state = useSourceDraft(first, secretName);
  const { start, draft, change, changes } = state;
  const [request, setRequest] = React.useState("");
  const kind = kindOf(draft);
  const mode = draft.config.postgres?.mode;
  const example = React.useMemo(() => (kind === "postgres" ? exampleOfDatabase(mode) : readExample(request)), [kind, mode, request]);
  const editor: SourceEditor = { kind, isNew: !saved, saved, start, draft, ...change, example };
  const saving = useSavingSource(saved, state);
  const typed = changes.length > 0 || request !== "" || (editor.isNew && draft.name !== "");
  useUnsavedChangesGuard(typed && !saving.done);
  return { editor, saving, changes, round: state.round, request, setRequest };
}

/** The settings of one webhook source, with trying them beside it (#3491 to #3493). */
export function SourceForm({ first, saved, form, at, onKind, onNavigate, back }: Props) {
  const { editor, saving, changes, round, request, setRequest } = useSourceForm({ first, saved });
  const { isNew, draft, kind } = editor;
  const [refused, setRefused] = React.useState(false);
  const [open, setOpen] = React.useState<OpenField[]>([]);
  const page = React.useRef<HTMLDivElement>(null);
  const sends = !saving.busy && (isNew || changes.length > 0);
  useSaveKey(() => { if (sends) page.current?.querySelector("form")?.requestSubmit(); });
  useStartAt(page, at);
  if (saving.done) return <SourceSaved saved={saving.done} start={editor.start} draft={draft} isNew={isNew} go={onNavigate} />;
  const example = <div data-part="example"><ExampleCard request={request} onRequest={setRequest} onRefused={setRefused} /></div>;
  return (
    <SourceEditorContext value={editor}>
      <div ref={page}>
        <Form onSubmit={sends ? saving.send : nothing} onOpenFields={setOpen}>
          <CardsOf editor={editor} example={example}>
            {({ main, aside, rest }) => (
              <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1fr)_minmax(17rem,22rem)] lg:grid-rows-[auto_1fr]" inert={saving.busy}>
                <Column>
                  {saving.refused && <Refused refusal={saving.refused} />}
                  {saving.clash}
                  <KindRow form={form} changes={changes} onKind={onKind && (() => onKind(draft))} />
                  <Column key={round}><NameCard />{main}</Column>
                </Column>
                <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3 lg:col-start-2 lg:row-span-2 lg:row-start-1">{aside}<Left open={open} /></div>
                <Column key={round}>{rest}<LimitsCard open={kind === "form"} /><OnCard /></Column>
              </div>
            )}
          </CardsOf>
          <SaveBar add="Add source" isNew={isNew} dirty={changes.length > 0} busy={saving.busy} busyText={isNew ? MAKING : ""} changes={changes} open={open} fine={refused ? REFUSED : undefined} onCancel={() => onNavigate(back)} />
        </Form>
      </div>
    </SourceEditorContext>
  );
}
