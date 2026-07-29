package tools

type Policy struct {
	nodeCaps map[string]map[Capability]bool
}

func NewPolicy() *Policy {
	return &Policy{
		nodeCaps: map[string]map[Capability]bool{},
	}
}

func (p *Policy) Allow(node string, cap Capability) {
	if p.nodeCaps[node] == nil {
		p.nodeCaps[node] = map[Capability]bool{}
	}
	p.nodeCaps[node][cap] = true
}

func (p *Policy) Can(node string, cap Capability) bool {
	return p.nodeCaps[node][cap]
}
