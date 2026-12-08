# PSAP 2.0: project notes for Copilot

Go backend in `backend/` (Gin API + SQLite, no Temporal) and React demo in `frontend/`; spec in `prd.md`, visual mockups in
`frontend/mockup/`. Status updated 2026-12-07. `backend-old/` was intentionally deleted.

## Status: streamlined aggregate assessment workflow (uncommitted)

### Data model and services
- `backend/model/model.go` is owned by the user. Assessment has `Mode` (`new|existing`), launch/threat/shield IDs, scores,
  calculated/final tier IDs and a documented tier-override note. Launch stores attestation/review metadata. Baseline decisions
  use `AssessmentBaseline` (`met|gap|exception`), and gaps create `ActionItem` rows.
- `UserAnswerDetail` remains a read model, not a table: it joins one of LAUNCH/SHIELD/THREAT_ANSWERS with ANSWERS and QUESTIONS.
- SQLite tables: WORKERS, TIERS, BASELINES, ASSETS, QUESTIONS, ANSWERS, ASSESSMENTS, LAUNCHES, LAUNCH_ANSWERS,
  LAUNCH_EVIDENCES, THREATS, THREAT_ANSWERS, THREAT_EVIDENCES, SHIELDS, SHIELD_ANSWERS, SHIELD_EVIDENCES,
  ASSESSMENT_BASELINES and ACTION_ITEMS.
- `service/data/workflow.go` implements aggregate, transactional operations:
  create assessment (+ asset for a new assessment), submit/attest LAUNCH, accept or return LAUNCH, submit Threat + required
  evidence, calculate/finalize tier, submit SHIELD for existing assets, and submit baseline decisions.
- Reference data (workers, tiers, baselines, assets, questions) is seeded on empty tables and exposed read-only.
- `utils/answers/` holds stateless `Validate`, `Score`, `Points`, `Answered`; it returns `data.ErrInvalid` from `service/data/type.go`.
- Old incremental launch/shield endpoints and their data methods remain for compatibility; the new UI uses the assessment endpoints.

### Assessment state flow
`pending-launch` -> `pending-launch-review` -> (`launch-changes-requested` -> resubmit) -> `pending-threat` -> `pending-tier`.
After tier finalization, mode `new` goes to `pending-baseline`; mode `existing` goes `pending-shield` -> `pending-baseline`.
Baseline submission completes the assessment and sets the asset to `implemented`. Gaps generate one ActionItem per baseline.

### Scoring and evidence
- LAUNCH score: Q3×0.20 + Q5×0.25 + Q6×0.20 + Q7×0.25 + Q8×0.10, as 1.00-5.00.
- Threat: four 1-5 questions weighted 0.30, 0.30, 0.20, 0.20; every question requires evidence.
- Tier score: LAUNCH × 0.70 + Threat × 0.30. Points are floored to hundredths and looked up in seeded TIERS.
- A changed calculated tier requires `TierOverrideNote`; the final actor is `TierApprovedBy`.
- SHIELD remains a 9-45 plain sum and no longer requires evidence.
- Launch evidence models/endpoints still exist for compatibility, but the aggregate flow does not collect launch evidence.

### Aggregate API
- Read: `GET /assessments`, `/:id`, `/:id/detail`; detail contains asset, launch/threat/shield answers, threat evidence, baseline decisions and action items.
- Mutate: `POST /assessments`, `/:id/launch`, `/:id/launch-review`, `/:id/threat`, `/:id/tier`, `/:id/shield`, `/:id/baseline`.
  Each endpoint represents a complete UI milestone, not a click/transition. Validation and all writes run in one SQLite transaction.

### Frontend
- `frontend/src/App.tsx` retains owner, manager and admin dashboards but uses assessments as the queue.
- `AssessmentWizard.tsx` keeps the current milestone in React state and submits one aggregate payload.
  Launch requires owner attestation; assessor review is accept/return for the whole LAUNCH; threat includes required evidence;
  tier can be overridden with a note; existing assets answer SHIELD; baseline controls support met/gap/exception and show the result.
- Owners can start an existing-asset reassessment or create a new asset assessment. New assets are created by `POST /assessments` in the same transaction.
- The Business Manager role represents the assessor in the demo. Admin is read-only.

### Verification and gotchas
- Verify: `cd backend && go build ./... && go vet ./... && go test ./...`; `npm --prefix frontend run build`.
- Delete `backend/psap.db*` after schema/seed changes. Never use the user's DB for tests.
- Test on `HTTP_PORT=18080 SQLITE_FILE=/tmp/psap-test.db` and point Vite at that host; never stop the user's backend on :8080.
- No answer history table. Temporal/timeouts/reminders are gone.
- Not yet separate: Security Implementer UI, control/action-item implementation tracking, auth, and action-item transactions.
- When committing, include `Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>`.
