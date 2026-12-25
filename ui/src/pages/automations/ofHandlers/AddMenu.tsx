import { Fragment } from "react";
import { ChevronDown, Plus } from "lucide-react";

import type { HandlersOf } from "@/api/automations/of";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { HANDLER } from "../words";
import { GROUP_OF, GROUPS, OFFERS, whyNotAdd, type Group } from "./handlerWords";

export type Offer = (typeof OFFERS)[number];

interface Props {
  of: HandlersOf;
  admin: boolean;
  onAdd: (offer: Offer) => void;
}

const FORM_OF_OTHERS = "Someone sends a form that you own";

/** What one automation can be started by. A kind that the reader cannot add says why. */
export function AddMenu({ of, admin, onAdd }: Props) {
  // Its code is either a form or answers another system, so one of the two fits.
  const fits = OFFERS.filter((o) => o.kind !== "endpoint" || (o.type === "form") === Boolean(of.endpoint?.is_form));
  const offered = fits.filter((o) => of.add.some((a) => a.kind === o.kind));
  const groups = (Object.keys(GROUPS) as Group[]).filter((g) => offered.some((o) => GROUP_OF[o.type] === g));
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline"><Plus aria-hidden />Add handler…<ChevronDown aria-hidden /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80 max-w-[calc(100vw-2rem)]">
        {groups.map((g, i) => (
          <Fragment key={g}>
            {i > 0 && <DropdownMenuSeparator />}
            <DropdownMenuLabel className="text-xs font-semibold text-muted-foreground">{GROUPS[g]}</DropdownMenuLabel>
            {offered.filter((o) => GROUP_OF[o.type] === g).map((o) => {
              const { icon: Icon, name } = HANDLER[o.type];
              const reason = whyNotAdd(of, o.kind, admin);
              const hint = o.type === "webhook" && !admin ? FORM_OF_OTHERS : o.hint;
              return (
                <DropdownMenuItem key={o.type} aria-disabled={reason ? true : undefined} onSelect={(e) => (reason ? e.preventDefault() : onAdd(o))}>
                  <Icon aria-hidden />
                  <span className="min-w-0 flex-1 break-words">
                    <span className="block font-medium">{name}</span>
                    <span className="block text-xs text-muted-foreground">{reason ?? hint}</span>
                  </span>
                </DropdownMenuItem>
              );
            })}
          </Fragment>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
