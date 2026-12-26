import { accessHandlers } from "./access";
import { choiceHandlers } from "./choices";
import { codeHandlers } from "./code";
import { endpointListHandlers } from "./endpoints";
import { fileHandlers } from "./files";
import { handlerHandlers } from "./handlers";
import { handlingHandlers } from "./handling";
import { libraryHandlers } from "./libraries";
import { listHandlers } from "./list";
import { oneHandlers } from "./one";
import { runHandlers } from "./runs";
import { scheduleHandlers } from "./schedules";
import { submissionHandlers } from "./submissions";
import { templateHandlers } from "./templates";
import { versionHandlers } from "./versions";

/** Everything the mock server answers about automations. */
export const automationHandlers = [...listHandlers, ...scheduleHandlers, ...runHandlers, ...handlerHandlers, ...endpointListHandlers, ...handlingHandlers, ...choiceHandlers, ...accessHandlers, ...libraryHandlers, ...submissionHandlers, ...templateHandlers, ...versionHandlers, ...codeHandlers, ...fileHandlers, ...oneHandlers];
