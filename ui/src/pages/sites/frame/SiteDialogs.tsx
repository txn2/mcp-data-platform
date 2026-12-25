import { lazy, Suspense, type ComponentType } from "react";

import type { DialogKind, DialogProps } from "./dialogs";

// Each window is read when it is opened: together they are larger than the page.

const from = <M,>(read: () => Promise<M>, pick: (m: M) => ComponentType<DialogProps>) => lazy(() => read().then((m) => ({ default: pick(m) })));

const site = () => import("./SiteSheets");
const environment = () => import("../environments/EnvironmentSheets");

const DIALOGS: Record<DialogKind, ComponentType<DialogProps>> = {
  about: from(site, (m) => m.AboutSheet),
  project: from(site, (m) => m.ProjectSheet),
  like: from(site, (m) => m.LikeSheet),
  delete: from(site, (m) => m.DeleteSheet),
  "close-branch": from(site, (m) => m.CloseBranchSheet),
  branch: from(() => import("../branches/NewBranchSheet"), (m) => m.NewBranchSheet),
  copy: from(() => import("../publish/CopySheet"), (m) => m.CopySheet),
  publish: from(() => import("../publish/PublishSheet"), (m) => m.PublishSheet),
  download: from(() => import("../releases/DownloadSheet"), (m) => m.DownloadSheet),
  promote: from(() => import("../promote/PromoteSheet"), (m) => m.PromoteSheet),
  rollback: from(() => import("../promote/RollBackSheet"), (m) => m.RollBackSheet),
  share: from(() => import("../share/ShareSheet"), (m) => m.ShareSheet),
  settings: from(() => import("../settings/SettingsSheet"), (m) => m.SettingsSheet),
  capture: from(() => import("../capture/CaptureSheet"), (m) => m.CaptureSheet),
  addresses: from(() => import("../addresses/AddressesSheet"), (m) => m.AddressesSheet),
  offline: from(environment, (m) => m.OfflineSheet),
  redirect: from(environment, (m) => m.RedirectSheet),
  environment: from(environment, (m) => m.AddSheet),
  rename: from(environment, (m) => m.RenameSheet),
  move: from(environment, (m) => m.MoveSheet),
  main: from(environment, (m) => m.MainSheet),
  remove: from(environment, (m) => m.RemoveSheet),
};

export function SiteDialogs(props: DialogProps) {
  const Dialog = DIALOGS[props.asked.kind];
  return <Suspense fallback={null}><Dialog {...props} /></Suspense>;
}
