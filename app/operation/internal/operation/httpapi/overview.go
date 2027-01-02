package httpapi

import (
	"net/http"

	"strata/app/operation/internal/operation/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/i18n"
)

type overviewItem struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Value string `json:"value"`
	Unit  string `json:"unit"`
}

type overviewData struct {
	ContractCount  int64          `json:"contract_count"`
	ContractAmount string         `json:"contract_amount"`
	ReceivedAmount string         `json:"received_amount"`
	ProjectCount   int64          `json:"project_count"`
	ProjectBudget  string         `json:"project_budget"`
	ProjectCost    string         `json:"project_cost"`
	TargetCount    int            `json:"target_count"`
	Items          []overviewItem `json:"items"`
}

type summaryData struct {
	ContractTotal      string           `json:"contract_total"`
	ReceivedTotal      string           `json:"received_total"`
	UnreceivedTotal    string           `json:"unreceived_total"`
	ProjectBudgetTotal string           `json:"project_budget_total"`
	ProjectCostTotal   string           `json:"project_cost_total"`
	ContractByStatus   map[string]int64 `json:"contract_by_status"`
	ProjectByStatus    map[string]int64 `json:"project_by_status"`
}

func overviewPage() dbx.PageReq {
	return dbx.PageReq{Page: 1, PageSize: 1000}.Normalize()
}

// overview 经营首页总览：合同、项目、目标口径汇总。 | overview Management homepage overview: summary of contracts, projects, and target calibers.
func (h *Server) overview(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	page := overviewPage()
	contracts, contractTotal, err := h.svc.ListContracts(r.Context(), id, repo.ContractFilter{Page: page})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	projects, projectTotal, err := h.svc.ListProjects(r.Context(), id, repo.ProjectFilter{Page: page})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	targets, err := h.svc.ListTargets(r.Context(), id, 0, "")
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var contractAmount, receivedAmount, projectBudget, projectCost decimals.Amount
	for _, c := range contracts {
		contractAmount = contractAmount.Add(c.Amount)
		receivedAmount = receivedAmount.Add(c.ReceivedAmount)
	}
	for _, p := range projects {
		projectBudget = projectBudget.Add(p.BudgetAmount)
		projectCost = projectCost.Add(p.ActualCost)
	}
	loc := i18n.FromRequest(r)
	data := overviewData{
		ContractCount:  contractTotal,
		ContractAmount: contractAmount.StringFixed(2),
		ReceivedAmount: receivedAmount.StringFixed(2),
		ProjectCount:   projectTotal,
		ProjectBudget:  projectBudget.StringFixed(2),
		ProjectCost:    projectCost.StringFixed(2),
		TargetCount:    len(targets),
		Items: []overviewItem{
			{Key: "contract_amount", Name: i18n.T(loc, "total contract amount"), Value: contractAmount.StringFixed(2), Unit: "CNY"},
			{Key: "received_amount", Name: i18n.T(loc, "received amount"), Value: receivedAmount.StringFixed(2), Unit: "CNY"},
			{Key: "project_budget", Name: i18n.T(loc, "project budget"), Value: projectBudget.StringFixed(2), Unit: "CNY"},
			{Key: "project_cost", Name: i18n.T(loc, "actual project cost"), Value: projectCost.StringFixed(2), Unit: "CNY"},
		},
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: data})
}

// summary 经营状态汇总：按状态分组的合同与项目数量及金额合计。 | summary Operational status summary: Number and total amount of contracts and projects grouped by status.
func (h *Server) summary(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	page := overviewPage()
	contracts, _, err := h.svc.ListContracts(r.Context(), id, repo.ContractFilter{Page: page})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	projects, _, err := h.svc.ListProjects(r.Context(), id, repo.ProjectFilter{Page: page})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var contractTotal, receivedTotal, projectBudget, projectCost decimals.Amount
	contractByStatus := make(map[string]int64)
	projectByStatus := make(map[string]int64)
	for _, c := range contracts {
		contractTotal = contractTotal.Add(c.Amount)
		receivedTotal = receivedTotal.Add(c.ReceivedAmount)
		contractByStatus[c.Status]++
	}
	for _, p := range projects {
		projectBudget = projectBudget.Add(p.BudgetAmount)
		projectCost = projectCost.Add(p.ActualCost)
		projectByStatus[p.Status]++
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: summaryData{
		ContractTotal:      contractTotal.StringFixed(2),
		ReceivedTotal:      receivedTotal.StringFixed(2),
		UnreceivedTotal:    contractTotal.Sub(receivedTotal).StringFixed(2),
		ProjectBudgetTotal: projectBudget.StringFixed(2),
		ProjectCostTotal:   projectCost.StringFixed(2),
		ContractByStatus:   contractByStatus,
		ProjectByStatus:    projectByStatus,
	}})
}
