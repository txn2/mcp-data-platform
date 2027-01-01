import { defaultUrlTransform } from "react-markdown";

import { isRefUrn } from "@/lib/entityRefs";
import { placedId } from "@/lib/filePlace";

/** The address a text gives a link or a picture. A link may name anything of this platform, a picture only a file. */
export const addressOf = (url: string, part: string) => ((part === "href" ? isRefUrn(url) : placedId(url)) ? url : defaultUrlTransform(url));
