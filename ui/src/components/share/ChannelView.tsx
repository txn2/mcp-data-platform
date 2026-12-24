import { useRef, useState } from "react";
import { Building2, FileText, Globe, Hash, Lock, Mail, Webhook, type LucideIcon } from "lucide-react";

import { useShareToChannel } from "@/api/portal/hooks";
import { usePostResourceToChannel } from "@/api/resources/shares";
import { ListField, type Option } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { sayDay } from "@/lib/accessDay";
import type { Destination } from "./destinations";
import { useGuard, useSend } from "./frame";
import { LinkEndField } from "./LinkEndField";
import { endOf, expiresIn, MAX_MESSAGE, type LinkEnd } from "./model";

/** Who can open a posted link: an asset's two modes, a file's two. */
type PostAccess = "authenticated" | "public" | "existing";

/** The item a post shows. */
export interface PostItem {
  type: "asset" | "resource";
  id: string;
  name: string;
  thumbnail?: string;
  sharer: string;
}

const SIGNS: Record<string, LucideIcon> = { Email: Mail, Webhook };

const SIGNED_IN: Option<PostAccess> = { value: "authenticated", label: "Anyone who can sign in" };
const ACCESS: Record<PostItem["type"], Option<PostAccess>[]> = {
  asset: [SIGNED_IN, { value: "public", label: "Anyone with the link" }],
  resource: [SIGNED_IN, { value: "existing", label: "Only people with access" }],
};
const MEANS: Record<PostAccess, string> = {
  authenticated: "People in the channel sign in to open it.",
  public: "Anyone in the channel, and anyone they forward it to, can open it without signing in.",
  existing: "People in the channel who do not have access see the title but cannot open it.",
};

const itemOf = (d: Destination): PickItem => ({ id: d.key, name: d.label, detail: d.kind, group: d.kind, icon: SIGNS[d.kind] ?? Hash, reason: d.unavailable && `Not connected. ${d.unavailable}` });

/** What the channel view asks before a link anyone can open goes out. */
export interface PublicPost {
  channel: string;
  ends: string;
  post: () => void;
}

/**
 * ChannelView posts the item to a channel (#2241, #2291): where, who can open
 * the link it carries, a message, and a preview of what the channel will see.
 * A post that went out returns to the Share view; one refused keeps the form.
 */
export function ChannelView({ item, options, onPosted, onPublic, onState }: {
  item: PostItem;
  options: Destination[];
  onPosted: (label: string) => void;
  onPublic: (post: PublicPost) => void;
  /** Told where it goes and whether it is on its way, for the button. */
  onState: (state: { channel: string; busy: boolean }) => void;
}) {
  const [key, setKey] = useState<string | null>(null);
  const [access, setAccess] = useState<PostAccess>("authenticated");
  const [end, setEnd] = useState<LinkEnd>({ after: "168h", date: "" });
  const [message, setMessage] = useState("");
  const chosen = options.find((o) => o.key === key);
  const { post, error } = useChannelPost(item, onPosted, (busy) => onState({ channel: chosen?.label ?? "", busy }));
  useGuard("Leave without sending?", "Your message will be lost.", message.trim() !== "");
  useSend(() => {
    if (!chosen) return;
    const go = () => post(chosen, access, expiresIn(end, Date.now()), message);
    const at = endOf(end, Date.now());
    if (access === "public" && at) onPublic({ channel: chosen.label, ends: sayDay(at), post: go });
    else go();
  });
  const choose = (next: string | null) => {
    setKey(next);
    onState({ channel: options.find((o) => o.key === next)?.label ?? "", busy: false });
  };
  return (
    <>
      {error && <Note tone="error" title="It was not posted.">{error}</Note>}
      <PickOneField label="Channel" required missing="Choose a channel." value={key} onChange={choose} source={{ word: ["channel", "channels"], placeholder: "Search channels", items: options.map(itemOf), whenEmpty: "An administrator connects Slack, Mattermost, email lists and webhooks in Settings, Channels." }} />
      <ListField label="Who can open the link" required value={access} onChange={setAccess} options={ACCESS[item.type]} help={MEANS[access]} />
      {access === "public" && <LinkEndField value={end} onChange={setEnd} />}
      <TextAreaField label="Message above the link" max={MAX_MESSAGE} value={message} onChange={setMessage} />
      <Preview item={item} message={message} access={access} />
    </>
  );
}

function Preview({ item, message, access }: { item: PostItem; message: string; access: PostAccess }) {
  const Sign = { public: Globe, existing: Lock, authenticated: Building2 }[access];
  return (
    <div className="grid min-w-0 gap-1.5">
      <span className="font-semibold">The channel will see</span>
      <div className="grid min-w-0 gap-2 rounded-md border p-3.5" data-testid="post-preview">
        {message.trim() && <p className="whitespace-pre-wrap wrap-anywhere">{message.trim()}</p>}
        <div className="flex min-w-0 items-center gap-3 rounded-md border p-2.5">
          {item.thumbnail
            ? <img src={item.thumbnail} alt="" className="h-15 w-24 shrink-0 rounded-sm object-cover" />
            : <span aria-hidden className="grid h-15 w-24 shrink-0 place-items-center rounded-sm bg-muted text-muted-foreground"><FileText className="size-5" /></span>}
          <div className="min-w-0">
            <div className="line-clamp-2 font-semibold wrap-anywhere">{item.name}</div>
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground"><Sign aria-hidden className="size-3.5 shrink-0" /><span className="min-w-0 truncate">Shared by {item.sharer}</span></div>
          </div>
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        {item.type === "resource"
          ? "Everyone in the channel sees the title, even people who cannot open the link."
          : "Everyone in the channel sees the title and picture, and the first lines if this is a text item, even people who cannot open the link."}
      </p>
    </div>
  );
}

/**
 * useChannelPost sends one post and says what went wrong. A second click while
 * a post is on its way is ignored.
 */
function useChannelPost(item: PostItem, onPosted: (label: string) => void, onBusy: (busy: boolean) => void) {
  const share = useShareToChannel();
  const shareFile = usePostResourceToChannel();
  const [error, setError] = useState("");
  const sending = useRef(false);

  function post(to: Destination, access: PostAccess, expires: string, message: string) {
    if (sending.current) return;
    sending.current = true;
    onBusy(true);
    setError("");
    // Before the caller hears of it, so that nothing of this post is left for the next one.
    const settle = () => {
      sending.current = false;
      onBusy(false);
    };
    const handlers = {
      onSuccess: (res: { suppressed?: boolean; queued?: number; detail?: string }) => {
        settle();
        if (!res.suppressed && (res.queued ?? 0) > 0) onPosted(to.label);
        else setError(res.detail ?? "The post was not sent.");
      },
      onError: (err: unknown) => {
        settle();
        setError(err instanceof Error ? err.message : "The post failed.");
      },
    };
    const where = { channel: to.channel, target: to.target, message: message.trim() };
    if (item.type === "resource") {
      shareFile.mutate({ resourceId: item.id, ...where, access_mode: access === "existing" ? "existing" : "authenticated" }, handlers);
      return;
    }
    share.mutate(
      {
        assetId: item.id,
        ...where,
        access_mode: access === "public" ? "public" : "authenticated",
        expires_in: access === "public" ? expires : undefined,
      },
      handlers,
    );
  }

  return { post, error };
}
