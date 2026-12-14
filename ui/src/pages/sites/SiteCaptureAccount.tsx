import { useCaptureAccount, useRemoveCaptureAccount, type CaptureAccount as Account } from "@/api/portal/hooks/sites";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { AddressLink, Failure } from "./SiteParts";
import { errorText } from "./siteFormat";

// CaptureAccount is which of the application's accounts this person's captures
// of an environment are drawn as (#3006), on an environment that signs people
// in through its application. It shows nothing on any other.
export function CaptureAccount({ site, env }: { site: string; env: string }) {
  const account = useCaptureAccount(site, env).data;
  const remove = useRemoveCaptureAccount(site, env);
  if (!account?.needed) return null;
  const who = account.email || account.name || "Your account";
  return (
    <div className="space-y-2" data-testid="capture-account">
      {account.confirmed && account.signed_in ? (
        <p className="text-sm text-muted-foreground">
          Drawn as <span className="font-medium text-foreground">{who}</span>, your account in this application.
        </p>
      ) : (
        <SignInFirst account={account} who={who} env={env} />
      )}
      {account.confirmed && (
        <Button type="button" variant="outline" size="sm" disabled={remove.isPending} onClick={() => remove.mutate()}>
          Stop using this account
        </Button>
      )}
      {remove.error && <Failure text={errorText(remove.error, "The account could not be removed")} />}
    </div>
  );
}

/** What is left to do before a page can be captured, and where. */
function SignInFirst({ account, who, env }: { account: Account; who: string; env: string }) {
  const [title, text, link] = account.confirmed
    ? [`${who} is not signed in`, `Sign in to ${env} to capture its pages.`, "Sign in"]
    : [`${env} signs people in through its application`, "Sign in there and confirm your account to capture its pages.", "Sign in and confirm"];
  return (
    <Alert variant="warning">
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>
        <p>{text}</p>
        {account.address ? <AddressLink href={account.address} text={link} /> : <p>This environment has no address yet.</p>}
      </AlertDescription>
    </Alert>
  );
}
