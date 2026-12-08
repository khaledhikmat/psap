package data

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service/lgr"
)

const seedActor = "seed"

// seed fills the reference tables (workers, tiers, baselines, assets, questions and answers),
// but only when a table is empty, so it never overwrites or duplicates data that has since been
// edited. The reference data is read-only through IService; this is how it gets into the database
// until it is loaded by other means.
//
// See seedQuestions for the questions, answers and weights.
func seed(ctx context.Context, db *sqlx.DB) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	questions, predefined := seedQuestions()
	seeded := []string{}
	for _, s := range []struct {
		table table
		rows  func() error
	}{
		{workersTable, func() error { return seedRows(ctx, tx, workersTable, seedWorkers()) }},
		{tiersTable, func() error { return seedRows(ctx, tx, tiersTable, seedTiers()) }},
		{baselinesTable, func() error { return seedRows(ctx, tx, baselinesTable, seedBaselines()) }},
		{assetsTable, func() error { return seedRows(ctx, tx, assetsTable, seedAssets()) }},
		{questionsTable, func() error { return seedRows(ctx, tx, questionsTable, questions) }},
		{answersTable, func() error { return seedRows(ctx, tx, answersTable, predefined) }},
	} {
		var n int
		if err := tx.GetContext(ctx, &n, "SELECT COUNT(*) FROM "+s.table.name); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := s.rows(); err != nil {
			return fmt.Errorf("seed %s: %w", s.table.name, err)
		}
		seeded = append(seeded, s.table.name)
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	if len(seeded) > 0 {
		lgr.Logger.Info("seeded database", slog.Any("tables", seeded))
	}
	return nil
}

// seedRows inserts rows with creation times one millisecond apart, so lists come back in
// seed order.
func seedRows[T any](ctx context.Context, tx *sqlx.Tx, t table, rows []T) error {
	base := time.Now().UTC()
	for i, row := range rows {
		ts := base.Add(time.Duration(i) * time.Millisecond).Format(time.RFC3339Nano)
		v := reflect.ValueOf(&row)
		for _, col := range []string{"CREATED_AT", "UPDATED_AT"} {
			if f, ok := t.field(v, col); ok {
				f.SetString(ts)
			}
		}
		for _, col := range []string{"CREATED_BY", "UPDATED_BY"} {
			if f, ok := t.field(v, col); ok {
				f.SetString(seedActor)
			}
		}
		if err := insertRow(ctx, tx, t, row); err != nil {
			return err
		}
	}
	return nil
}

func stringPtr(s string) *string {
	return &s
}

func seedWorkers() []model.Worker {
	return []model.Worker{
		{ID: "worker-owner-1", Name: "Dana Whitfield", Title: "Facilities Director", Organization: "Facilities"},
		{ID: "worker-owner-2", Name: "Marcus Ito", Title: "Lab Operations Lead", Organization: "Research"},
		{ID: "worker-manager-1", Name: "Jessica Wheeler", Title: "VP Operations", Organization: "Operations"},
		{ID: "worker-manager-2", Name: "Tom Okafor", Title: "Director of Infrastructure", Organization: "IT"},
		{ID: "worker-reviewer-1", Name: "Elena Novak", Title: "Security Analyst", Organization: "Corporate Security"},
		{ID: "worker-admin-1", Name: "Sam Perkins", Title: "PSAP Administrator", Organization: "Corporate Security"},
	}
}

// seedTiers holds the working score ranges of prd.md in hundredths: a launch's points are its
// weighted score (1.00-5.00) times 100. Tier 4 also takes 0, which only unanswered questions
// can produce. Non-Tier can never be calculated (no points fall in -1..-1); the assessor
// assigns it when validating.
func seedTiers() []model.Tier {
	return []model.Tier{
		{ID: "tier-1", Name: "Tier 1", Title: "Severe impact", FromPoint: 400, ToPoint: 500, Cadence: model.ThreeMonthsTierCadence,
			Description: "Any resource whose loss, damage or compromise results in a degree of impact that critically changes and causes loss or irreversible business capabilities."},
		{ID: "tier-2", Name: "Tier 2", Title: "Significant impact", FromPoint: 300, ToPoint: 399, Cadence: model.SixMonthsTierCadence,
			Description: "Any resource whose loss, damage or compromise results in a degree of impact that damages and degrades business capabilities."},
		{ID: "tier-3", Name: "Tier 3", Title: "Moderate impact", FromPoint: 200, ToPoint: 299, Cadence: model.YearlyTierCadence,
			Description: "Any resource whose loss, damage or compromise results in a degree of impact that threatens to damage and degrade business capabilities."},
		{ID: "tier-4", Name: "Tier 4", Title: "Minor impact", FromPoint: 0, ToPoint: 199, Cadence: model.YearlyTierCadence,
			Description: "Any resource whose loss, damage or compromise results in a degree of impact that may disrupt business capabilities."},
		{ID: "non-tier", Name: "Non-Tier", Title: "No tier", FromPoint: -1, ToPoint: -1,
			Description: "Not a secure room or area. Assigned by the assessor when validating a launch; never calculated."},
	}
}

// seedBaselines are the illustrative control requirements per tier from sample-2.html. They are
// not approved baseline content.
func seedBaselines() []model.Baseline {
	controls := []struct {
		key, name string
		byTier    map[int]string // tier number -> requirement
	}{
		{"door", "Locked door with key control", map[int]string{1: "Required", 2: "Required", 3: "Required", 4: "Required"}},
		{"badge", "Badge access with logging", map[int]string{1: "Required", 2: "Required", 3: "Required"}},
		{"mfa", "Badge plus PIN or biometric", map[int]string{1: "Required"}},
		{"alarm", "Door alarm (forced or held open)", map[int]string{1: "Required", 2: "Required"}},
		{"cam", "Camera covering approach and entry", map[int]string{1: "Required", 2: "Required"}},
		{"mon", "24/7 alarm monitoring and guard response", map[int]string{1: "Required", 2: "Required"}},
		{"review", "Access list review", map[int]string{1: "Every quarter", 2: "Every 6 months", 3: "Every year", 4: "Every year"}},
		{"test", "Control testing", map[int]string{1: "Yearly, plus penetration test", 2: "Yearly", 3: "Every 3 years"}},
	}
	baselines := []model.Baseline{}
	for tier := 1; tier <= 4; tier++ {
		for _, c := range controls {
			requirement, ok := c.byTier[tier]
			if !ok {
				continue
			}
			baselines = append(baselines, model.Baseline{
				ID:     fmt.Sprintf("baseline-tier-%d-%s", tier, c.key),
				TierID: fmt.Sprintf("tier-%d", tier),
				Name:   c.name, Title: requirement,
				Description: fmt.Sprintf("Tier %d: %s: %s", tier, c.name, requirement),
			})
		}
	}
	return baselines
}

func seedAssets() []model.Asset {
	return []model.Asset{
		{ID: "asset-hq-dc", Name: "HQ Data Center", Campus: "Main Campus", Building: "B1", Section: "East",
			Level: "Basement", Wing: "East", Floor: "B1", Space: "DC-01", Priority: "high",
			State: model.PendingLaunchAssetState, BusinessOwnerID: stringPtr("worker-owner-1"), BusinessManagerID: stringPtr("worker-manager-1")},
		{ID: "asset-rd-lab", Name: "R&D Lab 3", Campus: "North Campus", Building: "N2", Section: "West",
			Level: "Ground", Wing: "West", Floor: "1", Space: "LAB-03", Priority: "medium",
			State: model.PendingLaunchAssetState, BusinessOwnerID: stringPtr("worker-owner-2"), BusinessManagerID: stringPtr("worker-manager-2")},
	}
}

type seedQuestion struct {
	key, title, text string
	multiple         bool // more than one answer may be selected
	weightType       model.QuestionWeightType
	weight           float64 // coefficient of a weighted question
	answerType       model.AnswerType
	answers          []string
	scores           []float64 // answer weights; 1, 2, 3... when empty and the answers are scored
}

// scored is a single-choice question whose answers score 1, 2, 3... in the order given and
// count toward the total with the given coefficient.
func scored(key, title, text string, weight float64, answers ...string) seedQuestion {
	return seedQuestion{key: key, title: title, text: text, weightType: model.CoefficientWeightType,
		weight: weight, answerType: model.IntegerAnswerType, answers: answers}
}

// informational is a single-choice question that is recorded and reviewed but carries no weight.
func informational(key, title, text string, answerType model.AnswerType, answers ...string) seedQuestion {
	return seedQuestion{key: key, title: title, text: text, weightType: model.ContextWeightType,
		answerType: answerType, answers: answers}
}

func seedQuestions() ([]model.Question, []model.Answer) {
	questions := []model.Question{}
	predefined := []model.Answer{}
	add := func(t model.QuestionType, evidenceRequired bool, seeds []seedQuestion) {
		for i, sq := range seeds {
			id := fmt.Sprintf("%s-%s", t, sq.key)
			questions = append(questions, model.Question{
				ID: id, Title: sq.title, Text: sq.text, Type: t,
				AllowMultipleAnswers: sq.multiple, EvidenceRequired: evidenceRequired,
				DisplayOrder: i + 1, WeightType: sq.weightType, WeightValue: sq.weight,
			})
			for j, text := range sq.answers {
				weight := 0.0
				switch {
				case len(sq.scores) > 0:
					weight = sq.scores[j]
				case sq.answerType == model.IntegerAnswerType:
					weight = float64(j + 1)
				}
				predefined = append(predefined, model.Answer{
					ID: fmt.Sprintf("%s-%d", id, j+1), QuestionID: id, Text: text, Type: sq.answerType,
					WeightValue: weight, DisplayOrder: j + 1,
				})
			}
		}
	}
	// Shield and threat require evidence for every answer; launch is validated by the assessor instead.
	add(model.LaunchQuestionType, false, seedLaunch)
	add(model.ShieldQuestionType, false, seedShield)
	add(model.ThreatQuestionType, true, seedThreat)
	return questions, predefined
}

// Launch questions classify an asset by business impact (see prd.md). The room function,
// regulatory requirement and routine access questions carry no weight; the other five carry
// the coefficients of sample-2.html (asset type 20%, business dependency 25%, recovery 20%,
// unauthorized access impact 25%, backup 10%).
var seedLaunch = []seedQuestion{
	{key: "room-function", title: "Room Function", multiple: true, weightType: model.ContextWeightType, answerType: model.StringAnswerType,
		text: "What functions does this room or area support? Select all that apply.",
		answers: []string{
			"Safekeeping of valuables such as currency or IT equipment",
			"High-value asset storage",
			"Data transmission / network infrastructure",
			"Data storage",
			"Sensitive business operations",
			"Building infrastructure such as water, electrical or HVAC",
			"Executive leadership area",
			"Physical security operations",
			"Life-safety systems",
			"Other",
		}},
	{key: "regulatory-requirement", title: "Regulatory Requirement", weightType: model.FlagWeightType, answerType: model.StringAnswerType,
		text: "Are there any legal, regulatory, or business requirements that require physical security measures for this room or area?",
		answers: []string{
			"Yes: Requirement identified by business/SME",
			"No: No known requirement",
			"Unknown: Needs Security/Compliance validation",
		}},
	scored("asset-type", "Asset Type",
		"What type of assets are housed in this room or area? Answer for the highest-criticality asset, system or information actually housed in the room.", 0.20,
		"General: General office equipment or supplies",
		"Department-specific: Department-specific equipment, records or resources",
		"Sensitive: Shared business systems or sensitive information",
		"Regulatory: Association systems, security systems or regulated information",
		"Mission-critical infrastructure: life-safety systems or highly sensitive assets"),
	informational("routine-access", "Routine Access",
		"How limited is the legitimate business population requiring access to this asset?", model.IntegerAnswerType,
		"Broad business population: no access restrictions",
		"Defined business population: all badged employees and contractors",
		"Limited business population: badged employees only",
		"Restricted access population: access limited to a small number of specifically approved individuals",
		"Highly restricted access only: normally limited to very few individuals and may require approval for a specific purpose each time"),
	scored("business-dependency", "Business Dependency",
		"How dependent are daily business operations on this room or area?", 0.25,
		"Minimal: convenience function only",
		"Limited: supports a single team or department",
		"Moderate: supports multiple departments or a business function",
		"Significant: supports critical business operations or major site functions",
		"Severe: supports Association-wide operations or could cause major business interruption"),
	scored("recovery-capability", "Recovery Capability",
		"If this room or area became unavailable, how quickly could operations be restored using existing recovery plans, redundancies or alternate locations?", 0.20,
		"Within hours",
		"Within 1 day",
		"Within 1 week",
		"Within 1 month",
		"More than 1 month or no practical recovery option"),
	scored("unauthorized-access-impact", "Unauthorized Access Impact",
		"What could be the impact if assets, systems, information or equipment in this room were accessed by an unauthorized person?", 0.25,
		"No meaningful impact",
		"Limited impact to a small workshop",
		"Moderate impact to a department or business function",
		"Significant impact to multiple departments, a site or customers",
		"Severe enterprise, regulatory, financial or reputational impact"),
	// "Not applicable" adds no criticality, so it scores like the lowest answer.
	{key: "backup-alternate-resources", title: "Backup / Alternate Resources", weightType: model.CoefficientWeightType, weight: 0.10, answerType: model.IntegerAnswerType,
		text: "Are backup systems or alternate resources available if a primary system or component in this room fails?",
		answers: []string{
			"Full redundancy: continuity with little or no interruption",
			"High redundancy: backup available with minimal downtime",
			"Moderate redundancy: backups exist, but single points of failure remain",
			"Limited redundancy: some backup capability exists but recovery requires significant effort",
			"No redundancy: critical functions depend on a single point of failure",
			"Not applicable: no function requiring redundancy",
		},
		scores: []float64{1, 2, 3, 4, 5, 1}},
}

// Shield questions score observable exposure (see prd.md). Each is single-choice, scored 1
// (lowest exposure) to 5 (highest) in the order its answers appear, and counts once in the sum.
var seedShield = []seedQuestion{
	scored("physical-proximity", "Physical Proximity",
		"Counting from the nearest uncontrolled or public point, how many access-controlled zone boundaries must be crossed to reach the room or area?", 1,
		"Must cross 3 or more access-controlled zone boundaries",
		"Must cross 2 access-controlled zone boundaries",
		"Must cross 1 access-controlled zone boundary",
		"Can reach the immediate area without crossing a zone boundary, but not directly from a public area",
		"Can directly approach the asset from a public or unrestricted area"),
	scored("entry", "Entry",
		"How difficult would it be for an unauthorized individual to gain entry through the room or area’s own boundary?", 1,
		"Entry requires defeating 3 or more independent barriers at the room/area boundary",
		"Entry requires defeating 2 independent barriers at the room/area boundary",
		"Entry requires defeating 1 hardened or rated barrier (per job-aid barrier table)",
		"Entry requires bypassing 1 standard, unrated barrier (standard door, gate or similar)",
		"No physical barrier prevents entry"),
	scored("time", "Time",
		"How long does it take to walk from the nearest uncontrolled approach point to the room or area’s outermost door or opening? (Record a timed walk)", 1,
		"More than 10 minutes",
		"5 to 10 minutes",
		"2 to 5 minutes",
		"30 seconds to 2 minutes",
		"Less than 30 seconds"),
	scored("skill", "Skill",
		"What level of skill, tools, inside knowledge, or specialized equipment would be needed to bypass or defeat the room or area’s physical boundary?", 1,
		"Requires specialized technical knowledge and equipment not commonly available",
		"Requires specialized equipment or documented technical knowledge",
		"Requires commercially available tools and basic knowledge of the barrier or control",
		"Ordinary hand tools or simple manipulation could defeat the boundary",
		"No tools or specialized knowledge needed; boundary is easily bypassed"),
	scored("visual-exposure", "Visual Exposure",
		"How easily can the asset be seen and observed in its environment?", 1,
		"Not visible from any uncontrolled area",
		"Visible only from a restricted or controlled adjacent area",
		"Partially visible from an uncontrolled area",
		"Fully visible from an uncontrolled (non-public) area",
		"Fully visible from a public or unrestricted area"),
	scored("recog", "Recog",
		"How easily can the asset’s purpose, value or importance be understood by someone unfamiliar with it?", 1,
		"Purpose cannot reasonably be determined from visible characteristics",
		"Purpose can only be determined with specialized or internal knowledge",
		"General function can be inferred, but specific purpose/value is not apparent",
		"Purpose is apparent from signage, equipment, layout or routine activity",
		"Purpose and security significance are explicitly identified or obvious"),
	scored("information-availability", "Information Availability",
		"How readily available is information about the asset’s characteristics, location or function to the general public?", 1,
		"No public information identifies the asset or its location",
		"General facility information is public, but the asset is not identified",
		"Asset type/function is publicly identifiable, but location/details are not",
		"Asset location or operational details are publicly available",
		"Detailed location, function, configuration or access information is publicly available"),
	scored("human-operational-exposure", "Human / Operational Exposure",
		"Which people not permanently assigned to the room or area enter or work in the immediate area, and how often?", 1,
		"No non-assigned persons, or exception-only (escorted) access",
		"Non-assigned persons enter less than monthly",
		"Non-assigned employees or contractors enter monthly to weekly",
		"Contractors or service personnel enter daily or routinely",
		"Visitors, customers/members or the public enter daily or routinely"),
	scored("exterior-environmental-exposure", "Exterior / Environmental Exposure",
		"Does the room or area have direct exposure to exterior, uncontrolled or environmental conditions that affect required protection?", 1,
		"Fully interior; no uncontrolled adjacency or exterior exposure",
		"Adjacent to lower-controlled interior space only",
		"Exterior wall, service penetration or nearby utility/environmental exposure",
		"Accessible exterior opening, service route, dock or equipment opening",
		"Direct public exterior door, vehicle-accessible boundary or high-risk environmental exposure"),
}

// Threat questions come from sample-2.html. They are stored and validated like the others but
// no API or screen uses them yet.
var seedThreat = []seedQuestion{
	scored("incident-history", "Incident History",
		"How many confirmed security incidents were recorded for this room or its office in the last 12 months? Count theft, intrusion or attempted entry, tailgating, threats and workplace violence.", 0.30,
		"None",
		"1 minor incident",
		"2 to 3 minor incidents",
		"4 or more minor incidents, or 1 serious incident",
		"2 or more serious incidents"),
	scored("documented-threats", "Documented Threats",
		"What is the most specific threat documented against the organization, this site or its people in the last 12 months?", 0.30,
		"No documented threat",
		"Industry-wide alerts only; the organization is not named",
		"Documented threat or protest naming the organization at another site",
		"Documented threat or protest at this site or in this city",
		"Specific, credible threat naming this site, this room or its occupants"),
	scored("area-crime", "Area Crime (CAP Index)",
		"What is the CAP Index total crime score for the facility's address? (100 = national average)", 0.20,
		"0 to 49 (less than half the national average)",
		"50 to 99 (below the national average)",
		"100 to 199 (up to 2 times the national average)",
		"200 to 399 (2 to 4 times the national average)",
		"400 and above (4 or more times the national average)"),
	scored("access-population", "Access Population",
		"How many people currently hold access to this room in the access control system? Count employees and contractors together.", 0.20,
		"1 to 5 people",
		"6 to 15 people",
		"16 to 30 people",
		"31 to 75 people",
		"More than 75 people, or access is granted to a whole group or department"),
}
