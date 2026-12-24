import { useRef, useState } from "react";

import { useAuthStore, type UserProfile } from "@/stores/auth";

export interface Looking {
  /** What the last look came to; "same" is still no access, "open" is access given. */
  state: "" | "busy" | "same" | "unknown" | "open";
  look: () => void;
  /** Goes in, once it is open. */
  enter: () => void;
}

/**
 * Looks again whether the caller was given access. What it finds is used only
 * when they go on, so the page does not change under them.
 */
export function useLookAgain(gives: (profile: UserProfile) => boolean = () => true): Looking {
  const lookAgain = useAuthStore((s) => s.lookAgain);
  const [state, setState] = useState<Looking["state"]>("");
  const enter = useRef(() => {});
  const look = async () => {
    setState("busy");
    const found = await lookAgain();
    if (found.is === "unknown") return setState("unknown");
    if (found.is !== "in" || !gives(found.profile)) return setState("same");
    enter.current = found.enter;
    setState("open");
  };
  return { state, look: () => void look(), enter: () => enter.current() };
}
