import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Toasts } from "@/components/ui/toast";
import { entries } from "./entries";
import type { GalleryEntry } from "./types";

const chosen = () => window.location.pathname.replace(/^\/portal\/gallery\/?/, "");

function Entry({ entry }: { entry: GalleryEntry }) {
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-4" aria-labelledby={`g-${entry.id}`}>
      <div className="grid max-w-[75ch] gap-1">
        <h2 id={`g-${entry.id}`} className="text-lg font-semibold">{entry.title}</h2>
        <p><b>Use it:</b> {entry.use}</p>
        <p><b>Not for:</b> {entry.avoid}</p>
      </div>
      {entry.specimens.map((s) => (
        <section key={s.name} className="grid min-w-0 gap-2 rounded-lg border bg-card p-4" data-specimen={s.name}>
          <h3 className="text-xs font-semibold text-muted-foreground">{s.name}</h3>
          <div className="flex min-w-0 flex-wrap items-start gap-3">{s.show()}</div>
        </section>
      ))}
    </section>
  );
}

/**
 * Every shared component in every variant, state and length (#3267). It is
 * where a component is reviewed, and where to look before writing a new one.
 * Development only: `make frontend-mock`, then /portal/gallery.
 */
export function Gallery() {
  const [dark, setDark] = useState(() => document.documentElement.classList.contains("dark"));
  const only = chosen();
  const shown = only ? entries.filter((e) => e.id === only) : entries;
  const flip = () => {
    document.documentElement.classList.toggle("dark", !dark);
    setDark(!dark);
  };
  return (
    <main className="mx-auto grid max-w-6xl grid-cols-[minmax(0,1fr)] gap-8 p-4 md:p-6">
      <header className="flex flex-wrap items-center gap-3">
        <h1 className="flex-1 text-lg font-semibold">Component gallery</h1>
        <Button variant="outline" onClick={flip}>{dark ? "Light" : "Dark"}</Button>
      </header>
      <nav aria-label="Components" className="flex flex-wrap gap-x-4 gap-y-1">
        <a className="inline-flex items-center text-link underline max-md:min-h-11 max-md:min-w-11" href="/portal/gallery">All</a>
        {entries.map((e) => (
          <a key={e.id} className="inline-flex items-center text-link underline max-md:min-h-11 max-md:min-w-11" href={`/portal/gallery/${e.id}`}>{e.title}</a>
        ))}
      </nav>
      {shown.map((e) => <Entry key={e.id} entry={e} />)}
      <Toasts />
    </main>
  );
}
