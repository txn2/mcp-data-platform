import { useState, type ReactNode } from "react";

import { changedSince, type ChangedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import { VersionCompareText } from "@/components/reading/VersionCompareText";
import { exceedsInlineLimit } from "@/components/renderers/registry";
import { CodeFile } from "@/components/ui/code-file";
import { TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { sayWhen } from "@/lib/values";
import { useText } from "./useText";

interface Props<V extends number | string> {
  textKey: readonly unknown[];
  url: string;
  name: string;
  /** What people call it, where that is not the name of the file. */
  title?: string;
  contentType: string;
  sizeBytes: number;
  /** The version it is now: its number, or when it was last changed. */
  version: V;
  /** The most characters of a description of the change. */
  mostWhy: number;
  /** Who sees what is saved, for someone who changes what another person owns. */
  about?: ReactNode;
  whenBroken: string;
  /** Saves it as a new version. `from` is the version it was written from, or none to save over a newer one. */
  onSave: (change: { text: string; why: string; from?: V }) => Promise<unknown>;
  onDownload: () => void;
  onClose: () => void;
}

const length = (s: string) => [...s].length;

function stateOf({ isError, data }: { isError: boolean; data?: string }) {
  if (isError) return "failed" as const;
  return data === undefined ? ("loading" as const) : undefined;
}

const WhyField = ({ value, onChange, most, over }: { value: string; onChange: (why: string) => void; most: number; over: number }) => (
  <TextField label="Describe the change" max={most} value={value} onChange={onChange} check={() => (over > 0 ? `${over} characters too many. The text can have ${most} characters.` : "")} />
);

const sayBy = ({ by }: ChangedSince) => by || "Somebody else";

/** A newer version was saved by somebody else while this text was written. */
const newerWords = (by: string, at?: string) => ({
  title: `${by} saved a newer version${at ? ` ${sayWhen(new Date(at))}` : ""}.`,
  kept: `The version by ${by} stays in the list of versions.`,
});

function useWhoSaved(first: ChangedSince | null): string {
  const name = useName(first?.by);
  return first ? name || sayBy(first) : "";
}

/**
 * Writing in a document in its own place in the portal: with the reason for
 * the change, and without losing either text when somebody saved first.
 */
export function TextEditor<V extends number | string>({ textKey, url, name, title, contentType, sizeBytes, version, mostWhy, about, whenBroken, onSave, onDownload, onClose }: Props<V>) {
  const large = exceedsInlineLimit(contentType, sizeBytes, name);
  // Read once: what somebody else saves meanwhile must not change the text under the cursor.
  const [from] = useState(version);
  const read = useText([...textKey, "edited", from], url, !large);
  const [why, setWhy] = useState("");
  const [first, setFirst] = useState<ChangedSince | null>(null);
  const [mine, setMine] = useState<string | null>(null);
  const by = useWhoSaved(first);
  const over = length(why) - mostWhy;

  const save = (anyway = false) => async (text: string) => {
    try {
      await onSave({ text, why, from: anyway ? undefined : from });
    } catch (e) {
      setFirst(changedSince(e));
      throw e;
    }
    toast({ text: "Saved as a new version" });
    onClose();
  };
  const state = large ? { tooLarge: sizeBytes } : stateOf(read);
  return (
    <>
      <CodeFile
        key={state === undefined ? "open" : "waiting"}
        className="rounded-lg border md:h-full"
        name={name}
        title={title}
        contentType={contentType}
        text={read.data ?? ""}
        state={state}
        startEditing
        whenBroken={whenBroken}
        onBack={onClose}
        onRetry={() => void read.refetch()}
        onDownload={onDownload}
        onSave={save()}
        held={over > 0 ? "The description of the change is too long." : undefined}
        extra={(dirty) => (
          <>
            {about && <p className="text-muted-foreground">{about}</p>}
            {(dirty || why) && <WhyField value={why} onChange={setWhy} most={mostWhy} over={over} />}
          </>
        )}
        newer={first ? {
          ...newerWords(by, first.at),
          onCompare: setMine,
          onKeep: save(true),
          onUse: onClose,
        } : undefined}
      />
      {mine !== null && <VersionCompareText url={url} textKey={textKey} name={title || name} by={by} mine={mine} onClose={() => setMine(null)} />}
    </>
  );
}
