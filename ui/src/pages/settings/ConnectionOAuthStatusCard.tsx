// ConnectionOAuthStatusCard renders the OAuth 2.1 authorization_code
// state for ANY connection kind. Driven by the unified
// /api/v1/admin/connections/{kind}/{name}/oauth-status endpoint, so the
// same visual surface appears for MCP-kind and API-kind connections —
// the consistency that was missing when this lived only in the MCP
// gateway view. The event history, the needs-reauth explainers, the
// status grid, and the text helpers live under ./connoauth/ (#1206).
import { useState } from "react";
import {
  useConnectionOAuthStatus,
  useReacquireConnectionOAuth,
  useStartConnectionOAuth,
} from "@/api/admin/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { ExternalLink, KeyRound, RefreshCw } from "lucide-react";
import { AuthEventHistory } from "./connoauth/AuthEventHistory";
import { ConnectionStatePrompt } from "./connoauth/ConnectionStatePrompt";
import { StatusGrid } from "./connoauth/StatusGrid";
import {
  LostRegistration,
  RegisterAgain,
  RegistrationBadge,
  RegistrationRows,
} from "./connoauth/ClientRegistration";
import { formatActionError, formatRelative } from "./connoauth/format";

// The card's text helpers and the revocation headline keep their historical
// import path: the test suite asserts their exact wording from this module.
export {
  describeVerdictCode,
  formatActionError,
  renderDetailHint,
} from "./connoauth/format";
export { revocationHeadline } from "./connoauth/ConnectionStatePrompt";

interface Props {
  kind: string;
  name: string;
  // authMode is the connection's auth_mode value (from the connection
  // record itself). The parent decides up-front whether this card is
  // relevant — the card no longer "self-hides" based on an async
  // status fetch, which previously caused the entire OAuth section to
  // silently disappear on a slow / failed / loading status response.
  authMode: string;
  // grant is the connection's oauth_grant value. Only the
  // authorization_code grant has a sign-in to complete and a stored token
  // to report; the status route answers 409 for the others.
  grant?: string;
}

// hasAuthorizationCodeState reports whether a connection's stored config
// selects the authorization_code grant, in either spelling: the legacy
// auth_mode that encoded it, or auth_mode "oauth" with the grant stated.
// An oauth connection that states no grant is client_credentials, which
// is the server's default.
export function hasAuthorizationCodeState(authMode: string, grant?: string): boolean {
  if (authMode === "oauth2_authorization_code") return true;
  return authMode === "oauth" && grant === "authorization_code";
}

export function ConnectionOAuthStatusCard({ kind, name, authMode, grant }: Props) {
  // Render NOTHING (intentionally) only when the connection has no
  // authorization_code state to show: not OAuth at all, or a grant with
  // no browser sign-in (client_credentials, jwt_bearer), where a Connect
  // button would start a flow the server refuses. Past this gate, the
  // card always renders — even while the status fetch is loading or
  // errored — so the operator is never left wondering "where did the
  // OAuth section go?".
  if (!hasAuthorizationCodeState(authMode, grant)) {
    return null;
  }
  // Key on (kind, name) so React unmounts/remounts the inner card
  // when the operator switches connections in the sidebar. Without
  // the key, React reuses the same instance and the inner useState
  // (actionMsg) plus the mutation hooks' state (isSuccess flags, last
  // error) bleed across connections — e.g., refreshing the API
  // token's "Token refreshed" success banner would still show after
  // clicking the MCP connection, even though no MCP refresh happened.
  return <Inner key={`${kind}/${name}`} kind={kind} name={name} />;
}

function Inner({ kind, name }: { kind: string; name: string }) {
  const { data: status, isLoading, error } = useConnectionOAuthStatus(kind, name);
  const reacquire = useReacquireConnectionOAuth();
  const startOAuth = useStartConnectionOAuth(kind);
  const [actionMsg, setActionMsg] = useState<{ ok: boolean; text: string } | null>(
    null,
  );

  const handleConnect = async () => {
    setActionMsg(null);
    try {
      const res = await startOAuth.mutateAsync({
        name,
        returnURL: window.location.pathname + window.location.search,
      });
      if (!/^https?:\/\//i.test(res.authorization_url)) {
        setActionMsg({
          ok: false,
          text: "Server returned an invalid authorization URL. Check the connection's authorization_url field.",
        });
        return;
      }
      window.location.href = res.authorization_url;
    } catch (err) {
      setActionMsg({ ok: false, text: formatActionError(err, "Connect failed") });
    }
  };

  const handleReacquire = async () => {
    setActionMsg(null);
    try {
      await reacquire.mutateAsync({ kind, name });
      setActionMsg({ ok: true, text: "Token refreshed" });
    } catch (err) {
      setActionMsg({ ok: false, text: formatActionError(err, "Refresh failed") });
    }
  };

  const tokenAcquired = status?.token_acquired ?? false;
  const needsReauth = status?.needs_reauth ?? !status; // assume reauth needed until we know otherwise

  // A client the platform registered itself has its own rows and a way to
  // register again (#3249); one entered by hand reads as it did.
  const registration = status?.registration;
  const unregistered = registration?.needs_registration ?? false;

  return (
    <div className="space-y-2 rounded-md border bg-muted/10 px-3 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
          <span className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            OAuth status
          </span>
          <Badge variant="muted" className="rounded font-mono text-[11px]">
            authorization_code
          </Badge>
          {status?.pkce_off && (
            <Badge variant="warning" className="rounded text-[11px]">
              PKCE off
            </Badge>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {status && registration && (
            <>
              <RegistrationBadge status={status} />
              <RegisterAgain
                kind={kind}
                name={name}
                registration={registration}
              />
            </>
          )}
          {!unregistered && (
            <Button
              type="button"
              variant={needsReauth ? "default" : "outline"}
              size="xs"
              onClick={handleConnect}
              disabled={startOAuth.isPending}
            >
              <ExternalLink />
              {needsReauth ? "Connect" : "Reconnect"}
            </Button>
          )}
          {tokenAcquired && !unregistered && (
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={handleReacquire}
              disabled={reacquire.isPending}
            >
              <RefreshCw className={cn(reacquire.isPending && "animate-spin")} />
              {reacquire.isPending ? "Refreshing..." : "Refresh now"}
            </Button>
          )}
        </div>
      </div>

      {isLoading && (
        <div className="text-xs text-muted-foreground">Loading OAuth status…</div>
      )}

      {error && (
        <Alert variant="destructive" className="px-2 py-1">
          <AlertDescription className="text-xs">
            <span className="font-medium">Status unavailable:</span>{" "}
            {formatActionError(error, "fetch failed")}
          </AlertDescription>
        </Alert>
      )}

      {status?.config_vocabulary === "mixed" && (
        <Alert variant="destructive" className="px-2 py-1">
          <AlertDescription className="text-xs">
            {/* One paragraph: AlertDescription is a grid, so sibling inline
                elements would each take a row of their own. */}
            <p>
              <span className="font-medium">
                Two OAuth configurations on one connection:
              </span>{" "}
              the canonical <code>oauth_*</code> keys are the ones this
              connection authenticates with
              {(status.shadowed_config_keys?.length ?? 0) > 0 && (
                <>
                  , and{" "}
                  <span className="font-mono">
                    {status.shadowed_config_keys?.join(", ")}
                  </span>{" "}
                  {status.shadowed_config_keys?.length === 1 ? "is" : "are"}{" "}
                  ignored
                </>
              )}
              . Open the editor and save to drop the unused keys.
            </p>
          </AlertDescription>
        </Alert>
      )}

      {registration && (
        <LostRegistration name={name} registration={registration} />
      )}

      {status?.needs_reauth && !unregistered && (
        <ConnectionStatePrompt status={status} />
      )}

      {status && registration && (
        <RegistrationRows status={status} registration={registration} />
      )}

      {status && !registration && <StatusGrid status={status} />}

      {!registration && status?.authenticated_by && (
        <div className="text-xs text-muted-foreground">
          Authorized by <span className="font-mono">{status.authenticated_by}</span>
          {status.authenticated_at && <> {formatRelative(status.authenticated_at)}</>}
        </div>
      )}

      {status?.last_error && status.last_error.trim() !== "" && (
        <Alert variant="destructive" className="px-2 py-1">
          <AlertDescription className="text-xs">
            <span className="font-medium">Last error:</span> {status.last_error}
          </AlertDescription>
        </Alert>
      )}

      {actionMsg && actionMsg.text.trim() !== "" && (
        <Alert
          variant={actionMsg.ok ? "success" : "destructive"}
          className="px-2 py-1"
        >
          <AlertDescription className="text-xs">{actionMsg.text}</AlertDescription>
        </Alert>
      )}

      <AuthEventHistory kind={kind} name={name} />
    </div>
  );
}
