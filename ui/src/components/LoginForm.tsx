import { useEffect, useState } from "react";

import { buildLoginURL } from "@/lib/loginUrl";
import { Frame } from "@/pages/gate/Frame";
import { Checking, Leaving, NoAnswer, SignIn } from "@/pages/gate/SignIn";
import { faultOf, type SignInFault } from "@/lib/signInWords";
import { useGateBrand } from "@/pages/gate/useGateBrand";
import { useAuthStore } from "@/stores/auth";

const DEFAULT_ACCOUNT_LABEL = "Sign in with your work account";
const TO_THE_APPROVAL = "The approval request opens after you sign in.";
const BACK_HERE = "You return to the same page after you sign in.";

// The query parameter that keeps the API key form reachable on a deployment
// that sends sign-in straight to the identity provider (#2242).
function apiKeyLoginRequested(): boolean {
  return new URLSearchParams(window.location.search).get("login") === "api_key";
}

/** Reads why the last sign-in failed, and takes it out of the address without reloading. */
function takeFault(): SignInFault | null {
  const fault = faultOf(new URLSearchParams(window.location.search).get("error"));
  if (fault) window.history.replaceState({}, "", window.location.pathname);
  return fault;
}

/**
 * Where signing in leads, when that is not simply the start of the portal: one
 * approval request (#3174), or the page that was opened signed out (#710).
 */
function whatComesAfter(signedOut: boolean): string | undefined {
  const path = window.location.pathname.replace(/\/+$/, "");
  if (/^\/portal\/approvals\/[^/]+$/.test(path)) return TO_THE_APPROVAL;
  const deep = path !== "" && path !== "/portal";
  // An address too long to bring back is not promised.
  return (deep || signedOut) && buildLoginURL().includes("return_to=") ? BACK_HERE : undefined;
}

/** What the address asks for, read once: the query string is cleared after a failed sign-in. */
interface Asked {
  key: boolean;
  fault: SignInFault | null;
}

/** What the deployment set about signing in, and what holds where it could not be read. */
const rulesOf = (branding: ReturnType<typeof useGateBrand>["branding"]) => ({
  straight: branding?.login_redirect ?? false,
  keyAllowed: branding?.allow_api_key_login ?? true,
  account: branding?.oidc_enabled ?? false,
});

/** Which ways in this deployment has, and whether it goes to its identity provider by itself. */
function useWays(asked: Asked) {
  const gate = useGateBrand();
  const problem = useAuthStore((s) => s.problem);
  const { straight, keyAllowed, account } = rulesOf(gate.branding);
  const keyOffered = !straight || (asked.key && keyAllowed);
  return {
    ...gate,
    problem,
    keyOffered,
    account,
    // A sign-in the identity provider refused is not redirected again until the
    // user asks, or the portal and the provider would loop (#2242). Nor is one
    // the portal could not check, which would come back to the same failure.
    redirecting: straight && !keyOffered && !asked.fault && !problem,
  };
}

/** The ways in as the page draws them. */
function waysIn({ keyOffered, account, branding }: ReturnType<typeof useWays>, open: boolean, onAccount: () => void, onUse: (key: string) => Promise<void>) {
  const label = keyOffered ? branding?.oidc_button_label || DEFAULT_ACCOUNT_LABEL : "Try again";
  return {
    account: account ? { label, onGo: onAccount } : undefined,
    accessKey: keyOffered ? { onUse, open } : undefined,
  };
}

/** What a signed-out visitor sees, at the address they opened. */
export function LoginForm() {
  const [asked] = useState<Asked>(() => ({ key: apiKeyLoginRequested(), fault: takeFault() }));
  const ways = useWays(asked);
  const signedOut = useAuthStore((s) => s.sessionExpired);
  const loginApiKey = useAuthStore((s) => s.loginApiKey);
  const loginOIDC = useAuthStore((s) => s.loginOIDC);
  const checkSession = useAuthStore((s) => s.checkSession);

  useEffect(() => {
    if (ways.redirecting) window.location.replace(buildLoginURL());
  }, [ways.redirecting]);

  // The name first: once the session is checked this page may be the sign-in.
  const retry = async () => {
    await ways.again();
    await checkSession({ quiet: true });
  };
  const face = () => {
    if (ways.problem) return <NoAnswer problem={ways.problem} name={ways.branding ? ways.brand.name : "The portal"} onRetry={retry} />;
    if (ways.loading) return <Checking />;
    if (ways.redirecting) return <Leaving onGo={loginOIDC} />;
    return null;
  };
  return (
    <Frame brand={ways.brand}>
      {face() ?? (
        <SignIn
          name={ways.brand.name}
          welcome={ways.branding?.portal_tagline}
          after={whatComesAfter(signedOut)}
          fault={asked.fault}
          signedOut={signedOut}
          {...waysIn(ways, asked.key, loginOIDC, loginApiKey)}
        />
      )}
    </Frame>
  );
}
