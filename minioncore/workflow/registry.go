package workflow

type NodeFactory func() Node

type Registry struct {
	nodes map[string]NodeFactory
}

func NewRegistry() *Registry {
	return &Registry{
		nodes: map[string]NodeFactory{},
	}
}

func (r *Registry) Register(name string, factory NodeFactory) {
	r.nodes[name] = factory
}

func (r *Registry) Create(name string) (Node, bool) {
	f, ok := r.nodes[name]
	if !ok {
		return nil, false
	}
	return f(), true
}
