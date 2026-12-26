import { useState } from "react";

import { useSourcePage, type SourcePage as Source } from "@/api/admin/hooks/webhookList";
import { isRereading, useSourceDetail, useSourceFile } from "@/api/admin/hooks/webhookSource";
import type { WebhookSourceDetail } from "@/api/admin/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { DetailPage } from "@/components/ui/detail";
import { usePlaceName } from "@/lib/goBack";
import { toast } from "@/lib/toast";
import { Loaded } from "@/pages/connections/parts";
import { folderAddress } from "@/pages/projects/resources/keptAt";
import { useTurnOn } from "../shared/TurnOff";
import { PAGE } from "../words";
import { Asking } from "./Asking";
import { CameIn, NothingYet } from "./CameIn";
import { DatabaseCard } from "./DatabaseCard";
import { EventsCard } from "./EventsCard";
import { FilesCard } from "./FilesCard";
import { FoldersCard } from "./FoldersCard";
import { FormCard } from "./FormCard";
import { MailboxCard } from "./MailboxCard";
import { RefusedCard } from "./RefusedCard";
import { RereadCard } from "./RereadCard";
import { SenderCard } from "./SenderCard";
import { Address, Line, SourceActions, standing, type Asked } from "./SourceHead";
import { Trouble } from "./Trouble";

interface Props {
  name: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

const frameOf = ({ name, onNavigate }: Props) => ({ crumbs: [{ label: "Webhooks", onOpen: () => onNavigate(PAGE) }], name, word: "source" });
const isMissing = (error: unknown) => (error as { status?: number } | null)?.status === 404;

/** One webhook source: whether events arrive, what is wrong, where they are kept, and what the sender has to match (#3494 to #3497). */
export function SourcePage(props: Props) {
  const { name } = props;
  const { data, error, refetch } = useSourcePage(name);
  const [deleted, setDeleted] = useState(false);
  usePlaceName(name);
  if (deleted || (!data && isMissing(error))) return <DetailPage {...frameOf(props)} gone={{ kind: "deleted", by: deleted ? "Its events, files and table were deleted." : "It was deleted, or the link is incorrect." }} />;
  if (!data) return <DetailPage {...frameOf(props)} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
  return <Whole {...props} source={data} onDeleted={() => setDeleted(true)} />;
}

/** Where its files are among the resources: found by one of them, since a file of administrators can be in one of several places. */
function useFilesAt(name: string, detail?: WebhookSourceDetail): string | undefined {
  const some = Boolean(detail?.status.last_compacted_window);
  const { data: file } = useSourceFile(name, some);
  if (file) return folderAddress([file.scope, ...(file.scope === "global" ? [] : [file.scope_id]), "webhooks", name].join("/"));
  const persona = detail?.source.config.persona;
  return some && persona ? folderAddress(`persona/${persona}/webhooks/${name}`) : undefined;
}

function noAgain(source: Source, detail?: WebhookSourceDetail): string | undefined {
  if (!source.enabled) return "Turn on the source first.";
  return isRereading(detail?.reread) ? "A folder is being imported." : undefined;
}

interface Cards {
  source: Source;
  detail: WebhookSourceDetail;
  go: (path: string) => void;
}

/** What only this kind of source has to say. */
function Own(props: Cards) {
  switch (props.source.kind) {
    case "imap": return <MailboxCard {...props} />;
    case "postgres": return <DatabaseCard {...props} />;
    case "form": return <FormCard {...props} />;
    default: return <SenderCard {...props} />;
  }
}

function Body({ source, detail, go, onAgain }: Cards & { onAgain: () => void }) {
  const filesAt = useFilesAt(source.name, detail);
  const mailbox = source.kind === "imap";
  const reason = noAgain(source, detail);
  const nothing = !source.last_event_at && source.refused_24h === 0;
  const encrypted = (detail.source.config.form?.decrypt_personas ?? []).length > 0;
  return (
    <>
      {detail.reread && <RereadCard source={source.name} reread={detail.reread} reason={reason} onAgain={onAgain} />}
      {nothing ? <NothingYet source={source} /> : <CameIn source={source} go={go} />}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="contents xl:grid xl:grid-cols-[minmax(0,1fr)] xl:gap-3.5">
          {mailbox && <div className="max-xl:order-1"><FoldersCard detail={detail} reason={reason} onAgain={onAgain} /></div>}
          <div className="max-xl:order-3 empty:hidden"><RefusedCard source={source} /></div>
          <div className="max-xl:order-5"><FilesCard source={source} detail={detail} /></div>
        </div>
        <div className="contents xl:grid xl:grid-cols-[minmax(0,1fr)] xl:gap-3.5">
          <div className="max-xl:order-2"><Own source={source} detail={detail} go={go} /></div>
          <div className="max-xl:order-4"><EventsCard source={source} filesAt={filesAt} encrypted={encrypted} go={go} /></div>
          <div className="max-xl:order-6"><AttributesCard kind="webhook_source" id={source.name} onNavigate={go} /></div>
        </div>
      </div>
    </>
  );
}

function Whole({ source, onDeleted, ...props }: Props & { source: Source; onDeleted: () => void }) {
  const { name, onNavigate: go } = props;
  const read = useSourceDetail(name);
  const [asked, setAsked] = useState<Asked | null>(null);
  const [refused, setRefused] = useState("");
  const on = useTurnOn(setRefused);
  const turnOn = () => {
    setRefused("");
    on.run(source);
  };
  return (
    <>
      <DetailPage
        {...frameOf(props)}
        status={standing(source)}
        line={<Line source={source} />}
        actions={<SourceActions source={source} turningOn={on.busy} noAgain={noAgain(source, read.data)} onTurnOn={turnOn} onAsk={setAsked} go={go} />}
      >
        {source.kind === "http" && <Address name={name} />}
        <Trouble source={source} detail={read.data} refused={refused} turningOn={on.busy} onTurnOn={turnOn} go={go} />
        <Loaded from={read} what="The settings and files of this source">{(detail) => <Body source={source} detail={detail} go={go} onAgain={() => setAsked("again")} />}</Loaded>
      </DetailPage>
      {asked && <Asking asked={asked} source={source} detail={read.data} onClose={() => setAsked(null)} onDeleted={() => { setAsked(null); toast({ text: `“${name}” was deleted` }); onDeleted(); }} />}
    </>
  );
}

