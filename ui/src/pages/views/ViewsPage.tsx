import { useState } from "react";
import { Plus } from "lucide-react";
import { PageTitle } from "@/components/patterns/PageTitle";
import { useCreateView, useViews, type SavedView } from "@/api/portal/hooks/views";
import { AssetsTabs } from "@/components/AssetsTabs";
import { Button } from "@/components/ui/button";
import { useIsMobile } from "@/hooks/useIsMobile";
import { ViewFormDialog } from "./ViewFormDialog";
import { Failure } from "./ViewPage";
import { filterSummary, layoutLabel, sharedWithText, shortDate, youCan } from "./viewText";

// ViewsPage is the Views tab beside Assets and Collections (#2505): the
// caller's own views and the views shared with them. It shows no counts: a
// view's results depend on who opens it, so a count shows only inside it.

type Tab = "mine" | "shared";

export function ViewsPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const views = useViews();
  const create = useCreateView();
  const phone = useIsMobile();
  const [tab, setTab] = useState<Tab>("mine");
  const [creating, setCreating] = useState(false);
  const all = views.data ?? [];
  const mine = all.filter((v) => v.permission === "owner");
  const shared = all.filter((v) => v.permission !== "owner");
  const list = tab === "mine" ? mine : shared;

  return (
    <div className="space-y-4">
      <AssetsTabs active="views" onNavigate={onNavigate} />
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="space-y-1">
          <PageTitle>Views</PageTitle>
          <p className="text-sm text-muted-foreground">
            Views are saved filters. They stay current as assets are added, and show each person only what they can open.
          </p>
        </div>
        <Button onClick={() => setCreating(true)} size={phone ? "icon" : "default"} aria-label="New view">
          <Plus />
          {!phone && "New view"}
        </Button>
      </div>

      <WhoseTabs tab={tab} onTab={setTab} mine={mine.length} shared={shared.length} />

      <Body
        state={stateOf(views)}
        tab={tab}
        list={list}
        phone={phone}
        onRetry={() => void views.refetch()}
        onCreate={() => setCreating(true)}
        onNavigate={onNavigate}
      />
      {list.length > 0 && <p className="text-xs text-muted-foreground">{FOOTNOTES[tab]}</p>}

      {creating && (
        <ViewFormDialog
          mode="create"
          title="New view"
          onSave={async (def) => {
            const v = await create.mutateAsync(def);
            onNavigate(`/views/${v.id}`);
          }}
          onClose={() => setCreating(false)}
        />
      )}
    </div>
  );
}

const FOOTNOTES: Record<Tab, string> = {
  mine: "No counts on this list: a view’s results depend on who opens it, so the count shows only inside the view.",
  shared: "Shared through a persona you hold, to you by name, or to everyone signed in.",
};

function stateOf(q: { isError: boolean; isLoading: boolean }): "loading" | "error" | "ready" {
  if (q.isError) return "error";
  return q.isLoading ? "loading" : "ready";
}

function WhoseTabs({ tab, onTab, mine, shared }: { tab: Tab; onTab: (t: Tab) => void; mine: number; shared: number }) {
  const tabs: [Tab, string][] = [
    ["mine", `Mine ${mine}`],
    ["shared", `Shared with me ${shared}`],
  ];
  return (
    <div role="tablist" aria-label="Whose views" className="inline-flex gap-1 rounded-lg bg-muted p-0.5">
      {tabs.map(([key, label]) => (
        <button
          key={key}
          type="button"
          role="tab"
          aria-selected={tab === key}
          onClick={() => onTab(key)}
          className={`min-h-9 rounded-md px-3 text-sm ${tab === key ? "bg-background font-semibold shadow-sm" : "text-muted-foreground"}`}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

function Body({
  state,
  tab,
  list,
  phone,
  onRetry,
  onCreate,
  onNavigate,
}: {
  state: "loading" | "error" | "ready";
  tab: Tab;
  list: SavedView[];
  phone: boolean;
  onRetry: () => void;
  onCreate: () => void;
  onNavigate: (path: string) => void;
}) {
  if (state === "error") return <Failure text="Views could not be loaded." onRetry={onRetry} />;
  if (state === "loading") {
    return (
      <div className="space-y-2" aria-label="Loading">
        {[0, 1, 2].map((i) => (
          <div key={i} className="h-12 animate-pulse rounded-md bg-muted" />
        ))}
      </div>
    );
  }
  if (list.length === 0) {
    return tab === "shared" ? (
      <p className="rounded-lg border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">Nothing has been shared with you yet.</p>
    ) : (
      <div className="space-y-3 rounded-lg border border-dashed px-4 py-10 text-center" data-testid="views-empty">
        <p className="font-medium">No views yet</p>
        <p className="mx-auto max-w-md text-sm text-muted-foreground">
          Filter the Assets list the way you use it, then save it as a view. It keeps itself current as assets are added.
        </p>
        <div className="flex justify-center gap-2">
          <Button variant="outline" onClick={() => onNavigate("/assets")}>Go to Assets</Button>
          <Button onClick={onCreate}>New view</Button>
        </div>
      </div>
    );
  }
  if (phone) {
    return (
      <ul className="divide-y rounded-lg border">
        {list.map((v) => (
          <li key={v.id}>
            <button type="button" onClick={() => onNavigate(`/views/${v.id}`)} className="block min-h-14 w-full px-3 py-2 text-left">
              <span className="block truncate font-medium">{v.name}</span>
              <span className="block truncate text-xs text-muted-foreground">
                {layoutLabel(v.layout)} · {tab === "mine" ? <SharedWith view={v} /> : v.owner_email}
              </span>
            </button>
          </li>
        ))}
      </ul>
    );
  }
  return (
    <div className="overflow-x-auto rounded-lg border">
      <table className="w-full text-sm">
        <thead className="bg-muted/50 text-left text-xs text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">Name</th>
            <th className="px-3 py-2 font-medium">{tab === "mine" ? "Shared with" : "Owner"}</th>
            {tab === "shared" && <th className="px-3 py-2 font-medium">You can</th>}
            <th className="px-3 py-2 font-medium">Layout</th>
            <th className="px-3 py-2 font-medium">Updated</th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {list.map((v) => (
            <tr key={v.id} className="cursor-pointer hover:bg-accent/50" onClick={() => onNavigate(`/views/${v.id}`)}>
              <td className="max-w-[24rem] px-3 py-2">
                <a
                  href={`/portal/views/${v.id}`}
                  className="block truncate font-medium hover:underline"
                  onClick={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    onNavigate(`/views/${v.id}`);
                  }}
                >
                  {v.name}
                </a>
                <span className="block truncate text-xs text-muted-foreground">{filterSummary(v.filters)}</span>
              </td>
              <td className="px-3 py-2 text-muted-foreground">{tab === "mine" ? <SharedWith view={v} /> : v.owner_email}</td>
              {tab === "shared" && <td className="px-3 py-2">{youCan(v)}</td>}
              <td className="px-3 py-2">{layoutLabel(v.layout)}</td>
              <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">{shortDate(v.updated_at)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Who one of the caller's own views reaches, from the shares its list row carries. */
function SharedWith({ view }: { view: SavedView }) {
  return <span>{sharedWithText(view.shares ?? [])}</span>;
}
