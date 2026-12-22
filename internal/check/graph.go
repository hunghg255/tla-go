package check

import "github.com/hunghg255/tla-go/internal/interp"

// Graph is the part of the state graph a finished check explored.
type Graph struct {
	States []*interp.State
	Depth  []int
	Edges  []GraphEdge
}

// GraphEdge is a step between two states, by their indexes.
type GraphEdge struct {
	From, To int
	Label    string
}

// Graph returns the explored state graph.
func (c *Checker) Graph() *Graph {
	g := &Graph{States: c.states}
	for i := range c.states {
		g.Depth = append(g.Depth, int(c.depth[i]))
		for _, e := range c.edges[i] {
			g.Edges = append(g.Edges, GraphEdge{From: i, To: int(e.to), Label: e.label})
		}
	}
	return g
}
