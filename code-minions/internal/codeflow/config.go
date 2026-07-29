package codeflow

import "github.com/sumittiware/minioncore/workflow"

// LoadDefaultConfig loads the default workflow configuration for code-minions.
func LoadDefaultConfig() (*workflow.WorkflowConfig, error) {
	return workflow.LoadWorkflow("configs/code-minion.json")
}
