# PSAP business portals demo

The shared React interface reads everything from the PSAP API: workers, tiers, baselines, assets, questionnaires, and the
LAUNCHes and SHIELDs with their answers and evidence. Reference data is seeded in the backend database and is read-only, so
the demo cannot request new assets.

The demo user picker selects assigned Business Owner, Business Manager and Admin actors and routes to `/business-owner`,
`/business-manager` or `/admin`. It is role selection, not authentication or authorization; the selected worker is sent as
`actor` with every change.

Business Owners complete LAUNCH answers and request reassessments. Business Managers can review
submitted LAUNCH answers, accept the calculated tier or assign a tier override, revise the owner's answers while the LAUNCH
waits for approval (saved under the manager's name, recalculating the suggested tier), and complete SHIELD answers and the
required evidence. Validating a tier starts the asset's SHIELD. Admins get a read-only, searchable view of all assets,
LAUNCHes and SHIELDs. Both roles can read historic LAUNCH and SHIELD answers. Security Assessor and Implementer portals are
not part of this demo.

The API keeps no answer history, so a revision shows the manager's current selection rather than the old one.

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

The backend seeds the reference data when its database is empty.
