package workflow

type NodeConfig struct {
	ID        string `json:"id"`
	Next      string `json:"next,omitempty"`
	OnSuccess string `json:"on_success,omitempty"`
	OnFailure string `json:"on_failure,omitempty"`
}

type WorkflowConfig struct {
	Name  string       `json:"name"`
	Start string       `json:"start"`
	Nodes []NodeConfig `json:"nodes"`
}
