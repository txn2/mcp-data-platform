import { useState } from "react";
import { Copy, History, RotateCcw } from "lucide-react";

import { usePlatformText, type PlatformText, type TextName } from "@/api/admin/hooks/texts";
import { useName } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { CompareText } from "@/components/ui/compare";
import { LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { backWords, TextCard } from "./TextCard";
import { useWriting, type WritingState } from "./useWriting";
import { Versions } from "./Versions";
import { WhatTheyGet, WhatToWrite } from "./WhatTheyGet";
import { WORDS } from "./words";

/** Somebody else saved while this was written: whose text goes on. */
function SavedFirst({ state: { clash, text, value, replace } }: { state: WritingState }) {
  const [compare, setCompare] = useState(false);
  const name = useName(clash?.by) || clash?.by || "Somebody";
  if (!clash) return null;
  return (
    <div role="alert">
      <Note tone="warn" title={<><bdi>{name}</bdi> saved this text while you were writing.</>}>
        <p>Yours is not saved yet. If you save it, it replaces theirs. Theirs stays under “Earlier versions”.</p>
        {compare && <div className="my-2 rounded-md border bg-card p-3"><CompareText label="From theirs to yours" before={text.value} after={value} /></div>}
        <div className="mt-1.5 flex flex-wrap gap-2">
          <Button type="button" variant="outline" aria-expanded={compare} onClick={() => setCompare(!compare)}>{compare ? "Hide the difference" : "Show the difference"}</Button>
          <Button type="button" variant="outline" onClick={() => replace(null, `The field has the text of ${name} now`)}>Take theirs</Button>
        </div>
      </Note>
    </div>
  );
}

function sayState({ saving, dirty }: WritingState) {
  if (saving) return "";
  return dirty ? "Not saved yet" : "";
}

/** Save, which stays in view under a long text. */
function SaveBar({ state, onDiscard }: { state: WritingState; onDiscard: () => void }) {
  const { dirty, clash, failed, saving, waits, save } = state;
  const nothing = !dirty && !clash;
  return (
    <div role="region" aria-label="Save" className="sticky -bottom-3 z-10 -mx-3 grid grid-cols-[minmax(0,1fr)] gap-2 border-t bg-background px-3 py-2.5 sm:-bottom-6 sm:-mx-6 sm:px-6">
      {failed && <Note tone="error" title="It was not saved.">{failed.charAt(0).toUpperCase()}{failed.slice(1)} Your text is still here.</Note>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" busy={saving && "Saving…"} disabled={nothing || (waits && !saving)} onClick={save}>{failed ? "Try again" : clash ? "Save mine" : "Save"}</Button>
        <Button type="button" variant="outline" disabled={!dirty || saving} onClick={onDiscard}>Discard changes</Button>
        <span role="status" className="text-muted-foreground">{sayState(state)}</span>
      </div>
    </div>
  );
}

/** The question before the text of an administrator gives way to the original, or to nothing. */
function BackQuestion({ state: { text, dirty, write }, onClose }: { state: WritingState; onClose: () => void }) {
  const { original } = text;
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={original ? "Use the original text again?" : "Delete this text?"}
      description={
        <div className="grid gap-2">
          <p>{original ? "Assistants read the original in their next conversation:" : "Assistants get no text from you any more."}</p>
          {original && <blockquote className="max-h-60 overflow-y-auto border-l-2 pl-3 whitespace-pre-wrap text-foreground wrap-anywhere">{original}</blockquote>}
          <p>The present text stays under “Earlier versions”.{dirty && " What you have not saved is lost."}</p>
        </div>
      }
      confirmLabel={original ? "Use the original" : "Delete the text"}
      cancelLabel="Keep the text"
      destructive={!original}
      onConfirm={() => {
        onClose();
        void write(undefined, original ? "Assistants read the original text in their next conversation." : "The text is deleted.");
      }}
    />
  );
}

interface Props {
  name: TextName;
  onNavigate: (path: string) => void;
}

function Menu({ state, name, onNavigate, onBack }: Props & { state: WritingState; onBack: () => void }) {
  const { text, value } = state;
  const back = { id: "back", label: backWords(text), icon: RotateCcw, onSelect: onBack };
  const canGoBack = text.editable && text.origin === "portal";
  return (
    <ActionMenu
      label={`More for ${WORDS[name].title}`}
      groups={[
        [
          { id: "copy", label: "Copy the text", icon: Copy, reason: value ? undefined : "Nothing is written.", onSelect: () => copyText(value, "The text") },
          { id: "log", label: "Open the Change log", icon: History, onSelect: () => onNavigate(WORDS[name].log) },
        ],
        ...(canGoBack && text.original ? [[back]] : []),
      ]}
      destructive={canGoBack && !text.original ? [back] : undefined}
    />
  );
}

function Page({ name, text, onNavigate, onRetry }: Props & { text: PlatformText; onRetry: () => void }) {
  const state = useWriting(name, text);
  const [asks, setAsks] = useState<"" | "back" | "discard">("");
  const { value, dirty, replace } = state;
  const { editable, original } = state.text;
  const onBack = () => setAsks("back");
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader title={WORDS[name].title} subtitle={WORDS[name].intro} actions={<Menu name={name} state={state} onNavigate={onNavigate} onBack={onBack} />} />
      <SavedFirst state={state} />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1fr)_21rem]">
        <TextCard name={name} state={state} onBack={onBack} />
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
          <WhatTheyGet name={name} text={state.text} value={value} dirty={dirty} onRetry={onRetry} go={onNavigate} />
          {editable && <WhatToWrite name={name} go={onNavigate} />}
          {editable && <Versions name={name} original={original} value={value} editable={editable} onUse={(text) => replace(text, "The earlier text is in the field. Press “Save” to use it.")} go={onNavigate} />}
        </div>
      </div>
      {editable && <SaveBar state={state} onDiscard={() => setAsks("discard")} />}
      {asks === "back" && <BackQuestion state={state} onClose={() => setAsks("")} />}
      <ConfirmDialog
        open={asks === "discard"}
        onOpenChange={(open) => !open && setAsks("")}
        title="Discard your changes?"
        description="The text goes back to how it was last saved."
        confirmLabel="Discard changes"
        cancelLabel="Keep writing"
        onConfirm={() => {
          setAsks("");
          replace(null, "Changes discarded");
        }}
      />
    </div>
  );
}

function Opening({ name }: Pick<Props, "name">) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,1fr)_21rem]">
      <div role="status"><span className="sr-only">Loading {WORDS[name].title}</span><Card className="px-3.5 py-3"><LoadingRows rows={8} /></Card></div>
      <Card aria-hidden className="px-3.5 py-3 max-lg:hidden"><LoadingRows rows={5} /></Card>
    </div>
  );
}

/** One of the two texts that assistants read first: Description (#3445) and Agent instructions (#3446). */
export function PlatformTextPage({ name, onNavigate }: Props) {
  const text = usePlatformText(name);
  const again = () => void text.refetch();
  if (text.data) return <Page key={name} name={name} text={text.data} onNavigate={onNavigate} onRetry={again} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader title={WORDS[name].title} subtitle={WORDS[name].intro} />
      {text.isError ? <NotLoaded what="The text" still="Assistants still read it as it was last saved." onRetry={again} /> : <Opening name={name} />}
    </div>
  );
}
