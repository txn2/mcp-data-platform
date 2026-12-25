import { useCallback, useState } from "react";
import { ArrowLeft, FileCog } from "lucide-react";

import { useConnection, type ConnectionKind, type OneConnection } from "@/api/admin/hooks/connectionList";
import { useConnectionSettings } from "@/api/admin/hooks/connectionPage";
import { PageTitle } from "@/components/patterns/PageTitle";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { isKind, PAGE, pageOf } from "../words";
import { KIND_WORDS } from "./kindWords";
import { KindCards } from "./KindCards";
import { SettingsForm } from "./SettingsForm";
import type { Words } from "./useDraft";

type Go = (path: string) => void;

function Frame({ title, back, to, go, children }: { title: string; back: string; to: string; go: Go; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <div>
        <Button asChild variant="link" className="max-w-full px-0"><a href={inBase(to)} onClick={(e) => { e.preventDefault(); go(to); }}><ArrowLeft aria-hidden /><span className="truncate">{back}</span></a></Button>
        <PageTitle>{title}</PageTitle>
      </div>
      {children}
    </div>
  );
}

/** Adding a connection: what it is first, then its settings (#3470). */
export function AddConnection({ currentPath, onNavigate }: { currentPath: string; onNavigate: Go }) {
  const [asked] = useState(() => new URLSearchParams(currentPath.split("?")[1] ?? "").get("kind") ?? "");
  const [kind, setKind] = useState<ConnectionKind | null>(isKind(asked) ? asked : null);
  const [words, setWords] = useState<Words>({ name: "", description: "" });
  // With a kind, the form asks before leaving. Between two kinds only the name and the description can be lost.
  useUnsavedChangesGuard(kind === null && (words.name !== "" || words.description !== ""));
  return (
    <Frame title="Add a connection" back="Connections" to={PAGE} go={onNavigate}>
      {kind
        ? <SettingsForm key={kind} kind={kind} saved={KIND_WORDS[kind].start} words={words} onWords={setWords} onKind={() => setKind(null)} onNavigate={onNavigate} back={PAGE} />
        : <KindCards onChoose={setKind} />}
    </Frame>
  );
}

/** Changing a connection. Its kind and its name stay. */
export function EditConnection({ kind, name, onNavigate }: { kind: ConnectionKind; name: string; onNavigate: Go }) {
  // What was saved when the page was opened: a later answer does not change a form somebody works in.
  const [open, setOpen] = useState<{ connection: OneConnection; config: Record<string, unknown>; description: string } | null>(null);
  const one = useConnection(kind, name);
  const settings = useConnectionSettings({ kind, name });
  const ready = one.isFetchedAfterMount && settings.isFetchedAfterMount;
  const [words, setWords] = useState<Words>({ name, description: "" });
  if (!open && ready && one.data && settings.data) {
    const description = settings.data.description ?? "";
    setOpen({ connection: one.data, config: settings.data.config, description });
    setWords({ name, description });
  }
  const to = pageOf({ kind, name });
  const again = useCallback(() => { void one.refetch(); void settings.refetch(); }, [one, settings]);
  const failed = one.error ?? settings.error;
  return (
    <Frame title={`Edit ${name}`} back={name} to={to} go={onNavigate}>
      {open ? <Known open={open} words={words} setWords={setWords} to={to} onNavigate={onNavigate} /> : failed ? <Missing error={failed} onAgain={again} go={onNavigate} /> : <Loading label="Opening the settings" />}
    </Frame>
  );
}

function Missing({ error, onAgain, go }: { error: Error; onAgain: () => void; go: Go }) {
  if ((error as { status?: number }).status === 404) return <Say title="There is no such connection" actions={<Button type="button" onClick={() => go(PAGE)}>All connections</Button>}>Someone deleted it, or the link is wrong.</Say>;
  return <NotLoaded what="The settings" still="The connection itself goes on working." onRetry={onAgain} />;
}

function Known({ open, words, setWords, to, onNavigate }: { open: { connection: OneConnection; config: Record<string, unknown> }; words: Words; setWords: (words: Words) => void; to: string; onNavigate: Go }) {
  const { connection, config } = open;
  if (!connection.can_change) {
    return <Say icon={FileCog} title="It cannot be changed here" actions={<Button type="button" onClick={() => onNavigate(to)}>Open the connection</Button>}>{connection.set_in === "file" ? "It is set in the configuration file. Whoever runs the platform changes it there." : "It belongs to the portal itself."}</Say>;
  }
  return <SettingsForm kind={connection.kind} connection={connection} saved={config} words={words} onWords={setWords} onNavigate={onNavigate} back={to} />;
}
