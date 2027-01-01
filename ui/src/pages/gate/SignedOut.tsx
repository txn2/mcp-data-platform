import { useEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { desktopApp } from "@/lib/desktopApp";
import { buildLoginURL } from "@/lib/loginUrl";
import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { useAuthStore } from "@/stores/auth";
import { SignedOutQuestion } from "./SignedOutQuestion";

/**
 * Looks again when the person comes back to this page, and only then: looking
 * after every refusal would ask forever where one address keeps refusing.
 */
function useResume(waiting: boolean) {
  const resume = useAuthStore((s) => s.resume);
  const queries = useQueryClient();
  const looking = useRef(false);
  useEffect(() => {
    if (!waiting) return;
    const look = async () => {
      // A return to the page is told twice: by the window and by the document.
      if (looking.current || document.visibilityState === "hidden") return;
      looking.current = true;
      await resume();
      looking.current = false;
      // Only what failed is read again, so nothing changes under what was typed.
      const { user, sessionExpired } = useAuthStore.getState();
      if (user && !sessionExpired) void queries.refetchQueries({ type: "active", predicate: (q) => q.state.status === "error" });
    };
    const back = () => void look();
    window.addEventListener("focus", back);
    document.addEventListener("visibilitychange", back);
    return () => {
      window.removeEventListener("focus", back);
      document.removeEventListener("visibilitychange", back);
    };
  }, [waiting, resume, queries]);
}

/** Asked over the page when a sign-in ends while it is open (#3290). */
export function SignedOut() {
  const open = useAuthStore((s) => s.user !== null && s.sessionExpired);
  const loginOIDC = useAuthStore((s) => s.loginOIDC);
  useResume(open);
  const signIn = () => {
    // The app signs in outside this page, which stays as it is.
    if (hasUnsavedChanges() && !desktopApp()) window.open(buildLoginURL(), "_blank", "noopener");
    else loginOIDC();
  };
  return <SignedOutQuestion open={open} typed={open && hasUnsavedChanges()} onSignIn={signIn} />;
}
