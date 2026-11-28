package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/khaledhikmat/psap/model"
)

var questionTypes = []model.QuestionType{model.LaunchQuestionType, model.ShieldQuestionType, model.ThreatQuestionType}

// listQuestions returns the questions of the type named by the optional `type` query
// parameter (all questions when omitted), each with its predefined answers.
func (c *Controller) listQuestions(ctx *gin.Context) {
	types := questionTypes
	if requested := ctx.Query("type"); requested != "" {
		types = nil
		for _, t := range questionTypes {
			if string(t) == requested {
				types = []model.QuestionType{t}
			}
		}
		if types == nil {
			newError(ctx, http.StatusBadRequest, fmt.Errorf("unknown question type %q", requested))
			return
		}
	}

	result := []model.Question{}
	for _, t := range types {
		questions, err := c.DataSvc.RetrieveQuestionsByType(ctx, t)
		if err != nil {
			newError(ctx, http.StatusInternalServerError, err)
			return
		}
		result = append(result, questions...)
	}
	ctx.JSON(http.StatusOK, result)
}
