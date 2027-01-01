import { useState, type ReactNode } from "react";
import { Check, Copy, Download } from "lucide-react";

import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { useCopy } from "@/lib/useCopy";
import { Buttons, Card, GateTitle } from "@/pages/gate/Frame";
import { addressOf, APP, deviceOf, OFFERS, setupLink, type Package, type System } from "./downloads";
import { PORTAL } from "./TurnedOff";

interface SetUpProps {
  /** The name of the portal, as its pages show it. */
  portal: string;
  /** What its tab in the app is called. */
  tab: string;
  /** The address people sign in at, when it is not the one this page was opened at. */
  at?: string;
}

/** How the app gets onto this computer and this portal into the app (#3720). */
export function SetUp({ portal, tab, at }: SetUpProps) {
  const [device] = useState(() => deviceOf());
  return (
    <Card>
      <GateTitle>{APP}</GateTitle>
      <p>An app for your computer. It keeps {portal} open in its own window, shows how much is unread, and alerts you when something new arrives.</p>
      {device === "phone" ? <OnAPhone portal={portal} /> : <Steps own={device} portal={portal} tab={tab} at={at} />}
    </Card>
  );
}

function OnAPhone({ portal }: { portal: string }) {
  return (
    <>
      <p>The app does not run on phones or tablets. To set it up, open this page on a computer with macOS, Windows or Linux.</p>
      <ThisPage main />
      <Buttons><Button asChild size="lg" variant="outline" wrap className="text-center"><a href={PORTAL}>Open {portal} here</a></Button></Buttons>
    </>
  );
}

function Steps({ own, portal, tab, at }: SetUpProps & { own: System }) {
  return (
    <>
      <ol className="grid grid-cols-[minmax(0,1fr)] gap-5 pt-2">
        <Step n={1} title="Download and install the app"><Downloads own={own} /></Step>
        <Step n={2} title="Set up the app"><Connect tab={tab} at={at} /></Step>
        <Step n={3} title="Sign in">
          <p>Your browser opens the sign-in page. After you sign in and confirm, {portal} opens in the app.</p>
        </Step>
      </ol>
      <div className="mt-2 grid gap-2 border-t pt-4">
        <p>To use the app on another computer, open this page there.</p>
        <ThisPage />
      </div>
    </>
  );
}

function Step({ n, title, children }: { n: number; title: string; children: ReactNode }) {
  return (
    <li className="grid grid-cols-[1.75rem_minmax(0,1fr)] gap-x-3">
      <span aria-hidden className="grid size-7 place-items-center rounded-full bg-selected text-sm font-semibold text-link">{n}</span>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
        <h2 className="pt-0.5 text-base font-semibold">{title}</h2>
        {children}
      </div>
    </li>
  );
}

const SYSTEMS = (Object.keys(OFFERS) as System[]).map((value) => ({ value, label: OFFERS[value].name }));

function Downloads({ own }: { own: System }) {
  const [system, setSystem] = useState(own);
  const { first, others, which } = OFFERS[system];
  return (
    <>
      <SegmentField label="Your computer" value={system} onChange={setSystem} options={SYSTEMS} />
      <Buttons><Button asChild size="lg"><a href={addressOf(first)}><Download aria-hidden />{first.label}</a></Button></Buttons>
      {which && <p className="text-sm text-muted-foreground">{which}</p>}
      <ul className="text-sm">
        {others.map((o) => (
          <li key={o.for} className="flex flex-wrap items-center gap-x-3">
            <span className="text-muted-foreground">{o.for}</span>
            {o.packages.map((p) => <Other key={p.file} of={p} />)}
          </li>
        ))}
      </ul>
    </>
  );
}

const Other = ({ of }: { of: Package }) => <a href={addressOf(of)} className="inline-flex min-h-11 items-center text-link underline underline-offset-2 md:min-h-7">{of.label}</a>;

function Connect({ tab, at = "" }: Pick<SetUpProps, "tab" | "at">) {
  const [pressed, setPressed] = useState(false);
  const { origin, host } = URL.canParse(at) ? new URL(at) : window.location;
  return (
    <>
      <p>Your browser asks whether to open {APP}. Allow it. The app then shows this name and address. Check them and confirm.</p>
      <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-4 gap-y-1 rounded-md border bg-background px-3 py-2">
        <dt className="text-muted-foreground">Name</dt><dd className="font-semibold">{tab}</dd>
        <dt className="text-muted-foreground">Address</dt><dd className="font-semibold">{host}</dd>
      </dl>
      <Buttons><Button asChild size="lg"><a href={setupLink(origin, tab)} onClick={() => setPressed(true)}>Set up the app</a></Button></Buttons>
      <p role="status" className="text-sm text-muted-foreground empty:hidden">{pressed && "Did the app not open? Install it first, then select Set up the app again."}</p>
    </>
  );
}

/** The address of this page, to be opened on another computer. */
function ThisPage({ main }: { /** It is what the page is for here. */ main?: boolean }) {
  const { copied, copy } = useCopy();
  const address = window.location.origin + window.location.pathname.replace(/\/+$/, "");
  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="flex min-h-field min-w-0 flex-[1_1_14rem] items-center rounded-md border bg-background px-3 py-1 wrap-anywhere select-all">{address}</span>
      <Button type="button" size="lg" variant={main ? "default" : "outline"} className="max-md:w-full" onClick={() => copy(address)}>{copied === "yes" ? <Check aria-hidden /> : <Copy aria-hidden />}{copied === "yes" ? "Copied" : "Copy link"}</Button>
      <span role="status" className="sr-only">{copied === "yes" && "Link copied"}</span>
      {copied === "no" && <p role="alert" className="w-full text-sm text-destructive">The link was not copied. Select the address and copy it.</p>}
    </div>
  );
}
