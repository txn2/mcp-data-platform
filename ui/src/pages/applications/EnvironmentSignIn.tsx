import { useState } from "react";
import { useApplicationIdentity, type ApplicationIdentityProvider } from "@/api/portal/hooks/applicationIdentity";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { useSites } from "@/api/portal/hooks/sites";
import { Button } from "@/components/ui/button";
import { IdentityProviderDialog } from "./IdentityProviderDialog";
import { SessionsDialog } from "./SessionsDialog";

// EnvironmentSignIn is an environment card's Sign-in and Sessions rows
// (#2878): the identity provider the environment signs people in through, or
// platform sign-in, how many are signed in, and the button that sets or edits
// it. Shown to the application's owner and administrators.

/** issuerLabel is an issuer as a person reads it: host and path, no scheme. */
export function issuerLabel(issuer: string): string {
  return issuer.replace(/^https?:\/\//, "");
}

export function EnvironmentSignIn({ detail, env }: { detail: ApplicationDetail; env: string }) {
  const { provider, count, pagesDomain } = useEnvironmentSignIn(detail.application.id, env);
  const [editing, setEditing] = useState(false);
  const [listing, setListing] = useState(false);
  return (
    <>
      <dt className="text-muted-foreground">Sign-in</dt>
      <dd className="flex min-w-0 flex-col gap-1" data-testid={`environment-signin-${env}`}>
        <SignInSummary provider={provider} />
        <Button size="sm" variant={provider ? "outline" : "default"} className="h-auto max-w-full self-start whitespace-normal py-1 text-left" onClick={() => setEditing(true)}>
          {provider ? "Edit identity provider" : "Set identity provider"}
        </Button>
      </dd>
      {provider && <SessionsRow count={count} onOpen={() => setListing(true)} />}
      {editing && <IdentityProviderDialog detail={detail} env={env} current={provider} pagesDomain={pagesDomain} onClose={() => setEditing(false)} />}
      {listing && provider && <SessionsDialog detail={detail} env={env} issuer={issuerLabel(provider.issuer)} onClose={() => setListing(false)} />}
    </>
  );
}

/** useEnvironmentSignIn is env's provider, its open sessions and the pages domain. */
function useEnvironmentSignIn(appID: string, env: string) {
  const { data } = useApplicationIdentity(appID, true);
  const sites = useSites();
  return {
    provider: data?.identity_providers.find((p) => p.environment === env),
    count: data?.sessions?.[env] ?? 0,
    pagesDomain: (sites.data as { pages_domain?: string } | undefined)?.pages_domain ?? "",
  };
}

function SignInSummary({ provider }: { provider?: ApplicationIdentityProvider }) {
  if (!provider) {
    return (
      <>
        <span>Platform sign-in</span>
        <span className="text-xs text-muted-foreground">People sign in with their platform account</span>
      </>
    );
  }
  return (
    <>
      <span>Identity provider</span>
      <span className="break-all text-xs text-muted-foreground">
        {issuerLabel(provider.issuer)} · client {provider.client_id}
      </span>
    </>
  );
}

function SessionsRow({ count, onOpen }: { count: number; onOpen: () => void }) {
  return (
    <>
      <dt className="text-muted-foreground">Sessions</dt>
      <dd>
        <button type="button" className="text-left text-primary underline-offset-2 hover:underline" onClick={onOpen}>
          {count} active
        </button>
      </dd>
    </>
  );
}
