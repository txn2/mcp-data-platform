import { useName } from "@/api/portal/hooks/names";
import type { PromptDetail } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import type { Draft } from "./draft";
import type { About, PromptWriting } from "./usePromptWriting";

const OFF = " The prompt is turned off and cannot be run until it is turned on.";

/** What becomes of the new text of a library prompt when it is saved. */
function sayText({ scope, approve, enabled }: Draft): { title: string; text: string } {
  if (scope === "personal") return { title: "The new text is used as soon as you save.", text: "The prompt is removed from the library, so no approval is needed." };
  if (approve && enabled) return { title: "The new text is available as soon as you save.", text: "As an administrator you approve the text and values yourself." };
  if (approve) return { title: "The new text is approved when you save.", text: OFF };
  if (!enabled) return { title: "The new text needs approval after you save.", text: OFF };
  return { title: "The new text is available after an administrator approves it.", text: "Until then, the current text and values are used. All other changes apply when you save." };
}

/** What to know before writing: whose prompt it is, and who gets the new text when. */
export function BeforeYouSave({ about: { saved }, writing }: { about: About; writing: PromptWriting }) {
  if (!saved) return null;
  if (!saved.library) return saved.mine ? null : <Theirs owner={saved.owner} />;
  const { title, text } = sayText(writing.value);
  return <><Note title={title}>{text}</Note><Waiting saved={saved} writing={writing} /></>;
}

function Theirs({ owner }: { owner: string }) {
  const name = useName(owner) ?? owner;
  return <Note title={<>This prompt belongs to <bdi>{name}</bdi>.</>}>Your change is recorded in the version history with your name.</Note>;
}

/** Another new text waits already. Whoever may read it can go on from it. */
function Waiting({ saved: { waiting }, writing: { value, change } }: { saved: PromptDetail; writing: PromptWriting }) {
  if (!waiting) return null;
  const { version, content } = waiting;
  const goOn = content !== undefined && value.text !== content;
  return (
    <Note tone="warn" title={`Version ${version} is already waiting for approval.`}>
      The current text is shown below, without that change.{" "}
      {goOn && <Button type="button" variant="link" className="px-0" onClick={() => change({ text: content, helps: { ...value.helps, ...Object.fromEntries((waiting.arguments ?? []).map((a) => [a.name, a])) } })}>Continue with version {version}</Button>}
    </Note>
  );
}
