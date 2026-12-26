import * as React from "react";
import { History, RotateCcw } from "lucide-react";

import type { ChangeDetail, useChange } from "@/api/admin/hooks/changes";
import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { ShowAs, TextBox } from "@/components/ui/document-parts";
import { ListSheet } from "@/components/ui/list-sheet";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { sayDateAndHour, sayMomentInFull } from "@/lib/values";
import { ActionMark } from "./ActionMark";
import { ToolNames } from "./ToolNames";
import { UseAgainQuestion } from "./UseAgainQuestion";
import { hasFields, OPEN_WORDS } from "./words";

/** One change, whole, beside the list. */
export function ChangeSheet({ item, id, state, onShow, onNavigate, ...sheet }: ReturnType<typeof useChange> & {
  id: string;
  state: ListState;
  /** Shows another change in its place. */
  onShow: OpenRow["onStep"];
  onNavigate: (path: string) => void;
}) {
  // Kept through Previous and Next: whoever compares goes on comparing.
  const [view, setView] = React.useState<View>("difference");
  return (
    <ListSheet {...sheet} id={id} icon={History} title={!item || !hasFields(item) ? "Change" : item.kind_name} name={item?.name} what="This change">
      {item && (
        <>
          <About change={item} />
          <section className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
            <h3 className="font-semibold">{sayWhat(item)}</h3>
            {hasFields(item) || item.kind === "other" ? <Fields change={item} /> : <TextChange change={item} view={view} onView={setView} />}
          </section>
          <Ways change={item} state={state} onShow={onShow} onNavigate={onNavigate} />
        </>
      )}
    </ListSheet>
  );
}

function sayWhat(change: ChangeDetail) {
  if (hasFields(change) && change.action === "created") return "Values";
  return change.action === "deleted" ? "Deleted values" : "Changes";
}

function About({ change: { name, action, at, by } }: { change: ChangeDetail }) {
  const person = useName(by) ?? by;
  return (
    <div className="grid gap-1.5">
      <h3 className="text-base font-semibold wrap-anywhere">{name}</h3>
      <p>
        <ActionMark action={action} />{" "}
        <span className="text-muted-foreground wrap-anywhere">{by && <>by <bdi>{person}</bdi>, </>}<time dateTime={at} title={sayMomentInFull(new Date(at))}>{sayDateAndHour(new Date(at))}</time></span>
      </p>
      {!by && <p className="text-muted-foreground">The details of this change are not in the log.</p>}
    </div>
  );
}

function Fields({ change: { fields, kind, summary } }: { change: ChangeDetail }) {
  if (kind === "other") return <p>{summary}</p>;
  if (fields.length === 0) return <p>Saved without changes.</p>;
  return (
    <>
      <ul aria-label="Fields" className="flex flex-wrap gap-1.5">
        {fields.map((f) => <li key={f} className="rounded-sm border px-2 py-1 wrap-anywhere">{f === "other fields" ? <>Other fields <span className="text-muted-foreground">unknown for this type</span></> : f}</li>)}
      </ul>
      <p className="text-muted-foreground">The log lists only the names of the fields, because some of the values are secret.</p>
    </>
  );
}

type View = "difference" | "before" | "after";

function TextChange({ change, view, onView }: { change: ChangeDetail; view: View; onView: (view: View) => void }) {
  if (change.tools && change.action !== "original") return <ToolNames key={change.id} tools={change.tools} />;
  const { before, after } = change.text ?? {};
  if (after === undefined) return <Original before={before} tools={change.tools?.shown} />;
  if (before === undefined) return <First first={change.first} text={after} />;
  return <BothTexts before={before} after={after} view={view} onView={onView} />;
}

function First({ first, text }: { first: boolean; text: string }) {
  return (
    <>
      <p className="text-muted-foreground">{first ? "This is the first change in the log." : "Before this change, the original text was used."} The previous text is not available.</p>
      <TextBox label="Text">{text}</TextBox>
    </>
  );
}

function BothTexts({ before, after, view, onView }: { before: string; after: string; view: View; onView: (view: View) => void }) {
  return (
    <>
      <div><ShowAs label="View" value={view} onChange={onView} options={[{ value: "difference", label: "Difference" }, { value: "before", label: "Before" }, { value: "after", label: "After" }]} /></div>
      {view === "difference" ? <CompareText label="Text changes" before={before} after={after} /> : <TextBox label={view === "before" ? "Previous text" : "New text"}>{view === "before" ? before : after}</TextBox>}
    </>
  );
}

/** The text that was written here was deleted. */
function Original({ before, tools }: { before?: string; tools?: string[] }) {
  if (tools) return <ToolNames tools={{ hidden: [], shown: tools, all: [] }} />;
  return (
    <>
      <p>Assistants use the original text again. The original text is not in the log.</p>
      {before !== undefined && <><h4 className="font-semibold">Deleted text</h4><TextBox label="Deleted text">{before}</TextBox></>}
    </>
  );
}

interface WaysProps {
  change: ChangeDetail;
  state: ListState;
  onShow: OpenRow["onStep"];
  onNavigate: (path: string) => void;
}

/** What can be done from here: use a text again, or go to where the thing is set. */
function Ways({ onNavigate, ...props }: WaysProps) {
  const { change: { use, page, kind } } = props;
  return (
    <>
      {(use || page) && (
        <div className="flex flex-wrap items-center gap-2">
          {use && <UseAgain {...props} use={use} />}
          {page && <Button asChild variant={use ? "link" : "outline"}><a href={inBase(page)} onClick={openHere(() => onNavigate(page))}>{OPEN_WORDS[kind]}</a></Button>}
        </div>
      )}
      <Since {...props.change} />
    </>
  );
}

/** What became of the thing after this change. */
function Since({ gone, action, newest, use, tools, text }: ChangeDetail) {
  if (gone && action !== "deleted") return <p className="text-muted-foreground">This item was deleted later.</p>;
  if (newest && (use || tools || text)) return <p className="text-muted-foreground">This is the latest version and is in use.</p>;
  return null;
}

function UseAgain({ change, use, ...question }: Omit<WaysProps, "onNavigate"> & { use: NonNullable<ChangeDetail["use"]> }) {
  const [asks, setAsks] = React.useState(false);
  const text = change.tools ? "list" : "text";
  return (
    <>
      <Button type="button" variant="outline" onClick={() => setAsks(true)}><RotateCcw aria-hidden />{change.newest ? `Restore the previous ${text}…` : `Restore this ${text}…`}</Button>
      {asks && <UseAgainQuestion {...question} change={change} use={use} onClose={() => setAsks(false)} />}
    </>
  );
}
