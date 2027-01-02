package httpapi

import (
	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/i18n"
)

// nodeNameZhToEn 是流程节点名中文到英文的翻译映射。 | nodeNameZhToEn is the Chinese-to-English translation map for workflow node names.
// 种子流程与中文界面创建的节点名以中文落库，英文界面按此表翻译；英文界面创建的英文节点名由反向映射回译中文。 | Node names from seeded processes or created in the Chinese UI are stored in Chinese and translated by this map in the English UI; English node names created in the English UI are translated back to Chinese by the reverse map.
// 未收录的自定义节点名无法翻译，按原文展示。 | Custom node names not covered here cannot be translated and are displayed as-is.
var nodeNameZhToEn = map[string]string{
	"开始":      "Start",
	"结束":      "End",
	"发起":      "Initiate",
	"主管":      "Manager",
	"一级主管":    "First-Level Manager",
	"二级主管":    "Second-Level Manager",
	"主管审批":    "Manager Approval",
	"直属主管审批":  "Direct Manager Approval",
	"部门经理":    "Department Manager",
	"部门审批":    "Department Approval",
	"财务审批":    "Finance Approval",
	"财务总监":    "Finance Director",
	"财务复核":    "Finance Review",
	"总经理审批":   "General Manager Approval",
	"总监审批":    "Director Approval",
	"人事审批":    "HR Approval",
	"合同审批":    "Contract Approval",
	"抄送财务":    "CC to Finance",
	"审批":      "Approve",
	"普通审批":    "Normal Approval",
	"AI 风险检查": "AI Risk Check",
	"AI 摘要":   "AI Summary",
	"AI 智能体":  "AI Agent",
}

// nodeNameEnToZh 是英文节点名到中文译文的映射，由 nodeNameZhToEn 反转构建。 | nodeNameEnToZh is the English-to-Chinese node name map built by reversing nodeNameZhToEn.
var nodeNameEnToZh = func() map[string]string {
	out := make(map[string]string, len(nodeNameZhToEn))
	for zh, en := range nodeNameZhToEn {
		out[en] = zh
	}
	return out
}()

// localizeNodeName 按请求语言翻译流程节点名，无法翻译时保持原文。 | localizeNodeName translates a workflow node name for the requested locale and keeps the original text when no translation is available.
func localizeNodeName(locale i18n.Locale, name string) string {
	if name == "" {
		return name
	}
	if locale == i18n.LocaleEN {
		if en, ok := nodeNameZhToEn[name]; ok {
			return en
		}
		return name
	}
	if zh, ok := nodeNameEnToZh[name]; ok {
		return zh
	}
	return name
}

// localizeTasks 就地翻译任务列表中的节点名。 | localizeTasks translates node names in a task list in place.
func localizeTasks(locale i18n.Locale, tasks []model.ProcessTask) {
	for i := range tasks {
		tasks[i].NodeName = localizeNodeName(locale, tasks[i].NodeName)
	}
}

// localizeInstanceDetail 就地翻译流程实例详情中的节点名。 | localizeInstanceDetail translates node names in the process instance detail in place.
func localizeInstanceDetail(locale i18n.Locale, detail *service.InstanceDetail) {
	if detail == nil {
		return
	}
	if detail.CurrentNode != nil {
		detail.CurrentNode.NodeName = localizeNodeName(locale, detail.CurrentNode.NodeName)
	}
	localizeTasks(locale, detail.Tasks)
	for i := range detail.Records {
		detail.Records[i].NodeName = localizeNodeName(locale, detail.Records[i].NodeName)
	}
	for i := range detail.AITasks {
		detail.AITasks[i].NodeName = localizeNodeName(locale, detail.AITasks[i].NodeName)
	}
}

// localizeDefDetail 就地翻译流程定义详情中的节点名。 | localizeDefDetail translates node names in the process definition detail in place.
func localizeDefDetail(locale i18n.Locale, detail *service.DefDetail) {
	if detail == nil {
		return
	}
	for i := range detail.Nodes {
		detail.Nodes[i].NodeName = localizeNodeName(locale, detail.Nodes[i].NodeName)
	}
}
