package claudetool

import (
	"context"
	"errors"
	"strings"

	"shelley.exe.dev/llm"
)

// GoalDoneName is the tool the agent calls when it believes the
// conversation's /goal is met.
const GoalDoneName = "goal_done"

// GoalClaimer records a goal_done claim for the server to check after the
// turn ends.
type GoalClaimer interface {
	ClaimGoal(ctx context.Context, evidence string) error
}

// GoalDoneInput is goal_done's input.
type GoalDoneInput struct {
	Evidence string `json:"evidence"`
}

const goalDoneDescription = `Call when the conversation's goal is fully met, with the evidence: what you changed, the commands you ran and their results. After this turn ends, Shelley runs the goal's verify command, then a reviewer with a fresh context checks the work. Only call it when the whole objective is met.`

const goalDoneSchema = `{
  "type": "object",
  "required": ["evidence"],
  "properties": {
    "evidence": {"type": "string", "description": "What shows the goal is met: changes, commands run and their results"}
  }
}`

// GoalDoneResult is goal_done's reply to a recorded claim.
const GoalDoneResult = "Recorded. Shelley checks it after this turn: it runs the verify command, then a reviewer with a fresh context checks the work."

// GoalDoneTool returns the goal_done tool.
func GoalDoneTool(c GoalClaimer) *llm.Tool {
	return &llm.Tool{
		Name:        GoalDoneName,
		Description: goalDoneDescription,
		InputSchema: llm.MustSchema(goalDoneSchema),
		Run: llm.RunJSON(func(ctx context.Context, in GoalDoneInput) llm.ToolOut {
			if strings.TrimSpace(in.Evidence) == "" {
				return llm.ErrorToolOut(errors.New("evidence is required"))
			}
			if err := c.ClaimGoal(ctx, in.Evidence); err != nil {
				return llm.ErrorToolOut(err)
			}
			return llm.ToolOut{LLMContent: llm.TextContent(GoalDoneResult)}
		}),
	}
}
