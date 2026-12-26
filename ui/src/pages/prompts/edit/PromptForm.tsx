import { useRef } from "react";

import { usePrompt } from "@/api/prompts/prompts";
import type { PromptDetail } from "@/api/prompts/types";
import type { EditorHold } from "@/components/MarkdownEditor";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Form } from "@/components/ui/form";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { usePlaceName } from "@/lib/goBack";
import { NoAccess } from "@/pages/gate/ItemNoAccess";
import { FromBefore, SavedFirst } from "@/pages/knowledge/parts/Writing";
import { quoted, titleOf, toPrompt, type Home, type Navigate } from "../parts/words";
import { asText } from "./draft";
import { NameCard } from "./NameCard";
import { PeopleCard } from "./PeopleCard";
import { SaveBar } from "./SaveBar";
import { ChangeCard, FilesCard, FindingCard } from "./SideCards";
import { BeforeYouSave } from "./BeforeYouSave";
import { usePromptWriting } from "./usePromptWriting";
import { ValuesCard } from "./ValuesCard";
import { WriteCard } from "./WriteCard";

interface Props {
  /** Left out for a new prompt. */
  id?: string;
  home?: Home;
  onNavigate: Navigate;
}

const LIST = "/prompts";

/** Writes a new prompt, or changes one (#3429, #3451). */
export function PromptForm({ id, home = LIST, onNavigate }: Props) {
  usePlaceName(id ? undefined : "New prompt");
  return id ? <Change id={id} home={home} onNavigate={onNavigate} /> : <Editor home={home} admin={home !== LIST} onNavigate={onNavigate} />;
}

function Change({ id, home, onNavigate }: { id: string; home: Home; onNavigate: Navigate }) {
  const { data, error, refetch } = usePrompt(id, home !== LIST);
  if (data?.can.edit) return <Editor saved={data} home={home} admin={home !== LIST || data.library || !data.mine} onNavigate={onNavigate} />;
  if ((error as { status?: number } | null)?.status === 404) return <NoAccess type="prompt" id={id} onNavigate={onNavigate} />;
  return (
    <div className="grid max-w-190 gap-3">
      <PageHeader crumbs={[{ label: "Prompts", onOpen: () => onNavigate(home) }]} title={data ? titleOf(data) : "Edit prompt"} />
      <Card className="px-5 py-0">{data ? <NotYours prompt={data} onNavigate={onNavigate} /> : <Reading failed={error !== null} onAgain={() => void refetch()} />}</Card>
    </div>
  );
}

const Reading = ({ failed, onAgain }: { failed: boolean; onAgain: () => void }) => (failed ? <NotLoaded what="This prompt" onRetry={onAgain} /> : <Loading />);

const NotYours = ({ prompt, onNavigate }: { prompt: PromptDetail; onNavigate: Navigate }) => (
  <Say title="You cannot edit this prompt" actions={<Button type="button" variant="outline" onClick={() => onNavigate(toPrompt(prompt.id))}>Open prompt</Button>}>
    {prompt.system ? "This prompt is part of the portal configuration." : "Only the owner can edit a personal prompt, and only an administrator can edit a prompt in the library."}
  </Say>
);

function Editor({ saved, home, admin, onNavigate }: { saved?: PromptDetail; home: Home; admin: boolean; onNavigate: Navigate }) {
  const about = { saved, admin };
  const writing = usePromptWriting({ ...about, home, onNavigate });
  const editor = useRef<EditorHold | null>(null);
  const form = useRef<HTMLFormElement>(null);
  const crumbs = [{ label: "Prompts", onOpen: () => onNavigate(home) }, ...(saved ? [{ label: titleOf(saved), onOpen: () => onNavigate(toPrompt(saved.id, home)) }] : [])];
  return (
    <div className="@container grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader crumbs={crumbs} title={saved ? `Edit ${quoted(titleOf(saved))}` : "New prompt"} subtitle={!saved && !admin && "New prompts are visible only to you. You can share them later."} />
      <FromBefore {...writing} />
      <SavedFirst state={writing} word="prompt" read={asText} />
      <BeforeYouSave about={about} writing={writing} />
      <Form ref={form} className="gap-3.5" onSubmit={() => { if (!writing.clash) void writing.save(); }}>
        <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 @4xl:grid-cols-[minmax(0,1fr)_21rem]">
          <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
            <NameCard about={about} writing={writing} />
            <WriteCard writing={writing} editor={editor} onSave={() => form.current?.requestSubmit()} />
            <ValuesCard writing={writing} editor={editor} />
          </div>
          <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
            {admin && <PeopleCard about={about} writing={writing} />}
            <FindingCard about={about} writing={writing} />
            <FilesCard about={about} writing={writing} />
            <ChangeCard about={about} writing={writing} />
          </div>
        </div>
        <SaveBar about={about} writing={writing} />
      </Form>
    </div>
  );
}
