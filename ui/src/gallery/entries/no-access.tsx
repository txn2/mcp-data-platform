import { useState, type ComponentProps, type ReactNode } from "react";
import { AccessAsk, type AccessAskProps, type AskState, type LookState, type Wanted } from "@/components/ui/access-ask";
import { Button } from "@/components/ui/button";
import { Frame, InsideAPage } from "@/pages/gate/Frame";
import { ItemChecking, ItemNotChecked, ItemOpenNow, ItemRefusal } from "@/pages/gate/ItemRefusal";
import { LookAgainButton, NotYet } from "@/pages/gate/NotYet";
import { AdministratorsOnly, GoHome, SectionNotYours } from "@/pages/gate/Refusal";
import type { Looking } from "@/pages/gate/useLookAgain";
import { resolvePortalLogo } from "@/lib/portalLogo";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const ME = "sam.doe@example.com";
const nothing = () => {};

/** Looks for a moment, then says the same every time. */
function useLooking(finds: Looking["state"], start: Looking["state"] = ""): Looking {
  const [state, setState] = useState(start);
  const look = () => {
    setState("busy");
    setTimeout(() => setState(finds), 700);
  };
  return { state, look, enter: nothing };
}

const Inside = ({ children }: { children: ReactNode }) => <InsideAPage.Provider value={true}>{children}</InsideAPage.Provider>;

function New({ finds = "same", start, name = "Acme Data", email = ME, help }: { finds?: Looking["state"]; start?: Looking["state"]; name?: string; email?: string; help?: string }) {
  return (
    <Inside>
      <div className="overflow-hidden rounded-lg border">
        <Frame brand={{ name, logo: resolvePortalLogo(undefined, document.documentElement.classList.contains("dark")) }} help={help}>
          <NotYet name={name} email={email} help={help} looking={useLooking(finds, start)} onSwitch={nothing} />
        </Frame>
      </div>
    </Inside>
  );
}

function Section({ section = "Automations", finds = "same", start }: { section?: string; finds?: Looking["state"]; start?: Looking["state"] }) {
  const looking = useLooking(finds, start);
  return <Inside><SectionNotYours section={section} email={ME} looking={looking}><Ask reader={undefined} chooses={false}><GoHome variant="outline" /><LookAgainButton looking={looking} /></Ask></SectionNotYours></Inside>;
}

const HOURS = 3_600_000;
const sentOn = (hoursAgo: number, message?: string, wanted: Wanted = "viewer") => ({ at: new Date(Date.now() - hoursAgo * HOURS), until: new Date(Date.now() + (14 * 24 - hoursAgo) * HOURS), message, wanted });

type AskSample = Partial<Pick<AccessAskProps, "reader" | "chooses" | "more" | "sent" | "last" | "asking" | "children">> & { sends?: boolean };

function Ask({ sends = true, ...props }: AskSample) {
  const [asking, setAsking] = useState<AskState>(props.asking ?? "");
  const [sent, setSent] = useState(props.sent);
  const [looking, setLooking] = useState<LookState>("");
  const [message, setMessage] = useState("");
  const [wanted, setWanted] = useState<Wanted>("viewer");
  const ask = () => {
    setAsking("busy");
    setTimeout(() => {
      setAsking(sends ? "" : "failed");
      if (sends) setSent(sentOn(0, message, wanted));
    }, 700);
  };
  const look = () => {
    setLooking("busy");
    setTimeout(() => setLooking("same"), 700);
  };
  return <AccessAsk reader="Priya Shah" chooses {...props} {...{ sent, asking, looking, message, wanted }} onWanted={setWanted} onMessage={setMessage} onAsk={ask} onTakeBack={() => setSent(undefined)} onLook={look} />;
}

const Item = ({ name = "Weekly sales by store", owner = "Priya Shah", me = ME, ...ask }: Partial<Omit<ComponentProps<typeof ItemRefusal>, "children">> & AskSample) => (
  <Inside><ItemRefusal noun="asset" {...{ name, owner, me }}><Ask {...ask}><Button type="button" variant="ghost">Use another account</Button></Ask></ItemRefusal></Inside>
);

export const noAccess: GalleryEntry = {
  id: "no-access",
  title: "No access",
  covers: ["access-ask"],
  use: "In place of a page that a person may not see. It says whose decision it is and what to do next: ask the owner of a thing, or an administrator.",
  avoid: "Do not send a person who is signed in back to the sign-in page. Do not say which administrator pages exist.",
  specimens: [
    { name: "A new account", show: () => <New /> },
    { name: "A new account, still nothing", show: () => <New start="same" /> },
    { name: "A new account, could not look", show: () => <New start="unknown" /> },
    { name: "A new account, given access", show: () => <New start="open" /> },
    { name: "A new account, with someone to write to", show: () => <New help="data-team@example.com" /> },
    { name: "A page for administrators", show: () => <Inside><AdministratorsOnly onSwitch={nothing} /></Inside> },
    { name: "A section you do not have", show: () => <Section /> },
    { name: "A section, given now", show: () => <Section start="open" /> },
    { name: "A thing someone else owns", show: () => <Item /> },
    { name: "A thing whose name is not told", show: () => <Item name="" /> },
    { name: "Asked", show: () => <Item sent={sentOn(0, "For the meeting on Monday.")} /> },
    { name: "Declined, with a reason", show: () => <Item last={{ how: "declined", by: "Priya Shah", at: new Date(Date.now() - 20 * HOURS), reason: "These numbers are only for the finance team. Ask me for the summary." }} /> },
    { name: "Ended without an answer", show: () => <Item last={{ how: "expired", at: new Date(Date.now() - 90 * HOURS) }} /> },
    { name: "Owner is no longer active", show: () => <Inside><ItemRefusal noun="asset" name="Weekly sales by store" left me={ME}><Ask reader={undefined} /></ItemRefusal></Inside> },
    { name: "Asking for more of the portal", show: () => <Ask reader={undefined} chooses={false} more /> },
    { name: "Asked some days ago", show: () => <Item sent={sentOn(9 * 24)} /> },
    { name: "Could not be sent", show: () => <Item sends={false} asking="failed" /> },
    { name: "Asked three times today", show: () => <Item asking="limit" /> },
    { name: "Looking whether it opens", show: () => <Inside><ItemChecking /></Inside> },
    { name: "Could not be checked", show: () => <Inside><ItemNotChecked busy={false} onRetry={nothing} /></Inside> },
    { name: "Open now", show: () => <Inside><ItemOpenNow onOpen={nothing} /></Inside> },
    { name: "The longest", show: () => <Item name={LONG_NAME} owner={`${LONG_WORD}@example.com`} me={`${LONG_WORD}@example.com`} sent={sentOn(30, `${LONG_NAME}\n${LONG_WORD}`)} /> },
  ],
};
