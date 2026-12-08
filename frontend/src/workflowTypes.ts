import type { Answer, Asset, Baseline, Question, UserAnswerDetail } from "./types";

export type Assessment = {
  id: string;
  assetId: string;
  mode: "new" | "existing";
  requiresShield: boolean;
  tierId?: string;
  calculatedTierId?: string;
  tierApprovedBy?: string;
  tierOverrideNote?: string;
  threatId?: string;
  launchId?: string;
  shieldId?: string;
  state: string;
  launchScore: number;
  threatScore: number;
  tierScore: number;
  startedAt?: string;
  completedAt?: string;
  result?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
};

export type LaunchRecord = {
  id: string;
  assetId: string;
  assetmentId: string;
  score: number;
  state: string;
  reviewNote: string;
  attestedBy: string;
  attestedAt?: string;
  reviewedBy: string;
};

export type ThreatRecord = {
  id: string;
  assetId: string;
  assetmentId: string;
  score: number;
  state: string;
};

export type ShieldRecord = {
  id: string;
  assetId: string;
  assetmentId: string;
  score: number;
  state: string;
};

export type ThreatEvidence = {
  id: string;
  questionId: string;
  desc?: string | null;
  url?: string | null;
};

export type BaselineDecision = {
  id: string;
  assessmentId: string;
  baselineId: string;
  disposition: "met" | "gap" | "exception";
  note: string;
  reference: string;
  decidedBy: string;
};

export type ActionItem = {
  id: string;
  baselineId: string;
  assessmentId: string;
  state: "gap" | "met";
};

export type AssessmentDetail = {
  assessment: Assessment;
  asset: Asset;
  launch?: LaunchRecord;
  launchAnswers: UserAnswerDetail[];
  threat?: ThreatRecord;
  threatAnswers: UserAnswerDetail[];
  threatEvidences: ThreatEvidence[];
  shield?: ShieldRecord;
  shieldAnswers: UserAnswerDetail[];
  baselineDecisions: BaselineDecision[];
  actionItems: ActionItem[];
};

export type WorkflowQuestion = Question & { answers: Answer[]; evidenceRequired: boolean };
export type BaselineMap = Record<string, Baseline>;
