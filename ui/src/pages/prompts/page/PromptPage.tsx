import { useState } from "react";

import { usePrompt } from "@/api/prompts/prompts";
import type { PromptDetail } from "@/api/prompts/types";
import { RecordOpen } from "@/components/library/RecordOpen";
import { StarOf } from "@/components/library/StarOf";
import { DetailPage, type DetailPageProps } from "@/components/ui/detail";
import { Note } from "@/components/ui/say";
import { usePlaceName } from "@/lib/goBack";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { NoAccess } from "@/pages/gate/ItemNoAccess";
import { usePersonaNames } from "../parts/usePersonaNames";
import { titleOf, titlesIn, type Home, type Navigate } from "../parts/words";
import { AboutSide } from "./AboutSide";
import { Description } from "./Description";
import { AutomationsCard } from "./AutomationsCard";
import { FilesCard } from "./FilesCard";
import { Notices } from "./Notices";
import { Sheets, type Doing } from "./Sheets";
import { RunCard } from "./RunCard";
import { PromptActions } from "./PromptActions";
import { standingOf } from "./statusLine";
import { TextCard } from "./TextCard";
import { useCopyAsAsset } from "./useCopyAsAsset";
import { VersionsCard } from "./VersionsCard";

const statusOf = (error: unknown) => (error as { status?: number } | null)?.status;

/** One prompt: how to run it, what it says, and looking after it (#3428). */
export function PromptPage({ id, home = "/prompts", onNavigate }: { id: string; home?: Home; onNavigate: Navigate }) {
  const { data, error, refetch } = usePrompt(id, home !== "/prompts");
  usePlaceName(data && titleOf(data));
  const frame = { crumbs: [{ label: "Prompts", onOpen: () => onNavigate(home) }], name: data ? titleOf(data) : "Prompt", word: "prompt" };
  if (!data && statusOf(error) === 404) return <NoAccess type="prompt" id={id} onNavigate={onNavigate} />;
  if (!data) return <DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole prompt={data} home={home} frame={frame} onNavigate={onNavigate} />;
}

function Whole({ prompt: p, home, frame, onNavigate }: { prompt: PromptDetail; home: Home; frame: Pick<DetailPageProps, "crumbs" | "name" | "word">; onNavigate: Navigate }) {
  const [doing, setDoing] = useState<Doing>(null);
  const personaOf = titlesIn(p, usePersonaNames());
  const copy = useCopyAsAsset(p);
  return (
    <>
      {home === "/prompts" && <RecordOpen kind="prompt" id={p.id} />}
      <DetailPage
        {...frame}
        {...standingOf(p, personaOf)}
        marks={home === "/prompts" && <StarOf kind="prompt" id={p.id} />}
        actions={<PromptActions prompt={p} home={home} set={setDoing} onCopy={copy.save} onNavigate={onNavigate} />}
        notice={<>
          <Notices prompt={p} personaOf={personaOf} onNavigate={onNavigate} onTakeBack={() => setDoing("take-back")} onOffer={() => setDoing("offer")} />
          {copy.saved && <Note title="A copy was saved as an asset.">Later changes to the prompt do not affect the copy. <InnerLink inText to={`/assets/${encodeURIComponent(copy.saved)}`} go={onNavigate}>Open asset</InnerLink></Note>}
        </>}
        about={<Description p={p} />}
        facts={<AboutSide prompt={p} personaOf={personaOf} onCollection={() => setDoing("collection")} onNavigate={onNavigate} />}
        mainFact={p.runs === undefined ? undefined : p.runs > 0 ? plural(p.runs, "run") : "Not run yet"}
      >
        <RunCard prompt={p} />
        <TextCard prompt={p} />
        {!p.system && <FilesCard prompt={p} onNavigate={onNavigate} />}
        <AutomationsCard automations={p.automations} hidden={p.hidden_automations} onNavigate={onNavigate} />
        {p.can.history && !p.system && <VersionsCard prompt={p} />}
      </DetailPage>
      <Sheets prompt={p} home={home} doing={doing} onClose={() => setDoing(null)} onNavigate={onNavigate} />
    </>
  );
}
