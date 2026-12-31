import { PLACES, toApproval, toInsight } from "../section/places";
import { QueueAlert, queuePlan, type QueueWords } from "./QueueAlert";

const APPROVALS: QueueWords = {
  id: "approvals-queue",
  path: "/settings/approval-queue-alert",
  title: "Approvals",
  about: "Reminders about approval requests that are waiting.",
  page: PLACES.approvals,
  open: "Open Approvals",
  switch: "Send reminders about waiting approvals",
  many: "Number of requests waiting",
  days: 2,
  stop: "No reminders are sent about waiting approvals. They are still listed under Approvals.",
  toItem: toApproval,
  onPeople: true,
};

const KNOWLEDGE: QueueWords = {
  id: "knowledge-review",
  path: "/settings/review-queue-alert",
  title: "Knowledge review",
  about: "Reminders about knowledge suggestions that are waiting for review.",
  page: PLACES.suggestions,
  open: "Open suggestions",
  switch: "Send reminders about waiting suggestions",
  many: "Number of suggestions waiting",
  days: 30,
  stop: "No reminders are sent about waiting suggestions. They are still listed under Knowledge.",
  toItem: toInsight,
};

const APPROVALS_PLAN = queuePlan(APPROVALS);
const KNOWLEDGE_PLAN = queuePlan(KNOWLEDGE);

export const Approvals = () => <QueueAlert words={APPROVALS} plan={APPROVALS_PLAN} />;
export const KnowledgeReview = () => <QueueAlert words={KNOWLEDGE} plan={KNOWLEDGE_PLAN} />;
