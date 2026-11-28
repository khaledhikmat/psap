## Run Locally

```bash
cd backend
go run .
```

The API listens on `:8080` (`HTTP_PORT` changes it) under `/v1/physec/accesscontrol/psap`. The database file is
`psap.db` (`SQLITE_FILE` changes it). On first start the backend creates the tables and seeds the reference data when a table is empty:
workers, tiers, baselines (illustrative, from sample-2), assets, and the question catalog (8 launch, 9 shield and
4 threat questions with their answers). After changing
`service/data/seed.go`, delete the database file.

## API

The reference data (workers, tiers, baselines, assets, questions) is seeded and read-only: there are no create or update
endpoints for it. Launches and shields are the dynamic objects, and starting one creates or updates its assessment and the
asset's state. Mutations accept an optional `actor` (worker ID) in the JSON body, recorded as who made
the change (the demo has no authentication).

| Method and path | Purpose |
| --- | --- |
| `GET /ping` | Health check |
| `GET /workers`, `GET /workers/:id` | Seeded workers |
| `GET /tiers`, `GET /tiers/:id` | Seeded tiers with their point ranges |
| `GET /baselines[?tierId=]`, `GET /baselines/:id` | Seeded baselines |
| `GET /assets`, `GET /assets/:id` | Seeded assets; the state and `lastAssessmentId` follow the launches and shields |
| `GET /assessments[?assetId=]`, `GET /assessments/:id` | Assessments, one per pass over an asset (launch, shield, tier, state) |
| `GET /questions[?type=launch\|shield\|threat]` | Questions in display order, each with its predefined `answers` |
| `GET /launches[?assetId=]`, `GET /launches/:id` | List or show launches |
| `POST /launches` `{assetId}` | Start a launch (cancels the asset's unfinished one) |
| `GET /launches/:id/answers` | Selected answers, one entry per selected answer |
| `POST /launches/:id/submit-answers` `{answers:[{questionId, answerIds}]}` | Save progress (state `waiting-4-answers`) |
| `POST /launches/:id/finalize-answers` `{answers}` | Save, calculate the tier, move to `waiting-4-tier-approval`; returns `tierId` |
| `POST /launches/:id/revise-answers` `{answers}` | Reviewer corrects answers while waiting for approval; recalculates the tier |
| `POST /launches/:id/validate-tier` `{tierId?}` | Validate the calculated tier (or the given one, e.g. `non-tier`) and start the asset's shield; returns `shieldId` |
| `GET /shields[?assetId=]`, `GET /shields/:id` | List or show shields |
| `POST /shields` `{assetId}` | Start a shield (cancels the asset's unfinished one) |
| `GET /shields/:id/answers`, `GET /shields/:id/evidences` | Saved answers and evidence (`desc`, `url`) |
| `POST /shields/:id/submit-answers` `{answers}` | Save progress |
| `POST /shields/:id/finalize-answers` `{answers}` | Requires all 9 questions answered; moves to `waiting-4-evidences` |
| `POST /shields/:id/submit-evidences` `{evidences:[{questionId, description, url}]}` | Save evidence for answered questions |
| `POST /shields/:id/finalize-evidences` `{evidences}` | Requires evidence for every required question; completes the shield and returns `score` |

A launch or shield for an unknown asset returns 404. An assessment starts with `POST /launches` (state `pending-launch`)
and moves to `pending-tier-validation`, `pending-shield` (tier recorded) and `shielded` (completed); replacing an unfinished
launch cancels its assessment.

Invalid or incomplete submissions return 400, wrong-state requests 409 and unknown IDs 404.

### Scoring

- The tier is the seeded tier whose `fromPoint`..`toPoint` range holds the launch points (score x 100, floored).
- Launch: answers score 1-5 in the order listed. Asset type (0.20), business dependency (0.25), recovery capability (0.20),
  unauthorized access impact (0.25) and backup (0.10) are weighted; room function, regulatory requirement and routine access carry no
  weight. The score is the weighted sum (1.00-5.00). As seeded, Tier 1 is 4.00+, Tier 2 3.00-3.99, Tier 3 2.00-2.99, Tier 4 below 2.00.
  Non-Tier is never calculated; the assessor assigns it when validating.
- Shield: 9 questions scored 1-5, all requiring evidence. The score is the plain sum (9-45).

## Tests

```bash
cd backend
go test ./...
```

## Database Access

```bash
cd backend
sqlite3 psap.db
.tables
.schema
.schema <table-name>
SELECT * FROM LAUNCHES;
.quit
```

