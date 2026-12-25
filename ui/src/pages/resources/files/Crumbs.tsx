import { Fragment, useState } from "react";
import { ArrowLeft } from "lucide-react";

import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { useIsMobile } from "@/hooks/useIsMobile";
import { inBase } from "@/lib/inApp";

export interface Crumb {
  name: string;
  href: string;
}

const LINK = "min-h-6 content-center rounded-sm text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring wrap-anywhere max-md:min-h-control";
/** More than these are folded into "…". */
const SHOWN = 4;

/** The folders above this one. A phone has room for the way up alone. */
export function Crumbs({ above, name, onNavigate }: { above: Crumb[]; name: string; onNavigate: (href: string) => void }) {
  const phone = useIsMobile();
  const [all, setAll] = useState(false);
  const up = above[above.length - 1];
  const link = ({ name: to, href }: Crumb) => <a href={inBase(href)} onClick={openHere(() => onNavigate(href))} className={LINK}><bdi>{to}</bdi></a>;
  if (!up) return <b className="wrap-anywhere"><bdi>{name}</bdi></b>;
  if (phone) {
    return (
      <nav aria-label="Where this is" className="grid justify-items-start">
        <a href={inBase(up.href)} onClick={openHere(() => onNavigate(up.href))} className={`${LINK} flex items-center gap-1`}><ArrowLeft aria-hidden className="size-4" /><span className="sr-only">Up to </span><bdi>{up.name}</bdi></a>
        <b className="wrap-anywhere"><bdi>{name}</bdi></b>
      </nav>
    );
  }
  const folds = above.length > SHOWN && !all;
  const shown = folds ? [above[0]!, ...above.slice(-2)] : above;
  return (
    <nav aria-label="Where this is" className="flex min-w-0 flex-wrap items-center gap-x-1.5">
      {shown.map((c, i) => (
        <Fragment key={c.href}>
          {link(c)}<span aria-hidden className="text-muted-foreground">/</span>
          {folds && i === 0 && <><Button type="button" variant="link" className="px-1" aria-label="Show the folders between" onClick={() => setAll(true)}>…</Button><span aria-hidden className="text-muted-foreground">/</span></>}
        </Fragment>
      ))}
      <b aria-current="page" className="wrap-anywhere"><bdi>{name}</bdi></b>
    </nav>
  );
}
