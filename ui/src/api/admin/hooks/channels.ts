import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { saveSetting, useReread } from "./settingSections";

// Channels (#3505): where the platform posts besides a person's own Inbox and
// email. A channel holds no secret: what signs a post in is its connection.

export type ChannelKind = "slack" | "mattermost" | "email" | "webhook";

export interface Channel {
  name: string;
  kind: ChannelKind;
  description?: string;
  enabled: boolean;
  connection?: string;
  /** The chat channel, or the path of a webhook. */
  target?: string;
  recipients?: string[];
  /** Each alert by itself, or several in one message. */
  mode: string;
  /** How long the same alert is held back, as Go writes a time: "4h0m0s". */
  repeat_after?: string;
  max_per_hour?: number;
  format?: string;
  /** Every address gets everything, whether it has email turned off or not. */
  delivery_list?: boolean;
  reply_to?: string;
  updated_at?: string;
  warnings?: string[];
}

export type ChannelInput = Omit<Channel, "name" | "updated_at" | "warnings">;

const CHANNELS = ["notification-channels"] as const;
const at = (name: string, more = "") => `/notification-channels/${encodeURIComponent(name)}${more}`;

export const useChannels = () => useQuery({ queryKey: CHANNELS, queryFn: () => apiFetch<{ channels: Channel[]; kinds: ChannelKind[] }>("/notification-channels") });

/** What every change of a channel is seen in: the section, and the choices of every alert. */
function useSeen() {
  const qc = useQueryClient();
  const reread = useReread("channels");
  return () => Promise.all([qc.invalidateQueries({ queryKey: CHANNELS }), qc.invalidateQueries({ queryKey: ["settings", "alert-recipients"] }), reread()]);
}

export function useSaveChannel() {
  const seen = useSeen();
  return useMutation({
    mutationFn: ({ name, input, version }: { name: string; input: ChannelInput; version?: string }) => saveSetting<Channel>(at(name), input, version),
    onSuccess: () => void seen(),
  });
}

export function useDeleteChannel() {
  const seen = useSeen();
  return useMutation({ mutationFn: ({ name, version }: { name: string; version?: string }) => saveSetting(at(name), undefined, version, "DELETE"), onSuccess: () => void seen() });
}

export interface ChannelTest {
  delivered: boolean;
  detail?: string;
}

export function useTestChannel() {
  const reread = useReread("channels");
  return useMutation({ mutationFn: (name: string) => apiFetch<ChannelTest>(at(name, "/test"), { method: "POST" }), onSettled: () => void reread() });
}

export interface Chat {
  id: string;
  name: string;
  private?: boolean;
}

/** The chat channels the connection's bot is in now. The service may refuse to list them. */
export const useChats = (kind: string, connection: string | undefined) =>
  useQuery({
    queryKey: [...CHANNELS, "chats", kind, connection],
    queryFn: () => apiFetch<{ chats: Chat[] }>(`/settings/channels/chats?${new URLSearchParams({ kind, connection: connection ?? "" })}`),
    enabled: Boolean(connection) && (kind === "slack" || kind === "mattermost"),
    retry: false,
  });
