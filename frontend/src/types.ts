export type Worker = {
  id: string;
  name: string;
  title: string;
  organization: string;
};

// The API keeps an asset's state; its tier is the tier of its newest validated launch.
export type Asset = {
  id: string;
  name: string;
  campus: string;
  building: string;
  section: string;
  level: string;
  wing: string;
  floor: string;
  space: string;
  priority: string;
  state: string;
  tierId?: string;
  lastAssessmentId?: string;
  businessOwner?: string;
  businessManager?: string;
};

export type Launch = {
  id: string;
  assetId: string;
  assetmentId: string;
  tierId?: string;
  state: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
};

export type Tier = {
  id: string;
  name: string;
  title: string;
  description: string;
  fromPoint: number;
  toPoint: number;
};

export type Baseline = {
  id: string;
  tierId: string;
  name: string;
  title: string;
  description: string;
};

export type Answer = {
  id: string;
  questionId: string;
  text: string;
  type: string;
  weightValue: number;
  displayOrder: number;
};

export type Question = {
  id: string;
  title: string;
  text: string;
  allowMultipleAnswers: boolean;
  evidenceRequired: boolean;
  displayOrder: number;
  type: string;
  weightType: string;
  weightValue: number;
  answers: Answer[];
};

// One selected answer of a saved questionnaire. A question that allows several answers has
// one entry per selected answer.
export type UserAnswerDetail = {
  id: string;
  questionId: string;
  answerId: string;
  answerText: string;
  submittedBy: string;
  updatedAt: string;
};

// An answer someone other than the launch's owner selected (a reviewer's revision).
export type AnswerRevision = {
  id: string;
  questionId: string;
  answerId: string;
  changedBy: string;
  changedAt: string;
};

export type Shield = {
  id: string;
  assetId: string;
  assetmentId: string;
  score: number;
  state: string;
  createdAt: string;
  updatedAt: string;
};

export type Evidence = {
  id: string;
  questionId: string;
  desc?: string | null;
  url?: string | null;
};
