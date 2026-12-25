import { useEffect, useState } from "react";
import { LoaderCircle } from "lucide-react";

import { TileImg } from "@/components/thumbnail/TileImg";
import { useFreshTile } from "@/components/thumbnail/useFreshTile";
import { Note } from "@/components/ui/say";
import { formatBytes } from "@/lib/format";
import type { ThumbnailSubject } from "@/lib/thumbnailSubject";
import { isThumbnailSupported, thumbnailSrc } from "@/lib/thumbnailSupport";
import { useResolvedDark } from "@/stores/theme";
import { CardAct, FactCard } from "./FactCard";

interface Props {
  subject: ThumbnailSubject;
  /** Throws the picture away, and has a new one made. */
  again: { mutate: (id: string, options: { onSuccess: () => void }) => void; isPending: boolean; isError: boolean };
}

/** The picture lists show, for whoever may ask for another. */
export function PictureCard({ subject, again }: Props) {
  const src = thumbnailSrc(subject.target, subject.captures, useResolvedDark(), subject.base);
  const { ask, shown } = useFreshTile(src, subject.behind);
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [shown]);
  if (!isThumbnailSupported(subject.contentType)) return null;
  const start = () => again.mutate(subject.target.id, { onSuccess: ask });
  const act = subject.skippedLimit === undefined && <CardAct onClick={start}>{subject.failure ? "Try again" : "Create a new picture"}</CardAct>;
  const busy = subject.behind || again.isPending;
  return (
    <FactCard title="Picture in lists" action={!busy && act}>
      {busy ? <p role="status" className="text-muted-foreground"><Making /></p> : <Made subject={subject} src={broken ? undefined : shown} onBroken={() => setBroken(true)} />}
      {again.isError && <Note tone="error">A new picture was not asked for. The connection dropped. Try again.</Note>}
    </FactCard>
  );
}

function Made({ subject, src, onBroken }: { subject: ThumbnailSubject; src?: string; onBroken: () => void }) {
  return (
    <>
      {src && <Tile src={src} onBroken={onBroken} />}
      <p role="status" className="text-muted-foreground">{words(subject, Boolean(src))}</p>
      {subject.failure && <p className="text-xs text-muted-foreground wrap-anywhere">{subject.failure}</p>}
    </>
  );
}

const Tile = ({ src, onBroken }: { src: string; onBroken: () => void }) => <TileImg src={src} alt="How it looks in lists" className="aspect-4/3 w-full max-w-60 rounded-md border bg-muted object-cover object-top" loading="eager" onError={onBroken} onLoadFailed={onBroken} />;
const Making = () => <span className="flex items-center gap-1.5"><LoaderCircle aria-hidden className="size-4 motion-safe:animate-spin" />Creating the picture…</span>;

function words({ failure, skippedLimit, sizeBytes, failedPart }: ThumbnailSubject, picture: boolean): string {
  if (skippedLimit !== undefined) return `Pictures are created for files up to ${formatBytes(skippedLimit)}. This one is ${formatBytes(sizeBytes)}.`;
  if (failure && picture) return failedPart === "dark" ? "The picture for the dark theme could not be created." : "This picture is of an earlier version. A new one could not be created.";
  if (failure) return "The picture could not be created. Lists show an icon.";
  return picture ? "" : "No picture yet. Lists show an icon.";
}
