import type { ReactNode } from "react";
import { Trash2 } from "lucide-react";

import { useAsset } from "@/api/portal/hooks";
import type { AssetRow } from "@/api/portal/hooks/assetList";
import { authHeaders } from "@/api/portal/client";
import type { Asset } from "@/api/portal/types";
import { contentUrlOf, PreviewBody } from "@/components/AssetPreviewBody";
import { Person } from "@/components/patterns/Person";
import { DownloadButton } from "@/components/StandaloneDownload";
import { Button } from "@/components/ui/button";
import type { Neighbors } from "@/components/ui/list-sheet";
import { Loading, NotLoaded, Note, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { ViewerIn } from "@/components/ui/viewer";
import { useIsMobile } from "@/hooks/useIsMobile";
import { fileKindName } from "@/lib/fileKindName";
import { Steps } from "../parts/Steps";
import { kindWord, statusWord } from "../parts/words";

type Looked = Pick<Asset, "id" | "name" | "content_type" | "size_bytes" | "updated_at" | "owner_email" | "status" | "verification"> & Partial<Pick<AssetRow, "mine" | "kind_label" | "incomplete">>;

const kindOf = (a: Looked) => (a.kind_label ? kindWord(a.kind_label) : fileKindName({ contentType: a.content_type, fileName: a.name }));

/** What it is, whose, and how it stands, in one line. */
function About({ asset }: { asset: Looked }) {
  const word = statusWord(asset.status?.value);
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
      <span>{kindOf(asset)}</span>
      <span>{asset.mine ? "Yours" : <Person email={asset.owner_email} />}</span>
      <span>Changed <When at={asset.updated_at} /></span>
      {word && <Status word={word} />}
      {asset.verification && <span>Verified</span>}
      {asset.incomplete && <span>Not complete</span>}
    </span>
  );
}

interface Props {
  id: string;
  /** What the list knows of it, once its page is read. */
  row?: AssetRow;
  /** The list is read, so an asset that is not in it is asked for on its own. */
  settled: boolean;
  steps?: Neighbors;
  onClose: () => void;
  onOpen: () => void;
  onAgain: () => void;
}

/** An asset, looked at without leaving the list, and the way on to the ones beside it. */
export function QuickLook({ id, row, settled, steps, onClose, onOpen, onAgain }: Props) {
  const alone = useAsset(settled && !row ? id : "");
  const asset: Looked | undefined = row ?? alone.data;
  const gone = <Say icon={Trash2} title="This asset is not available" actions={<Button type="button" onClick={() => { onClose(); onAgain(); }}>Reload the list</Button>}>This asset was deleted or is no longer shared with you.</Say>;
  return (
    <Sheet
      open
      onClose={onClose}
      dirty={false}
      wide
      fills
      startAt="title"
      className="md:max-w-5xl"
      title={asset?.name ?? "Preview"}
      about={asset && <About asset={asset} />}
      footer={<Foot steps={steps} asset={asset} onOpen={onOpen} />}
    >
      <Body asset={asset} missing={(alone.error as { status?: number } | null)?.status === 404} failed={alone.isError} onAgain={() => void alone.refetch()} gone={gone} />
    </Sheet>
  );
}

function Foot({ steps, asset, onOpen }: { steps?: Neighbors; asset?: Looked; onOpen: () => void }) {
  const phone = useIsMobile();
  return (
    <>
      {steps && <Steps steps={steps} />}
      <span className="flex-1" />
      {asset && <DownloadButton contentUrl={contentUrlOf(asset.id)} name={asset.name} contentType={asset.content_type} variant="outline" icon={phone} authHeaders={authHeaders} />}
      {asset && <Button type="button" className="max-md:max-w-32" onClick={onOpen}>Open</Button>}
    </>
  );
}

function Body({ asset, missing, failed, onAgain, gone }: { asset?: Looked; missing: boolean; failed: boolean; onAgain: () => void; gone: ReactNode }) {
  if (missing) return gone;
  if (!asset) return failed ? <NotLoaded what="The asset" onRetry={onAgain} /> : <Loading label="Opening the asset" className="px-4" />;
  const outdated = asset.status?.value === "deprecated";
  return (
    <>
      {outdated && <Note tone="warn" className="m-3" title="Replaced by something newer.">{asset.status?.note}</Note>}
      <div className="flex min-h-0 flex-1 flex-col overflow-auto">
        <ViewerIn fill download="place">
          <PreviewBody key={asset.id} assetId={asset.id} assetName={asset.name} contentType={asset.content_type} sizeBytes={asset.size_bytes} whenGone={gone} />
        </ViewerIn>
      </div>
    </>
  );
}
