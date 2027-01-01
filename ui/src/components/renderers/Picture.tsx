import { useState } from "react";
import { ImageDown } from "lucide-react";

import { AuthImg } from "@/components/AuthImg";
import { Button } from "@/components/ui/button";
import { contentOf, idIn, pageOf } from "@/lib/filePlace";

// How a picture in a text is drawn, the same in a comment (#3731) and in the
// text of a work item or an epic (#3755).

/** A picture kept in Resources, at its place in the text. The server gives it only to who may open it: anyone else reads its words. */
export function PlacedPicture({ id, alt }: { id: string; alt?: string }) {
  const [refused, setRefused] = useState("");
  const file = { resource_id: id };
  if (refused === id) return <>{alt}</>;
  const refuse = () => setRefused(id);
  return (
    <a href={pageOf(file)} target="_blank" rel="noopener" aria-label={`Open ${alt || "the picture"}`} className="my-1.5 block w-fit max-w-full">
      <AuthImg src={contentOf(file)} alt={alt ?? ""} loading="lazy" onError={refuse} onLoadFailed={refuse} className="m-0 max-h-96 min-h-12 max-w-full rounded-md border object-contain md:max-w-140" />
    </a>
  );
}

/** A picture that a text names: one of Resources is drawn, one from elsewhere when the reader asks. */
export function Picture({ src, alt }: { src?: string; alt?: string }) {
  const id = idIn(src);
  if (id) return <PlacedPicture id={id} alt={alt} />;
  if (!src && alt?.startsWith("Uploading ")) return <span className="my-1.5 block w-fit rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">{alt}</span>;
  return <RemotePicture src={src} alt={alt} />;
}

/**
 * A picture somewhere else is not loaded until the reader asks: loading it
 * tells whoever keeps it that the text was read, and by whom.
 */
function RemotePicture({ src, alt }: { src?: string; alt?: string }) {
  const [asked, setAsked] = useState(false);
  if (!src) return <>{alt}</>;
  if (asked) return <img src={src} alt={alt ?? ""} referrerPolicy="no-referrer" className="my-1 max-h-96 max-w-full rounded-md" />;
  return (
    <Button type="button" variant="outline" size="xs" className="max-w-full" onClick={(e) => { e.preventDefault(); setAsked(true); }}>
      <ImageDown aria-hidden /><span className="truncate">Load the picture from {placeOf(src)}{alt && `: ${alt}`}</span>
    </Button>
  );
}

function placeOf(src: string): string {
  try {
    return new URL(src, window.location.origin).host;
  } catch {
    return "another site";
  }
}
