import { useName } from "@/api/portal/hooks/names";
import type { PromptDetail } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import type { Draft } from "./draft";
import type { About, PromptWriting } from "./usePromptWriting";

const OFF = " The prompt is turned off, so nobody can run it until it is turned on.";

/** What becomes of the new text of a library prompt when it is saved. */
function sayText({ scope, approve, enabled }: Draft): { title: string; text: string } {
  if (scope === "personal") return { title: "Your new text is used when you save.", text: "The prompt leaves the library then, so it needs no approval." };
  if (approve && enabled) return { title: "People get your new text when you save.", text: "You approve it yourself. The same goes for the values." };
  if (approve) return { title: "Your new text is approved when you save.", text: OFF };
  if (!enabled) return { title: "Your new text waits for approval when you save.", text: OFF };
  return { title: "People get your new text after an administrator approves it.", text: "Until then, they get the text they have now. The same goes for the values. Everything else changes when you save." };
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
  return <Note title={<>This prompt belongs to <bdi>{name}</bdi>.</>}>Your change stands in the list of versions with your name.</Note>;
}

/** Another new text waits already. Whoever may read it can go on from it. */
function Waiting({ saved: { waiting }, writing: { value, change } }: { saved: PromptDetail; writing: PromptWriting }) {
  if (!waiting) return null;
  const { version, content } = waiting;
  const goOn = content !== undefined && value.text !== content;
  return (
    <Note tone="warn" title={`Version ${version} is waiting for approval already.`}>
      Below is the text in use, without that change.{" "}
      {goOn && <Button type="button" variant="link" className="px-0" onClick={() => change({ text: content, helps: { ...value.helps, ...Object.fromEntries((waiting.arguments ?? []).map((a) => [a.name, a])) } })}>Go on with version {version}</Button>}
    </Note>
  );
}
