import { PLACES, toApproval, toInsight } from "../section/places";
import { QueueAlert, queuePlan, type QueueWords } from "./QueueAlert";

const APPROVALS: QueueWords = {
  id: "approvals-queue",
  path: "/settings/approval-queue-alert",
  title: "Approvals",
  about: "Tells people when requests for approval wait too long.",
  page: PLACES.approvals,
  open: "Open Approvals",
  switch: "Tell people when approvals wait",
  many: "Requests waiting",
  days: 2,
  stop: "Nobody is told when approvals wait too long. They still see them under Approvals.",
  toItem: toApproval,
};

const KNOWLEDGE: QueueWords = {
  id: "knowledge-review",
  path: "/settings/review-queue-alert",
  title: "Knowledge review",
  about: "Tells people when suggestions for the knowledge of this portal wait too long for a review.",
  page: PLACES.suggestions,
  open: "Open the suggestions",
  switch: "Tell people when suggestions wait",
  many: "Suggestions waiting",
  days: 30,
  stop: "Nobody is told when suggestions wait too long. They still see them under Knowledge.",
  toItem: toInsight,
};

const APPROVALS_PLAN = queuePlan(APPROVALS);
const KNOWLEDGE_PLAN = queuePlan(KNOWLEDGE);

export const Approvals = () => <QueueAlert words={APPROVALS} plan={APPROVALS_PLAN} />;
export const KnowledgeReview = () => <QueueAlert words={KNOWLEDGE} plan={KNOWLEDGE_PLAN} />;
