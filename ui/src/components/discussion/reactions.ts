import type { ReactionKind } from "@/api/portal/types";

/** The reactions there are, in the order they are offered. */
export const REACTIONS: { id: ReactionKind; sign: string; name: string }[] = [
  { id: "thumbs_up", sign: "👍", name: "Thumbs up" },
  { id: "celebrate", sign: "🎉", name: "Celebrate" },
  { id: "heart", sign: "❤️", name: "Heart" },
  { id: "smile", sign: "😄", name: "Smile" },
  { id: "eyes", sign: "👀", name: "Eyes" },
  { id: "thanks", sign: "🙏", name: "Thanks" },
];
