import * as React from "react";

import { useInUse, useUseAgain, type Change, type ChangeDetail } from "@/api/admin/hooks/changes";
import { changedSince } from "@/api/changes";
import { pageOf } from "@/api/list";
import { useName } from "@/api/portal/hooks/names";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { CompareText } from "@/components/ui/compare";
import { TextBox } from "@/components/ui/document-parts";
import { whyNot } from "@/lib/discussion";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { sayDate } from "@/lib/values";
import { ToolList } from "./ToolNames";

/** The names in a stored list of hidden tools. */
function namesIn(value: string): string[] {
  const list: unknown = JSON.parse(value);
  return Array.isArray(list) ? list.map(String) : [];
}

function What({ isList, now, value }: { isList: boolean; now?: string; value: string }) {
  if (isList) return <><p>Assistants are not told about these tools:</p>{namesIn(value).length ? <ToolList names={namesIn(value)} /> : <p>None. Every tool is shown.</p>}</>;
  if (now === undefined) return <><p>It replaces the original text.</p><TextBox label="The text">{value}</TextBox></>;
  return <><p>This changes in the text that is used now:</p><CompareText label="What changes in the text" before={now} after={value} /></>;
}

function useSomebodyElse(change?: Change): string | undefined {
  const name = useName(change?.by);
  return change && (name || change.by || "somebody");
}

/** Asks before an earlier text is used again, and shows what that changes. */
export function UseAgainQuestion({ change, use, state, onShow, onClose }: {
  change: ChangeDetail;
  use: NonNullable<ChangeDetail["use"]>;
  state: ListState;
  onShow: OpenRow["onStep"];
  onClose: () => void;
}) {
  const again = useUseAgain(state);
  const newest = useInUse(state);
  // What was asked about stays, whatever is read again behind the question.
  const [{ key, value, at, version, now }] = React.useState(use);
  const used = newest.data ? { version: newest.data.version, now: newest.data.text } : { version, now };
  const word = change.tools ? "list" : "text";
  const what = `${word} of ${sayDate(new Date(at))}`;
  const [failed, setFailed] = React.useState("");
  const theirs = useSomebodyElse(newest.data?.change);

  const run = async () => {
    setFailed("");
    try {
      const { change: made } = await again.mutateAsync({ key, value, ...used, said: `The ${what} is used again` });
      onClose();
      if (!made) return;
      const { position } = made.place;
      onShow(String(made.id), position > 0 ? { page: pageOf(position) } : EMPTY_LIST);
    } catch (e) {
      if (!changedSince(e)) setFailed(`Nothing was changed: ${whyNot(e)}`);
      // The question goes on with what they saved.
      else await newest.mutateAsync(change.thing);
    }
  };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={`Use the ${what} again?`}
      confirmLabel={`Use this ${word}`}
      cancelLabel="Keep what is used now"
      error={failed || (theirs && `Nothing was changed: ${theirs} saved another ${word} since you opened this.`)}
      onConfirm={run}
      description={
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
          <What isList={Boolean(change.tools)} value={value} now={used.now} />
          <p>Assistants get it in their next conversation. {used.now !== undefined && `The ${word} used until now stays in the change log.`}</p>
        </div>
      }
    />
  );
}
