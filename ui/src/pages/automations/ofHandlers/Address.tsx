import { useState } from "react";
import { ChevronDown, ChevronRight, Copy, ExternalLink } from "lucide-react";

import type { OfHandler } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { Note } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { plural } from "@/lib/values";
import type { One } from "../page/useOne";
import { embedCode } from "./embed";
import { exampleOf } from "./forms/addressRules";
import { addressOf, pageOf } from "./handlerWords";
import { OpenToAll } from "./OpenToAll";
import { PreviewForm } from "./PreviewForm";

// The address of a form or an endpoint, with what one does with it (#3411).

const isWeb = (address: string) => /^https?:\/\//.test(address);

/** The address in full, and what one can do with it. */
function Line({ one, handler: h, template }: { one: One; handler: OfHandler; template: boolean }) {
  const form = h.type === "form";
  const page = pageOf(h);
  const address = page ?? `${addressOf(h)}${h.path ?? ""}`;
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <div className="min-w-0 flex-1 basis-60">
        <div className="text-xs text-muted-foreground">{page && !form ? "Address of the page" : "Address"}</div>
        <div className="wrap-anywhere">{address}</div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" aria-label="Copy the address" onClick={() => copyText(address, "The address")}><Copy aria-hidden />Copy</Button>
        {page && !template && isWeb(page) && <Button asChild variant="outline"><a href={page} target="_blank" rel="noopener noreferrer"><ExternalLink aria-hidden />{form ? "Open the form" : "Open the page"}</a></Button>}
        {form && <PreviewForm one={one} />}
      </div>
    </div>
  );
}

export function Address({ one, handler: h, onChange }: { one: One; handler: OfHandler; onChange: () => void }) {
  const form = h.type === "form";
  const template = !form && Boolean(h.path?.includes("{"));
  return (
    <>
      {h.warning && <Note tone="warn" title="The limit for one internet address may stop everyone at once.">The portal does not know the addresses of the visitors and takes all of them for one. An administrator can change this in the configuration of the server.</Note>}
      <Line one={one} handler={h} template={template} />
      {template && <p className="text-xs text-muted-foreground wrap-anywhere">Replace what stands in {"{ }"} with a value. For example: /endpoints/{h.endpoint}{exampleOf(h.path!)}</p>}
      {form && <OpenToAll one={one} handler={h} onChange={onChange} />}
    </>
  );
}

function Code({ handler: h, page, may, onChange }: { handler: OfHandler; page: string; may: boolean; onChange: () => void }) {
  const sites = (h.allowed_origins ?? []).map((o) => o.replace(/^https:\/\//, ""));
  return (
    <>
      {sites.length > 0
        ? <p>Copy this code into a page of {sites.length === 1 ? <b className="font-semibold wrap-anywhere">{sites[0]}</b> : `one of the ${plural(sites.length, "website")}`}.</p>
        : <Note tone="warn" title="No website may show the form yet.">{may && <Button type="button" variant="link" className="px-0" onClick={onChange}>Add the website…</Button>}</Note>}
      <CodeBlock title="Code for the website" text={embedCode(page, h.endpoint ?? "")} />
      {h.auth_mode === "authenticated" && <p className="text-xs text-muted-foreground">People see “Sign in” there first, because only people who are signed in can open the form.</p>}
    </>
  );
}

/** The code that shows a form on another website, folded away until somebody needs it. */
export function OnWebsite({ handler: h, may, onChange }: { handler: OfHandler; may: boolean; onChange: () => void }) {
  const [open, setOpen] = useState(false);
  const Arrow = open ? ChevronDown : ChevronRight;
  if (!h.page_url || !isWeb(h.page_url)) return null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div><Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}><Arrow aria-hidden />Show it on a website</Button></div>
      {open && <Code handler={h} page={h.page_url} may={may} onChange={onChange} />}
    </div>
  );
}
