import { useState } from "react";
import { KeyRound } from "lucide-react";
import { useMailboxPasswords, useSetMailboxPassword, type MailboxPasswordCard } from "@/api/portal/hooks/mailboxPasswords";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SettingsCard } from "@/pages/settings/panels";
import { useAuthStore } from "@/stores/auth";

// MailboxPasswordCards are the Mailbox password cards on the Profile page
// (#3129): one for each mailbox source an administrator named the signed-in
// person to set the password for. The password is entered and replaced here,
// never shown.

/** setWhen is when a password was set, as the card shows it. */
function setWhen(iso: string | undefined): string {
  if (!iso) return "";
  return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

export function MailboxPasswordCards() {
  const { data } = useMailboxPasswords();
  const cards = data?.cards ?? [];
  return (
    <>
      {cards.map((c) => (
        <MailboxPasswordCardView key={c.source} card={c} />
      ))}
    </>
  );
}

function MailboxPasswordCardView({ card }: { card: MailboxPasswordCard }) {
  const me = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const save = useSetMailboxPassword(card.source);
  const [replacing, setReplacing] = useState(false);
  const [password, setPassword] = useState("");
  const [refusal, setRefusal] = useState<string | null>(null);
  const entering = !card.set || replacing;
  const submit = () => {
    setRefusal(null);
    save.mutate(password, {
      onSuccess: () => {
        setPassword("");
        setReplacing(false);
      },
      onError: (e) => setRefusal(e instanceof Error ? e.message : "The password could not be saved."),
    });
  };
  return (
    <SettingsCard
      icon={KeyRound}
      title="Mailbox password"
      description={
        <>
          The webhook source <span className="font-medium text-foreground">{card.source}</span> reads {card.username} on{" "}
          {card.host}. An administrator named you to set its password.
        </>
      }
    >
      <div className="space-y-3 px-4 py-4 text-sm" data-testid={`mailbox-password-${card.source}`}>
        {card.set && <SetSummary card={card} me={me} />}
        {entering ? (
          <PasswordForm
            card={card}
            password={password}
            onPassword={setPassword}
            replacing={replacing}
            onCancel={() => setReplacing(false)}
            onSubmit={submit}
            pending={save.isPending}
          />
        ) : (
          <div className="flex justify-end">
            <Button type="button" variant="outline" size="sm" onClick={() => setReplacing(true)}>
              Replace password
            </Button>
          </div>
        )}
        {refusal && (
          <Alert variant="destructive">
            <AlertTitle>The password was not saved</AlertTitle>
            <AlertDescription>{refusal}</AlertDescription>
          </Alert>
        )}
      </div>
    </SettingsCard>
  );
}

/** setByText is who set a password, as the card shows it: "you" for the reader. */
function setByText(card: MailboxPasswordCard, me: string): string {
  return card.set_by && card.set_by.toLowerCase() !== me ? card.set_by : "you";
}

/** SetSummary is who set the password and when, and whether the source waits to be enabled. */
function SetSummary({ card, me }: { card: MailboxPasswordCard; me: string }) {
  return (
    <dl className="grid grid-cols-[10rem_1fr] gap-x-4 gap-y-2">
      <dt className="text-muted-foreground">Password</dt>
      <dd>
        Password set by {setByText(card, me)} · {setWhen(card.set_at)}
      </dd>
      {!card.enabled && (
        <>
          <dt className="text-muted-foreground">Source</dt>
          <dd>Waiting for an administrator to enable it</dd>
        </>
      )}
    </dl>
  );
}

/** PasswordForm enters a first password or a replacement. */
function PasswordForm({
  card,
  password,
  onPassword,
  replacing,
  onCancel,
  onSubmit,
  pending,
}: {
  card: MailboxPasswordCard;
  password: string;
  onPassword: (v: string) => void;
  replacing: boolean;
  onCancel: () => void;
  onSubmit: () => void;
  pending: boolean;
}) {
  return (
    <div className="space-y-2">
      <Label htmlFor={`mailbox-password-input-${card.source}`} className="text-xs">
        {card.set ? "New password" : "Password"}
      </Label>
      <Input
        id={`mailbox-password-input-${card.source}`}
        type="password"
        autoComplete="new-password"
        value={password}
        onChange={(e) => onPassword(e.target.value)}
      />
      <p className="text-xs text-muted-foreground">
        {card.set
          ? "Replacing it takes effect at the next check."
          : "Nobody can read it back, you included. You can replace it here at any time."}
      </p>
      <div className="flex justify-end gap-2">
        {replacing && (
          <Button type="button" variant="ghost" size="sm" onClick={onCancel} disabled={pending}>
            Cancel
          </Button>
        )}
        <Button type="button" size="sm" onClick={onSubmit} disabled={password === "" || pending}>
          {pending ? "Saving…" : "Save password"}
        </Button>
      </div>
    </div>
  );
}
