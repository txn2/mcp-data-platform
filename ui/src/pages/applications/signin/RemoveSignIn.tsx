import { hostOf, useRemoveSignIn, useSignInServices } from "@/api/applications/signIn";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { plural } from "@/lib/values";
import type { AppPage } from "../page/asks";

/** Ends that people without a portal account can sign in. Those who are signed in are signed out. */
export function RemoveSignIn({ id, detail, environment, onClose }: AppPage & { environment: string; onClose: () => void }) {
  const { data } = useSignInServices(id, true);
  const remove = useRemoveSignIn(id, environment);
  const service = data?.of[environment];
  const signedIn = data?.signedIn[environment] ?? 0;
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`Remove ${service ? `“${hostOf(service.issuer)}”` : "the sign-in service"} from ${environment}?`}
      description={
        <div className="grid gap-2">
          <p>People without an account in the portal can no longer open {detail.application.name} in {environment}.{signedIn > 0 && ` ${plural(signedIn, "person is", "people are")} signed out at once.`}</p>
          <p>From then on, people sign in with a portal account.</p>
        </div>
      }
      confirmLabel="Remove sign-in service"
      cancelLabel="Keep it"
      destructive
      onConfirm={async () => { await remove.mutateAsync(); onClose(); }}
    />
  );
}
