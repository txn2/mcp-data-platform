import { siteAccessHandlers } from "./access";
import { siteAddressHandlers } from "./addresses";
import { siteBranchHandlers } from "./branches";
import { siteCaptureHandlers } from "./captures";
import { siteDomainHandlers } from "./domains";
import { siteElsewhereHandlers } from "./elsewhere";
import { siteEnvironmentHandlers } from "./environments";
import { siteFileHandlers } from "./files";
import { siteFolderHandlers } from "./folders";
import { siteHistoryHandlers } from "./history";
import { siteJobHandlers } from "./jobs";
import { siteListHandlers } from "./list";
import { sitePublishHandlers } from "./publish";
import { siteReleaseHandlers } from "./releases";
import { siteResourceHandlers } from "./resources";
import { siteScriptHandlers } from "./scripts";
import { siteTrafficHandlers } from "./traffic";

/** Every route the Sites pages ask. */
export const sitePageHandlers = [...siteListHandlers, ...siteEnvironmentHandlers, ...siteFolderHandlers, ...siteReleaseHandlers, ...siteScriptHandlers, ...siteAccessHandlers, ...siteBranchHandlers, ...siteJobHandlers, ...sitePublishHandlers, ...siteAddressHandlers, ...siteFileHandlers, ...siteCaptureHandlers, ...siteTrafficHandlers, ...siteHistoryHandlers, ...siteDomainHandlers, ...siteResourceHandlers, ...siteElsewhereHandlers];
