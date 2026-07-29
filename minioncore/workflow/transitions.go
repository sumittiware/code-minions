package workflow

type Transition struct {
	Next      string
	OnSuccess string
	OnFailure string
}
