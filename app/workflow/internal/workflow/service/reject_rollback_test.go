package service

import (
	"testing"

	"strata/app/workflow/internal/workflow/model"
)

// newTestFlowGraph 构造测试用流程图：nodes 为节点 key 与类型，edges 为 source->target。 | newTestFlowGraph builds a test flow graph: nodes are key and type, edges are source->target.
func newTestFlowGraph(nodes []model.ProcessNode, edges [][2]string) *flowGraph {
	g := &flowGraph{
		byKey:    make(map[string]*model.ProcessNode, len(nodes)),
		outEdges: make(map[string][]model.ProcessEdge, len(nodes)),
	}
	for i := range nodes {
		g.nodes = append(g.nodes, nodes[i])
	}
	for i := range g.nodes {
		node := &g.nodes[i]
		g.byKey[node.NodeKey] = node
	}
	for i, edge := range edges {
		g.outEdges[edge[0]] = append(g.outEdges[edge[0]], model.ProcessEdge{
			ID: int64(i + 1), SourceKey: edge[0], TargetKey: edge[1], Priority: i + 1,
		})
	}
	return g
}

func TestPreviousApprovalKeyWalksPastAINode(t *testing.T) {
	g := newTestFlowGraph([]model.ProcessNode{
		{NodeKey: "start", NodeType: model.NodeTypeStart},
		{NodeKey: "mgr", NodeType: model.NodeTypeApproval},
		{NodeKey: "ai_risk_node", NodeType: model.NodeTypeAI},
		{NodeKey: "fin_dir", NodeType: model.NodeTypeApproval},
		{NodeKey: "end", NodeType: model.NodeTypeEnd},
	}, [][2]string{
		{"start", "mgr"},
		{"mgr", "ai_risk_node"},
		{"ai_risk_node", "fin_dir"},
		{"fin_dir", "end"},
	})
	if got := g.previousApprovalKey("fin_dir"); got != "mgr" {
		t.Fatalf("previousApprovalKey(fin_dir) = %q, want mgr", got)
	}
	if got := g.previousApprovalKey("mgr"); got != "" {
		t.Fatalf("previousApprovalKey(mgr) = %q, want empty", got)
	}
}

func TestPreviousApprovalKeyDirectPredecessor(t *testing.T) {
	g := newTestFlowGraph([]model.ProcessNode{
		{NodeKey: "start", NodeType: model.NodeTypeStart},
		{NodeKey: "a", NodeType: model.NodeTypeApproval},
		{NodeKey: "b", NodeType: model.NodeTypeApproval},
		{NodeKey: "end", NodeType: model.NodeTypeEnd},
	}, [][2]string{
		{"start", "a"},
		{"a", "b"},
		{"b", "end"},
	})
	if got := g.previousApprovalKey("b"); got != "a" {
		t.Fatalf("previousApprovalKey(b) = %q, want a", got)
	}
}

func TestPreviousApprovalKeyNearestApproval(t *testing.T) {
	g := newTestFlowGraph([]model.ProcessNode{
		{NodeKey: "start", NodeType: model.NodeTypeStart},
		{NodeKey: "a", NodeType: model.NodeTypeApproval},
		{NodeKey: "cond", NodeType: model.NodeTypeCondition},
		{NodeKey: "b", NodeType: model.NodeTypeApproval},
		{NodeKey: "c", NodeType: model.NodeTypeApproval},
		{NodeKey: "end", NodeType: model.NodeTypeEnd},
	}, [][2]string{
		{"start", "a"},
		{"a", "cond"},
		{"cond", "b"},
		{"b", "c"},
		{"c", "end"},
	})
	if got := g.previousApprovalKey("c"); got != "b" {
		t.Fatalf("previousApprovalKey(c) = %q, want b", got)
	}
}
