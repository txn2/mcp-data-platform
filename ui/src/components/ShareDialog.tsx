import { useEffect, useId, useMemo, useRef, useState } from "react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { AddingPeople } from "@/components/share/AddingPeople";
import { ChannelView } from "@/components/share/ChannelView";
import { ShareFrameContext, useGuard, useSend, type ShareFrame } from "@/components/share/frame";
import { tooMany } from "@/components/share/model";
import { PublicQuestion } from "@/components/share/PublicQuestion";
import { useRecipientSource } from "@/components/share/recipients";
import { ShareFooter } from "@/components/share/ShareFooter";
import { ShareView } from "@/components/share/ShareView";
import { useAdding, type AddingState } from "@/components/share/useAdding";
import { usePerson } from "@/components/share/usePerson";
import { useLinkChanges, type ShareQuestion } from "@/components/share/useLinkChanges";
import { useShare, type ShareState, type ShareTarget } from "@/components/share/useShare";
import { Button } from "@/components/ui/button";
import { Picker } from "@/components/ui/picker";
import { Sheet, type SheetQuestion } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { useLatest } from "@/lib/useLatest";
import { toast } from "@/lib/toast";

export type { ShareTarget } from "@/components/share/useShare";

interface Props {
  /** @deprecated Use `target` instead. */
  assetId?: string;
  target?: ShareTarget;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * ShareDialog answers one question, who can open this item (#2291): the people
 * and personas it is shared with, what anyone else can do with its link, and
 * where it was posted, each changed in place. Adding people and posting to a
 * channel are views of their own, reached from the Share view.
 */
export function ShareDialog({ assetId, target, open, onOpenChange }: Props) {
  if (!open) return null;
  return <Asking target={target ?? { type: "asset", id: assetId ?? "" }} onClose={() => onOpenChange(false)} />;
}

/** Asking holds what the dialog asks before something is lost or stopped, around the dialog itself. */
function Asking({ target, onClose }: { target: ShareTarget; onClose: () => void }) {
  const [lost, setLost] = useState<SheetQuestion | null>(null);
  const [question, setQuestion] = useState<ShareQuestion | null>(null);
  const [asking, setAsking] = useState(false);
  const latest = useLatest(lost);
  const now = useLatest(question);
  const send = useRef<(() => void) | null>(null);
  const frame = useMemo<ShareFrame & { ask: (q: ShareQuestion) => void }>(() => {
    const ask = (q: ShareQuestion) => {
      setQuestion(q);
      setAsking(true);
    };
    const leave = (then: () => void) => {
      const l = latest.current;
      if (l) ask({ title: l.title, description: l.text, confirmLabel: l.leave, cancelLabel: l.stay, run: then });
      else then();
    };
    return { send, setLost, leave, ask };
  }, [latest]);
  return (
    <ShareFrameContext.Provider value={frame}>
      <Dialog target={target} lost={lost} frame={frame} onClose={onClose} />
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={question?.title ?? ""}
        description={question?.description}
        confirmLabel={question?.confirmLabel}
        cancelLabel={question?.cancelLabel}
        busyLabel={question?.busyLabel}
        destructive={question?.destructive}
        onConfirm={async () => {
          await question?.run();
          // Agreeing to lose something can lead to the next question.
          if (now.current === question) setAsking(false);
        }}
      />
    </ShareFrameContext.Provider>
  );
}

type View = "share" | "adding" | "channel";

const COPY = {
  placeholder: "Add people, personas or an email address",
  footer: "Someone without an account? Type their full email address to invite them.",
};

function Dialog({ target, lost, frame, onClose }: { target: ShareTarget; lost: SheetQuestion | null; frame: ShareFrame & { ask: (q: ShareQuestion) => void }; onClose: () => void }) {
  const share = useShare(target);
  const [view, setView] = useState<View>("share");
  const [posting, setPosting] = useState({ channel: "", busy: false });
  const [typed, setTyped] = useState("");
  const adding = useAdding(share.data, share.personas, { viewersOnly: share.role === "editor", onDone: () => setView("share") });
  const links = useLinkChanges(share, frame.ask);
  const box = useId();
  const busy = adding.busy || posting.busy;
  useToBox(view === "adding", box);

  const back = () => {
    adding.drop();
    setPosting({ channel: "", busy: false });
    setView("share");
  };
  const add = () => {
    // Something is typed and not chosen: the box says so, and nobody is left out unseen.
    if (typed.trim()) document.getElementById(box)?.focus();
    else void adding.share();
  };
  const leave = () => frame.leave(back);
  return (
    <Sheet
      open
      title={titleOf(view, share.name)}
      steps={{ names: [], at: view === "share" ? 0 : 1, onBack: leave }}
      dirty={lost !== null}
      question={lost ?? undefined}
      busy={busy}
      onClose={onClose}
      onSubmit={() => frame.send.current?.()}
      footer={{
        share: <ShareFooter share={share} mode={links.mode} onPost={() => frame.leave(() => setView("channel"))} onDone={() => frame.leave(onClose)} />,
        adding: <AddingButtons adding={adding} onCancel={leave} />,
        channel: <Buttons onCancel={leave} off={posting.channel === ""} busy={posting.busy && "Posting…"} label={postTo(posting.channel)} />,
      }[view]}
    >
      {view === "channel"
        ? <Channel share={share} ask={frame.ask} onState={setPosting} onPosted={back} />
        : <Top id={box} share={share} adding={adding} disabled={busy} onText={setTyped} onPick={(items) => { adding.pick(items); if (items.length > 0) setView("adding"); }} />}
      {view === "share" && <ShareView share={share} links={links} />}
      {view === "adding" && <Adding adding={adding} share={share} onSend={add} />}
      {links.askingPublic && <PublicQuestion name={share.name} again={links.ended !== undefined} onClose={links.closePublic} onTurnOn={links.makePublic} />}
    </Sheet>
  );
}

function titleOf(view: View, name: string): string {
  if (view === "channel") return "Post to a channel";
  return name ? `Share “${name}”` : "Share";
}

function AddingButtons({ adding, onCancel }: { adding: AddingState; onCancel: () => void }) {
  const n = adding.ids.length;
  const label = n > 1 ? `Share with ${n}` : "Share";
  return <Buttons onCancel={onCancel} off={n === 0 || tooMany(n) !== ""} busy={adding.busy && "Sharing…"} label={adding.failed ? "Try again" : label} />;
}

/** The box people are added in, for those who may share it. It stays in view over a long list. */
function Top(props: React.ComponentProps<typeof AddBox>) {
  if (props.share.role === "none") return null;
  return <div className="sticky -top-1 z-10 -my-1 bg-card py-1"><AddBox {...props} /></div>;
}

function Channel({ share, ask, onState, onPosted }: { share: ShareState; ask: (q: ShareQuestion) => void; onState: React.ComponentProps<typeof ChannelView>["onState"]; onPosted: () => void }) {
  return (
    <ChannelView
      item={{ type: share.type === "resource" ? "resource" : "asset", id: share.id, name: share.name, thumbnail: share.thumbnail, sharer: share.owner.reader }}
      options={share.options}
      onState={onState}
      onPublic={({ channel, ends, post }) => ask({
        title: "Post a link anyone can open?",
        description: `Everyone in ${channel}, and anyone they forward it to, can view this without signing in. The link stops working ${ends}.`,
        confirmLabel: "Post it",
        run: post,
      })}
      onPosted={(label) => { onPosted(); toast({ text: `Posted to ${label}` }); }}
    />
  );
}

const postTo = (channel: string) => (channel ? `Post to ${channel.length > 24 ? "channel" : channel}` : "Post");

/** The first one chosen opens a view of its own. The next is often another one, so the cursor stays in the box. */
function useToBox(on: boolean, id: string) {
  useEffect(() => {
    if (!on) return;
    const timer = setTimeout(() => document.getElementById(id)?.focus());
    return () => clearTimeout(timer);
  }, [on, id]);
}

function AddBox({ id, share, adding, disabled, onText, onPick }: { id: string; share: ShareState; adding: AddingState; disabled: boolean; onText: (text: string) => void; onPick: (items: PickItem[]) => void }) {
  const guestDetail = share.type === "resource" ? "No account here. They get an email, and can open this once they have an account." : "No account here. They get an email with a link, and can only view.";
  const source = useRecipientSource(share.personas, { ...COPY, guestDetail }, { why: share.whyNot });
  return <Picker id={id} label="People, personas or an email address" source={source} many value={adding.ids} known={adding.items} disabled={disabled} limit={(items) => tooMany(items.length)} onText={onText} onChange={(_, items) => onPick(items)} />;
}

function Adding({ adding, share, onSend }: { adding: AddingState; share: ShareState; onSend: () => void }) {
  useGuard("Leave without sharing?", adding.losing, adding.losing !== "");
  useSend(onSend);
  return (
    <>
      {adding.draft.chips.filter((c) => c.kind === "guest").map((c) => <LookUp key={c.key} email={c.email ?? ""} onKnown={(name) => adding.know(c.key, name)} />)}
      <AddingPeople draft={adding.draft} onDraft={adding.setDraft} isFile={share.type === "resource"} owner={share.role === "editor" ? share.owner.name : undefined} />
    </>
  );
}

/** LookUp asks the directory about an address that was added as a guest. It draws nothing. */
function LookUp({ email, onKnown }: { email: string; onKnown: (name: string) => void }) {
  const { known, name } = usePerson(email);
  const tell = useLatest(onKnown);
  useEffect(() => {
    if (known) tell.current(name);
  }, [known, name, tell]);
  return null;
}

function Buttons({ onCancel, off, busy, label }: { onCancel: () => void; off: boolean; busy: string | false; label: string }) {
  return (
    <>
      <Button type="button" variant="outline" disabled={busy !== false} onClick={onCancel}>Cancel</Button>
      <Button type="submit" busy={busy} disabled={off}>{label}</Button>
    </>
  );
}
