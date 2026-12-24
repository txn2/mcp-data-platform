import { useEffect, useState } from "react";

import { AccessRequestsList } from "@/components/access/AccessRequestsList";
import { Note } from "@/components/ui/say";
import { editorAdds } from "./AddingPeople";
import { GeneralAccess, WiderLinks } from "./GeneralAccess";
import { linkSentence, wider } from "./model";
import { MoreSettings } from "./MoreSettings";
import { PeopleWithAccess } from "./PeopleWithAccess";
import type { LinkChanges } from "./useLinkChanges";
import { usePeopleChanges } from "./usePeopleChanges";
import type { ShareState } from "./useShare";

/** ShareView is who can open the item now: who asks to, who is added, what the link does, and what is seldom needed. */
export function ShareView({ share, links }: { share: ShareState; links: LinkChanges }) {
  const { role, owner, type, id } = share;
  if (role === "none") return <Note>Only the owner, {owner.name}, can add people.</Note>;
  return (
    <>
      {role === "owner" && <AccessRequestsList target={{ type, id }} />}
      {role === "editor" && <p className="text-muted-foreground">{editorAdds(owner.name)}</p>}
      <People share={share} links={links} />
      {role === "owner" && <OwnersPart share={share} links={links} />}
    </>
  );
}

function People({ share, links }: { share: ShareState; links: LinkChanges }) {
  const { data, groups, owner, role } = share;
  const { busy, failure, onRole, onRemove } = usePeopleChanges(data);
  const open = wider(groups, links.mode);
  const shut = links.mode === "none" && open.public + open.authenticated === 0;
  return (
    <PeopleWithAccess
      owner={owner.email ? owner : undefined}
      grants={groups.grants}
      personas={share.personas}
      now={share.now}
      by={{ owner: owner.email, editor: role !== "owner" }}
      busy={busy}
      failure={failure}
      alone={shut ? "Nobody else can open this yet." : "Nobody is added by name."}
      loading={data.isLoading || role === undefined}
      failed={data.failed}
      onRetry={data.retry}
      onRole={onRole}
      onRemove={onRemove}
    />
  );
}

function OwnersPart({ share, links }: { share: ShareState; links: LinkChanges }) {
  const { groups, general, data, sharing } = share;
  const [more, setMore] = useState(false);
  const [shown, setShown] = useState(false);
  useEffect(() => {
    if (!shown) return;
    setShown(false);
    const button = document.querySelector<HTMLElement>("[data-more]");
    button?.scrollIntoView({ block: "start" });
    button?.focus();
  }, [shown]);
  // What is not loaded says nothing about who can open it.
  if (data.isLoading || data.failed) return null;
  const others = groups.posts.length + groups.otherLinks.length > 0;
  return (
    <>
      {general && (
        <GeneralAccess
          mode={links.shownMode}
          link={links.link}
          ended={links.ended !== undefined}
          sentence={linkSentence(links.mode, { ended: links.ended !== undefined, others, alone: groups.grants.length === 0 })}
          busy={links.busy}
          failure={links.failure}
          editing={links.editing}
          onEdit={links.onEdit}
          onMode={links.onMode}
          onChange={links.onChange}
          onTurnOn={links.onTurnOn}
        />
      )}
      <WiderLinks open={wider(groups, links.mode)} onShow={() => { setMore(true); setShown(true); }} />
      <MoreSettings assetId={share.id} editorsShare={sharing?.editors_share} posts={groups.posts} otherLinks={groups.otherLinks} channels={share.channels} open={more} onOpen={setMore} onStop={links.stop} />
    </>
  );
}
