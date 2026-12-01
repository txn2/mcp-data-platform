import { useState } from "react";
import { useApplicationSessions, useEndSessions, type ApplicationSession } from "@/api/portal/hooks/applicationIdentity";
import type { ApplicationDetail } from "@/api/portal/hooks/applications";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { errorText, formatWhen } from "./applicationFormat";

// SessionsDialog lists the people signed in through an environment's identity
// provider (#2878) and ends one or every session; an ended session signs its
// person out on their next request, on every replica.

/** endsAt is when a session ends: its expiry or its idle end, the earlier. */
export function endsAt(s: ApplicationSession): { at: string; idle: boolean } {
  const idle = new Date(new Date(s.last_seen_at).getTime() + s.idle_seconds * 1000);
  const expires = new Date(s.expires_at);
  return idle < expires ? { at: idle.toISOString(), idle: true } : { at: expires.toISOString(), idle: false };
}

/** shortSubject keeps a long subject readable. */
export function shortSubject(subject: string): string {
  return subject.length > 12 ? `${subject.slice(0, 4)}…${subject.slice(-4)}` : subject;
}

export function SessionsDialog({ detail, env, issuer, onClose }: { detail: ApplicationDetail; env: string; issuer: string; onClose: () => void }) {
  const app = detail.application;
  const { data, error, isLoading } = useApplicationSessions(app.id, env, true);
  const end = useEndSessions(app.id);
  const [confirming, setConfirming] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const sessions = data?.sessions ?? [];
  const run = (id?: string) => {
    setFailure(null);
    end.mutate(
      { environment: env, id },
      {
        onSuccess: () => setConfirming(false),
        onError: (e: unknown) => setFailure(errorText(e, "The session could not be ended")),
      },
    );
  };
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-3xl" data-testid="sessions-dialog">
        <DialogHeader>
          <DialogTitle>Sessions in {env}</DialogTitle>
          <DialogDescription>People signed in through {issuer}. Ending a session signs that person out on their next request.</DialogDescription>
        </DialogHeader>
        <SessionsFailure failure={failure ?? (error ? errorText(error, "The sessions could not be read") : null)} />
        <SessionsBody env={env} loading={isLoading} sessions={sessions} ending={end.isPending} onEnd={run} />
        {confirming && (
          <EndAllConfirm env={env} count={sessions.length} ending={end.isPending} onCancel={() => setConfirming(false)} onConfirm={() => run()} />
        )}
        <DialogFooter className="flex justify-between gap-2 sm:justify-between">
          {sessions.length > 0 && !confirming ? (
            <Button variant="outline" className="border-destructive/40 text-destructive" onClick={() => setConfirming(true)}>
              End all sessions
            </Button>
          ) : (
            <span />
          )}
          <Button variant="outline" onClick={onClose}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function SessionsFailure({ failure }: { failure: string | null }) {
  if (!failure) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{failure}</AlertDescription>
    </Alert>
  );
}

/** who names a session's person as a reader knows them. */
const who = (s: ApplicationSession) => s.name || s.email || shortSubject(s.subject);

interface BodyProps {
  env: string;
  loading: boolean;
  sessions: ApplicationSession[];
  ending: boolean;
  onEnd: (id: string) => void;
}

function SessionsBody({ env, loading, sessions, ending, onEnd }: BodyProps) {
  if (loading) return <p className="text-sm text-muted-foreground">Loading...</p>;
  if (sessions.length === 0) {
    return (
      <div className="space-y-1 py-4" data-testid="sessions-empty">
        <p className="font-semibold">No one is signed in to {env}</p>
        <p className="text-sm text-muted-foreground">People appear here once they sign in through the environment's identity provider.</p>
      </div>
    );
  }
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm">
        <thead>
          <tr className="text-left text-xs text-muted-foreground">
            <th className="py-2 pr-3">Person</th>
            <th className="py-2 pr-3">Subject</th>
            <th className="py-2 pr-3">Signed in</th>
            <th className="py-2 pr-3">Last request</th>
            <th className="py-2 pr-3">Ends</th>
            <th className="py-2" />
          </tr>
        </thead>
        <tbody>
          {sessions.map((s) => (
            <SessionRow key={s.id} session={s} ending={ending} onEnd={onEnd} />
          ))}
        </tbody>
      </table>
    </div>
  );
}

function SessionRow({ session: s, ending, onEnd }: { session: ApplicationSession; ending: boolean; onEnd: (id: string) => void }) {
  const ends = endsAt(s);
  return (
    <tr className="border-t">
      <td className="py-2 pr-3">
        <div className="flex flex-col">
          <span>{who(s)}</span>
          {s.email && <span className="text-xs text-muted-foreground">{s.email}</span>}
        </div>
      </td>
      <td className="py-2 pr-3 text-xs text-muted-foreground">{shortSubject(s.subject)}</td>
      <td className="py-2 pr-3">{formatWhen(s.created_at)}</td>
      <td className="py-2 pr-3">{formatWhen(s.last_seen_at)}</td>
      <td className="py-2 pr-3">
        {formatWhen(ends.at)}
        {ends.idle ? " (idle)" : ""}
      </td>
      <td className="py-2 text-right">
        <Button
          size="sm"
          variant="outline"
          aria-label={`End ${s.name || s.email || s.subject}'s session`}
          disabled={ending}
          onClick={() => onEnd(s.id)}
        >
          End
        </Button>
      </td>
    </tr>
  );
}

interface ConfirmProps {
  env: string;
  count: number;
  ending: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}

function EndAllConfirm({ env, count, ending, onCancel, onConfirm }: ConfirmProps) {
  return (
    <div role="alertdialog" aria-label={`End all sessions in ${env}`} className="space-y-2 rounded-lg border p-3">
      <p className="font-semibold">
        End all {count} sessions in {env}?
      </p>
      <p className="text-sm">Everyone signed in to {env} is signed out on their next request and signs in again through the identity provider.</p>
      <div className="flex justify-end gap-2">
        <Button variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button variant="destructive" disabled={ending} onClick={onConfirm}>
          End all sessions
        </Button>
      </div>
    </div>
  );
}
