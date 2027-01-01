import { Plus } from "lucide-react";

import { useEnvironmentFacts } from "@/api/applications/environments";
import { useSignInServices } from "@/api/applications/signIn";
import { Button } from "@/components/ui/button";
import { NotLoaded, Note } from "@/components/ui/say";
import { ENVIRONMENTS_MOST } from "../make/draft";
import { mayAddEnvironment, type AppPage } from "../page/asks";
import { About } from "./About";
import { EnvironmentCard } from "./EnvironmentCard";

/** How releases travel, in a sentence. */
function sayPath(names: string[]): string {
  if (names.length === 1) return `Each release goes to ${names[0]}. Add an environment to test a release before people use it.`;
  return `A release goes to ${names[0]} first. After you test it, promote it to the next environment. People and other systems use ${names[names.length - 1]}.`;
}

/** Automations that name the tables in full would change the data of the wrong environment. */
function PrepareFirst({ detail, admin, ask }: AppPage) {
  const { prepare, application, schema } = detail;
  const left = prepare ? prepare.scripts + prepare.libraries + prepare.migrations : 0;
  if (left === 0 || application.environments.length > 1) return null;
  return (
    <Note title="Remove the schema name from the code before you add an environment.">
      The automations and migrations use the schema name “{schema?.schema ?? application.schema}”. In a second environment, they would change the data of the first one.{" "}
      {admin ? <Button type="button" variant="link" size="text" onClick={() => ask({ is: "prepare" })}>Review the changes…</Button> : "An administrator can do this in one step."}
    </Note>
  );
}

function Environments(page: AppPage) {
  const { detail, id, mayEdit, ask } = page;
  const { environments } = detail.application;
  const facts = useEnvironmentFacts(id);
  const signIn = useSignInServices(id, mayEdit);
  const reason = environments.length >= ENVIRONMENTS_MOST ? `An application has at most ${ENVIRONMENTS_MOST} environments.` : undefined;
  return (
    <section aria-label="Environments" className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">Environments <span className="font-normal text-muted-foreground">{environments.length}</span></h2>
        {mayAddEnvironment(page) && <Button type="button" variant="outline" reason={reason} onClick={() => ask({ is: "add-environment" })}><Plus aria-hidden />Add environment…</Button>}
      </div>
      <p className="max-w-[80ch] text-xs text-muted-foreground">{sayPath(environments.map((e) => e.name))}</p>
      <PrepareFirst {...page} />
      {facts.isError && !facts.data && <NotLoaded small what="The details of the environments" still="The names and releases below are correct." onRetry={() => void facts.refetch()} />}
      <div className={environments.length > 1 && environments.length < 4 ? "grid grid-cols-[repeat(auto-fit,minmax(min(100%,18.5rem),1fr))] gap-3.5" : "grid grid-cols-[minmax(0,1fr)] gap-3.5"}>
        {environments.map((e) => <EnvironmentCard key={e.name} {...page} environment={e} facts={facts.data?.find((f) => f.name === e.name)} service={signIn.data?.of[e.name]} signedIn={signIn.data?.signedIn[e.name] ?? 0} />)}
      </div>
    </section>
  );
}

/** Where it runs, and what it is (#3370). */
export function Overview(page: AppPage) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <Environments {...page} />
      <About {...page} />
    </div>
  );
}
