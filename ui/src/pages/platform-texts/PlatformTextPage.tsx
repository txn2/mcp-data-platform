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
  const name = useName(clash?.by) || clash?.by || "Someone";
  if (!clash) return null;
  return (
    <div role="alert">
      <Note tone="warn" title={<><bdi>{name}</bdi> saved a new version while you were editing.</>}>
        <p>Your changes are not saved yet. If you save, they replace the new version. The new version is kept under “Earlier versions”.</p>
        {compare && <div className="my-2 rounded-md border bg-card p-3"><CompareText label="Changes from the new version to yours" before={text.value} after={value} /></div>}
        <div className="mt-1.5 flex flex-wrap gap-2">
          <Button type="button" variant="outline" aria-expanded={compare} onClick={() => setCompare(!compare)}>{compare ? "Hide differences" : "Show differences"}</Button>
          <Button type="button" variant="outline" onClick={() => replace(null, `The version of ${name} was copied to the field`)}>Use the new version</Button>
        </div>
      </Note>
    </div>
  );
}

function sayState({ saving, dirty }: WritingState) {
  if (saving) return "";
  return dirty ? "Not saved" : "";
}

/** Save, which stays in view under a long text. */
function SaveBar({ state, onDiscard }: { state: WritingState; onDiscard: () => void }) {
  const { dirty, clash, failed, saving, waits, save } = state;
  const nothing = !dirty && !clash;
  return (
    <div role="region" aria-label="Save" className="sticky -bottom-3 z-10 -mx-3 grid grid-cols-[minmax(0,1fr)] gap-2 border-t bg-background px-3 py-2.5 sm:-bottom-6 sm:-mx-6 sm:px-6">
      {failed && <Note tone="error" title="The text could not be saved.">{failed.charAt(0).toUpperCase()}{failed.slice(1)} Your text is still in the field.</Note>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" busy={saving && "Saving…"} disabled={nothing || (waits && !saving)} onClick={save}>{failed ? "Try again" : clash ? "Save my version" : "Save"}</Button>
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
      title={original ? "Restore the original text?" : "Delete this text?"}
      description={
        <div className="grid gap-2">
          <p>{original ? "Assistants use the original text from their next conversation:" : "Assistants no longer receive a text from you."}</p>
          {original && <blockquote className="max-h-60 overflow-y-auto border-l-2 pl-3 whitespace-pre-wrap text-foreground wrap-anywhere">{original}</blockquote>}
          <p>The current text is kept under “Earlier versions”.{dirty && " Unsaved changes are lost."}</p>
        </div>
      }
      confirmLabel={original ? "Restore original" : "Delete text"}
      cancelLabel="Cancel"
      destructive={!original}
      onConfirm={() => {
        onClose();
        void write(undefined, original ? "The original text was restored. Assistants use it from their next conversation." : "The text was deleted.");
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
      label={`More actions for ${WORDS[name].title}`}
      groups={[
        [
          { id: "copy", label: "Copy text", icon: Copy, reason: value ? undefined : "There is no text.", onSelect: () => copyText(value, "The text") },
          { id: "log", label: "Open change log", icon: History, onSelect: () => onNavigate(WORDS[name].log) },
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
          {editable && <Versions name={name} original={original} value={value} editable={editable} onUse={(text) => replace(text, "The earlier version was copied to the field. Select “Save” to use it.")} go={onNavigate} />}
        </div>
      </div>
      {editable && <SaveBar state={state} onDiscard={() => setAsks("discard")} />}
      {asks === "back" && <BackQuestion state={state} onClose={() => setAsks("")} />}
      <ConfirmDialog
        open={asks === "discard"}
        onOpenChange={(open) => !open && setAsks("")}
        title="Discard your changes?"
        description="The last saved text is restored."
        confirmLabel="Discard changes"
        cancelLabel="Keep editing"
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
      {text.isError ? <NotLoaded what="The text" still="Assistants still use the last saved text." onRetry={again} /> : <Opening name={name} />}
    </div>
  );
}
