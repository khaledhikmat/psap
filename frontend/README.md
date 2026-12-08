# PSAP business portals demo

The shared React interface reads workers, tiers, baselines, assets, questionnaires and assessments from the PSAP API. The
owner and manager dashboards stay in place, while each assessment milestone is a one-screen wizard backed by one aggregate API
submission. Wizard drafts live in React state until the user submits that complete milestone.

The demo user picker selects assigned Business Owner, Business Manager and Admin actors and routes to `/business-owner`,
`/business-manager` or `/admin`. It is role selection, not authentication or authorization; the selected worker is sent as
`actor` with every change.

The streamlined flow is:

1. A Business Owner creates an assessment for an existing asset or a new asset. New-asset data is created in the same request
   as the assessment.
2. The owner answers all LAUNCH questions, attests, and submits the complete LAUNCH.
3. A Business Manager accepts the complete LAUNCH or returns it with a note. A returned launch can be corrected and resubmitted.
4. The manager answers the Threat questions and submits each answer with required evidence. The system calculates
   `LAUNCH × 0.70 + Threat × 0.30` and suggests a tier.
5. The manager accepts or overrides the tier; overrides require a reason.
6. If the asset has no previous assessment, it proceeds directly to baseline controls. If it has a different previous assessment, it completes SHIELD first (without evidence).
7. The manager marks every baseline control met, gap or exception. Gaps create action items; exceptions need a note or reference.
8. The result shows the tier, baseline decisions and action-item count.

Admins get a read-only, searchable view of the underlying assets, LAUNCHes and SHIELDs. Security Assessor and Implementer
portals are not separate roles in this demo. The Business Manager represents the assessor.

## Run locally

Start the HTTP API from `backend/` (see the [backend README](../backend/README.md)):

```bash
cd backend
go run .
```

Then start the interface:

```bash
cd frontend
npm install
npm run dev
```

Vite serves the app on port 5173 and proxies `/api` requests to the API at `http://localhost:8080`. To use another API base
URL, set `VITE_API_BASE_URL` to the full PSAP API root, for example
`http://localhost:8080/v1/physec/accesscontrol/psap`.

The backend seeds reference data when its database is empty. After a model or seed change, remove the existing SQLite database
before starting the API so the aggregate workflow tables are recreated.
