package answers

import (
	"errors"
	"testing"

	"github.com/khaledhikmat/psap/model"
	"github.com/khaledhikmat/psap/service/data"
)

func TestPoints(t *testing.T) {
	for score, want := range map[float64]int{5.00: 500, 4.1: 410, 3.995: 399, 3.9: 390, 2.05: 205, 1.0: 100, 0: 0} {
		if got := Points(score); got != want {
			t.Errorf("Points(%v) = %d, want %d", score, got, want)
		}
	}
}

func TestScoreCountsOnlyWeightedQuestions(t *testing.T) {
	details := []model.UserAnswerDetail{
		{QuestionID: "a", AnswerWeight: 3, QuestionWeight: 0.20, QuestionWeightType: model.CoefficientWeightType},
		{QuestionID: "b", AnswerWeight: 4, QuestionWeight: 0.25, QuestionWeightType: model.CoefficientWeightType},
		{QuestionID: "c", AnswerWeight: 5, QuestionWeight: 0, QuestionWeightType: model.ContextWeightType},
		{QuestionID: "d", AnswerWeight: 5, QuestionWeight: 0.5, QuestionWeightType: model.FlagWeightType},
	}
	if got := Score(details); got != 1.6 {
		t.Errorf("Score = %v, want 1.6", got)
	}
	if got := Answered(details); got != 4 {
		t.Errorf("Answered = %d, want 4", got)
	}
}

func TestValidate(t *testing.T) {
	questions := []model.Question{
		{ID: "single", Answers: []model.Answer{{ID: "s1", QuestionID: "single"}, {ID: "s2", QuestionID: "single"}}},
		{ID: "multi", AllowMultipleAnswers: true, Answers: []model.Answer{{ID: "m1", QuestionID: "multi"}, {ID: "m2", QuestionID: "multi"}}},
	}
	valid := []model.AnswerSubmission{{QuestionID: "single", AnswerIDs: []string{"s1"}}, {QuestionID: "multi", AnswerIDs: []string{"m1", "m2"}}}
	if err := Validate(questions, valid); err != nil {
		t.Fatalf("valid submission: %v", err)
	}
	for name, submissions := range map[string][]model.AnswerSubmission{
		"unknown question": {{QuestionID: "x", AnswerIDs: []string{"s1"}}},
		"no answer":        {{QuestionID: "single"}},
		"foreign answer":   {{QuestionID: "single", AnswerIDs: []string{"m1"}}},
		"two for single":   {{QuestionID: "single", AnswerIDs: []string{"s1", "s2"}}},
		"same twice":       {{QuestionID: "multi", AnswerIDs: []string{"m1", "m1"}}},
		"question twice":   {{QuestionID: "single", AnswerIDs: []string{"s1"}}, {QuestionID: "single", AnswerIDs: []string{"s2"}}},
	} {
		if err := Validate(questions, submissions); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("%s: err = %v, want data.ErrInvalid", name, err)
		}
	}
}
