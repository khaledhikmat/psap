import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { AdminPortal } from "./AdminPortal";
import { AssessmentWizard } from "./AssessmentWizard";
import { get, post } from "./api";
import { assetStateLabel, assetsWithTiers, formatDate, locationLabel } from "./format";
import type { Asset, Launch, Shield, Tier, Worker } from "./types";
import type { Assessment } from "./workflowTypes";

type Role = "Business owner" | "Business manager" | "Admin";
type Actor = { key: string; role: Role; worker: Worker };
type Notice = { kind: "success" | "error"; text: string };

const managerStates = new Set([
  "pending-launch-review",
  "pending-threat",
  "pending-tier",
  "pending-shield",
  "pending-baseline",
]);
const ownerStates = new Set(["pending-launch", "launch-changes-requested"]);

function routeFor(role: Role) {
  return role === "Business manager" ? "/business-manager" : role === "Admin" ? "/admin" : "/business-owner";
}

function errorText(error: unknown) {
  return error instanceof Error ? error.message : "Something went wrong.";
}

function statusFor(assessment: Assessment) {
  const labels: Record<string, string> = {
    "pending-launch": "Owner input",
    "launch-changes-requested": "Returned to owner",
    "pending-launch-review": "Awaiting review",
    "pending-threat": "Threat questions",
    "pending-tier": "Tier decision",
    "pending-shield": "SHIELD",
    "pending-baseline": "Baseline controls",
    completed: "Completed",
    cancelled: "Cancelled",
  };
  return labels[assessment.state] ?? assessment.state.replaceAll("-", " ");
}

function App() {
  const navigate = useNavigate();
  const location = useLocation();
  const [assets, setAssets] = useState<Asset[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [tiers, setTiers] = useState<Tier[]>([]);
  const [launches, setLaunches] = useState<Launch[]>([]);
  const [shields, setShields] = useState<Shield[]>([]);
  const [assessments, setAssessments] = useState<Assessment[]>([]);
  const [actorKey, setActorKey] = useState("");
  const [assessmentId, setAssessmentId] = useState("");
  const [notice, setNotice] = useState<Notice | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [search, setSearch] = useState("");
  const [showNew, setShowNew] = useState(false);
  const [starting, setStarting] = useState("");

  const refresh = useCallback(async () => {
    setLoadError("");
    try {
      const [assetRows, workerRows, tierRows, assessmentRows, launchRows, shieldRows] = await Promise.all([
        get<Asset[]>("/assets"), get<Worker[]>("/workers"), get<Tier[]>("/tiers"),
        get<Assessment[]>("/assessments"), get<Launch[]>("/launches"), get<Shield[]>("/shields"),
      ]);
      setAssets(assetsWithTiers(assetRows ?? [], launchRows ?? []));
      setWorkers(workerRows ?? []);
      setTiers(tierRows ?? []);
      setAssessments(assessmentRows ?? []);
      setLaunches(launchRows ?? []);
      setShields(shieldRows ?? []);
    } catch (error) {
      setLoadError(errorText(error));
    } finally { setLoading(false); }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);

  const actors = useMemo<Actor[]>(() => {
    const rows: Actor[] = [];
    for (const worker of workers) {
      if (worker.id.startsWith("worker-admin")) rows.push({ key: `admin:${worker.id}`, role: "Admin", worker });
      if (assets.some((asset) => asset.businessOwner === worker.id)) rows.push({ key: `owner:${worker.id}`, role: "Business owner", worker });
      if (assets.some((asset) => asset.businessManager === worker.id)) rows.push({ key: `manager:${worker.id}`, role: "Business manager", worker });
    }
    return rows;
  }, [assets, workers]);

  const actor = actors.find((row) => row.key === actorKey);
  const workerId = actor?.worker.id ?? "";
  const isOwner = actor?.role === "Business owner";
  const isManager = actor?.role === "Business manager";
  const isAdmin = actor?.role === "Admin";

  useEffect(() => {
    if (!actors.length) return;
    const requested: Role = location.pathname === "/admin" ? "Admin" : location.pathname === "/business-manager" ? "Business manager" : "Business owner";
    if (!actor || actor.role !== requested) {
      const next = actors.find((row) => row.role === requested) ?? actors[0];
      setActorKey(next.key);
      if (routeFor(next.role) !== location.pathname) navigate(routeFor(next.role), { replace: true });
    }
  }, [actor, actors, location.pathname, navigate]);

  useEffect(() => {
    document.title = isAdmin ? "PSAP | Admin" : isManager ? "PSAP | Business Manager" : "PSAP | Business Owner";
  }, [isAdmin, isManager]);

  const visibleAssets = useMemo(() => assets.filter((asset) => isAdmin || (isOwner ? asset.businessOwner === workerId : asset.businessManager === workerId)), [assets, isAdmin, isManager, isOwner, workerId]);
  const visibleIds = useMemo(() => new Set(visibleAssets.map((asset) => asset.id)), [visibleAssets]);
  const visibleAssessments = useMemo(() => assessments.filter((row) => visibleIds.has(row.assetId)).sort((a, b) => b.createdAt.localeCompare(a.createdAt)), [assessments, visibleIds]);
  const latestByAsset = useMemo(() => {
    const rows = new Map<string, Assessment>();
    for (const assessment of visibleAssessments) {
      if (!rows.has(assessment.assetId)) rows.set(assessment.assetId, assessment);
    }
    return rows;
  }, [visibleAssessments]);
  const queue = visibleAssessments.filter((row) => isOwner ? ownerStates.has(row.state) : isManager ? managerStates.has(row.state) : false);
  const filteredAssets = visibleAssets.filter((asset) => [asset.name, asset.id, locationLabel(asset), asset.state].join(" ").toLowerCase().includes(search.trim().toLowerCase()));

  async function startAssessment(asset: Asset) {
    setStarting(asset.id);
    setNotice(null);
    try {
      const created = await post<Assessment>("/assessments", { assetId: asset.id, actor: workerId });
      setAssessments((rows) => [created, ...rows]);
      setAssessmentId(created.id);
    } catch (error) {
      setNotice({ kind: "error", text: errorText(error) });
    } finally { setStarting(""); }
  }

  async function createNewAssessment(payload: NewAssessmentPayload) {
    const created = await post<Assessment>("/assessments", { actor: workerId, asset: payload });
    setShowNew(false);
    await refresh();
    setAssessmentId(created.id);
    setNotice({ kind: "success", text: "New asset assessment created." });
  }

  function finishWorkflow() {
    setAssessmentId("");
    void refresh();
  }

  if (assessmentId && actor) return <AssessmentWizard assessmentId={assessmentId} role={isOwner ? "owner" : "manager"} actorId={workerId} tiers={tiers} onBack={finishWorkflow} />;

  return <div className="app-shell">
    <header className="topbar">
      <button className="brand" onClick={() => setAssessmentId("")}><span className="brand-mark">P</span><span className="brand-name">PSAP <small>Physical Security Assessment Program</small></span></button>
      <div className="topbar-right"><span className="demo-label"><span className="demo-dot" /> DEMO</span><label className="actor-picker"><span>Viewing as</span><select value={actorKey} onChange={(e) => { const next = actors.find((x) => x.key === e.target.value); setActorKey(e.target.value); if (next) navigate(routeFor(next.role)); }} aria-label="Select demo user and role">{actors.map((row) => <option key={row.key} value={row.key}>{row.worker.name} · {row.role}</option>)}</select></label><span className="avatar">{actor?.worker.name.split(" ").map((part) => part[0]).slice(0, 2).join("") ?? "—"}</span></div>
    </header>
    <div className="demo-banner">Demo environment · No authentication · Changes are stored by the PSAP API</div>
    {notice && <div className={notice.kind === "error" ? "error-banner" : "success-banner"}>{notice.text}</div>}
    {loadError ? <main className="main-content"><div className="inline-error">{loadError}</div></main> : loading ? <main className="main-content"><div className="panel">Loading…</div></main> : isAdmin ? <main className="main-content"><AdminPortal assets={assets} launches={launches} shields={shields} workers={workers} tiers={tiers} onOpenAsset={() => {}} /></main> : <main className="main-content">
      <section className="hero-section"><div className="hero-copy"><div className="eyebrow">{isOwner ? "BUSINESS OWNER PORTAL" : "BUSINESS MANAGER PORTAL"}</div><h1>Good to see you, {actor?.worker.name ?? "User"}</h1><p>{isOwner ? "Create and complete security assessments for your rooms and areas." : "Review LAUNCH answers, complete threat and SHIELD questions, finalize the tier and assess baseline controls."}</p></div>{isOwner && <button className="button button-primary" onClick={() => setShowNew(true)}><span className="button-plus">＋</span> New asset assessment</button>}</section>
      <div className="metric-grid"><Metric label={isOwner ? "Assets you own" : "Assets you manage"} value={visibleAssets.length} caption="Seeded rooms and areas" accent="blue" /><Metric label={isOwner ? "LAUNCH actions" : "Assessments waiting"} value={queue.length} caption={isOwner ? "Owner input required" : "Assessor action required"} accent="amber" /><Metric label="Completed" value={visibleAssessments.filter((row) => row.state === "completed").length} caption="Full assessment records" accent="green" /></div>
      <section className="dashboard-grid">
        <div className="panel"><div className="section-heading"><div><div className="eyebrow">YOUR NEXT STEP</div><h2>{isOwner ? "LAUNCH tasks" : "Assessor work queue"}</h2></div><span className="count-badge">{queue.length}</span></div>{queue.length ? <div className="task-list">{queue.map((row) => { const asset = assets.find((item) => item.id === row.assetId); return <article className="task-card" key={row.id}><span className="task-icon">{row.state === "pending-shield" ? "S" : "A"}</span><div><strong>{asset?.name ?? row.assetId}</strong><span>{asset ? locationLabel(asset) : row.assetId}</span><small>{statusFor(row)} · {formatDate(row.createdAt)}</small></div><button className="button-link" onClick={() => setAssessmentId(row.id)}>{isOwner ? "Continue" : "Open"} →</button></article>; })}</div> : <div className="empty-check"><span>✓</span><strong>You’re all caught up</strong><p>No assessment step needs your input.</p></div>}</div>
        <aside className="portal-note"><span className="note-icon">i</span><div className="eyebrow">{isOwner ? "LAUNCH IS ABOUT BUSINESS IMPACT" : "ASSESSMENT FLOW"}</div><h2>{isOwner ? "One complete submission" : "One screen per milestone"}</h2><p>{isOwner ? "Work through the questions, attest, and submit the whole LAUNCH. An assessor can return the complete launch once and you can resubmit it." : "Threat answers require evidence. The asset's first assessment skips SHIELD; a later assessment goes through SHIELD before baseline controls."}</p></aside>
      </section>
      <section className="asset-section"><div className="section-heading"><div><div className="eyebrow">YOUR PORTFOLIO</div><h2>{isOwner ? "Assets you own" : "Assets you manage"}</h2></div></div><div className="asset-toolbar"><label className="asset-search"><span>Search assets</span><input type="search" value={search} onChange={(e) => setSearch(e.target.value)} /></label><span>Showing {filteredAssets.length} of {visibleAssets.length}</span></div><div className="asset-table-wrap"><table className="asset-table"><thead><tr><th>Asset</th><th>Location</th><th>Tier</th><th>Status</th><th>Action</th></tr></thead><tbody>{filteredAssets.map((asset) => { const latest = latestByAsset.get(asset.id); const hasActive = latest && latest.state !== "completed" && latest.state !== "cancelled"; const tier = latest?.tierId ? tiers.find((row) => row.id === latest.tierId) : undefined; return <tr key={asset.id}><td><button className="asset-name" onClick={() => latest && setAssessmentId(latest.id)}>{asset.name}</button><span>{asset.id}</span></td><td>{locationLabel(asset)}</td><td>{tier ? <><strong>{tier.name}</strong><span>{tier.title}</span></> : "Tier not assigned"}</td><td><span className="state-pill">{latest ? statusFor(latest) : assetStateLabel(asset.state)}</span></td><td>{hasActive ? <button className="button-link" onClick={() => setAssessmentId(latest.id)}>{statusFor(latest)} →</button> : isOwner ? <button className="button-link" disabled={starting === asset.id} onClick={() => void startAssessment(asset)}>{starting === asset.id ? "Starting…" : "Start reassessment"} →</button> : <span className="muted">No assessor action</span>}</td></tr>; })}</tbody></table></div></section>
    </main>}
    <footer className="site-footer"><span>PSAP · Secure room and area assessment</span><button onClick={() => void refresh()}>Refresh data</button></footer>
    {showNew && <NewAssessmentDialog ownerId={workerId} ownerName={actor?.worker.name ?? ""} managerOptions={workers.filter((worker) => assets.some((asset) => asset.businessManager === worker.id))} onClose={() => setShowNew(false)} onSubmit={createNewAssessment} />}
  </div>;
}

function Metric({ label, value, caption, accent }: { label: string; value: number; caption: string; accent: "blue" | "amber" | "green" }) { return <div className={`metric-card metric-${accent}`}><div className="metric-label">{label}</div><div className="metric-value">{value}</div><div className="metric-caption">{caption}</div></div>; }

type NewAssessmentPayload = { name: string; campus: string; building: string; floor: string; space: string; priority: string; businessOwnerId: string; businessManagerId: string };

function NewAssessmentDialog({ ownerId, ownerName, managerOptions, onClose, onSubmit }: { ownerId: string; ownerName: string; managerOptions: Worker[]; onClose: () => void; onSubmit: (payload: NewAssessmentPayload) => Promise<void> }) {
  const [form, setForm] = useState<NewAssessmentPayload>({ name: "", campus: "", building: "", floor: "", space: "", priority: "normal", businessOwnerId: ownerId, businessManagerId: managerOptions[0]?.id ?? "" });
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  function field(name: keyof NewAssessmentPayload, value: string) { setForm((current) => ({ ...current, [name]: value })); }
  async function submit(event: FormEvent) { event.preventDefault(); setSaving(true); setError(""); try { await onSubmit(form); } catch (e) { setError(errorText(e)); } finally { setSaving(false); } }
  return <div className="modal-backdrop"><section className="modal" role="dialog" aria-modal="true" aria-labelledby="new-title"><div className="modal-heading"><div><div className="eyebrow">NEW ASSET · FIRST ASSESSMENT</div><h2 id="new-title">Start an assessment</h2></div><button className="modal-close" onClick={onClose}>×</button></div><form className="modal-form" onSubmit={submit}><div className="form-grid"><label>Asset / room name<input required className="form-input" value={form.name} onChange={(e) => field("name", e.target.value)} /></label><label>Campus / site<input required className="form-input" value={form.campus} onChange={(e) => field("campus", e.target.value)} /></label><label>Building<input className="form-input" value={form.building} onChange={(e) => field("building", e.target.value)} /></label><label>Floor<input className="form-input" value={form.floor} onChange={(e) => field("floor", e.target.value)} /></label><label>Room / space<input className="form-input" value={form.space} onChange={(e) => field("space", e.target.value)} /></label><label>Priority<select className="form-input" value={form.priority} onChange={(e) => field("priority", e.target.value)}><option value="normal">Normal</option><option value="medium">Medium</option><option value="high">High</option></select></label></div><label>Business owner<input className="form-input" value={ownerName} disabled /></label><label>Business manager<select className="form-input" value={form.businessManagerId} onChange={(e) => field("businessManagerId", e.target.value)}>{managerOptions.map((worker) => <option value={worker.id} key={worker.id}>{worker.name}</option>)}</select></label><p className="privacy-note">This creates the asset and its first assessment in one request. Because this is the asset's first assessment, it proceeds directly from tier confirmation to baseline controls.</p>{error && <p className="form-error">{error}</p>}<div className="modal-actions"><button type="button" className="button button-secondary" onClick={onClose}>Cancel</button><button type="submit" className="button button-primary" disabled={saving}>{saving ? "Creating…" : "Create assessment"}</button></div></form></section></div>;
}

export default App;
