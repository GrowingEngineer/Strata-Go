package httpapi

import (
	"testing"

	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/i18n"
)

func TestLocalizeNodeName(t *testing.T) {
	cases := []struct {
		locale i18n.Locale
		in     string
		want   string
	}{
		{i18n.LocaleEN, "审批", "Approve"},
		{i18n.LocaleEN, "财务总监", "Finance Director"},
		{i18n.LocaleEN, "AI 风险检查", "AI Risk Check"},
		{i18n.LocaleEN, "Approve", "Approve"},
		{i18n.LocaleEN, "自定义审批", "自定义审批"},
		{i18n.LocaleZH, "Approve", "审批"},
		{i18n.LocaleZH, "AI Risk Check", "AI 风险检查"},
		{i18n.LocaleZH, "审批", "审批"},
		{i18n.LocaleZH, "", ""},
	}
	for _, c := range cases {
		if got := localizeNodeName(c.locale, c.in); got != c.want {
			t.Errorf("localizeNodeName(%v, %q)=%q want %q", c.locale, c.in, got, c.want)
		}
	}
}

func TestLocalizeResponses(t *testing.T) {
	detail := &service.InstanceDetail{
		CurrentNode: &model.ProcessNode{NodeKey: "n1", NodeName: "普通审批"},
		Tasks:       []model.ProcessTask{{NodeName: "审批"}},
		Records:     []model.ProcessRecord{{NodeName: "部门经理"}},
		AITasks:     []model.AITask{{NodeName: "AI 摘要"}},
	}
	localizeInstanceDetail(i18n.LocaleEN, detail)
	if detail.CurrentNode.NodeName != "Normal Approval" ||
		detail.Tasks[0].NodeName != "Approve" ||
		detail.Records[0].NodeName != "Department Manager" ||
		detail.AITasks[0].NodeName != "AI Summary" {
		t.Errorf("unexpected localized detail: %+v", detail)
	}
	def := &service.DefDetail{Nodes: []model.ProcessNode{{NodeName: "开始"}, {NodeName: "结束"}}}
	localizeDefDetail(i18n.LocaleEN, def)
	if def.Nodes[0].NodeName != "Start" || def.Nodes[1].NodeName != "End" {
		t.Errorf("unexpected localized def: %+v", def.Nodes)
	}
	// 中文模式保持不变。 | Chinese mode keeps Chinese labels.
	def2 := &service.DefDetail{Nodes: []model.ProcessNode{{NodeName: "开始"}}}
	localizeDefDetail(i18n.LocaleZH, def2)
	if def2.Nodes[0].NodeName != "开始" {
		t.Errorf("zh def changed: %+v", def2.Nodes)
	}
}
