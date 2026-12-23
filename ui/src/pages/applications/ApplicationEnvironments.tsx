import { useState } from "react";
import { ArrowRight } from "lucide-react";
import { useRollbackEnvironment } from "@/api/portal/hooks/applicationEnvironments";
import type { ApplicationDetail, ApplicationEnvironment } from "@/api/portal/hooks/applications";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ActionFailure } from "./ActionFailure";
import { formatWhen } from "./applicationFormat";
import { AddEnvironmentDialog, PromoteDialog, RemoveEnvironmentDialog } from "./EnvironmentDialogs";
import { EnvironmentEndpoints, endpointsOf } from "./EnvironmentEndpoints";
import { counted, envSchemaOf, prepareTotal, runsIn, siteLabel, sitePartsCalling } from "./environmentModel";
import { EnvironmentSettingsDialog, ruleSentence, type EnvironmentPlace } from "./EnvironmentRules";
import { MoveSchemaButton } from "./MoveSchemaDialog";
import { RollbackDialog } from "./RollbackDialog";
import { PrepareDialog } from "./PrepareDialog";
import { EnvironmentSignIn } from "./EnvironmentSignIn";

// ApplicationEnvironments is where an application runs (#2696): a card per
// environment in promotion order, each with the release it runs, where its
// endpoints answer, the schema it runs in and the site environments that call
// it (#2709). A release lands in the first; Promote copies a card's release
// to the next, after a dialog listing what that does; Roll back moves one
// card back. These controls are the person: an environment only people
// release into refuses an agent, never them. Administrators act; everyone else
// reads. An application whose files still name its schema or roles is shown
// the prepare banner, and adds no environment until prepare saves their
// change.

interface Props {
  detail: ApplicationDetail;
  isAdmin: boolean;
  /** The owner or an administrator: who sets an environment's identity provider (#2878). */
  canEdit?: boolean;
}

export function ApplicationEnvironments({ detail, isAdmin, canEdit = isAdmin }: Props) {
  const app = detail.application;
  const envs = app.environments ?? [];
  const [adding, setAdding] = useState(false);
  const [preparing, setPreparing] = useState(false);
  const [failure, setFailure] = useState<unknown>(null);
  if (envs.length === 0) return null;
  const unprepared = prepareTotal(detail.prepare) > 0;
  return (
    <SectionCard
      id="application-environments"
      title="Environments"
      action={
        isAdmin && (
          <Button
            size="sm"
            variant="outline"
            disabled={unprepared}
            title={unprepared ? "Prepare the application first" : undefined}
            onClick={() => setAdding(true)}
          >
            Add environment
          </Button>
        )
      }
    >
      <div className="space-y-3">
        <EnvironmentsIntro first={envs[0]!.name} last={envs[envs.length - 1]!.name} schema={Boolean(app.schema)} />
        {unprepared && <PrepareBanner detail={detail} onReview={() => setPreparing(true)} />}
        <ActionFailure error={failure} fallback="The environment could not be rolled back" outcome="Nothing was rolled back." />
        <div className="flex flex-col gap-3 lg:flex-row lg:items-stretch" data-testid="application-environments">
          {envs.map((e, i) => (
            <div key={e.name} className="flex min-w-0 flex-1 flex-col gap-3 lg:flex-row lg:items-stretch">
              {i > 0 && <ArrowRight aria-hidden className="hidden h-5 w-5 shrink-0 self-center text-muted-foreground lg:block" />}
              <EnvironmentCard
                detail={detail}
                env={e}
                next={envs[i + 1]}
                last={i === envs.length - 1}
                isAdmin={isAdmin}
                canEdit={canEdit}
                onFailure={setFailure}
              />
            </div>
          ))}
        </div>
      </div>
      {adding && <AddEnvironmentDialog detail={detail} onClose={() => setAdding(false)} />}
      {preparing && <PrepareDialog detail={detail} isAdmin={isAdmin} onClose={() => setPreparing(false)} />}
    </SectionCard>
  );
}

function EnvironmentsIntro({ first, last, schema }: { first: string; last: string; schema: boolean }) {
  return (
    <p className="text-sm text-muted-foreground">
      A release lands in {first} and is promoted one environment at a time. Each runs its own release with its own variables
      {schema ? " and its own schema" : ""}; {last} is what the platform's /endpoints serves. A site environment calls the environment with its name.
    </p>
  );
}

/** PrepareBanner says what still names the schema, and opens the change. */
function PrepareBanner({ detail, onReview }: { detail: ApplicationDetail; onReview: () => void }) {
  const app = detail.application;
  const envs = app.environments ?? [];
  const c = detail.prepare!;
  return (
    <div
      className="flex flex-col gap-2 rounded-lg border border-blue-200 bg-blue-50 p-3 text-sm text-blue-950 dark:border-blue-900 dark:bg-blue-950 dark:text-blue-50"
      data-testid="prepare-banner"
    >
      <span>
        {envs.length === 1 && (
          <b>
            {app.name} runs in {envs[0]!.name} only.{" "}
          </b>
        )}
        {counted(c.scripts, "script")}, {counted(c.libraries, "library", "libraries")} and {counted(c.migrations, "pending migration")} name
        the schema {app.schema} or its roles. A second environment would run them against {envs[envs.length - 1]!.name}'s schema, so prepare
        them first.
      </span>
      <Button size="sm" className="self-start" onClick={onReview}>
        Review the change
      </Button>
    </div>
  );
}

function EnvironmentCard({
  detail,
  env,
  next,
  last,
  isAdmin,
  canEdit,
  onFailure,
}: {
  detail: ApplicationDetail;
  env: ApplicationEnvironment;
  next?: ApplicationEnvironment;
  last: boolean;
  isAdmin: boolean;
  canEdit: boolean;
  onFailure: (error: unknown) => void;
}) {
  const schema = envSchemaOf(detail, env.name);
  return (
    <section
      aria-label={env.name}
      className="flex min-w-0 flex-1 flex-col gap-3 rounded-lg border bg-card p-4"
      data-testid={`environment-${env.name}`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-base font-semibold">{env.name}</h3>
        <ReleaseBadges env={env} />
      </div>
      <p className="text-sm" data-testid={`environment-rules-${env.name}`}>
        {ruleSentence(env, placeOf(detail, last))}
      </p>
      <dl className="grid grid-cols-[5rem_1fr] gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">Address</dt>
        <dd className="min-w-0">
          <EnvironmentEndpoints env={env.name} endpoints={endpointsOf(detail, env.name)} />
        </dd>
        {schema && <SchemaRow detail={detail} env={env.name} schema={schema} isAdmin={isAdmin} last={last} />}
        <RunsRow detail={detail} env={env} />
        <SitesRow detail={detail} env={env.name} />
        {canEdit && <EnvironmentSignIn detail={detail} env={env.name} />}
      </dl>
      <PinnedNote detail={detail} env={env} />
      {isAdmin && <EnvironmentActions detail={detail} env={env} next={next} last={last} onFailure={onFailure} />}
    </section>
  );
}

function ReleaseBadges({ env }: { env: ApplicationEnvironment }) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {env.released_only && <Badge variant="muted">Released versions only</Badge>}
      {env.release > 0 ? (
        <Badge variant="info" aria-label={`${env.name} runs release ${env.release}`}>
          Release {env.release}
        </Badge>
      ) : (
        <Badge variant="muted">No release</Badge>
      )}
    </div>
  );
}

// SchemaRow is the schema an environment runs in, and who shares it.
function SchemaRow({
  detail,
  env,
  schema,
  isAdmin,
  last,
}: {
  detail: ApplicationDetail;
  env: string;
  schema: NonNullable<ReturnType<typeof envSchemaOf>>;
  isAdmin: boolean;
  last: boolean;
}) {
  return (
    <>
      <dt className="text-muted-foreground">Schema</dt>
      <dd className="flex min-w-0 flex-wrap items-baseline gap-x-2" data-testid={`environment-schema-${env}`}>
        <span className="font-mono text-xs">{schema.schema}</span>
        <span className="text-xs text-muted-foreground">
          on {detail.application.connection} · migration {schema.migration_version}
          {schema.shared ? ` · shared with ${schema.shared}` : ""}
        </span>
        {schema.problem && <span className="text-xs text-destructive">{schema.problem}</span>}
        {isAdmin && schema.shared && !last && <MoveSchemaButton detail={detail} env={env} />}
      </dd>
    </>
  );
}

// SitesRow lists the site environments that call this environment.
function SitesRow({ detail, env }: { detail: ApplicationDetail; env: string }) {
  const sites = sitePartsCalling(detail, env);
  return (
    <>
      <dt className="text-muted-foreground">Sites</dt>
      <dd className="flex min-w-0 flex-col gap-0.5" data-testid={`environment-sites-${env}`}>
        {sites.length === 0 ? (
          <span className="text-muted-foreground">None</span>
        ) : (
          sites.map((p) => <span key={p.part_id}>{siteLabel(p.part_id)}</span>)
        )}
      </dd>
    </>
  );
}

/** placeOf is where an environment stands: the only one, the last of several, or another. */
function placeOf(detail: ApplicationDetail, last: boolean): EnvironmentPlace {
  if ((detail.application.environments ?? []).length === 1) return "only";
  return last ? "last" : "other";
}

// RunsRow names each script part at the version the environment's release
// pins, once it runs a release.
function RunsRow({ detail, env }: { detail: ApplicationDetail; env: ApplicationEnvironment }) {
  const runs = runsIn(detail, env);
  if (runs.length === 0) return null;
  return (
    <>
      <dt className="text-muted-foreground">Runs</dt>
      <dd className="flex min-w-0 flex-wrap gap-x-2" data-testid={`environment-runs-${env.name}`}>
        {runs.map((r, i) => (
          <span key={r.name}>
            <span className="font-mono text-xs">{r.name}</span> v{r.version}
            {i < runs.length - 1 ? "," : ""}
          </span>
        ))}
      </dd>
    </>
  );
}

// PinnedNote says why the environment runs a release the platform made
// (#3244); any other release shows who last changed the environment.
function PinnedNote({ detail, env }: { detail: ApplicationDetail; env: ApplicationEnvironment }) {
  const release = detail.releases.find((r) => r.number === env.release);
  if (release?.action !== "pin") return <ChangedBy env={env} />;
  return (
    <p className="text-xs text-muted-foreground" data-testid={`environment-pinned-${env.name}`}>
      Release {release.number}: {release.note} It holds the versions {env.name} ran at that moment, so nothing it runs changed.
    </p>
  );
}

function ChangedBy({ env }: { env: ApplicationEnvironment }) {
  if (!env.updated_by) return null;
  return (
    <p className="text-xs text-muted-foreground">
      Changed by {env.updated_by}, {formatWhen(env.updated_at)}
    </p>
  );
}

// PromoteAction puts this environment's release in the next one, once asked.
function PromoteAction({
  detail,
  env,
  next,
  disabled,
  onStart,
}: {
  detail: ApplicationDetail;
  env: ApplicationEnvironment;
  next: ApplicationEnvironment;
  disabled: boolean;
  onStart: () => void;
}) {
  const [promoting, setPromoting] = useState(false);
  return (
    <>
      <Button
        size="sm"
        aria-label={`Promote ${env.name} to ${next.name}`}
        disabled={disabled || env.release === 0 || env.release === next.release}
        onClick={() => {
          onStart();
          setPromoting(true);
        }}
      >
        Promote to {next.name}
      </Button>
      {promoting && <PromoteDialog detail={detail} from={env.name} to={next.name} onClose={() => setPromoting(false)} />}
    </>
  );
}

// EnvironmentActions are an administrator's Promote, Roll back and Remove on
// one environment.
function EnvironmentActions({
  detail,
  env,
  next,
  last,
  onFailure,
}: {
  detail: ApplicationDetail;
  env: ApplicationEnvironment;
  next?: ApplicationEnvironment;
  last: boolean;
  onFailure: (error: unknown) => void;
}) {
  const rollback = useRollbackEnvironment(detail.application.id);
  const [removing, setRemoving] = useState(false);
  const [settings, setSettings] = useState(false);
  const [rollingBack, setRollingBack] = useState(false);
  return (
    <div className="mt-auto flex flex-wrap gap-2">
      {next && <PromoteAction detail={detail} env={env} next={next} disabled={rollback.isPending} onStart={() => onFailure(null)} />}
      <Button
        size="sm"
        variant="outline"
        aria-label={`Roll back ${env.name}`}
        disabled={rollback.isPending || env.release <= 1}
        onClick={() => {
          onFailure(null);
          setRollingBack(true);
        }}
      >
        Roll back
      </Button>
      <Button size="sm" variant="outline" aria-label={`${env.name} settings`} onClick={() => setSettings(true)}>
        Settings
      </Button>
      {!last && (
        <Button size="sm" variant="ghost" aria-label={`Remove ${env.name}`} onClick={() => setRemoving(true)}>
          Remove
        </Button>
      )}
      {rollingBack && (
        <RollbackDialog
          detail={detail}
          env={env}
          onClose={() => setRollingBack(false)}
          onConfirm={(release) => {
            setRollingBack(false);
            rollback.mutate({ environment: env.name, to_release: release }, { onError: onFailure });
          }}
        />
      )}
      {settings && <EnvironmentSettingsDialog detail={detail} env={env} onClose={() => setSettings(false)} />}
      {removing && <RemoveEnvironmentDialog detail={detail} env={env.name} onClose={() => setRemoving(false)} />}
    </div>
  );
}
