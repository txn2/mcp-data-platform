import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Person } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { useItemProjects } from "@/api/portal/hooks/projects";
import { Button } from "@/components/ui/button";
import { Fact, Facts, ItemLink, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { AppPage } from "../page/asks";
import { WebAddresses } from "./WebAddresses";

function sayDatabase({ detail: { application: a } }: AppPage): string {
  if (!a.schema) return "None";
  const schemas = new Set(a.environments.map((e) => e.schema));
  if (a.environments.length === 1) return a.connection;
  return schemas.size === a.environments.length ? `${a.connection}, one schema for each environment` : `${a.connection}, some environments share one schema`;
}

function Projects({ detail, go, ask }: AppPage) {
  const { data } = useItemProjects("application", detail.application.name);
  const projects = (data?.projects ?? []).flatMap((p) => (p.id ? [{ id: p.id, name: p.name ?? "Project", to: `/projects/${encodeURIComponent(p.id)}` }] : []));
  if (projects.length === 0) return <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => ask({ is: "project" })}>Add to a project…</Button>;
  return projects.map(({ id, name, to }) => <div key={id}><ItemLink name={name} href={inBase(to)} onOpen={() => go(to)} /></div>);
}

/** Who made it, what for, and where else it is named. */
export function About(page: AppPage) {
  const { detail: { application: a }, mayEdit, go, ask } = page;
  return (
    <>
      <SectionCard title="About" action={mayEdit && <Button type="button" variant="ghost" onClick={() => ask({ is: "edit" })}>Edit…</Button>}>
        <p className={`mb-3 max-w-[80ch] whitespace-pre-line wrap-anywhere ${a.description ? "" : "text-muted-foreground"}`}>{a.description || (mayEdit ? "No description. Say what the application does, so that people find it." : "No description.")}</p>
        <Facts>
          <Fact label="Owner"><Person email={a.owner_email} /></Fact>
          <Fact label="Created"><When at={a.created_at} /></Fact>
          <Fact label="Projects"><Projects {...page} /></Fact>
          <Fact label="Database">{sayDatabase(page)}</Fact>
          <WebAddresses {...page} />
        </Facts>
      </SectionCard>
      <AttributesCard kind="application" id={a.name} onNavigate={go} />
    </>
  );
}
