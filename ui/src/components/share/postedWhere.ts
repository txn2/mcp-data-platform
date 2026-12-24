import type { PortalChannel } from "@/api/portal/hooks";
import { kindLabel } from "./destinations";

/**
 * postedWhere reads where a post went, as the server recorded it, against the
 * channels the dialog can see: an asset's post records "#general (team-chat)",
 * a file's "<chat channel id> on team-chat", and a channel with no chat
 * channels its own name. The kind comes from the channel of that name.
 */
export function postedWhere(postedTo: string, channels: PortalChannel[]): { channel: string; kind: string } {
  const asset = /^(#.+?)\s*\(([^)]+)\)$/.exec(postedTo);
  const file = /^(.+?) on (.+)$/.exec(postedTo);
  const ch = channels.find((c) => c.name === (asset?.[2] ?? file?.[2] ?? postedTo));
  return { channel: channelName(postedTo, asset?.[1], file?.[1], ch), kind: ch ? kindLabel(ch.kind) : "" };
}

/** channelName is the chat channel a post went to, or the channel it stands for. */
function channelName(postedTo: string, assetTarget: string | undefined, fileTarget: string | undefined, ch: PortalChannel | undefined): string {
  if (assetTarget) return assetTarget;
  if (fileTarget) {
    const t = ch?.targets.find((x) => x.id === fileTarget);
    return t ? `#${t.name}` : fileTarget;
  }
  return ch?.kind === "email" ? postedTo : `#${postedTo}`;
}
