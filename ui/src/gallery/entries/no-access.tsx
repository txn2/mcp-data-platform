import { useState, type ReactNode } from "react";
import { Frame, InsideAPage } from "@/pages/gate/Frame";
import { ItemChecking, ItemNotChecked, ItemOpenNow, ItemRefusal, type AskState, type ItemRefusalProps } from "@/pages/gate/ItemRefusal";
import { NotYet } from "@/pages/gate/NotYet";
import { AdministratorsOnly, SectionNotYours } from "@/pages/gate/Refusal";
import type { Looking } from "@/pages/gate/useLookAgain";
import { resolvePortalLogo } from "@/lib/portalLogo";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const ME = "sam.doe@example.com";
const OWNER = "priya.shah@example.com";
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
  return <Inside><SectionNotYours section={section} email={ME} looking={useLooking(finds, start)} /></Inside>;
}

const HOURS = 3_600_000;
const sentOn = (hoursAgo: number, message?: string) => ({ at: new Date(Date.now() - hoursAgo * HOURS), until: new Date(Date.now() + (14 * 24 - hoursAgo) * HOURS), message });

function Item({ sends = true, ...props }: Partial<ItemRefusalProps> & { sends?: boolean }) {
  const [asking, setAsking] = useState<AskState>(props.asking ?? "");
  const [sent, setSent] = useState(props.sent);
  const [looking, setLooking] = useState<ItemRefusalProps["looking"]>("");
  const [message, setMessage] = useState("");
  const ask = () => {
    setAsking("busy");
    setTimeout(() => {
      setAsking(sends ? "" : "failed");
      if (sends) setSent(sentOn(0, message));
    }, 700);
  };
  const look = () => {
    setLooking("busy");
    setTimeout(() => setLooking("same"), 700);
  };
  return <Inside><ItemRefusal noun="asset" name="Weekly sales by store" owner={OWNER} me={ME} onSwitch={nothing} {...props} sent={sent} asking={asking} message={message} onMessage={setMessage} onAsk={ask} looking={looking} onLook={look} /></Inside>;
}

export const noAccess: GalleryEntry = {
  id: "no-access",
  title: "No access",
  covers: [],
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
    { name: "A thing whose name is not told", show: () => <Item name={undefined} /> },
    { name: "Asked", show: () => <Item sent={sentOn(0, "For the meeting on Monday.")} /> },
    { name: "Asked some days ago", show: () => <Item sent={sentOn(9 * 24)} /> },
    { name: "Could not be sent", show: () => <Item sends={false} asking="failed" /> },
    { name: "Asked three times today", show: () => <Item asking="limit" /> },
    { name: "Looking whether it opens", show: () => <Inside><ItemChecking /></Inside> },
    { name: "Could not be checked", show: () => <Inside><ItemNotChecked busy={false} onRetry={nothing} /></Inside> },
    { name: "Open now", show: () => <Inside><ItemOpenNow onOpen={nothing} /></Inside> },
    { name: "The longest", show: () => <Item name={LONG_NAME} owner={`${LONG_WORD}@example.com`} me={`${LONG_WORD}@example.com`} sent={sentOn(30, `${LONG_NAME}\n${LONG_WORD}`)} /> },
  ],
};
