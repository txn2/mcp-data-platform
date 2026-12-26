import { useEffect, useRef } from "react";
import { Building2, Globe, Info, Link, Lock, Send, type LucideIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useCopy } from "@/lib/useCopy";
import { linkURL, pageLink, whoOpens, type GeneralMode } from "./model";
import type { ShareState } from "./useShare";

const SIGNS: Record<GeneralMode, LucideIcon> = { none: Lock, authenticated: Building2, public: Globe };

/** audience is who the link that is copied works for, as far as the reader can know. */
function audience({ role, data, owner, groups, general }: ShareState, mode: GeneralMode): [LucideIcon, string] {
  if (role === "none") return [Lock, `Copying the link does not give anyone access. The owner, ${owner.name}, manages access.`];
  if (data.failed) return [Info, "It is not known who can open this link, because the access list could not be loaded."];
  if (data.isLoading || role === undefined) return [Info, "Loading the access list…"];
  return [SIGNS[mode], whoOpens(mode, { alone: groups.grants.length === 0, general })];
}

/** ShareFooter copies the link, and says first who it works for. */
export function ShareFooter({ share, mode, onPost, onDone }: { share: ShareState; mode: GeneralMode; onPost: () => void; onDone: () => void }) {
  const { copied, copy } = useCopy();
  const { link } = share.groups;
  const origin = window.location.origin;
  const url = link ? linkURL(origin, link) : pageLink(origin, share.type, share.id);
  const [Sign, words] = audience(share, mode);
  return (
    <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-2.5" data-testid="share-footer">
      {copied === "no" ? <CopyIt url={url} /> : <p className="flex min-w-0 items-start gap-2 text-xs text-soft-foreground"><Sign aria-hidden className="size-3.5 shrink-0" /><span className="min-w-0 wrap-anywhere">{words}</span></p>}
      <div className="flex gap-2">
        <Button type="button" done={copied === "yes" && "Copied"} className="max-md:flex-1" onClick={() => copy(url)}><Link aria-hidden />Copy link</Button>
        {share.canPost && (
          <Button type="button" variant="ghost" aria-label="Post to a channel" className="max-md:flex-1" onClick={onPost}><Send aria-hidden /><span>Post<span className="max-md:hidden"> to a channel</span></span></Button>
        )}
        <Button type="button" variant="outline" className="ml-auto max-md:flex-1" onClick={onDone}>Done</Button>
      </div>
    </div>
  );
}

/** The link in a box, selected, where the browser refuses to copy it. */
function CopyIt({ url }: { url: string }) {
  const box = useRef<HTMLInputElement>(null);
  useEffect(() => {
    box.current?.focus();
    box.current?.select();
  }, []);
  return (
    <div role="alert" className="grid min-w-0 gap-1.5">
      <span>The link could not be copied automatically. Copy it here:</span>
      <Input ref={box} readOnly aria-label="Link" value={url} className="font-mono text-code" onFocus={(e) => e.currentTarget.select()} />
    </div>
  );
}
