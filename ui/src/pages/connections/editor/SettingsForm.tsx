import * as React from "react";

import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { SaveBar } from "@/components/patterns/SaveBar";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Form } from "@/components/ui/form";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { CheckCard } from "./CheckCard";
import { textOf } from "./config";
import { EditorContext } from "./context";
import { KindCard } from "./KindCard";
import { DatabaseFields } from "./kinds/DatabaseFields";
import { S3Fields } from "./kinds/S3Fields";
import { TrinoFields } from "./kinds/TrinoFields";
import { ApiFields, GraphqlFields, McpFields } from "./kinds/WebFields";
import { NameField } from "./NameFields";
import { addressKey } from "./names";
import type { Refusal } from "./refusal";
import { SavedPage } from "./SavedPage";
import { SignInCard } from "./SignInCard";
import { UnusedCard } from "./UnusedCard";
import { useEditorState, type EditorInput } from "./useEditorState";

const FIELDS: Record<ConnectionKind, React.ComponentType> = { trino: TrinoFields, s3: S3Fields, appdb: DatabaseFields, mcp: McpFields, graphql: GraphqlFields, api: ApiFields };
const LONGEST = 4000;

interface Props extends EditorInput {
  /** Goes back to the choice of the kind. */
  onKind?: () => void;
  onNavigate: (path: string) => void;
  /** Where Cancel goes. */
  back: string;
}

function Refused({ refusal }: { refusal: Refusal }) {
  const box = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => box.current?.focus(), [refusal]);
  return (
    <div ref={box} tabIndex={-1} role="alert" className="outline-none">
      <Note tone="error" title={refusal.title}>{refusal.text}{refusal.said && <p className="mt-1 font-mono text-xs wrap-anywhere">{refusal.said}</p>}</Note>
    </div>
  );
}

/** The name of a new connection, and what assistants read about it. */
function WordsCard({ kind, address, isNew, words, onWords }: Pick<Props, "kind" | "words" | "onWords"> & { address: string; isNew: boolean }) {
  // One that was longer before there was a limit can stay.
  const [longest] = React.useState(() => Math.max(LONGEST, words.description.length));
  return (
    <SectionCard title={isNew ? "Name and description" : "About this connection"}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
        {isNew && <NameField kind={kind} address={address} name={words.name} onChange={(name) => onWords({ ...words, name })} />}
        <TextAreaField
          label="Description" rows={4} max={longest} value={words.description} onChange={(description) => onWords({ ...words, description })}
          help="Assistants use the description to decide when to use this connection. Describe what it contains and what it does not contain. Markdown is supported."
        />
      </div>
    </SectionCard>
  );
}

/** Name, description and settings of one connection, with trying them beside it (#3470). */
export function SettingsForm({ onKind, onNavigate, back, ...input }: Props) {
  const { kind, words, onWords } = input;
  const { isNew, name, editor, draft, check, saving, signIn, open, setOpen, page, dirty, saveFirst, send } = useEditorState(input);
  if (saving.saved) return <SavedPage kind={kind} name={name} isNew={isNew} saved={saving.saved} config={draft.config} signIn={signIn} go={onNavigate} />;
  const Fields = FIELDS[kind];
  return (
    <EditorContext value={editor}>
      <div ref={page}>
        <Form onSubmit={send} onOpenFields={setOpen}>
          <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1fr)_minmax(17rem,22rem)]" inert={saving.busy}>
            <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
              {saving.refused && <Refused refusal={saving.refused} />}
              {saving.clash}
              <KindCard kind={kind} typed={draft.changed} onKind={onKind} />
              <WordsCard kind={kind} address={textOf(draft.config, addressKey(kind))} isNew={isNew} words={words} onWords={onWords} />
              <SectionCard title="Settings"><div key={draft.round} className="grid grid-cols-[minmax(0,1fr)] gap-5"><Fields /></div></SectionCard>
            </div>
            <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
              <CheckCard check={check} open={open} busy={saving.busy} isNew={isNew} />
              <SignInCard signIn={signIn} first={isNew || dirty} onSaveFirst={saveFirst(true)} />
              <UnusedCard />
            </div>
          </div>
          <SaveBar add="Add connection" isNew={isNew} dirty={dirty} busy={saving.busy} changes={draft.changes} open={open} onSave={saveFirst(false)} onCancel={() => onNavigate(back)} />
        </Form>
      </div>
    </EditorContext>
  );
}
