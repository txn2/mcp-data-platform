import { useSyncExternalStore } from "react";

/** Whether new things reach the open page by themselves (#3601). While they do not, it reads again at an interval. */
export type Live = "on" | "lost";

let live: Live = "on";
const heard = new Set<() => void>();

export function sayLive(next: Live): void {
  live = next;
  heard.forEach((changed) => changed());
}

const follow = (changed: () => void) => {
  heard.add(changed);
  return () => heard.delete(changed);
};

export const useLive = (): Live => useSyncExternalStore(follow, () => live);
