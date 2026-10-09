package api

func (n Node) Prop(key, fallback string) string {
	if value := n.Properties[key]; value != "" {
		return value
	}
	return fallback
}

func (t *Topology) FindFirst(nodeType string) *Node {
	for i := range t.Nodes {
		if string(t.Nodes[i].Type) == nodeType {
			return &t.Nodes[i]
		}
	}
	return nil
}
