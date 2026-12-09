import { useEffect, useState } from "react";
import { get, post } from "./api";
import { formatDate } from "./format";
import type { Baseline, Question, Tier, UserAnswerDetail } from "./types";
import type {
  AssessmentDetail,
  BaselineDecision,
} from "./workflowTypes";

type Props = {
  assessmentId: string;
  role: "owner" | "manager";
  actorId: string;
  tiers: Tier[];
  onBack: () => void;
};

type Notice = { kind: "ok" | "error"; text: string };

const stateLabels: Record<string, string> = {
  "pending-launch": "LAUNCH with Business Owner",
  "launch-changes-requested": "Returned to Business Owner",
  "pending-launch-review": "LAUNCH review",
  "pending-threat": "Threat questions",
  "pending-tier": "Tier decision",
  "pending-shield": "SHIELD assessment",
  "pending-baseline": "Baseline controls",
  completed: "Completed",
  cancelled: "Cancelled",
};

function groupAnswers(details: UserAnswerDetail[]) {
  const result: Record<string, string[]> = {};
  for (const detail of details) {
    result[detail.questionId] ??= [];
    result[detail.questionId].push(detail.answerId);
  }
  return result;
}

function answerLabel(question: Question, id: string) {
  return question.answers.find((answer) => answer.id === id)?.text ?? id;
}

export function AssessmentWizard({ assessmentId, role, actorId, tiers, onBack }: Props) {
  const [detail, setDetail] = useState<AssessmentDetail | null>(null);
  const [questions, setQuestions] = useState<Question[]>([]);
  const [baselines, setBaselines] = useState<Baseline[]>([]);
  const [selected, setSelected] = useState<Record<string, string[]>>({});
  const [questionIndex, setQuestionIndex] = useState(0);
  const [attested, setAttested] = useState(false);
  const [attestationPage, setAttestationPage] = useState(false);
  const [evidence, setEvidence] = useState<Record<string, { description: string; url: string }>>({});
  const [decision, setDecision] = useState<Record<string, { disposition: "met" | "gap" | "exception"; note: string; reference: string }>>({});
  const [accepted, setAccepted] = useState(true);
  const [reviewNote, setReviewNote] = useState("");
  const [tierId, setTierId] = useState("");
  const [tierNote, setTierNote] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState<Notice | null>(null);

  async function load() {
    setLoading(true);
    setNotice(null);
    try {
      const next = await get<AssessmentDetail>(`/assessments/${assessmentId}/detail`);
      setDetail(next);
      let type = "";
      if (next.assessment.state === "pending-launch" || next.assessment.state === "launch-changes-requested" || next.assessment.state === "pending-launch-review") type = "launch";
      else if (next.assessment.state === "pending-threat") type = "threat";
      else if (next.assessment.state === "pending-shield") type = "shield";
      const qs = type ? await get<Question[]>(`/questions?type=${type}`) : [];
      setQuestions(qs);
      setSelected(type === "launch" ? groupAnswers(next.launchAnswers) : type === "threat" ? groupAnswers(next.threatAnswers) : type === "shield" ? groupAnswers(next.shieldAnswers) : {});
      if (next.assessment.state === "pending-threat") {
        const ev: typeof evidence = {};
        for (const item of next.threatEvidences) ev[item.questionId] = { description: item.desc ?? "", url: item.url ?? "" };
        setEvidence(ev);
      }
      if (next.assessment.tierId) {
        const rows = await get<Baseline[]>(`/baselines?tierId=${encodeURIComponent(next.assessment.tierId)}`);
        setBaselines(rows);
        const existing = new Map(next.baselineDecisions.map((row) => [row.baselineId, row]));
        const draft: typeof decision = {};
        for (const row of rows) {
          const saved = existing.get(row.id);
          draft[row.id] = saved ? { disposition: saved.disposition, note: saved.note, reference: saved.reference } : { disposition: "met", note: "", reference: "" };
        }
        setDecision(draft);
      } else setBaselines([]);
      setQuestionIndex(0);
      setAttested(false);
      setAttestationPage(false);
      setAccepted(true);
      setReviewNote("");
      setTierId(next.assessment.calculatedTierId ?? "");
      setTierNote("");
    } catch (error) {
      setNotice({ kind: "error", text: error instanceof Error ? error.message : "Could not load the assessment." });
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => { void load(); }, [assessmentId]);

  const state = detail?.assessment.state ?? "";
  const question = questions[questionIndex];
  const answered = (id: string) => (selected[id] ?? []).length > 0;
  const unanswered = questions.filter((q) => !answered(q.id)).length;
  const missingEvidence = questions.filter((q) =>
    q.evidenceRequired &&
    !evidence[q.id]?.description.trim() &&
    !evidence[q.id]?.url.trim(),
  ).length;
  const isComplete = (q: Question) =>
    answered(q.id) &&
    (!q.evidenceRequired || Boolean(evidence[q.id]?.description.trim() || evidence[q.id]?.url.trim()));
  const tier = tiers.find((item) => item.id === (detail?.assessment.tierId ?? detail?.assessment.calculatedTierId));

  function choose(question: Question, answerId: string) {
    setSelected((current) => {
      const values = current[question.id] ?? [];
      if (question.allowMultipleAnswers) {
        return { ...current, [question.id]: values.includes(answerId) ? values.filter((id) => id !== answerId) : [...values, answerId] };
      }
      return { ...current, [question.id]: [answerId] };
    });
  }

  function submissions() {
    return questions.map((q) => ({ questionId: q.id, answerIds: selected[q.id] ?? [] }));
  }

  async function submit(path: string, body: unknown, success: string) {
    setSaving(true);
    setNotice(null);
    try {
      await post(`/assessments/${assessmentId}/${path}`, body);
      await load();
      setNotice({ kind: "ok", text: success });
    } catch (error) {
      setNotice({ kind: "error", text: error instanceof Error ? error.message : "The submission failed." });
    } finally { setSaving(false); }
  }

  if (loading) return <main className="main-content"><div className="panel">Loading assessment…</div></main>;
  if (!detail) return <main className="main-content"><button className="button button-secondary" onClick={onBack}>← Back</button><div className="panel">Assessment unavailable.</div>{notice && <p className="inline-error">{notice.text}</p>}</main>;

  const title = `${detail.asset.name} · ${stateLabels[state] ?? state}`;

  function questionnaire(type: "launch" | "threat" | "shield") {
    if (!question) return <div className="empty-state">No questions are configured.</div>;
    const values = selected[question.id] ?? [];
    const ownerEditable = type === "launch" && role === "owner" && (state === "pending-launch" || state === "launch-changes-requested");
    const managerEditable = type === "threat" && role === "manager" && state === "pending-threat";
    const shieldEditable = type === "shield" && role === "manager" && state === "pending-shield";
    const editable = ownerEditable || managerEditable || shieldEditable;
    const complete = unanswered === 0 && (type !== "threat" || missingEvidence === 0);
    if (type === "launch" && ownerEditable && attestationPage) {
      return <section className="panel attestation-page">
        <div className="eyebrow">FINAL REVIEW</div>
        <h2>Review and attest your LAUNCH</h2>
        <p className="muted">Review every answer below. Use Back to answers to make changes before you attest and submit to the assessor.</p>
        <div className="attestation-summary">
          {questions.map((q, index) => <div className="attestation-row" key={q.id}>
            <span className="attestation-number">{String(index + 1).padStart(2, "0")}</span>
            <div><strong>{q.title}</strong><p>{(selected[q.id] ?? []).map((id) => answerLabel(q, id)).join("; ") || "No answer"}</p></div>
            <span className={`state-pill ${answered(q.id) ? "met" : "gap"}`}>{answered(q.id) ? "Answered" : "Missing"}</span>
          </div>)}
        </div>
        <label className="attestation-check"><input type="checkbox" checked={attested} onChange={(e) => setAttested(e.target.checked)} /><span><strong>Attestation</strong>I attest that these LAUNCH answers are accurate and complete to the best of my knowledge.</span></label>
        <div className="attestation-actions">
          <button className="button button-secondary" onClick={() => { setAttestationPage(false); setQuestionIndex(questions.length - 1); }}>← Back to answers</button>
          <button className="button button-primary" disabled={saving || !complete || !attested} onClick={() => void submit("launch", { answers: submissions(), attested, actor: actorId }, "LAUNCH submitted for assessor review.")}>Attest and submit LAUNCH</button>
        </div>
      </section>;
    }
    return <>
      <div className="launch-layout">
        <aside className="step-panel">
          <div className="step-panel-title">{type.toUpperCase()} CATEGORIES</div>
          <div className="step-list">{questions.map((q, index) => <button key={q.id} className={`step-button ${index === questionIndex ? "step-current" : ""} ${isComplete(q) ? "step-complete" : ""}`} onClick={() => { setQuestionIndex(index); setAttestationPage(false); }}><span className="step-number">{isComplete(q) ? "✓" : String(index + 1).padStart(2, "0")}</span><span className="step-label">{q.title}</span><span className="step-status">{!answered(q.id) ? "Answer" : q.evidenceRequired && !isComplete(q) ? "Evidence" : "Done"}</span></button>)}{type === "launch" && ownerEditable && <button className={`step-button ${attestationPage ? "step-current" : ""}`} onClick={() => unanswered === 0 && setAttestationPage(true)} disabled={unanswered > 0}><span className="step-number">✓</span><span className="step-label">Review & attest</span><span className="step-status">Submit</span></button>}</div>
        </aside>
        <section className="question-panel">
          <div className="question-topline"><span className="eyebrow">CATEGORY {questionIndex + 1} OF {questions.length}</span><span className="optional-label">{editable ? "In progress" : "Read only"}</span></div>
          <h2>{question.title}</h2>
          <fieldset className="question-fieldset"><legend>{question.text}</legend>
            {question.allowMultipleAnswers && <p className="question-hint">Select all that apply.</p>}
            <div className="answer-options">{question.answers.map((answer, i) => {
              const checked = values.includes(answer.id);
              return <label key={answer.id} className={`answer-option ${checked ? "answer-selected" : ""} ${editable ? "" : "read-only-option"}`}>
                <input type={question.allowMultipleAnswers ? "checkbox" : "radio"} name={question.id} checked={checked} disabled={!editable} onChange={() => choose(question, answer.id)} />
                <span className="answer-copy"><span className="answer-text">{answer.text}</span><span className="answer-order">{String(i + 1).padStart(2, "0")}</span></span>
              </label>;
            })}</div>
          </fieldset>
          {type === "threat" && question.evidenceRequired && <div className={`evidence-editor ${!isComplete(question) ? "evidence-missing" : ""}`}>
            <div className="evidence-title"><strong>Evidence required</strong><span>{isComplete(question) ? "✓ Recorded" : "Action needed"}</span></div>
            <p>Enter a description, reference, or URL before you can continue. A blank answer will block submission.</p>
            <label>Description or source note <span className="required-label">Required unless a URL is provided</span><input className="form-input" disabled={!editable} placeholder="For example: incident report IR-104, CAP report dated May 2" value={evidence[question.id]?.description ?? ""} onChange={(e) => setEvidence((current) => ({ ...current, [question.id]: { description: e.target.value, url: current[question.id]?.url ?? "" } }))} /></label>
            <label>Evidence URL <span className="required-label">Optional when a description is provided</span><input className="form-input" type="url" disabled={!editable} placeholder="https://…" value={evidence[question.id]?.url ?? ""} onChange={(e) => setEvidence((current) => ({ ...current, [question.id]: { description: current[question.id]?.description ?? "", url: e.target.value } }))} /></label>
          </div>}
          <div className="question-nav"><button className="button button-secondary" disabled={questionIndex === 0} onClick={() => setQuestionIndex((x) => Math.max(0, x - 1))}>← Previous</button><span className="question-progress">{type === "threat" ? `${unanswered} answers and ${missingEvidence} evidence items remaining` : `${unanswered} questions unanswered`}</span><button className="button button-secondary" disabled={(type === "launch" && questionIndex === questions.length - 1 && unanswered > 0) || (type !== "launch" && questionIndex === questions.length - 1)} onClick={() => type === "launch" && questionIndex === questions.length - 1 ? setAttestationPage(true) : setQuestionIndex((x) => Math.min(questions.length - 1, x + 1))}>{type === "launch" && questionIndex === questions.length - 1 ? "Review & attest →" : "Next →"}</button></div>
          {type === "threat" && managerEditable && questionIndex === questions.length - 1 && <div className="submit-card"><div className={`submission-readiness ${complete ? "ready" : "not-ready"}`}><strong>{complete ? "Ready to calculate tier" : `${unanswered} answers and ${missingEvidence} evidence items remaining`}</strong><span>{complete ? "All required threat evidence has been recorded." : "Complete every answer and enter a description or URL for each evidence item."}</span></div><button className="button button-primary" disabled={saving || !complete} onClick={() => void submit("threat", { answers: submissions(), evidences: questions.map((q) => ({ questionId: q.id, description: evidence[q.id]?.description ?? "", url: evidence[q.id]?.url ?? "" })), actor: actorId }, "Threat answers and evidence submitted.")}>Calculate tier</button></div>}
          {type === "shield" && shieldEditable && questionIndex === questions.length - 1 && <div className="submit-card"><div className="submission-readiness"><strong>{complete ? "All SHIELD answers recorded" : `${unanswered} questions remaining`}</strong><span>Evidence is not required for SHIELD.</span></div><button className="button button-primary" disabled={saving || !complete} onClick={() => void submit("shield", { answers: submissions(), actor: actorId }, "SHIELD submitted. Baseline controls are ready.")}>Continue to baseline</button></div>}
        </section>
      </div>
    </>;
  }

  let body: React.ReactNode;
  if (state === "pending-launch" || state === "launch-changes-requested") body = <>
    {state === "launch-changes-requested" && <div className="inline-error"><strong>Returned by assessor</strong><p>{detail.launch?.reviewNote || "Please review and resubmit the complete LAUNCH."}</p></div>}
    {questionnaire("launch")}
  </>;
  else if (state === "pending-launch-review") body = role === "manager" ? <div className="panel"><div className="eyebrow">ASSESSOR REVIEW</div><h2>Review the complete LAUNCH</h2><p className="muted">The Business Owner attested these answers{detail.launch?.attestedAt ? ` on ${formatDate(detail.launch.attestedAt)}` : ""}. Accept the whole submission or return it with one instruction.</p><div className="review-table">{questions.map((q) => <div className="review-row" key={q.id}><div><strong>{q.title}</strong><p>{(detail.launchAnswers.filter((a) => a.questionId === q.id).map((a) => answerLabel(q, a.answerId))).join("; ") || "—"}</p></div><span className="state-pill">Attested</span></div>)}</div><div className="segmented"><button className={accepted ? "active" : ""} onClick={() => setAccepted(true)}>Accept LAUNCH</button><button className={!accepted ? "active danger" : ""} onClick={() => setAccepted(false)}>Return to owner</button></div>{!accepted && <label className="form-field">What the owner needs to fix<textarea className="form-input" value={reviewNote} onChange={(e) => setReviewNote(e.target.value)} /></label>}<button className="button button-primary" disabled={saving || (!accepted && !reviewNote.trim())} onClick={() => void submit("launch-review", { accepted, note: reviewNote, actor: actorId }, accepted ? "LAUNCH accepted. Threat questions are ready." : "LAUNCH returned to the owner.")}>{accepted ? "Accept and continue" : "Return LAUNCH"}</button></div> : <div className="panel"><h2>LAUNCH submitted</h2><p>Your attested answers are waiting for assessor review.</p></div>;
  else if (state === "pending-threat") body = questionnaire("threat");
  else if (state === "pending-tier") body = <div className="panel"><div className="eyebrow">CALCULATED TIER</div><h2>{tiers.find((x) => x.id === detail.assessment.calculatedTierId)?.name ?? "Tier"}</h2><div className="verdict-grid"><div><span>LAUNCH · 70%</span><strong>{detail.assessment.launchScore.toFixed(2)}</strong></div><div><span>Threat · 30%</span><strong>{detail.assessment.threatScore.toFixed(2)}</strong></div><div><span>Combined score</span><strong>{detail.assessment.tierScore.toFixed(2)}</strong></div></div><p className="formula">{detail.assessment.launchScore.toFixed(2)} × 0.70 + {detail.assessment.threatScore.toFixed(2)} × 0.30 = {detail.assessment.tierScore.toFixed(2)}</p>{role === "manager" && <><label className="form-field">Tier decision<select className="form-input" value={tierId} onChange={(e) => setTierId(e.target.value)}>{tiers.map((item) => <option value={item.id} key={item.id}>{item.name} · {item.title}</option>)}</select></label>{tierId !== detail.assessment.calculatedTierId && <label className="form-field">Reason for tier override<textarea className="form-input" value={tierNote} onChange={(e) => setTierNote(e.target.value)} /></label>}<button className="button button-primary" disabled={saving || (tierId !== detail.assessment.calculatedTierId && !tierNote.trim())} onClick={() => void submit("tier", { tierId, note: tierNote, actor: actorId }, detail.assessment.requiresShield ? "Tier finalized. Continue to SHIELD." : "Tier finalized. Baseline controls are ready.")}>Finalize tier</button></>}</div>;
  else if (state === "pending-shield") body = questionnaire("shield");
  else if (state === "pending-baseline") body = <div className="panel"><div className="eyebrow">BASELINE CONTROLS · {tier?.name ?? detail.assessment.tierId}</div><h2>Record control status</h2><div className="baseline-list">{baselines.map((baseline) => <div className="baseline-row" key={baseline.id}><div><strong>{baseline.name}</strong><p>{baseline.title}</p></div>{role === "manager" ? <div className="baseline-controls"><select className="form-input" value={decision[baseline.id]?.disposition ?? "met"} onChange={(e) => setDecision((current) => ({ ...current, [baseline.id]: { ...(current[baseline.id] ?? { note: "", reference: "" }), disposition: e.target.value as "met" | "gap" | "exception" } }))}><option value="met">Met</option><option value="gap">Gap · creates action item</option><option value="exception">Exception</option></select>{decision[baseline.id]?.disposition !== "met" && <input className="form-input" placeholder="Note" value={decision[baseline.id]?.note ?? ""} onChange={(e) => setDecision((current) => ({ ...current, [baseline.id]: { ...(current[baseline.id] ?? { disposition: "met", reference: "" }), note: e.target.value } }))} />}{decision[baseline.id]?.disposition === "exception" && <input className="form-input" placeholder="Exception reference" value={decision[baseline.id]?.reference ?? ""} onChange={(e) => setDecision((current) => ({ ...current, [baseline.id]: { ...(current[baseline.id] ?? { disposition: "exception", note: "" }), reference: e.target.value } }))} />}</div> : <span className="state-pill">{decision[baseline.id]?.disposition}</span>}</div>)}</div>{role === "manager" && <button className="button button-primary" disabled={saving} onClick={() => void submit("baseline", { decisions: baselines.map((b) => ({ baselineId: b.id, disposition: decision[b.id]?.disposition ?? "met", note: decision[b.id]?.note ?? "", reference: decision[b.id]?.reference ?? "" })), actor: actorId }, "Assessment completed.")}>Complete assessment</button>}</div>;
  else body = <div className="panel result-panel"><div className="eyebrow">ASSESSMENT RESULT</div><h2>{detail.asset.name}</h2><div className="verdict-grid"><div><span>Tier</span><strong>{tier?.name ?? detail.assessment.tierId}</strong><p>{tier?.title}</p></div><div><span>SHIELD</span><strong>{detail.assessment.requiresShield ? "Required" : "Not required"}</strong></div><div><span>Action items</span><strong>{detail.actionItems.length}</strong></div><div><span>Result</span><strong>{stateLabels[state] ?? state}</strong></div></div>{detail.baselineDecisions.length > 0 && <><h3>Baseline decisions</h3><ul className="record-list">{detail.baselineDecisions.map((row: BaselineDecision) => <li key={row.id}><span>{baselines.find((b) => b.id === row.baselineId)?.name ?? row.baselineId}</span><span className={`state-pill ${row.disposition}`}>{row.disposition}</span></li>)}</ul></>}</div>;

  return <main className="main-content assessment-page">
    <button className="back-link" onClick={onBack}>← Back to {role === "owner" ? "my assets" : "work queue"}</button>
    <header className="assessment-header"><div><div className="eyebrow">{detail.assessment.requiresShield ? "REASSESSMENT" : "FIRST ASSESSMENT"} · {detail.assessment.state}</div><h1>{title}</h1><p>{detail.asset.campus}{detail.asset.building ? ` · ${detail.asset.building}` : ""}{detail.asset.space ? ` · ${detail.asset.space}` : ""}</p></div><span className="readonly-indicator">{stateLabels[state] ?? state}</span></header>
    {notice && <div className={notice.kind === "error" ? "inline-error" : "success-banner"}>{notice.text}</div>}
    {body}
  </main>;
}
