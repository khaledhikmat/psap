// Package answers holds the rules shared by launches, shields and threats for validating
// submitted answers and scoring them.
package answers

import (
	"fmt"
	"math"

	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service/data"
)

// Validate checks that every submission targets one of the questions, selects at least one of
// that question's predefined answers, has no duplicates, and selects several answers only
// when the question allows it. The questions must carry their answers.
func Validate(questions []model.Question, submissions []model.AnswerSubmission) error {
	byQuestion := make(map[string]model.Question, len(questions))
	for _, q := range questions {
		byQuestion[q.ID] = q
	}

	seen := make(map[string]bool, len(submissions))
	for _, s := range submissions {
		q, ok := byQuestion[s.QuestionID]
		if !ok {
			return fmt.Errorf("%w: %q is not a question of this assessment", data.ErrInvalid, s.QuestionID)
		}
		if seen[s.QuestionID] {
			return fmt.Errorf("%w: question %s is answered more than once", data.ErrInvalid, s.QuestionID)
		}
		seen[s.QuestionID] = true

		if len(s.AnswerIDs) == 0 {
			return fmt.Errorf("%w: question %s needs at least one selected answer", data.ErrInvalid, s.QuestionID)
		}
		if len(s.AnswerIDs) > 1 && !q.AllowMultipleAnswers {
			return fmt.Errorf("%w: question %s allows a single answer", data.ErrInvalid, s.QuestionID)
		}

		owned := make(map[string]bool, len(q.Answers))
		for _, a := range q.Answers {
			owned[a.ID] = true
		}
		picked := make(map[string]bool, len(s.AnswerIDs))
		for _, id := range s.AnswerIDs {
			if !owned[id] {
				return fmt.Errorf("%w: %q is not an answer of question %s", data.ErrInvalid, id, s.QuestionID)
			}
			if picked[id] {
				return fmt.Errorf("%w: answer %q is selected twice for question %s", data.ErrInvalid, id, s.QuestionID)
			}
			picked[id] = true
		}
	}
	return nil
}

// Score is the sum of answer weight x question weight over the selected answers of weighted
// (coefficient) questions. Context and flag questions carry no weight.
func Score(details []model.UserAnswerDetail) float64 {
	total := 0.0
	for _, d := range details {
		if d.QuestionWeightType == model.CoefficientWeightType {
			total += d.AnswerWeight * d.QuestionWeight
		}
	}
	// Weights have at most two decimals, so rounding removes only floating point noise.
	return math.Round(total*10000) / 10000
}

// Points is a score in hundredths, compared to tier ranges without rounding up (3.995 is 399
// points, so it is not Tier 1's 400).
func Points(score float64) int {
	return int(math.Floor(score*100 + 1e-6))
}

// Answered counts the questions that have at least one selected answer.
func Answered(details []model.UserAnswerDetail) int {
	questions := make(map[string]bool, len(details))
	for _, d := range details {
		questions[d.QuestionID] = true
	}
	return len(questions)
}
