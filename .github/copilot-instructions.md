# PSAP 2.0: project notes for Copilot

Go backend in `backend/` (Gin API + SQLite, no Temporal) and a React demo in `frontend/`; product spec in `prd.md`, design
mockups in `frontend/mockup/`. Status below was last updated 2026-11-27. Keep this file current when the work moves on.
`backend-old/` is the previous backend (Temporal workflows, CLI, asset/worker/tier APIs); it is reference only.

## Status: reference data and assessments are in the database (uncommitted)

The backend has two services, `service/config` and `service/data`; the API reads seeded reference data and manages launches and
shields. `backend/model/model.go` and `backend/service/data/type.go` are owned by the user (I edit them on request).

### Where things live
- `model/model.go`: user's types. Mine: `UserAnswerDetail` (a read model, NOT a table: a join of LAUNCH/SHIELD/THREAT_ANSWERS with
  ANSWERS and QUESTIONS), `Question.Answers` (`db:"-"`, filled on retrieval) and extra `AssessmentState` constants.
- `service/data/`: `sqlite.go` (generic table helpers; tables come from the model `db` tags; `time.Time` columns are DATETIME),
  `sqlite_entities.go` (read-only reference data, questions, answers, launches, shields, action items), `assessment.go` (the
  transactional operations and assessment/asset bookkeeping), `seed.go` (seeds empty tables), `data_test.go`.
  Tables: WORKERS, TIERS, BASELINES, ASSETS, QUESTIONS, ANSWERS, ASSESSMENTS, LAUNCHES, LAUNCH_ANSWERS, LAUNCH_EVIDENCES, SHIELDS,
  SHIELD_ANSWERS, SHIELD_EVIDENCES, THREAT_ANSWERS, THREAT_EVIDENCES, ACTION_ITEMS. Answer rows are one per selected answer
  (ID `<scopeID>-<answerID>`); evidence is one per question (ID `<scopeID>-<questionID>-evidence`).
- Workers, tiers, baselines, assets and questions are seeded and read-only (no create/update in `IService` or the API).
  `InitiateLaunch` creates the assessment (`launch.AssetmentID`, sic) and sets the asset's `LastAssessmentID`/state; `UpdateLaunch`,
  `ValidateLaunchTier`, `InitiateShield` and `CompleteShield` keep the assessment (pending-launch -> pending-tier-validation ->
  pending-shield -> shielded, or cancelled) and the asset in step. Launch/shield for an unknown asset is `ErrNotFound`.
  `Assessment.Result` is never filled.
- `utils/answers/`: `Validate`, `Score`, `Points` (score in hundredths, floored), `Answered`; it returns `data.ErrInvalid` (defined in `service/data/type.go`). The tier comes from
  `RetrieveTierByPoints` on the seeded TIERS, not from code.
- `api/`: read-only `GET` for workers, tiers, baselines, assets, assessments, questions; launches and shields endpoints (see
  `backend/README.md`). Mutations take an optional `actor` (worker ID); no auth. HTTP persists directly through the data service.

### Scoring model
- **Launch:** 8 questions, answers score 1-5 (answer `WeightValue`). Weighted (coefficient): asset type 0.20, business dependency
  0.25, recovery 0.20, unauthorized access impact 0.25, backup 0.10. Room function, regulatory requirement (flag) and routine
  access carry no weight. Points = floor(score x 100). Seeded tiers: T1 400-500, T2 300-399, T3 200-299, T4 0-199, `non-tier`
  (-1..-1, assigned by the assessor only). "Not applicable" backup scores 1.
- **Shield:** 9 questions scored 1-5, all `EvidenceRequired`, coefficient 1; score = plain sum (9-45). Finalizing answers needs all 9;
  finalizing evidence needs every required question.
- Threat questions (4, from sample-2) are seeded and `SaveThreat*`/`RetrieveAnswersByThreatID` work; no threat API or screen.

### Gotchas
- Seeding only fills EMPTY tables. After changing `seed.go`, or when the schema changed, delete `backend/psap.db*` (gitignored).
- No answer history table: the frontend marks answers selected by someone other than the launch's creator as a reviewer revision.
- The user usually runs their own backend on :8080 against `backend/psap.db`. For tests use `HTTP_PORT=18080 SQLITE_FILE=/tmp/x.db`
  and `VITE_API_BASE_URL=http://localhost:18080/v1/physec/accesscontrol/psap`; never stop their process.

## Frontend
- `frontend/` is a shared React app with `/business-owner`, `/business-manager` and `/admin` routes; the actor picker is not auth.
- Owners submit LAUNCH answers (requesting new assets was removed: assets are seeded and read-only). Managers revise answers while a LAUNCH waits for tier approval
  (`POST /launches/:id/revise-answers`), validate or override the tier (which starts a SHIELD), and complete SHIELD answers and
  evidence. The asset detail lists the baselines of the asset's tier. Everything is loaded from the API; asset tier is derived from
  its newest validated launch. Admins get a read-only searchable view. Both roles can read historic LAUNCHes and SHIELDs.
- Launches in the `timedout` state show read-only in the manager queue; nothing in the backend sets that state any more (the old
  Temporal workflow did).
- Security Assessor and Implementer portals, baselines, compliance/investment and threat screens are not implemented.
- Verify with `npm --prefix frontend run build`.

## How to verify
- `cd backend && go build ./... && go vet ./... && go test ./...`.
- End to end: `SQLITE_FILE=/tmp/psap-test.db go run .` in `backend/` (port 8080), `npm --prefix frontend run dev` (proxies `/api`),
  then walk owner -> manager -> shield in the browser. Never use the user's `psap.db` for tests; delete the temp DB afterwards.

## Open items / next steps
1. Confirm: shield score is a plain sum; launch finalize with unanswered questions stays allowed; "Not applicable" backup scores 1.
2. Decide whether the answer history returns, and how a new asset gets requested now that assets are seed-only.
3. Timeouts/reminders (`timedout` launches and shields) were done by Temporal workflows and are gone.
4. Not done: launch-side evidence API, threat API/UI, PRD steps 5-6 (baseline, compliance, action items), assessor/implementer portals.
5. Nothing is committed. When committing, add the trailer `Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>`.
