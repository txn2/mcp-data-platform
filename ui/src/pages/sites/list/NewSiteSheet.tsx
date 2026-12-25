import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { CircleCheck } from "lucide-react";

import { ApiError } from "@/api/portal/client";
import { SITES } from "@/api/sites/base";
import { useNameCheck, type NameCheck } from "@/api/sites/site";
import { useCreateSite } from "@/api/sites/siteList";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { toast } from "@/lib/toast";
import { CheckedField } from "../CheckedField";
import { bareAddress, DESCRIPTION_MAX, toSite, type Navigate, quoted } from "../words";

/** What a typed name becomes, once the typing stops. */
export function useCheckedName(typed: string) {
  const settled = useDebounced(typed.trim(), 250);
  const { data } = useNameCheck(settled);
  return data && settled === typed.trim() && data.input.trim() === settled ? data : undefined;
}

/** The name as it will be, and the addresses it gives. */
export function NameResult({ check }: { check?: NameCheck }) {
  if (!check || check.refusal) return <div role="status" className="empty:hidden" />;
  const { dev, prod } = check.addresses;
  return (
    <div role="status" className="grid gap-1.5 rounded-md bg-muted px-3 py-2.5">
      <p className="wrap-anywhere">{prod ? <><CircleCheck aria-hidden className="mr-1 inline size-3.75 text-ok" /><b>This name is available.</b></> : <>It will be called <b>{check.name}</b>.</>} It cannot be changed later.</p>
      {prod && dev ? (
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5">
          <dt className="text-muted-foreground">For visitors</dt><dd className="wrap-anywhere">{bareAddress(prod)}</dd>
          <dt className="text-muted-foreground">For your changes</dt><dd className="wrap-anywhere">{bareAddress(dev)}</dd>
        </dl>
      ) : <p className="text-muted-foreground">It gets no web address, because the domain for sites is not set. You can add a domain of your own later.</p>}
    </div>
  );
}

/** Starts a site (#3378). Its page then offers the ways to add the first files. */
export function NewSiteSheet({ onClose, onNavigate }: { onClose: () => void; onNavigate: Navigate }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const check = useCheckedName(name);
  const create = useCreateSite();
  const qc = useQueryClient();
  const refused = create.error instanceof ApiError && create.error.status === 422 ? create.error.message : undefined;
  const send = () =>
    create.mutate({ name: name.trim(), description: description.trim() }, {
      onSuccess: (site) => {
        void qc.invalidateQueries({ queryKey: SITES });
        onClose();
        onNavigate(toSite(site.name));
        toast({ text: `${quoted(site.name)} is created` });
      },
    });
  const again = (value: string) => {
    if (create.isError) create.reset();
    setName(value);
  };
  return (
    <Sheet
      open
      onClose={onClose}
      title="New site"
      about="You become the owner."
      dirty={Boolean(name || description)}
      busy={create.isPending}
      onSubmit={send}
      failure={create.error && !refused && <Note tone="error" title="The site was not created">{create.error.message}</Note>}
      footer={<><Button type="button" variant="outline" disabled={create.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={create.isPending && "Creating…"}>Create site</Button></>}
    >
      <CheckedField label="Name" required example="Store finder" help="The name becomes part of the web address." value={name} onChange={again} error={refused} refusal={check?.refusal} />
      <NameResult check={check} />
      <TextAreaField label="Description" help="Say what the site is for. People see the description in the list and in search results." max={DESCRIPTION_MAX} value={description} onChange={setDescription} />
    </Sheet>
  );
}
