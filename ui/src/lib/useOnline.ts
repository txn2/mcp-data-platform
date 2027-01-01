import { useSyncExternalStore } from "react";

const follow = (changed: () => void) => {
  window.addEventListener("online", changed);
  window.addEventListener("offline", changed);
  return () => {
    window.removeEventListener("online", changed);
    window.removeEventListener("offline", changed);
  };
};

/** Whether the browser says it has a network, followed as it changes. */
export const useOnline = (): boolean => useSyncExternalStore(follow, () => navigator.onLine);
