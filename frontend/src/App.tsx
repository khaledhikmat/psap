import {
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { get, post } from "./api";
import { AdminPortal } from "./AdminPortal";
import {
  assetStateLabel,
  assetsWithTiers,
  formatDate,
  launchStateLabel,
  locationLabel,
  shieldStateLabel,
} from "./format";
import type {
  AnswerRevision,
  Asset,
  Baseline,
  Evidence,
  Launch,
  Question,
  Tier,
  UserAnswerDetail,
  Worker,
  Shield,
} from "./types";

type View = "dashboard" | "asset" | "assessment";
type DemoActor = {
  key: string;
  role: "Business owner" | "Business manager" | "Admin";
  worker: Worker;
};
type Notice = { kind: "success" | "error" | "info"; text: string };

const emptyArray = <T,>(): T[] => [];
const waitingForAnswers = "waiting-4-answers";
const waitingForTierApproval = "waiting-4-tier-approval";
const timedOut = "timedout";
// Admins are workers whose ID starts with this prefix; no assets are assigned to them.
const adminWorkerPrefix = "worker-admin";

function portalPath(role?: DemoActor["role"]): string {
  return role === "Business manager"
    ? "/business-manager"
    : role === "Admin"
      ? "/admin"
      : "/business-owner";
}
const launchesInReview = new Set(["answers-submitted", "waiting-4-tier-approval"]);
const shieldsInProgress = new Set([
  "waiting-4-answers",
  "answers-submitted",
  "waiting-4-evidences",
  "evidences-submitted",
]);

function sameSelection(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((id) => b.includes(id));
}

// Groups the selected answers of a saved questionnaire by question.
function selectionsByQuestion(
  details: UserAnswerDetail[],
): Record<string, string[]> {
  const selected: Record<string, string[]> = {};
  for (const detail of details) {
    selected[detail.questionId] ??= [];
    selected[detail.questionId].push(detail.answerId);
  }
  return selected;
}

// The API keeps no answer history; an answer selected by someone other than the launch's
// creator is a reviewer's revision.
function revisionsOf(
  details: UserAnswerDetail[],
  launch: Launch,
): AnswerRevision[] {
  return details
    .filter((detail) => detail.submittedBy !== launch.createdBy)
    .map((detail) => ({
      id: detail.id,
      questionId: detail.questionId,
      answerId: detail.answerId,
      changedBy: detail.submittedBy,
      changedAt: detail.updatedAt,
    }));
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : "Something went wrong.";
}

function assetDisplayState(
  asset: Asset,
  launches: Launch[],
  isBusinessOwner: boolean,
): string {
  const assetLaunches = launches.filter((launch) => launch.assetId === asset.id);
  const latestLaunch = [...assetLaunches].sort((a, b) =>
    b.createdAt.localeCompare(a.createdAt),
  )[0];
  const activeLaunch = isBusinessOwner
    ? assetLaunches.find((launch) => launch.state === waitingForAnswers)
    : undefined;
  return latestLaunch && launchesInReview.has(latestLaunch.state)
    ? latestLaunch.state
    : activeLaunch?.state ?? asset.state;
}

function safeEvidenceHref(value: string): string | undefined {
  try {
    const url = new URL(value);
    return url.protocol === "https:" || url.protocol === "http:"
      ? url.toString()
      : undefined;
  } catch {
    return undefined;
  }
}

function App() {
  const navigate = useNavigate();
  const location = useLocation();
  const [launches, setLaunches] = useState<Launch[]>([]);
  const [shields, setShields] = useState<Shield[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [tiers, setTiers] = useState<Tier[]>([]);
  const [assetRows, setAssetRows] = useState<Asset[]>([]);
  const assets = useMemo(
    () => assetsWithTiers(assetRows, launches),
    [assetRows, launches],
  );
  const [actorKey, setActorKey] = useState("");
  const [view, setView] = useState<View>("dashboard");
  const [notice, setNotice] = useState<Notice | null>(null);
  const [loadError, setLoadError] = useState("");
  const [isLoading, setIsLoading] = useState(true);
  const [selectedAssetBase, setSelectedAsset] = useState<Asset | null>(null);
  // The open asset follows the refreshed asset list, so its state and tier stay current.
  const selectedAsset = useMemo(
    () =>
      selectedAssetBase
        ? (assets.find((asset) => asset.id === selectedAssetBase.id) ??
          selectedAssetBase)
        : null,
    [assets, selectedAssetBase],
  );
  const [assetSearch, setAssetSearch] = useState("");
  const [assetLaunches, setAssetLaunches] = useState<Launch[]>([]);
  const [assetShields, setAssetShields] = useState<Shield[]>([]);
  const [assetBaselines, setAssetBaselines] = useState<Baseline[]>([]);
  const [detailLoading, setDetailLoading] = useState(false);
  const [activeLaunch, setActiveLaunch] = useState<Launch | null>(null);
  const [activeShield, setActiveShield] = useState<Shield | null>(null);
  const [tierOverride, setTierOverride] = useState("");
  const [evidenceDrafts, setEvidenceDrafts] = useState<
    Record<string, { description: string; url: string }>
  >({});
  const [assessmentType, setAssessmentType] = useState<"launch" | "shield">(
    "launch",
  );
  const [assessmentReadOnly, setAssessmentReadOnly] = useState(false);
  const [answerHistory, setAnswerHistory] = useState<AnswerRevision[]>([]);
  const [evidenceByQuestion, setEvidenceByQuestion] = useState<
    Record<string, Evidence[]>
  >({});
  const [questions, setQuestions] = useState<Question[]>([]);
  const [launchAnswers, setLaunchAnswers] = useState<
    Record<string, string[]>
  >({});
  const [savedAnswers, setSavedAnswers] = useState<Record<string, string[]>>(
    {},
  );
  const [categoryIndex, setCategoryIndex] = useState(0);
  const [launchLoading, setLaunchLoading] = useState(false);
  const [launchSaving, setLaunchSaving] = useState(false);
  const [shieldSaving, setShieldSaving] = useState(false);
  const [launchError, setLaunchError] = useState("");

  const refreshDashboard = useCallback(async (showLoading = true) => {
    if (showLoading) setIsLoading(true);
    setLoadError("");
    try {
      const [assetData, launchRows, shieldRows, workerRows, tierRows] =
        await Promise.all([
          get<Asset[]>("/assets"),
          get<Launch[]>("/launches"),
          get<Shield[]>("/shields"),
          get<Worker[]>("/workers"),
          get<Tier[]>("/tiers"),
        ]);
      setAssetRows(assetData ?? emptyArray());
      setLaunches(launchRows ?? emptyArray());
      setShields(shieldRows ?? emptyArray());
      setWorkers(workerRows ?? emptyArray());
      setTiers(tierRows ?? emptyArray());
    } catch (error) {
      setLoadError(errorText(error));
    } finally {
      if (showLoading) setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    void refreshDashboard();
  }, [refreshDashboard]);

  useEffect(() => {
    if (view !== "dashboard" || isLoading) return;
    const refreshIfVisible = () => {
      if (document.visibilityState === "visible") {
        void refreshDashboard(false);
      }
    };
    const interval = window.setInterval(refreshIfVisible, 5000);
    window.addEventListener("focus", refreshIfVisible);
    return () => {
      window.clearInterval(interval);
      window.removeEventListener("focus", refreshIfVisible);
    };
  }, [isLoading, refreshDashboard, view]);

  const demoActors = useMemo(() => {
    const actors: DemoActor[] = [];
    for (const worker of workers) {
      if (worker.id.startsWith(adminWorkerPrefix)) {
        actors.push({ key: `admin:${worker.id}`, role: "Admin", worker });
        continue;
      }
      if (assets.some((asset) => asset.businessOwner === worker.id)) {
        actors.push({
          key: `owner:${worker.id}`,
          role: "Business owner",
          worker,
        });
      }
      if (assets.some((asset) => asset.businessManager === worker.id)) {
        actors.push({
          key: `manager:${worker.id}`,
          role: "Business manager",
          worker,
        });
      }
    }
    return actors;
  }, [assets, workers]);

  useEffect(() => {
    if (
      demoActors.length > 0 &&
      !demoActors.some((actor) => actor.key === actorKey)
    ) {
      setActorKey(demoActors[0].key);
    }
  }, [actorKey, demoActors]);

  const activeActor = demoActors.find((actor) => actor.key === actorKey);
  const activeWorkerId = activeActor?.worker.id ?? "";
  const isBusinessOwner = activeActor?.role === "Business owner";
  const isBusinessManager = activeActor?.role === "Business manager";
  const isAdmin = activeActor?.role === "Admin";

  useEffect(() => {
    document.title = isAdmin
      ? "PSAP | Admin"
      : isBusinessManager
        ? "PSAP | Business Manager"
        : "PSAP | Business Owner";
  }, [isAdmin, isBusinessManager]);

  useEffect(() => {
    if (demoActors.length === 0) return;
    const requestedRole =
      location.pathname === "/business-manager"
        ? "Business manager"
        : location.pathname === "/admin"
          ? "Admin"
          : location.pathname === "/business-owner"
            ? "Business owner"
            : null;
    if (requestedRole === null) {
      const actor = demoActors[0];
      setActorKey(actor.key);
      navigate(portalPath(actor.role), { replace: true });
      return;
    }
    const matchingActor = demoActors.find((actor) => actor.role === requestedRole);
    if (!matchingActor) {
      navigate("/business-owner", { replace: true });
      return;
    }
    if (activeActor?.role !== requestedRole) {
      setActorKey(matchingActor.key);
    }
  }, [activeActor?.role, demoActors, location.pathname, navigate]);
  const visibleAssets = useMemo(
    () =>
      assets.filter((asset) =>
        isAdmin
          ? true
          : isBusinessOwner
            ? asset.businessOwner === activeWorkerId
            : asset.businessManager === activeWorkerId,
      ),
    [activeWorkerId, assets, isAdmin, isBusinessOwner],
  );
  const visibleAssetIds = useMemo(
    () => new Set(visibleAssets.map((asset) => asset.id)),
    [visibleAssets],
  );
  const visibleLaunches = useMemo(
    () => launches.filter((launch) => visibleAssetIds.has(launch.assetId)),
    [launches, visibleAssetIds],
  );
  const managerReviewQueue = useMemo(
    () =>
      isBusinessManager
        ? visibleLaunches
            .filter((launch) => launch.state === waitingForTierApproval)
            .filter(
              (launch) =>
                !visibleLaunches.some(
                  (other) =>
                    other.assetId === launch.assetId &&
                    other.createdAt > launch.createdAt,
                ),
            )
            .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
        : [],
    [isBusinessManager, visibleLaunches],
  );
  const managerExpiredLaunches = useMemo(
    () =>
      isBusinessManager
        ? visibleLaunches
            .filter((launch) => launch.state === timedOut)
            .filter(
              (launch) =>
                !visibleLaunches.some(
                  (other) =>
                    other.assetId === launch.assetId &&
                    other.createdAt > launch.createdAt,
                ),
            )
            .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
        : [],
    [isBusinessManager, visibleLaunches],
  );
  const managerShieldQueue = useMemo(
    () => {
      if (!isBusinessManager) return [];
      // One task per asset: a replaced or terminated SHIELD can keep an in-progress state.
      const newest = new Map<string, Shield>();
      for (const shield of shields) {
        if (
          !visibleAssetIds.has(shield.assetId) ||
          !shieldsInProgress.has(shield.state)
        ) {
          continue;
        }
        const current = newest.get(shield.assetId);
        if (!current || shield.createdAt > current.createdAt) {
          newest.set(shield.assetId, shield);
        }
      }
      return [...newest.values()].sort((a, b) =>
        b.createdAt.localeCompare(a.createdAt),
      );
    },
    [isBusinessManager, shields, visibleAssetIds],
  );
  const pendingLaunches = useMemo(
    () =>
      (isBusinessOwner ? visibleLaunches : [])
        .filter((launch) => launch.state === waitingForAnswers)
        .filter(
          (launch) =>
            !visibleLaunches.some(
              (other) =>
                other.assetId === launch.assetId &&
                other.createdAt > launch.createdAt,
            ),
        )
        .sort((a, b) => b.createdAt.localeCompare(a.createdAt)),
    [isBusinessOwner, visibleLaunches],
  );
  const ownerLaunchesInReview = useMemo(
    () =>
      isBusinessOwner
        ? visibleLaunches.filter((launch) =>
            launchesInReview.has(launch.state),
          )
        : [],
    [isBusinessOwner, visibleLaunches],
  );
  const owner = activeActor?.worker;
  const tierById = useMemo(
    () => new Map(tiers.map((tier) => [tier.id, tier])),
    [tiers],
  );
  const filteredAssets = useMemo(() => {
    const query = assetSearch.trim().toLowerCase();
    if (!query) return visibleAssets;
    return visibleAssets.filter((asset) => {
      const tier = asset.tierId ? tierById.get(asset.tierId) : undefined;
      const status = assetStateLabel(
        assetDisplayState(asset, visibleLaunches, isBusinessOwner),
      );
      return [
        asset.name,
        asset.id,
        asset.campus,
        asset.building,
        asset.section,
        asset.level,
        asset.wing,
        asset.floor,
        asset.space,
        asset.priority,
        locationLabel(asset),
        tier?.name,
        tier?.title,
        status,
      ]
        .filter((value): value is string => Boolean(value))
        .some((value) => value.toLowerCase().includes(query));
    });
  }, [assetSearch, isBusinessOwner, tierById, visibleAssets, visibleLaunches]);

  async function loadAsset(asset: Asset) {
    setSelectedAsset(asset);
    setView("asset");
    setDetailLoading(true);
    setNotice(null);
    try {
      const query = `?assetId=${encodeURIComponent(asset.id)}`;
      const [history, shields, baselines] = await Promise.all([
        get<Launch[]>(`/launches${query}`),
        get<Shield[]>(`/shields${query}`),
        asset.tierId
          ? get<Baseline[]>(`/baselines?tierId=${encodeURIComponent(asset.tierId)}`)
          : Promise.resolve<Baseline[]>([]),
      ]);
      setAssetBaselines(baselines ?? []);
      setAssetLaunches(
        (history ?? []).sort((a, b) => b.createdAt.localeCompare(a.createdAt)),
      );
      setAssetShields(
        (shields ?? []).sort((a, b) =>
          b.createdAt.localeCompare(a.createdAt),
        ),
      );
    } catch (error) {
      setNotice({ kind: "error", text: errorText(error) });
      setAssetLaunches([]);
      setAssetShields([]);
      setAssetBaselines([]);
    } finally {
      setDetailLoading(false);
    }
  }

  async function loadLaunch(launch: Launch, readOnly = false) {
    setActiveLaunch(null);
    setActiveShield(null);
    setLaunchLoading(true);
    setLaunchError("");
    setNotice(null);
    try {
      const [questionRows, savedRows] = await Promise.all([
        get<Question[]>("/questions?type=launch"),
        get<UserAnswerDetail[]>(
          `/launches/${encodeURIComponent(launch.id)}/answers`,
        ),
      ]);
      const initial = selectionsByQuestion(savedRows ?? []);
      setActiveLaunch(launch);
      setAnswerHistory(revisionsOf(savedRows ?? [], launch));
      setTierOverride("");
      setAssessmentType("launch");
      setAssessmentReadOnly(readOnly);
      setEvidenceByQuestion({});
      setQuestions(questionRows ?? []);
      setLaunchAnswers(initial);
      setSavedAnswers(initial);
      setCategoryIndex(0);
      setView("assessment");
    } catch (error) {
      setLaunchError(errorText(error));
      setView("assessment");
    } finally {
      setLaunchLoading(false);
    }
  }

  async function loadShield(shield: Shield, readOnly = true) {
    setActiveLaunch(null);
    setActiveShield(null);
    setAnswerHistory([]);
    setLaunchLoading(true);
    setLaunchError("");
    setNotice(null);
    try {
      const [questionRows, savedRows, evidenceRows] = await Promise.all([
        get<Question[]>("/questions?type=shield"),
        get<UserAnswerDetail[]>(
          `/shields/${encodeURIComponent(shield.id)}/answers`,
        ),
        get<Evidence[]>(`/shields/${encodeURIComponent(shield.id)}/evidences`),
      ]);
      const initial = selectionsByQuestion(savedRows ?? []);
      const evidencesByQuestion: Record<string, Evidence[]> = {};
      const evidenceDraftsByQuestion: Record<
        string,
        { description: string; url: string }
      > = {};
      for (const evidence of evidenceRows ?? []) {
        evidencesByQuestion[evidence.questionId] ??= [];
        evidencesByQuestion[evidence.questionId].push(evidence);
        evidenceDraftsByQuestion[evidence.questionId] = {
          description: evidence.desc ?? "",
          url: evidence.url ?? "",
        };
      }
      setActiveShield(shield);
      setAssessmentType("shield");
      setAssessmentReadOnly(
        readOnly ||
          !isBusinessManager ||
          !["waiting-4-answers", "waiting-4-evidences"].includes(shield.state),
      );
      setQuestions(questionRows ?? []);
      setLaunchAnswers(initial);
      setSavedAnswers(initial);
      setEvidenceByQuestion(evidencesByQuestion);
      setEvidenceDrafts(evidenceDraftsByQuestion);
      setCategoryIndex(0);
      setView("assessment");
    } catch (error) {
      setLaunchError(errorText(error));
      setView("assessment");
    } finally {
      setLaunchLoading(false);
    }
  }

  async function beginLaunch(asset: Asset) {
    setNotice({ kind: "info", text: "Starting a new LAUNCH questionnaire…" });
    try {
      const launch = await post<Launch>("/launches", {
        assetId: asset.id,
        actor: activeWorkerId,
      });
      await refreshDashboard();
      await loadLaunch(launch);
      setNotice({
        kind: "success",
        text: "LAUNCH is ready. Your answers are saved only when you choose Save progress.",
      });
    } catch (error) {
      await refreshDashboard();
      setNotice({
        kind: "error",
        text: `LAUNCH could not be started: ${errorText(error)}`,
      });
    }
  }

  async function openManagerReview(launch: Launch) {
    const asset = assets.find((row) => row.id === launch.assetId);
    if (!asset) {
      setNotice({
        kind: "error",
        text: "The asset for this LAUNCH could not be found.",
      });
      return;
    }
    await loadAsset(asset);
    await loadLaunch(launch, true);
  }

  async function beginShield(asset: Asset) {
    // The list on screen can be stale (a SHIELD starts on its own when a tier is validated),
    // so check the live history before replacing anything.
    let existing: Shield[];
    try {
      existing = (await get<Shield[]>(
        `/shields?assetId=${encodeURIComponent(asset.id)}`,
      )) ?? [];
    } catch (error) {
      setNotice({
        kind: "error",
        text: `SHIELD could not be started: ${errorText(error)}`,
      });
      return;
    }
    const newestFirst = [...existing].sort((a, b) =>
      b.createdAt.localeCompare(a.createdAt),
    );
    const running = newestFirst.find((shield) =>
      shieldsInProgress.has(shield.state),
    );
    if (
      running &&
      !window.confirm(
        `A SHIELD assessment for ${asset.name} is already in progress (${shieldStateLabel(running.state)}).\n\nStarting a new one cancels it, and its answers and evidence stay in the history as a replaced assessment. Start a new SHIELD anyway?`,
      )
    ) {
      await refreshDashboard();
      await loadAsset(asset);
      await loadShield(running, false);
      return;
    }

    setNotice({ kind: "info", text: "Starting a SHIELD assessment…" });
    try {
      const createdShield = await post<Shield>("/shields", {
        assetId: asset.id,
        actor: activeWorkerId,
      });
      await refreshDashboard();
      await loadAsset(asset);
      await loadShield(createdShield, false);
      setNotice({
        kind: "success",
        text: "SHIELD is ready. Record the observed exposure and supporting evidence.",
      });
    } catch (error) {
      setNotice({
        kind: "error",
        text: `SHIELD could not be started: ${errorText(error)}`,
      });
    }
  }

  async function validateLaunchTier() {
    if (!activeLaunch || !isBusinessManager) return;
    setLaunchSaving(true);
    setLaunchError("");
    try {
      await post(
        `/launches/${encodeURIComponent(activeLaunch.id)}/validate-tier`,
        { tierId: tierOverride, actor: activeWorkerId },
      );
      const validated = {
        ...activeLaunch,
        state: "tier-validated",
        ...(tierOverride ? { tierId: tierOverride } : {}),
      };
      setLaunches((current) =>
        current.map((launch) =>
          launch.id === activeLaunch.id ? validated : launch,
        ),
      );
      setAssetLaunches((current) =>
        current.map((launch) =>
          launch.id === activeLaunch.id ? validated : launch,
        ),
      );
      setActiveLaunch(null);
      setView("dashboard");
      setNotice({
        kind: "success",
        text: "LAUNCH tier validated. SHIELD has started and is in your work queue.",
      });
      await refreshDashboard(false);
    } catch (error) {
      setLaunchError(errorText(error));
    } finally {
      setLaunchSaving(false);
    }
  }

  async function reviseLaunchAnswers() {
    if (!activeLaunch || !managerCanValidate || revisedQuestions.length === 0) {
      return;
    }
    const submissions = revisedQuestions.map((question) => ({
      questionId: question.id,
      answerIds: launchAnswers[question.id] ?? [],
    }));
    const previousTierId = activeLaunch.tierId;
    setLaunchSaving(true);
    setLaunchError("");
    try {
      const result = await post<{ tierId?: string }>(
        `/launches/${encodeURIComponent(activeLaunch.id)}/revise-answers`,
        { answers: submissions, actor: activeWorkerId },
      );
      const revised = {
        ...activeLaunch,
        tierId: result.tierId || activeLaunch.tierId,
      };
      const apply = (rows: Launch[]) =>
        rows.map((launch) => (launch.id === revised.id ? revised : launch));
      setLaunches(apply);
      setAssetLaunches(apply);
      setActiveLaunch(revised);
      setSavedAnswers(launchAnswers);
      setAnswerHistory(
        revisionsOf(
          (await get<UserAnswerDetail[]>(
            `/launches/${encodeURIComponent(activeLaunch.id)}/answers`,
          )) ?? [],
          activeLaunch,
        ),
      );
      const newName = revised.tierId ? tierById.get(revised.tierId)?.name : "";
      setNotice({
        kind: "success",
        text:
          revised.tierId === previousTierId
            ? "Your revisions were recorded under your name. The suggested tier is unchanged."
            : `Your revisions were recorded under your name. The suggested tier is now ${newName || "updated"}.`,
      });
    } catch (error) {
      setLaunchError(errorText(error));
    } finally {
      setLaunchSaving(false);
    }
  }

  async function saveShieldAnswers(finalize = false) {
    if (!activeShield || !isBusinessManager || assessmentReadOnly) return;
    const unanswered = questions.filter(
      (question) => (launchAnswers[question.id] ?? []).length === 0,
    ).length;
    if (finalize && unanswered > 0) {
      setLaunchError(
        `Answer all ${questions.length} SHIELD questions before continuing. ${unanswered} remain unanswered.`,
      );
      return;
    }
    const submissions = questions
      .filter((question) => (launchAnswers[question.id] ?? []).length > 0)
      .map((question) => ({
        questionId: question.id,
        answerIds: launchAnswers[question.id],
      }));
    setShieldSaving(true);
    setLaunchError("");
    try {
      await post(
        `/shields/${encodeURIComponent(activeShield.id)}/${
          finalize ? "finalize-answers" : "submit-answers"
        }`,
        { answers: submissions, actor: activeWorkerId },
      );
      setSavedAnswers(launchAnswers);
      if (finalize) {
        setActiveShield((current) =>
          current ? { ...current, state: "waiting-4-evidences" } : current,
        );
        setNotice({
          kind: "success",
          text: "SHIELD answers saved. Add evidence for each required question.",
        });
      } else {
        setNotice({ kind: "success", text: "SHIELD answers saved." });
      }
    } catch (error) {
      setLaunchError(errorText(error));
    } finally {
      setShieldSaving(false);
    }
  }

  async function saveShieldEvidences(finalize = false) {
    if (!activeShield || !isBusinessManager || assessmentReadOnly) return;
    const evidences = questions
      .map((question) => ({
        questionId: question.id,
        description: evidenceDrafts[question.id]?.description.trim() ?? "",
        url: evidenceDrafts[question.id]?.url.trim() ?? "",
      }))
      .filter((evidence) => evidence.description || evidence.url);
    const hasInvalidEvidenceUrl = evidences.some(
      (evidence) => evidence.url && !safeEvidenceHref(evidence.url),
    );
    if (hasInvalidEvidenceUrl) {
      setLaunchError("Evidence links must be valid HTTP or HTTPS URLs.");
      return;
    }
    const missingEvidence = questions.filter(
      (question) =>
        question.evidenceRequired &&
        !evidenceDrafts[question.id]?.description.trim() &&
        !evidenceDrafts[question.id]?.url.trim(),
    ).length;
    if (finalize && missingEvidence > 0) {
      setLaunchError(
        `Add evidence for each required question. ${missingEvidence} still need evidence.`,
      );
      return;
    }
    setShieldSaving(true);
    setLaunchError("");
    try {
      const result = await post<{ score?: number }>(
        `/shields/${encodeURIComponent(activeShield.id)}/${
          finalize ? "finalize-evidences" : "submit-evidences"
        }`,
        { evidences, actor: activeWorkerId },
      );
      if (finalize) {
        const completed = {
          ...activeShield,
          state: "completed",
          score: result.score ?? activeShield.score,
        };
        setActiveShield(completed);
        setShields((current) =>
          current.map((shield) =>
            shield.id === completed.id ? completed : shield,
          ),
        );
        setAssetShields((current) =>
          current.map((shield) =>
            shield.id === completed.id ? completed : shield,
          ),
        );
        setAssessmentReadOnly(true);
        await refreshDashboard(false);
        setNotice({
          kind: "success",
          text: `SHIELD completed. Exposure score: ${completed.score} / 45.`,
        });
      } else {
        setNotice({ kind: "success", text: "SHIELD evidence saved." });
      }
    } catch (error) {
      setLaunchError(errorText(error));
    } finally {
      setShieldSaving(false);
    }
  }

  function changeAnswer(question: Question, answerId: string) {
    if (assessmentReadOnly && !managerCanValidate) return;
    setLaunchError("");
    setLaunchAnswers((current) => {
      const selected = current[question.id] ?? [];
      if (!question.allowMultipleAnswers) {
        return { ...current, [question.id]: [answerId] };
      }
      if (selected.includes(answerId)) {
        const next = selected.filter((id) => id !== answerId);
        if (
          next.length === 0 &&
          (savedAnswers[question.id]?.length ?? 0) > 0
        ) {
          setLaunchError(
            "Keep at least one choice selected for a saved question. The API does not support clearing an answer.",
          );
          return current;
        }
        return { ...current, [question.id]: next };
      }
      return { ...current, [question.id]: [...selected, answerId] };
    });
  }

  async function saveLaunch(finalize = false) {
    if (!activeLaunch || assessmentReadOnly) return;
    const unanswered = questions.filter(
      (question) => (launchAnswers[question.id] ?? []).length === 0,
    ).length;
    if (
      finalize &&
      unanswered > 0 &&
      !window.confirm(
        `${unanswered} question${unanswered === 1 ? "" : "s"} will remain unanswered. You can still submit this LAUNCH for review. Continue?`,
      )
    ) {
      return;
    }

    const submissions = questions
      .filter((question) => (launchAnswers[question.id] ?? []).length > 0)
      .map((question) => ({
        questionId: question.id,
        answerIds: launchAnswers[question.id],
      }));
    setLaunchSaving(true);
    setLaunchError("");
    try {
      await post(
        `/launches/${encodeURIComponent(activeLaunch.id)}/${
          finalize ? "finalize-answers" : "submit-answers"
        }`,
        { answers: submissions, actor: activeWorkerId },
      );
      if (finalize) {
        setLaunches((current) =>
          current.map((launch) =>
            launch.id === activeLaunch.id
              ? { ...launch, state: "answers-submitted" }
              : launch,
          ),
        );
        setNotice({
          kind: "success",
          text: "LAUNCH submitted. Your business manager or security assessor will review it.",
        });
        await refreshDashboard();
        setView("dashboard");
        setActiveLaunch(null);
      } else {
        setSavedAnswers(launchAnswers);
        setNotice({ kind: "success", text: "Your progress has been saved." });
      }
    } catch (error) {
      setLaunchError(errorText(error));
    } finally {
      setLaunchSaving(false);
    }
  }

  function goToDashboard() {
    setView("dashboard");
    setSelectedAsset(null);
    setActiveLaunch(null);
    setActiveShield(null);
    setNotice(null);
  }

  function backToAssetDetails() {
    setView("asset");
    setActiveLaunch(null);
    setActiveShield(null);
    setNotice(null);
  }

  // Each question is its own category: the step panel lists the questions by title.
  const category = questions[categoryIndex];
  const categoryQuestions = category ? [category] : [];
  const unansweredCount = questions.filter(
    (question) => (launchAnswers[question.id] ?? []).length === 0,
  ).length;
  const latestAssetLaunch = assetLaunches[0];
  const assetDetailState =
    latestAssetLaunch &&
    (latestAssetLaunch.state === waitingForAnswers ||
      launchesInReview.has(latestAssetLaunch.state))
      ? latestAssetLaunch.state
      : selectedAsset?.state;
  const managerCanValidate =
    isBusinessManager &&
    activeLaunch !== null &&
    activeLaunch.state === waitingForTierApproval;
  const answersLocked = assessmentReadOnly && !managerCanValidate;
  const revisedQuestions = managerCanValidate
    ? questions.filter(
        (question) =>
          !sameSelection(
            launchAnswers[question.id] ?? [],
            savedAnswers[question.id] ?? [],
          ),
      )
    : [];
  const revisionsByQuestion = useMemo(() => {
    const byQuestion = new Map<string, AnswerRevision[]>();
    for (const entry of answerHistory) {
      byQuestion.set(entry.questionId, [
        ...(byQuestion.get(entry.questionId) ?? []),
        entry,
      ]);
    }
    return byQuestion;
  }, [answerHistory]);
  const workerName = (id: string) =>
    workers.find((worker) => worker.id === id)?.name ?? id;
  const answerText = (id?: string) =>
    questions
      .flatMap((question) => question.answers)
      .find((answer) => answer.id === id)?.text ?? "";

  useEffect(() => {
    if (view !== "assessment" || questions.length < 2) return;
    function onKeyDown(event: KeyboardEvent) {
      if (!event.altKey || !["ArrowLeft", "ArrowRight"].includes(event.key)) {
        return;
      }
      event.preventDefault();
      setCategoryIndex((current) =>
        event.key === "ArrowRight"
          ? Math.min(current + 1, questions.length - 1)
          : Math.max(current - 1, 0),
      );
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [questions.length, view]);

  return (
    <div className="app-shell">
      <header className="topbar">
        <button className="brand" onClick={goToDashboard} aria-label="PSAP home">
          <span className="brand-mark">P</span>
          <span className="brand-name">
            PSAP <small>Physical Security Assessment Program</small>
          </span>
        </button>
        <div className="topbar-right">
          <span className="demo-label">
            <span className="demo-dot" /> DEMO
          </span>
          <label className="owner-picker">
            <span>Viewing as</span>
            <select
              aria-label="Select demo user and role"
              value={actorKey}
              onChange={(event) => {
                const nextActor = demoActors.find(
                  (actor) => actor.key === event.target.value,
                );
                setActorKey(event.target.value);
                navigate(portalPath(nextActor?.role));
                setView("dashboard");
                setSelectedAsset(null);
                setActiveLaunch(null);
                setActiveShield(null);
              }}
              disabled={demoActors.length === 0}
            >
              {demoActors.map((actor) => (
                <option key={actor.key} value={actor.key}>
                  {actor.worker.name} · {actor.role}
                </option>
              ))}
            </select>
          </label>
          <div className="avatar" aria-hidden="true">
            {owner?.name
              ?.split(/\s+/)
              .map((part) => part[0])
              .join("")
              .slice(0, 2) ?? "BO"}
          </div>
        </div>
      </header>

      <div className="demo-banner">
        Demo environment · No authentication · Changes are stored by the PSAP API
      </div>

      <main className="main-content">
        {notice && (
          <div className={`notice notice-${notice.kind}`} role="status">
            <span>{notice.text}</span>
            <button
              className="notice-close"
              onClick={() => setNotice(null)}
              aria-label="Dismiss message"
            >
              ×
            </button>
          </div>
        )}

        {loadError && (
          <div className="error-state" role="alert">
            <div>
              <strong>Could not load PSAP data</strong>
              <p>{loadError}</p>
              <p className="error-hint">
                Make sure the backend API is running on localhost:8080.
              </p>
            </div>
            <button
              className="button button-secondary"
              onClick={() => void refreshDashboard()}
            >
              Try again
            </button>
          </div>
        )}

        {isLoading && !loadError && (
          <div className="loading-state">
            <span className="spinner" /> Connecting to PSAP…
          </div>
        )}

        {!isLoading && !loadError && view === "dashboard" && isAdmin && (
          <AdminPortal
            assets={assets}
            launches={launches}
            shields={shields}
            workers={workers}
            tiers={tiers}
            onOpenAsset={(asset) => void loadAsset(asset)}
          />
        )}

        {!isLoading && !loadError && view === "dashboard" && !isAdmin && (
          <section aria-labelledby="dashboard-title">
            <div className="page-heading heading-row">
              <div>
                <div className="eyebrow">
                  {isBusinessOwner ? "BUSINESS OWNER PORTAL" : "BUSINESS MANAGER PORTAL"}
                </div>
                <h1 id="dashboard-title">
                  Good to see you, {owner?.name ?? "User"}
                </h1>
                <p>
                  {isBusinessOwner
                    ? "Manage your secure spaces and keep their business assessments up to date."
                    : "Validate submitted LAUNCH assessments and assess observable SHIELD exposure for assigned assets."}
                </p>
              </div>
            </div>

            <div className="metric-grid">
              <Metric
                label={isBusinessOwner ? "Assets you own" : "Assets you manage"}
                value={visibleAssets.length}
                caption={
                  isBusinessOwner
                    ? "Secure rooms and areas"
                    : "Assigned secure rooms and areas"
                }
                accent="blue"
              />
              <Metric
                label={isBusinessOwner ? "LAUNCH actions" : "LAUNCH reviews"}
                value={
                  isBusinessOwner
                    ? pendingLaunches.length
                    : managerReviewQueue.length
                }
                caption={
                  isBusinessOwner
                    ? pendingLaunches.length > 0
                      ? "Waiting for your input"
                      : ownerLaunchesInReview.length > 0
                        ? `${ownerLaunchesInReview.length} submitted for review`
                        : "No owner action needed"
                    : managerReviewQueue.length > 0
                      ? "Awaiting tier validation"
                      : "No LAUNCH reviews waiting"
                }
                accent={
                  (isBusinessOwner
                    ? pendingLaunches.length
                    : managerReviewQueue.length) > 0
                    ? "amber"
                    : "green"
                }
              />
              <Metric
                label={isBusinessManager ? "SHIELD in progress" : "Tiered assets"}
                value={
                  isBusinessManager
                    ? managerShieldQueue.length
                    : visibleAssets.filter((asset) => asset.tierId).length
                }
                caption={
                  isBusinessManager
                    ? "Continue exposure assessments"
                    : "Validated by security"
                }
                accent="navy"
              />
            </div>

            <div className="dashboard-grid">
              <section className="panel work-panel" aria-labelledby="work-title">
                <div className="panel-heading">
                  <div>
                    <div className="eyebrow">YOUR NEXT STEP</div>
                    <h2 id="work-title">
                      {isBusinessOwner ? "LAUNCH tasks" : "Manager work queue"}
                    </h2>
                  </div>
                  <span className="count-badge">
                    {isBusinessOwner
                      ? pendingLaunches.length
                      : managerReviewQueue.length +
                        managerShieldQueue.length +
                        managerExpiredLaunches.length}
                  </span>
                </div>
                {isBusinessManager ? (
                  managerReviewQueue.length === 0 &&
                  managerShieldQueue.length === 0 &&
                  managerExpiredLaunches.length === 0 ? (
                    <div className="empty-state compact-empty">
                      <span className="empty-icon">✓</span>
                      <strong>You’re all caught up</strong>
                      <span>
                        Submitted LAUNCH assessments and active SHIELD work will
                        appear here.
                      </span>
                    </div>
                  ) : (
                    <div className="task-list">
                      {managerReviewQueue.map((launch) => {
                        const asset = assets.find(
                          (row) => row.id === launch.assetId,
                        );
                        return (
                          <article className="task-card" key={launch.id}>
                            <div className="task-icon" aria-hidden="true">L</div>
                            <div className="task-copy">
                              <strong>{asset?.name ?? launch.assetId}</strong>
                              <span>
                                {asset
                                  ? locationLabel(asset)
                                  : "Asset details loading"}
                              </span>
                              <small>
                                Submitted {formatDate(launch.updatedAt)}
                              </small>
                            </div>
                            <button
                              className="button button-small button-primary"
                              onClick={() => void openManagerReview(launch)}
                            >
                              Review LAUNCH <span aria-hidden="true">→</span>
                            </button>
                          </article>
                        );
                      })}
                      {managerShieldQueue.map((shield) => {
                        const asset = assets.find(
                          (row) => row.id === shield.assetId,
                        );
                        return (
                          <article className="task-card" key={shield.id}>
                            <div className="task-icon shield-task-icon" aria-hidden="true">S</div>
                            <div className="task-copy">
                              <strong>{asset?.name ?? shield.assetId}</strong>
                              <span>
                                {asset
                                  ? locationLabel(asset)
                                  : "Asset details loading"}
                              </span>
                              <small>
                                SHIELD · {shieldStateLabel(shield.state)}
                              </small>
                            </div>
                            <button
                              className="button button-small button-primary"
                              onClick={() => {
                                if (asset) {
                                  void loadAsset(asset).then(() =>
                                    loadShield(shield, false),
                                  );
                                }
                              }}
                              disabled={!asset}
                            >
                              Continue SHIELD <span aria-hidden="true">→</span>
                            </button>
                          </article>
                        );
                      })}
                      {managerExpiredLaunches.map((launch) => {
                        const asset = assets.find(
                          (row) => row.id === launch.assetId,
                        );
                        return (
                          <article className="task-card expired-task-card" key={launch.id}>
                            <div className="task-icon expired-task-icon" aria-hidden="true">!</div>
                            <div className="task-copy">
                              <strong>{asset?.name ?? launch.assetId}</strong>
                              <span>
                                {asset
                                  ? locationLabel(asset)
                                  : "Asset details loading"}
                              </span>
                              <small>
                                LAUNCH timed out · Ask the owner to request a
                                reassessment
                              </small>
                            </div>
                            <button
                              className="button button-small button-secondary"
                              onClick={() => void openManagerReview(launch)}
                              disabled={!asset}
                            >
                              View record <span aria-hidden="true">→</span>
                            </button>
                          </article>
                        );
                      })}
                    </div>
                  )
                ) : pendingLaunches.length === 0 ? (
                  <div className="empty-state compact-empty">
                    <span className="empty-icon">✓</span>
                    <strong>
                      {ownerLaunchesInReview.length > 0
                        ? "Your LAUNCH is in review"
                        : isBusinessOwner
                          ? "You’re all caught up"
                          : "No assessments awaiting your review"}
                    </strong>
                    <span>
                      {ownerLaunchesInReview.length > 0
                        ? "Your business manager or security assessor will review your submitted answers."
                        : isBusinessOwner
                          ? "No LAUNCH questionnaires need your input."
                          : "You can open an asset to view its LAUNCH and SHIELD history."}
                    </span>
                  </div>
                ) : (
                  <div className="task-list">
                    {pendingLaunches.map((launch) => {
                      const asset = assets.find(
                        (row) => row.id === launch.assetId,
                      );
                      return (
                        <article className="task-card" key={launch.id}>
                          <div className="task-icon" aria-hidden="true">
                            L
                          </div>
                          <div className="task-copy">
                            <strong>{asset?.name ?? launch.assetId}</strong>
                            <span>
                              {asset ? locationLabel(asset) : "Asset details loading"}
                            </span>
                            <small>
                              Started {formatDate(launch.createdAt)} ·{" "}
                              {launchStateLabel(launch.state)}
                            </small>
                          </div>
                          <button
                            className="button button-small button-primary"
                            onClick={() => void loadLaunch(launch)}
                          >
                            Continue <span aria-hidden="true">→</span>
                          </button>
                        </article>
                      );
                    })}
                  </div>
                )}
              </section>

              <aside className="panel principle-panel">
                <div className="principle-symbol" aria-hidden="true">
                  i
                </div>
                <div className="eyebrow">
                  {isBusinessManager ? "MANAGER RESPONSIBILITIES" : "A QUICK REMINDER"}
                </div>
                <h2>
                  {isBusinessManager
                    ? "Validate business impact, then assess exposure"
                    : "LAUNCH is about business impact"}
                </h2>
                <p>
                  {isBusinessManager
                    ? "Check submitted answers against the available evidence. Confirm or override the tier, then record SHIELD conditions with evidence."
                    : "Describe what the room supports and what would happen if it were unavailable. Security will validate your answers and confirm the tier."}
                </p>
                <div className="principle-rule">
                  {isBusinessManager
                    ? "SHIELD documents observable exposure. It does not change the validated tier."
                    : "You won’t be asked to choose cameras, alarms, or other security controls."}
                </div>
              </aside>
            </div>

            <section className="assets-section" aria-labelledby="assets-title">
              <div className="section-heading">
                <div>
                  <div className="eyebrow">YOUR PORTFOLIO</div>
                  <h2 id="assets-title">
                    {isBusinessOwner ? "Assets you own" : "Assets you manage"}
                  </h2>
                </div>
              </div>
              {visibleAssets.length === 0 ? (
                <div className="panel empty-assets">
                  <div className="empty-icon">⌂</div>
                  <h3>
                    {isBusinessOwner
                      ? "No assets assigned yet"
                      : "No assets assigned to you"}
                  </h3>
                  <p>
                    {isBusinessOwner
                      ? "Secure rooms and areas assigned to you as business owner will appear here."
                      : "Assets assigned to you as business manager will appear here."}
                  </p>
                </div>
              ) : (
                <>
                  <div className="asset-toolbar">
                    <label className="asset-search">
                      <span>Search assets</span>
                      <input
                        type="search"
                        value={assetSearch}
                        onChange={(event) => setAssetSearch(event.target.value)}
                        placeholder="Name, location, tier, or status"
                      />
                    </label>
                    <span className="muted" aria-live="polite">
                      Showing {filteredAssets.length} of {visibleAssets.length}{" "}
                      {visibleAssets.length === 1 ? "asset" : "assets"}
                    </span>
                  </div>
                  {filteredAssets.length === 0 ? (
                    <div className="panel asset-search-empty">
                      <strong>No matching assets</strong>
                      <span>Try a different name, location, tier, or status.</span>
                    </div>
                  ) : (
                    <div className="asset-table-wrap">
                      <table
                        className="asset-table"
                        aria-label="Assets assigned to your selected role"
                      >
                        <thead>
                          <tr>
                            <th scope="col">Asset</th>
                            <th scope="col">Location</th>
                            <th scope="col">Tier</th>
                            <th scope="col">Status</th>
                            <th scope="col">Action</th>
                          </tr>
                        </thead>
                        <tbody>
                  {filteredAssets.map((asset) => {
                    const assetLaunchesForCurrent = visibleLaunches.filter(
                      (launch) => launch.assetId === asset.id,
                    );
                    const active = isBusinessOwner
                      ? assetLaunchesForCurrent.find(
                      (launch) =>
                        launch.state === waitingForAnswers,
                      )
                      : undefined;
                    const latestLaunch = assetLaunchesForCurrent
                      .sort((a, b) =>
                        b.createdAt.localeCompare(a.createdAt),
                      )[0];
                    const activeShield = isBusinessManager
                      ? shields
                          .filter(
                            (shield) =>
                              shield.assetId === asset.id &&
                              shieldsInProgress.has(shield.state),
                          )
                          .sort((a, b) =>
                            b.createdAt.localeCompare(a.createdAt),
                          )[0]
                      : undefined;
                    const awaitingReview =
                      latestLaunch && launchesInReview.has(latestLaunch.state);
                    const displayState = assetDisplayState(
                      asset,
                      visibleLaunches,
                      isBusinessOwner,
                    );
                    const tier = asset.tierId
                      ? tierById.get(asset.tierId)
                      : undefined;
                    return (
                      <tr key={asset.id}>
                        <th scope="row">
                          <button
                            className="asset-table-name"
                            onClick={() => void loadAsset(asset)}
                          >
                            {asset.name}
                          </button>
                          <span className="asset-table-id">{asset.id}</span>
                        </th>
                        <td>{locationLabel(asset) || "—"}</td>
                        <td>
                          {tier ? (
                            <>
                              <span className="tier-dot" />
                              {tier.name} · {tier.title}
                            </>
                          ) : (
                            <span className="muted">Tier not assigned</span>
                          )}
                        </td>
                        <td>
                          <span
                            className={`state-pill state-${displayState}`}
                          >
                            {assetStateLabel(displayState)}
                          </span>
                        </td>
                        <td>
                          {active ? (
                            <button
                              className="asset-table-action"
                              onClick={() => void loadLaunch(active)}
                            >
                              Continue LAUNCH <span aria-hidden="true">→</span>
                            </button>
                          ) : isBusinessManager && activeShield ? (
                            <span className="asset-table-actions">
                              <button
                                className="asset-table-action"
                                onClick={() => {
                                  void loadAsset(asset).then(() =>
                                    loadShield(activeShield, false),
                                  );
                                }}
                              >
                                Continue SHIELD <span aria-hidden="true">→</span>
                              </button>
                              <button
                                className="asset-table-action asset-table-action-secondary"
                                onClick={() => void beginShield(asset)}
                              >
                                Start new SHIELD
                              </button>
                            </span>
                          ) : isBusinessManager ? (
                            latestLaunch?.state === "tier-validated" ||
                            asset.state === "pending-shield" ||
                            asset.state === "shielded" ? (
                              <button
                                className="asset-table-action"
                                onClick={() => void beginShield(asset)}
                              >
                                Start SHIELD <span aria-hidden="true">→</span>
                              </button>
                            ) : latestLaunch?.state === waitingForTierApproval ? (
                              <button
                                className="asset-table-action"
                                onClick={() => void openManagerReview(latestLaunch)}
                              >
                                Review LAUNCH <span aria-hidden="true">→</span>
                              </button>
                            ) : (
                              <button
                                className="asset-table-action"
                                onClick={() => void loadAsset(asset)}
                              >
                                View history <span aria-hidden="true">→</span>
                              </button>
                            )
                          ) : !isBusinessOwner ? (
                            <button
                              className="asset-table-action"
                              onClick={() => void loadAsset(asset)}
                            >
                              View history <span aria-hidden="true">→</span>
                            </button>
                          ) : awaitingReview ? (
                            <span className="asset-table-note">In review</span>
                          ) : (
                            <button
                              className="asset-table-action"
                              onClick={() => void beginLaunch(asset)}
                            >
                              {latestLaunch ? "Request reassessment" : "Start LAUNCH"}{" "}
                              <span aria-hidden="true">→</span>
                            </button>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                        </tbody>
                      </table>
                    </div>
                  )}
                </>
              )}
            </section>

            <footer className="page-footer">
              <span>PSAP · Secure room and area assessment</span>
              <button
                className="text-button"
                onClick={() => void refreshDashboard()}
              >
                Refresh data
              </button>
            </footer>
          </section>
        )}

        {!isLoading && !loadError && view === "asset" && selectedAsset && (
          <section aria-labelledby="asset-title">
            <button className="back-link" onClick={goToDashboard}>
              <span aria-hidden="true">←</span> Back to my assets
            </button>
            <div className="page-heading detail-heading">
              <div>
                <div className="eyebrow">ASSET DETAILS</div>
                <h1 id="asset-title">{selectedAsset.name}</h1>
                <p>{locationLabel(selectedAsset)}</p>
              </div>
              <div className="detail-actions">
                {isBusinessOwner &&
                latestAssetLaunch?.state === waitingForAnswers ? (
                  <button
                    className="button button-primary"
                    onClick={() => void loadLaunch(latestAssetLaunch)}
                  >
                    Continue LAUNCH
                  </button>
                ) : latestAssetLaunch &&
                  launchesInReview.has(latestAssetLaunch.state) ? (
                  <button className="button button-secondary" disabled>
                    Awaiting review
                  </button>
                ) : isBusinessOwner ? (
                  <button
                    className="button button-primary"
                    onClick={() => void beginLaunch(selectedAsset)}
                  >
                    {assetLaunches.length === 0
                      ? "Start LAUNCH"
                      : "Request reassessment"}
                  </button>
                ) : isBusinessManager ? (
                  (() => {
                    const activeShield = assetShields.find((shield) =>
                      shieldsInProgress.has(shield.state),
                    );
                    const canStartShield =
                      latestAssetLaunch?.state === "tier-validated" ||
                      selectedAsset.state === "pending-shield" ||
                      selectedAsset.state === "shielded";
                    return activeShield ? (
                      <>
                        <button
                          className="button button-secondary"
                          onClick={() => void beginShield(selectedAsset)}
                        >
                          Start new SHIELD
                        </button>
                        <button
                          className="button button-primary"
                          onClick={() =>
                            void loadShield(activeShield, false)
                          }
                        >
                          Continue SHIELD
                        </button>
                      </>
                    ) : canStartShield ? (
                      <button
                        className="button button-primary"
                        onClick={() => void beginShield(selectedAsset)}
                      >
                        Start SHIELD
                      </button>
                    ) : null;
                  })()
                ) : null}
              </div>
            </div>

            {detailLoading ? (
              <div className="loading-state">
                <span className="spinner" /> Loading asset history…
              </div>
            ) : (
              <>
                <div className="detail-summary-grid">
                  <div className="panel detail-summary">
                    <div className="eyebrow">CURRENT STATUS</div>
                    <span
                      className={`state-pill state-${assetDetailState}`}
                    >
                      {assetStateLabel(assetDetailState ?? selectedAsset.state)}
                    </span>
                    <h2>
                      {selectedAsset.tierId
                        ? tierById.get(selectedAsset.tierId)?.name ??
                          "Tier assigned"
                        : "Tier not assigned"}
                    </h2>
                    <p>
                      {selectedAsset.tierId
                        ? tierById.get(selectedAsset.tierId)?.title ??
                          "Confirmed by the assessment process."
                        : "A tier is confirmed after a business assessment is reviewed."}
                    </p>
                  </div>
                  <div className="panel location-panel">
                    <div className="eyebrow">LOCATION</div>
                    <dl className="location-list">
                      <div>
                        <dt>Campus</dt>
                        <dd>{selectedAsset.campus || "—"}</dd>
                      </div>
                      <div>
                        <dt>Building</dt>
                        <dd>{selectedAsset.building || "—"}</dd>
                      </div>
                      <div>
                        <dt>Floor / space</dt>
                        <dd>
                          {[selectedAsset.floor, selectedAsset.space]
                            .filter(Boolean)
                            .join(" · ") || "—"}
                        </dd>
                      </div>
                    </dl>
                  </div>
                </div>

                <div className="panel history-panel">
                  <div className="panel-heading">
                    <div>
                      <div className="eyebrow">ASSESSMENT RECORD</div>
                      <h2>LAUNCH history</h2>
                    </div>
                    <span className="muted">
                      {assetLaunches.length}{" "}
                      {assetLaunches.length === 1 ? "assessment" : "assessments"}
                    </span>
                  </div>
                  {assetLaunches.length === 0 ? (
                    <p className="muted">
                      No LAUNCH assessments have been started for this asset.
                    </p>
                  ) : (
                    <div className="history-list">
                      {assetLaunches.map((launch) => (
                        <div className="history-row" key={launch.id}>
                          <div className="history-marker" aria-hidden="true" />
                          <div className="history-copy">
                            <strong>{launchStateLabel(launch.state)}</strong>
                            <span>
                              Started {formatDate(launch.createdAt)}
                            </span>
                          </div>
                          <span className="muted">
                            {launch.tierId
                              ? tierById.get(launch.tierId)?.name ??
                                "Tier review"
                              : "Tier pending"}
                          </span>
                          {launch.state === waitingForAnswers &&
                          isBusinessOwner ? (
                            <button
                              className="text-button"
                              onClick={() => void loadLaunch(launch)}
                            >
                              Continue
                            </button>
                          ) : (
                            <button
                              className="text-button"
                              onClick={() =>
                                void loadLaunch(
                                  launch,
                                  launch.state !== waitingForAnswers ||
                                    !isBusinessOwner,
                                )
                              }
                            >
                              View answers
                            </button>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="panel history-panel">
                  <div className="panel-heading">
                    <div>
                      <div className="eyebrow">EXPOSURE RECORD</div>
                      <h2>SHIELD history</h2>
                    </div>
                    <span className="muted">
                      {assetShields.length}{" "}
                      {assetShields.length === 1 ? "assessment" : "assessments"}
                    </span>
                  </div>
                  {assetShields.length === 0 ? (
                    <p className="muted">
                      No SHIELD assessments have been started for this asset.
                    </p>
                  ) : (
                    <div className="history-list">
                      {assetShields.map((shield) => (
                        <div className="history-row" key={shield.id}>
                          <div className="history-marker shield-marker" aria-hidden="true" />
                          <div className="history-copy">
                            <strong>
                              {shieldStateLabel(shield.state)}
                            </strong>
                            <span>
                              Started {formatDate(shield.createdAt)}
                            </span>
                          </div>
                          <span className="muted">
                            {shield.score > 0
                              ? `Exposure score ${shield.score} / 45`
                              : "Score pending"}
                          </span>
                          <button
                            className="text-button"
                            onClick={() =>
                              void loadShield(
                                shield,
                                !(isBusinessManager &&
                                  shieldsInProgress.has(shield.state)),
                              )
                            }
                          >
                            {isBusinessManager &&
                            shieldsInProgress.has(shield.state)
                              ? "Continue SHIELD"
                              : "View SHIELD"}
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="detail-lower-grid">
                  <div className="panel">
                    <div className="eyebrow">RELATED RECORDS</div>
                    <h2>Baselines</h2>
                    {assetBaselines.length === 0 ? (
                      <p className="muted">
                        Baselines appear once the asset has a validated tier.
                      </p>
                    ) : (
                      <ul className="record-list">
                        {assetBaselines.map((baseline) => (
                          <li key={baseline.id}>
                            <span>{baseline.name}</span>
                            <span className="state-pill">{baseline.title}</span>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                  <div className="panel guide-panel">
                    <div className="eyebrow">
                      {isBusinessOwner ? "BUSINESS OWNER GUIDE" : "ASSESSMENT GUIDE"}
                    </div>
                    <h2>{isBusinessOwner ? "What to expect" : "Manager review"}</h2>
                    {isBusinessOwner ? (
                      <ul className="guide-list">
                        <li>Answer based on the room as it is used today.</li>
                        <li>Describe business impact, not security equipment.</li>
                        <li>
                          Security reviews the answers and confirms the tier.
                        </li>
                        <li>
                          A tier changes only through a formal reassessment.
                        </li>
                      </ul>
                    ) : (
                      <ul className="guide-list">
                        <li>Verify business answers against available evidence.</li>
                        <li>Confirm the calculated tier or assign an override.</li>
                        <li>Record SHIELD exposure with supporting evidence.</li>
                        <li>SHIELD does not change the validated tier.</li>
                      </ul>
                    )}
                    <p className="guide-note">
                      SHIELD measures observable exposure; it does not change
                      this asset’s tier.
                    </p>
                  </div>
                </div>
              </>
            )}
          </section>
        )}

        {view === "assessment" && (
          <section className="launch-view" aria-labelledby="assessment-title">
            <button className="back-link" onClick={backToAssetDetails}>
              <span aria-hidden="true">←</span> Back to asset details
            </button>
            {launchLoading ? (
              <div className="loading-state">
                <span className="spinner" /> Loading assessment…
              </div>
            ) : launchError && !activeLaunch && !activeShield ? (
              <div className="error-state" role="alert">
                <div>
                  <strong>Could not open this assessment</strong>
                  <p>{launchError}</p>
                </div>
                <button className="button button-secondary" onClick={goToDashboard}>
                  Return to overview
                </button>
              </div>
            ) : activeLaunch || activeShield ? (
              <>
                <div className="page-heading launch-heading">
                  <div>
                    <div className="eyebrow">
                      {assessmentType === "launch"
                        ? managerCanValidate
                          ? "LAUNCH VALIDATION"
                          : "BUSINESS IMPACT ASSESSMENT"
                        : isBusinessManager
                          ? "MANAGER SHIELD ASSESSMENT"
                          : "SECURITY EXPOSURE ASSESSMENT"}
                      {assessmentReadOnly ? " · READ ONLY" : ""}
                    </div>
                    <h1 id="assessment-title">
                      {assets.find(
                        (asset) =>
                          asset.id === (activeLaunch?.assetId ?? activeShield?.assetId),
                      )?.name ??
                        (assessmentType === "launch"
                          ? "LAUNCH questionnaire"
                          : "SHIELD questionnaire")}
                    </h1>
                    <p>
                      {managerCanValidate
                        ? "Review the submitted answers. You can correct an answer if needed (your changes are saved under your name and the tier is recalculated), then confirm the calculated tier or select an override."
                        : assessmentReadOnly
                        ? `Viewing saved ${assessmentType.toUpperCase()} answers${activeLaunch ? ` · ${launchStateLabel(activeLaunch.state)}` : activeShield ? ` · ${shieldStateLabel(activeShield.state)}` : ""}. This historical assessment cannot be changed.`
                        : assessmentType === "shield"
                          ? activeShield?.state === "waiting-4-evidences"
                            ? "Record evidence for each SHIELD rating, then submit to finalize the exposure score."
                            : "Select the highest exposure condition actually observed for each question."
                          : "Answer for the actual room or area. Your business manager or security assessor will validate the result."}
                    </p>
                    {activeShield?.state === "evidences-submitted" ? (
                      <p className="assessment-score">
                        SHIELD exposure score is being finalized.
                      </p>
                    ) : activeShield &&
                      (activeShield.score > 0 ||
                        activeShield.state === "completed") ? (
                      <p className="assessment-score">
                        SHIELD exposure score:{" "}
                        <strong>{activeShield.score} / 45</strong>
                      </p>
                    ) : null}
                  </div>
                  {managerCanValidate ? (
                    <span className="readonly-indicator">Manager review</span>
                  ) : assessmentReadOnly ? (
                    <span className="readonly-indicator">
                      Read-only record
                    </span>
                  ) : (
                    <span className="draft-indicator">
                      <span className="draft-dot" />
                      {Object.keys(savedAnswers).length > 0
                        ? "Saved progress"
                        : "Not yet saved"}
                    </span>
                  )}
                </div>

                <div className="launch-layout">
                  <aside className="step-panel" aria-label="Question categories">
                    <div className="step-panel-title">
                      {assessmentType.toUpperCase()} CATEGORIES
                    </div>
                    <div className="step-list">
                      {questions.map((item, index) => {
                        const complete =
                          (launchAnswers[item.id] ?? []).length > 0;
                        return (
                          <button
                            className={`step-button ${
                              index === categoryIndex ? "step-current" : ""
                            } ${complete ? "step-complete" : ""}`}
                            key={item.id}
                            aria-current={
                              index === categoryIndex ? "step" : undefined
                            }
                            onClick={() => setCategoryIndex(index)}
                          >
                            <span className="step-number">
                              {complete ? "✓" : String(index + 1).padStart(2, "0")}
                            </span>
                            <span className="step-label">{item.title}</span>
                            <span className="step-status">
                              {complete ? "Done" : "Open"}
                            </span>
                          </button>
                        );
                      })}
                    </div>
                    {!assessmentReadOnly && (
                      <div className="step-help">
                      <strong>Keyboard tip</strong>
                      <span>
                        Use Alt + ← / → to move between categories.
                      </span>
                      </div>
                    )}
                  </aside>

                  <div className="question-panel">
                    {category ? (
                      <>
                        <div className="question-topline">
                          <span className="eyebrow">
                            CATEGORY {String(categoryIndex + 1).padStart(2, "0")}{" "}
                            OF {String(questions.length).padStart(2, "0")}
                          </span>
                          <span className="optional-label">
                            {assessmentType === "launch"
                              ? managerCanValidate
                                ? "Business owner answer · you may revise"
                                : assessmentReadOnly
                                  ? "Recorded business answer"
                                  : "Business owner input"
                              : "Recorded exposure rating"}
                          </span>
                        </div>
                        <h2>{category.title}</h2>
                        {categoryQuestions.length === 0 ? (
                          <div className="inline-error" role="alert">
                            No questions are configured for this category.
                          </div>
                        ) : (
                          categoryQuestions.map((question) => {
                            const selected =
                              launchAnswers[question.id] ?? [];
                            const options = question.answers;
                            return (
                              <fieldset
                                className="question-fieldset"
                                key={question.id}
                              >
                                <legend>{question.text}</legend>
                                {question.allowMultipleAnswers && (
                                  <p className="question-hint">
                                    Select all that apply.
                                  </p>
                                )}
                                <div className="answer-options">
                                  {options.map((answer, answerIndex) => {
                                    const checked = selected.includes(answer.id);
                                    const inputId = `${question.id}-${answer.id}`;
                                    return (
                                      <label
                                        className={`answer-option ${
                                          checked ? "answer-selected" : ""
                                        } ${
                                          answersLocked
                                            ? "read-only-option"
                                            : ""
                                        }`}
                                        htmlFor={inputId}
                                        key={answer.id}
                                      >
                                        <input
                                          id={inputId}
                                          type={
                                            question.allowMultipleAnswers
                                              ? "checkbox"
                                              : "radio"
                                          }
                                          name={question.id}
                                          value={answer.id}
                                          checked={checked}
                                          disabled={answersLocked}
                                          onChange={() =>
                                            changeAnswer(question, answer.id)
                                          }
                                        />
                                        <span className="answer-copy">
                                          <span className="answer-text">
                                            {answer.text}
                                          </span>
                                          {question.weightType === "coefficient" && (
                                            <span className="answer-order">
                                              {String(answerIndex + 1).padStart(
                                                2,
                                                "0",
                                              )}
                                            </span>
                                          )}
                                        </span>
                                      </label>
                                    );
                                  })}
                                </div>
                                {assessmentType === "launch" &&
                                  assessmentReadOnly &&
                                  (revisionsByQuestion.get(question.id) ?? [])
                                    .length > 0 && (
                                    <ul
                                      className="answer-history"
                                      aria-label="Answer changes"
                                    >
                                      {(
                                        revisionsByQuestion.get(question.id) ??
                                        []
                                      ).map((entry) => (
                                        <li key={entry.id}>
                                          <strong>
                                            {workerName(entry.changedBy)}
                                          </strong>{" "}
                                          selected{" "}
                                          {`“${answerText(entry.answerId)}”`}
                                          <span>
                                            {" "}
                                            · {formatDate(entry.changedAt)}
                                          </span>
                                        </li>
                                      ))}
                                    </ul>
                                  )}
                                {assessmentType === "shield" && (
                                  !assessmentReadOnly &&
                                  isBusinessManager &&
                                  activeShield?.state ===
                                    "waiting-4-evidences" ? (
                                    <div className="evidence-editor">
                                      <strong>
                                        Evidence
                                        {question.evidenceRequired
                                          ? " · Required"
                                          : " · Optional"}
                                      </strong>
                                      <label>
                                        <span>Description or source note</span>
                                        <input
                                          value={
                                            evidenceDrafts[question.id]
                                              ?.description ?? ""
                                          }
                                          onChange={(event) =>
                                            setEvidenceDrafts((current) => ({
                                              ...current,
                                              [question.id]: {
                                                description: event.target.value,
                                                url:
                                                  current[question.id]?.url ??
                                                  "",
                                              },
                                            }))
                                          }
                                          placeholder="For example, site floor plan or timed walk"
                                        />
                                      </label>
                                      <label>
                                        <span>Evidence URL</span>
                                        <input
                                          type="url"
                                          value={
                                            evidenceDrafts[question.id]?.url ??
                                            ""
                                          }
                                          onChange={(event) =>
                                            setEvidenceDrafts((current) => ({
                                              ...current,
                                              [question.id]: {
                                                description:
                                                  current[question.id]
                                                    ?.description ?? "",
                                                url: event.target.value,
                                              },
                                            }))
                                          }
                                          placeholder="https://…"
                                        />
                                      </label>
                                    </div>
                                  ) : activeShield?.state ===
                                    "waiting-4-answers" ? (
                                    <div className="evidence-record">
                                      {question.evidenceRequired
                                        ? "Evidence will be recorded after all exposure ratings are saved."
                                        : "Evidence is optional for this question."}
                                    </div>
                                  ) : (
                                    <div className="evidence-record">
                                      <strong>Recorded evidence</strong>
                                      {(evidenceByQuestion[question.id] ?? [])
                                        .length === 0 ? (
                                        evidenceDrafts[question.id]
                                          ?.description ||
                                        evidenceDrafts[question.id]?.url ? (
                                          <div className="evidence-item">
                                            <span>
                                              {evidenceDrafts[question.id]
                                                ?.description ||
                                                "Evidence source"}
                                            </span>
                                            {evidenceDrafts[question.id]?.url &&
                                              safeEvidenceHref(
                                                evidenceDrafts[question.id].url,
                                              ) && (
                                                <a
                                                  href={safeEvidenceHref(
                                                    evidenceDrafts[question.id]
                                                      .url,
                                                  )}
                                                  target="_blank"
                                                  rel="noreferrer"
                                                >
                                                  View evidence source
                                                </a>
                                              )}
                                          </div>
                                        ) : (
                                          <span>No evidence was recorded.</span>
                                        )
                                      ) : (
                                        (
                                          evidenceByQuestion[question.id] ?? []
                                        ).map((evidence) => (
                                          <div
                                            className="evidence-item"
                                            key={evidence.id}
                                          >
                                            <span>
                                              {evidence.desc || "Evidence source"}
                                            </span>
                                            {evidence.url &&
                                              safeEvidenceHref(evidence.url) && (
                                                <a
                                                  href={safeEvidenceHref(
                                                    evidence.url,
                                                  )}
                                                  target="_blank"
                                                  rel="noreferrer"
                                                >
                                                  View evidence source
                                                </a>
                                              )}
                                          </div>
                                        ))
                                      )}
                                    </div>
                                  )
                                )}
                              </fieldset>
                            );
                          })
                        )}
                        <div className="question-footer">
                          <button
                            className="button button-secondary"
                            onClick={() =>
                              setCategoryIndex((index) =>
                                Math.max(0, index - 1),
                              )
                            }
                            disabled={categoryIndex === 0}
                          >
                            ← Previous
                          </button>
                          <span className="muted">
                            {assessmentReadOnly
                              ? `${questions.length - unansweredCount} of ${questions.length} questions answered`
                              : `${unansweredCount} ${unansweredCount === 1 ? "question" : "questions"} unanswered`}
                          </span>
                          <button
                            className="button button-secondary"
                            onClick={() =>
                              setCategoryIndex((index) =>
                                Math.min(questions.length - 1, index + 1),
                              )
                            }
                            disabled={categoryIndex === questions.length - 1}
                          >
                            Next category →
                          </button>
                        </div>
                      </>
                    ) : (
                      <div className="empty-state">
                        <strong>
                          No {assessmentType.toUpperCase()} categories are
                          available.
                        </strong>
                        <span>Check the API question configuration.</span>
                      </div>
                    )}
                    {launchError && (
                      <div className="inline-error" role="alert">
                        {launchError}
                      </div>
                    )}
                    {managerCanValidate && activeLaunch && (
                      <>
                      {revisedQuestions.length > 0 && (
                        <div className="revision-bar" role="status">
                          <div>
                            <strong>
                              {revisedQuestions.length}{" "}
                              {revisedQuestions.length === 1
                                ? "answer"
                                : "answers"}{" "}
                              changed
                            </strong>
                            <p>
                              Save to record your changes under your name
                              and recalculate the suggested tier. Validate the
                              tier after saving.
                            </p>
                          </div>
                          <div className="revision-actions">
                            <button
                              className="button button-secondary"
                              onClick={() => setLaunchAnswers(savedAnswers)}
                              disabled={launchSaving}
                            >
                              Discard changes
                            </button>
                            <button
                              className="button button-primary"
                              onClick={() => void reviseLaunchAnswers()}
                              disabled={launchSaving}
                            >
                              {launchSaving ? "Saving…" : "Save revisions"}
                            </button>
                          </div>
                        </div>
                      )}
                      <div className="manager-approval">
                        <div>
                          <div className="eyebrow">TIER VALIDATION</div>
                          <strong>
                            Calculated suggestion:{" "}
                            {activeLaunch.tierId
                              ? tierById.get(activeLaunch.tierId)?.name ??
                                "Tier calculated"
                              : "Not available"}
                          </strong>
                          <p>
                            Accept the calculated tier, or choose an override
                            after reviewing the answers and applicable requirements.
                          </p>
                        </div>
                        <label className="manager-tier-select">
                          <span>Tier decision</span>
                          <select
                            aria-label="Tier decision"
                            value={tierOverride}
                            onChange={(event) =>
                              setTierOverride(event.target.value)
                            }
                          >
                            <option value="">Accept calculated tier</option>
                            {tiers.map((tier) => (
                              <option key={tier.id} value={tier.id}>
                                {tier.name} · {tier.title}
                              </option>
                            ))}
                          </select>
                        </label>
                        <button
                          className="button button-primary"
                          onClick={() => void validateLaunchTier()}
                          disabled={launchSaving || revisedQuestions.length > 0}
                          title={
                            revisedQuestions.length > 0
                              ? "Save or discard your answer changes first"
                              : undefined
                          }
                        >
                          {launchSaving ? "Validating…" : "Validate tier"}
                        </button>
                      </div>
                      </>
                    )}
                    {assessmentType === "shield" &&
                      !assessmentReadOnly &&
                      activeShield && (
                        <div className="launch-actions">
                          <button
                            className="button button-secondary"
                            onClick={() =>
                              activeShield.state === "waiting-4-evidences"
                                ? void saveShieldEvidences(false)
                                : void saveShieldAnswers(false)
                            }
                            disabled={shieldSaving || questions.length === 0}
                          >
                            {shieldSaving ? "Saving…" : "Save progress"}
                          </button>
                          <button
                            className="button button-primary"
                            onClick={() =>
                              activeShield.state === "waiting-4-evidences"
                                ? void saveShieldEvidences(true)
                                : void saveShieldAnswers(true)
                            }
                            disabled={shieldSaving || questions.length === 0}
                          >
                            {shieldSaving
                              ? "Submitting…"
                              : activeShield.state === "waiting-4-evidences"
                                ? "Complete SHIELD"
                                : "Continue to evidence"}
                          </button>
                        </div>
                      )}
                    {!assessmentReadOnly &&
                      assessmentType === "launch" &&
                      !managerCanValidate && (
                      <div className="launch-actions">
                      <button
                        className="button button-secondary"
                        onClick={() => void saveLaunch(false)}
                        disabled={launchSaving || questions.length === 0}
                      >
                        {launchSaving ? "Saving…" : "Save progress"}
                      </button>
                      <button
                        className="button button-primary"
                        onClick={() => void saveLaunch(true)}
                        disabled={launchSaving || questions.length === 0}
                      >
                        {launchSaving ? "Submitting…" : "Submit LAUNCH"}
                      </button>
                      </div>
                    )}
                    {activeShield?.state === "evidences-submitted" && (
                      <p className="privacy-note">
                        Evidence was submitted. The workflow is finalizing the
                        exposure score.
                      </p>
                    )}
                    <p className="privacy-note">
                      {managerCanValidate
                        ? "Changes you make to the owner's answers are saved under your name and replace the owner's selection; the suggested tier is recalculated."
                        : assessmentReadOnly
                          ? "This saved assessment is read-only. Use Back to asset details to return to the assessment history."
                        : assessmentType === "shield"
                          ? activeShield?.state === "waiting-4-evidences"
                            ? "Provide a description, a source link, or both for every required question. You can save partial evidence before completing SHIELD."
                            : "Rate observable conditions only. You can save partial answers before continuing to evidence."
                          : "Your answers are stored by the PSAP API. You may save partial progress and return later."}
                    </p>
                  </div>
                </div>
              </>
            ) : (
              <div className="empty-state">
                <strong>No assessment selected.</strong>
                <button className="button button-secondary" onClick={goToDashboard}>
                  Return to overview
                </button>
              </div>
            )}
          </section>
        )}
      </main>

    </div>
  );
}

function Metric({
  label,
  value,
  caption,
  accent,
}: {
  label: string;
  value: number;
  caption: string;
  accent: "blue" | "amber" | "green" | "navy";
}) {
  return (
    <div className={`metric-card metric-${accent}`}>
      <div className="metric-label">{label}</div>
      <div className="metric-value">{value}</div>
      <div className="metric-caption">{caption}</div>
    </div>
  );
}

export default App;
