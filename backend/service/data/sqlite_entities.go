package data

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/khaledhikmat/psap/model"
)

// Reference data (seeded, read-only)

func (s *sqliteService) RetrieveWorkers(ctx context.Context) ([]model.Worker, error) {
	return listRows[model.Worker](ctx, s.db, workersTable, "")
}

func (s *sqliteService) RetrieveWorkerByID(ctx context.Context, id string) (model.Worker, error) {
	return getRow[model.Worker](ctx, s.db, workersTable, "ID = ?", id)
}

func (s *sqliteService) RetrieveTiers(ctx context.Context) ([]model.Tier, error) {
	return listRows[model.Tier](ctx, s.db, tiersTable, "")
}

func (s *sqliteService) RetrieveTierByID(ctx context.Context, id string) (model.Tier, error) {
	return getRow[model.Tier](ctx, s.db, tiersTable, "ID = ?", id)
}

func (s *sqliteService) RetrieveTierByPoints(ctx context.Context, points int) (model.Tier, error) {
	return getRow[model.Tier](ctx, s.db, tiersTable, "FROM_POINT <= ? AND TO_POINT >= ?", points, points)
}

func (s *sqliteService) RetrieveBaselines(ctx context.Context) ([]model.Baseline, error) {
	return listRows[model.Baseline](ctx, s.db, baselinesTable, "")
}

func (s *sqliteService) RetrieveBaselinesByTierID(ctx context.Context, tierID string) ([]model.Baseline, error) {
	return listRows[model.Baseline](ctx, s.db, baselinesTable, "TIER_ID = ?", tierID)
}

func (s *sqliteService) RetrieveBaselineByID(ctx context.Context, id string) (model.Baseline, error) {
	return getRow[model.Baseline](ctx, s.db, baselinesTable, "ID = ?", id)
}

func (s *sqliteService) RetrieveAssets(ctx context.Context) ([]model.Asset, error) {
	return listRows[model.Asset](ctx, s.db, assetsTable, "")
}

func (s *sqliteService) RetrieveAssetByID(ctx context.Context, id string) (model.Asset, error) {
	return getRow[model.Asset](ctx, s.db, assetsTable, "ASSET_ID = ?", id)
}

// Assessments

func (s *sqliteService) RetrieveAssessments(ctx context.Context) ([]model.Assessment, error) {
	return listRows[model.Assessment](ctx, s.db, assessmentsTable, "")
}

func (s *sqliteService) RetrieveAssessmentsByAssetID(ctx context.Context, assetID string) ([]model.Assessment, error) {
	return listRows[model.Assessment](ctx, s.db, assessmentsTable, "ASSET_ID = ?", assetID)
}

func (s *sqliteService) RetrieveAssessmentByID(ctx context.Context, id string) (model.Assessment, error) {
	return getRow[model.Assessment](ctx, s.db, assessmentsTable, "ID = ?", id)
}

// Questions

// RetrieveQuestionsByType returns the questions of the given type in display order, each with
// its predefined answers in display order.
func (s *sqliteService) RetrieveQuestionsByType(ctx context.Context, questionType model.QuestionType) ([]model.Question, error) {
	return retrieveQuestionsByType(ctx, s.db, questionType)
}

func retrieveQuestionsByType(ctx context.Context, q dbtx, questionType model.QuestionType) ([]model.Question, error) {
	questions := []model.Question{}
	query := fmt.Sprintf("SELECT %s FROM %s WHERE TYPE = ? ORDER BY DISPLAY_ORDER, ID",
		questionsTable.columnList(""), questionsTable.name)
	if err := q.SelectContext(ctx, &questions, query, questionType); err != nil {
		return nil, err
	}

	predefined := []model.Answer{}
	query = fmt.Sprintf("SELECT %s FROM %s a JOIN %s q ON q.ID = a.QUESTION_ID WHERE q.TYPE = ? ORDER BY a.DISPLAY_ORDER, a.ID",
		answersTable.columnList("a."), answersTable.name, questionsTable.name)
	if err := q.SelectContext(ctx, &predefined, query, questionType); err != nil {
		return nil, err
	}
	byQuestion := make(map[string][]model.Answer, len(questions))
	for _, a := range predefined {
		byQuestion[a.QuestionID] = append(byQuestion[a.QuestionID], a)
	}
	for i := range questions {
		questions[i].Answers = byQuestion[questions[i].ID]
		if questions[i].Answers == nil {
			questions[i].Answers = []model.Answer{}
		}
	}
	return questions, nil
}

// Answers

func (s *sqliteService) SaveLaunchAnswers(ctx context.Context, launchID string, submissions []model.AnswerSubmission, actor string) error {
	actor = actorOrDefault(actor, "data-service")
	return saveAnswers(ctx, s, launchAnswersTable, "LAUNCH_ID", launchID, submissions, actor,
		func(id, questionID, answerID string) model.LaunchAnswer {
			return model.LaunchAnswer{
				ID: id, QuestionID: questionID, LaunchID: launchID, AnswerID: answerID,
				SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
			}
		})
}

func (s *sqliteService) SaveShieldAnswers(ctx context.Context, shieldID string, submissions []model.AnswerSubmission, actor string) error {
	actor = actorOrDefault(actor, "data-service")
	return saveAnswers(ctx, s, shieldAnswersTable, "SHIELD_ID", shieldID, submissions, actor,
		func(id, questionID, answerID string) model.ShieldAnswer {
			return model.ShieldAnswer{
				ID: id, QuestionID: questionID, ShieldID: shieldID, AnswerID: answerID,
				SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
			}
		})
}

func (s *sqliteService) SaveThreatAnswers(ctx context.Context, threatID string, submissions []model.AnswerSubmission, actor string) error {
	actor = actorOrDefault(actor, "data-service")
	return saveAnswers(ctx, s, threatAnswersTable, "THREAT_ID", threatID, submissions, actor,
		func(id, questionID, answerID string) model.ThreatAnswer {
			return model.ThreatAnswer{
				ID: id, QuestionID: questionID, ThreatID: threatID, AnswerID: answerID,
				SubmittedBy: actor, CreatedBy: actor, UpdatedBy: actor,
			}
		})
}

// saveAnswers sets the selected answers of each submitted question of the launch, shield or
// threat (scopeCol = scopeID) in a single transaction. Row IDs derive from the scope and the
// answer, so repeating a submission that already succeeded changes nothing. Questions that
// are not submitted are left unchanged.
func saveAnswers[T any](ctx context.Context, s *sqliteService, t table, scopeCol, scopeID string,
	submissions []model.AnswerSubmission, actor string, build func(id, questionID, answerID string) T) error {
	if scopeID == "" {
		return fmt.Errorf("%s: missing scope ID", t.name)
	}
	actor = actorOrDefault(actor, "data-service")
	return s.withTx(ctx, func(tx *sqlx.Tx) error {
		for _, sub := range submissions {
			if len(sub.AnswerIDs) == 0 {
				return fmt.Errorf("%w: question %s needs at least one selected answer", ErrInvalid, sub.QuestionID)
			}
			for _, answerID := range sub.AnswerIDs {
				var n int
				query := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE ID = ? AND QUESTION_ID = ?", answersTable.name)
				if err := tx.GetContext(ctx, &n, query, answerID, sub.QuestionID); err != nil {
					return err
				}
				if n == 0 {
					return fmt.Errorf("%w: %q is not an answer of question %s", ErrInvalid, answerID, sub.QuestionID)
				}
			}

			var previous []string
			query := fmt.Sprintf("SELECT ANSWER_ID FROM %s WHERE %s = ? AND QUESTION_ID = ? ORDER BY ANSWER_ID", t.name, scopeCol)
			if err := tx.SelectContext(ctx, &previous, query, scopeID, sub.QuestionID); err != nil {
				return err
			}
			added, removed := diffIDs(previous, sub.AnswerIDs)
			for _, answerID := range removed {
				query := fmt.Sprintf("DELETE FROM %s WHERE %s = ? AND QUESTION_ID = ? AND ANSWER_ID = ?", t.name, scopeCol)
				if _, err := tx.ExecContext(ctx, query, scopeID, sub.QuestionID, answerID); err != nil {
					return err
				}
			}
			for _, answerID := range added {
				if err := insertRow(ctx, tx, t, build(scopeID+"-"+answerID, sub.QuestionID, answerID)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// diffIDs returns the IDs in next that are not in previous (added) and vice versa (removed).
func diffIDs(previous, next []string) (added, removed []string) {
	was := make(map[string]bool, len(previous))
	for _, id := range previous {
		was[id] = true
	}
	is := make(map[string]bool, len(next))
	for _, id := range next {
		is[id] = true
		if !was[id] {
			added = append(added, id)
		}
	}
	for _, id := range previous {
		if !is[id] {
			removed = append(removed, id)
		}
	}
	return added, removed
}

func (s *sqliteService) RetrieveAnswersByLaunchID(ctx context.Context, launchID string) ([]model.UserAnswerDetail, error) {
	return answerDetails(ctx, s.db, launchAnswersTable, "LAUNCH_ID", launchID)
}

func (s *sqliteService) RetrieveAnswersByShieldID(ctx context.Context, shieldID string) ([]model.UserAnswerDetail, error) {
	return answerDetails(ctx, s.db, shieldAnswersTable, "SHIELD_ID", shieldID)
}

func (s *sqliteService) RetrieveAnswersByThreatID(ctx context.Context, threatID string) ([]model.UserAnswerDetail, error) {
	return answerDetails(ctx, s.db, threatAnswersTable, "THREAT_ID", threatID)
}

// answerDetails returns the selected answers of the scope in question order, then answer
// order, each with the text and weights of its predefined answer.
func answerDetails(ctx context.Context, q dbtx, t table, scopeCol, scopeID string) ([]model.UserAnswerDetail, error) {
	details := []model.UserAnswerDetail{}
	query := fmt.Sprintf(`SELECT a.ID AS ID, a.QUESTION_ID AS QUESTION_ID, a.ANSWER_ID AS ANSWER_ID,
		COALESCE(a.ANSWER_TEXT, ans.TEXT) AS ANSWER_TEXT, a.SUBMITTED_BY AS SUBMITTED_BY, a.UPDATED_AT AS UPDATED_AT,
		ans.WEIGHT_VALUE AS ANSWER_WEIGHT, qs.WEIGHT_VALUE AS QUESTION_WEIGHT, qs.WEIGHT_TYPE AS QUESTION_WEIGHT_TYPE
		FROM %s a JOIN %s ans ON ans.ID = a.ANSWER_ID JOIN %s qs ON qs.ID = a.QUESTION_ID
		WHERE a.%s = ? ORDER BY qs.DISPLAY_ORDER, ans.DISPLAY_ORDER, a.ID`,
		t.name, answersTable.name, questionsTable.name, scopeCol)
	err := q.SelectContext(ctx, &details, query, scopeID)
	return details, err
}

// Launches

func (s *sqliteService) NewLaunch(ctx context.Context, launch model.Launch) error {
	return insertRow(ctx, s.db, launchesTable, launch)
}

func (s *sqliteService) RetrieveLaunches(ctx context.Context) ([]model.Launch, error) {
	return listRows[model.Launch](ctx, s.db, launchesTable, "")
}

func (s *sqliteService) RetrieveLaunchesByAssetID(ctx context.Context, assetID string) ([]model.Launch, error) {
	return listRows[model.Launch](ctx, s.db, launchesTable, "ASSET_ID = ?", assetID)
}

func (s *sqliteService) RetrieveLaunchByID(ctx context.Context, id string) (model.Launch, error) {
	return getRow[model.Launch](ctx, s.db, launchesTable, "ID = ?", id)
}

// Shields

func (s *sqliteService) NewShield(ctx context.Context, shield model.Shield) error {
	return insertRow(ctx, s.db, shieldsTable, shield)
}

func (s *sqliteService) RetrieveShields(ctx context.Context) ([]model.Shield, error) {
	return listRows[model.Shield](ctx, s.db, shieldsTable, "")
}

func (s *sqliteService) RetrieveShieldsByAssetID(ctx context.Context, assetID string) ([]model.Shield, error) {
	return listRows[model.Shield](ctx, s.db, shieldsTable, "ASSET_ID = ?", assetID)
}

func (s *sqliteService) RetrieveShieldByID(ctx context.Context, id string) (model.Shield, error) {
	return getRow[model.Shield](ctx, s.db, shieldsTable, "ID = ?", id)
}

func (s *sqliteService) UpdateShield(ctx context.Context, shield model.Shield) error {
	return updateRow(ctx, s.db, shieldsTable, shield)
}

// Evidences

func (s *sqliteService) RetrieveLaunchEvidencesByLaunchID(ctx context.Context, launchID string) ([]model.LaunchEvidence, error) {
	return listRows[model.LaunchEvidence](ctx, s.db, launchEvidencesTable, "LAUNCH_ID = ?", launchID)
}

func (s *sqliteService) RetrieveShieldEvidencesByShieldID(ctx context.Context, shieldID string) ([]model.ShieldEvidence, error) {
	return listRows[model.ShieldEvidence](ctx, s.db, shieldEvidencesTable, "SHIELD_ID = ?", shieldID)
}

func (s *sqliteService) RetrieveThreatEvidencesByThreatID(ctx context.Context, threatID string) ([]model.ThreatEvidence, error) {
	return listRows[model.ThreatEvidence](ctx, s.db, threatEvidencesTable, "THREAT_ID = ?", threatID)
}

// Action items

func (s *sqliteService) NewActionItem(ctx context.Context, actionItem model.ActionItem) error {
	return insertRow(ctx, s.db, actionItemsTable, actionItem)
}

func (s *sqliteService) RetrieveActionItems(ctx context.Context) ([]model.ActionItem, error) {
	return listRows[model.ActionItem](ctx, s.db, actionItemsTable, "")
}

func (s *sqliteService) RetrieveActionItemsByBaselineID(ctx context.Context, baselineID string) ([]model.ActionItem, error) {
	return listRows[model.ActionItem](ctx, s.db, actionItemsTable, "BASELINE_ID = ?", baselineID)
}

func (s *sqliteService) RetrieveActionItemsByAssessmentID(ctx context.Context, assessmentID string) ([]model.ActionItem, error) {
	return listRows[model.ActionItem](ctx, s.db, actionItemsTable, "ASSESSMENT_ID = ?", assessmentID)
}

func (s *sqliteService) RetrieveActionItemByID(ctx context.Context, id string) (model.ActionItem, error) {
	return getRow[model.ActionItem](ctx, s.db, actionItemsTable, "ID = ?", id)
}

func (s *sqliteService) UpdateActionItem(ctx context.Context, actionItem model.ActionItem) error {
	return updateRow(ctx, s.db, actionItemsTable, actionItem)
}
