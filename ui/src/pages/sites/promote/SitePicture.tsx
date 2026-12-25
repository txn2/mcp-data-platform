import { useState } from "react";
import { ImageOff } from "lucide-react";

import { AuthImg } from "@/components/AuthImg";
import { cn } from "@/lib/utils";

/** The start page as visitors see it, or an empty frame while there is no picture. */
export function SitePicture({ src, alt, className }: { src?: string; alt: string; className?: string }) {
  const [failed, setFailed] = useState<string>();
  const box = cn("aspect-video w-full rounded-sm border bg-muted", className);
  if (!src || failed === src) return <span className={cn(box, "grid place-items-center border-dashed text-muted-foreground")}><ImageOff aria-hidden className="size-4.5" /><span className="sr-only">{alt}: there is no picture</span></span>;
  return <AuthImg src={src} alt={alt} className={cn(box, "object-cover object-top")} onLoadFailed={() => setFailed(src)} onError={() => setFailed(src)} />;
}
