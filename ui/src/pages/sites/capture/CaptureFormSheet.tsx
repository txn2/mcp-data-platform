import { useState } from "react";
import { ChevronDown, ChevronRight, LogIn } from "lucide-react";

import { pageSource } from "@/api/sites/addresses";
import { useCaptureAccount, useForgetAccount } from "@/api/sites/captures";
import type { Site, SiteEnvironment } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { CheckField, SegmentField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { externalLinkProps } from "@/lib/assetLinks";
import type { PickItem } from "@/lib/picker";
import { sayCount } from "@/lib/values";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { FormSheet } from "../FormSheet";
import { quoted, wordsOf } from "../words";
import { changedOptions, pageAddress, type CaptureForm } from "./captureForm";
import { CaptureOptions } from "./CaptureOptions";

/** Which page, on which screen. Everything else is under "More options". */
export function CaptureFormSheet({ site, environment: e, form: first, more: opened, busy, error, onTake, onClose, onEarlier }: {
  site: Site;
  environment: SiteEnvironment;
  form: CaptureForm;
  /** The options are open: a step has to be changed. */
  more: boolean;
  busy: boolean;
  error: Error | null;
  onTake: (form: CaptureForm) => void;
  onClose: () => void;
  /** Opens the newest picture that was taken before. */
  onEarlier?: () => void;
}) {
  const [f, setForm] = useState(first);
  const [more, setMore] = useState(opened);
  const set = (change: Partial<CaptureForm>) => setForm((was) => ({ ...was, ...change }));
  const part = f.of !== "page" ? "The picture shows only a part of the page." : undefined;
  return (
    <FormSheet title="Take a picture of a page" about={`${quoted(site.name)}, ${e.name}, release ${sayCount(e.release)}`} act="Take the picture" acting="Starting…" fault="The picture was not taken" dirty={f !== first} busy={busy} error={error} onSubmit={() => onTake(part ? { ...f, full: false } : f)} onClose={onClose}>
      <SignIn site={site.name} environment={e} />
      {onEarlier && <p>Your pictures of the last days are kept. <Button type="button" variant="link" className="px-1" onClick={onEarlier}>Show them</Button></p>}
      <PickOneField
        label="Page" required missing="Choose a page, or type its address." value={f.path || null} known={f.path ? [{ id: f.path, name: f.path }] : []} onChange={(id) => set({ path: id ?? "" })}
        source={{ word: ["page", "pages"], placeholder: "Search pages, or type an address", search: pageSource(site.name, e.name), accept: typedPage }}
      />
      <ScreenFields form={f} set={set} />
      <SegmentField label="Colors" value={f.dark ? "dark" : "light"} onChange={(v) => set({ dark: v === "dark" })} options={[{ value: "light", label: "Light" }, { value: "dark", label: "Dark" }]} />
      <CheckField label="Show the whole page, not only the first screen" reason={part} value={f.full && !part} onChange={(full) => set({ full })} />
      <CheckField label="Look for accessibility problems" help="Finds missing labels, pale text and other problems for people with disabilities. Takes a few seconds longer." value={f.accessibility} onChange={(accessibility) => set({ accessibility })} />
      <MoreOptions open={more} changed={changedOptions(f)} onOpen={setMore} />
      {more && <CaptureOptions site={site.name} environment={e.name} form={f} set={set} />}
    </FormSheet>
  );
}

interface FieldProps {
  form: CaptureForm;
  set: (change: Partial<CaptureForm>) => void;
}

function typedPage(text: string): PickItem | null {
  const path = pageAddress(text);
  return path ? { id: path, name: path, detail: "Use this address" } : null;
}

function ScreenFields({ form: f, set }: FieldProps) {
  return (
    <>
      <SegmentField label="Screen" value={f.screen} onChange={(screen) => set({ screen })} options={[{ value: "phone", label: "Phone" }, { value: "tablet", label: "Tablet" }, { value: "desktop", label: "Desktop" }, { value: "all", label: "All three" }, { value: "width", label: "Other width" }]} />
      {f.screen === "width" && (
        <div className="grid gap-3 sm:grid-cols-2">
          <NumberField label="Width" required unit="pixels" min={320} max={2560} help="From 320 to 2,560." value={f.width} onChange={(width) => set({ width })} />
          <NumberField label="Height" unit="pixels" min={480} max={2000} help="From 480 to 2,000. If you leave this empty, the height is 800." value={f.height} onChange={(height) => set({ height })} />
        </div>
      )}
    </>
  );
}

function MoreOptions({ open, changed, onOpen }: { open: boolean; changed: number; onOpen: (open: boolean) => void }) {
  const Sign = open ? ChevronDown : ChevronRight;
  return <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={open} onClick={() => onOpen(!open)}><Sign aria-hidden />More options{!open && changed > 0 && `, ${changed} changed`}</Button>;
}

const namesOf = ({ application: a }: SiteEnvironment) => (a ? { application: quoted(a.name), short: a.name } : { application: "its application", short: "the application" });

/** As whom the page is drawn, where an application signs people in. */
export function SignIn({ site, environment: e }: { site: string; environment: SiteEnvironment }) {
  const { data: account } = useCaptureAccount(site, e.name);
  if (!account?.needed) return <p>The page is drawn as you see it when you are signed in.</p>;
  const { application, short } = namesOf(e);
  if (account.confirmed && account.signed_in) return <SignedIn site={site} environment={e.name} application={application} as={account.email || account.name} />;
  return (
    <Note tone="warn" title={account.confirmed ? `You are no longer signed in to ${application}.` : `${e.name} uses the sign-in of ${application}.`}>
      <p>Sign in there first. Otherwise the picture shows the sign-in page.</p>
      {account.address && <Button asChild variant="outline" className="mt-1.5"><a href={account.address} {...externalLinkProps(account.address)}><LogIn aria-hidden />Sign in to {short}</a></Button>}
    </Note>
  );
}

function SignedIn({ site, environment, application, as }: { site: string; environment: string; application: string; as?: string }) {
  const forget = useForgetAccount(site, environment);
  const [asking, setAsking] = useState(false);
  return (
    <>
      <p>The page is drawn as you see it. You are signed in to {application} as {as}. <Button type="button" variant="link" className="px-1" onClick={() => setAsking(true)}>Remove this account…</Button></p>
      {asking && (
        <AskSheet title={`Remove your account of ${application}?`} act="Remove account" no="Keep it" busy={forget.isPending && "Removing…"} failure={forget.isError && wordsOf(forget.error)} onClose={() => setAsking(false)} onAct={() => forget.mutate(undefined, { onSuccess: () => setAsking(false) })}>
          <p>You have to sign in again before you can take pictures of its pages. Your account in the application does not change.</p>
        </AskSheet>
      )}
    </>
  );
}
