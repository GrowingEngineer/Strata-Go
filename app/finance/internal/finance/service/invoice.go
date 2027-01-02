package service

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
)

// InvoiceListFilter 是发票列表筛选条件。 | InvoiceListFilter is the filter condition for the invoice list.
type InvoiceListFilter struct {
	VerifyStatus string
	InvoiceNo    string
	StartTime    *time.Time
	EndTime      *time.Time
	Page         dbx.PageReq
}

// CreateInvoiceInput 是发票登记入参。 | CreateInvoiceInput is the invoice registration parameter.
type CreateInvoiceInput struct {
	InvoiceType string          `json:"invoice_type"`
	InvoiceCode string          `json:"invoice_code"`
	InvoiceNo   string          `json:"invoice_no"`
	Amount      decimals.Amount `json:"amount"`
	TaxAmount   decimals.Amount `json:"tax_amount"`
	IssueDate   string          `json:"issue_date"`
	SellerName  string          `json:"seller_name"`
	FileID      *int64          `json:"file_id"`
	OrgID       int64           `json:"org_id"`
}

// VerifyInvoiceInput 是发票验真入参，VerifyStatus 缺省为 PASSED。 | VerifyInvoiceInput is the input for invoice verification, VerifyStatus defaults to PASSED.
type VerifyInvoiceInput struct {
	VerifyStatus string `json:"verify_status"`
}

// CreateInvoice 登记发票，同租户内发票号唯一（冲突返回 40901）。 | CreateInvoice registers invoice, invoice number unique within the same tenant (conflict returns 40901).
func (s *Service) CreateInvoice(ctx context.Context, id *Identity, in CreateInvoiceInput) (*model.Invoice, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	invoiceNo := strings.TrimSpace(in.InvoiceNo)
	if invoiceNo == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invoice number cannot be empty")
	}
	amount := model.NormalizeAmount(in.Amount)
	if amount.IsZero() || amount.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invoice amount must be greater than 0")
	}
	tax := model.NormalizeAmount(in.TaxAmount)
	if tax.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invoice tax amount cannot be negative")
	}
	issue, err := parseIssueDate(in.IssueDate)
	if err != nil {
		return nil, err
	}
	if in.FileID != nil && *in.FileID > 0 {
		if err := s.fl.ensureFile(ctx, id.Token, *in.FileID); err != nil {
			return nil, err
		}
	}
	existing, _, err := s.repo.ListInvoices(ctx, id.TenantID, repo.InvoiceFilter{
		InvoiceNo: invoiceNo,
		Page:      dbx.PageReq{Page: 1, PageSize: 20},
	})
	if err != nil {
		return nil, err
	}
	for _, item := range existing {
		if strings.TrimSpace(item.InvoiceNo) == invoiceNo {
			return nil, errcode.Newf(errcode.CodeConflict, "invoice number already exists: %s", invoiceNo)
		}
	}
	orgID := in.OrgID
	if orgID <= 0 {
		orgID = id.OrgID
	}
	invoice := &model.Invoice{
		TenantID:     id.TenantID,
		OrgID:        orgID,
		InvoiceType:  strings.ToUpper(strings.TrimSpace(in.InvoiceType)),
		InvoiceCode:  strings.TrimSpace(in.InvoiceCode),
		InvoiceNo:    invoiceNo,
		Amount:       amount,
		TaxAmount:    tax,
		IssueDate:    issue,
		SellerName:   strings.TrimSpace(in.SellerName),
		FileID:       in.FileID,
		VerifyStatus: model.InvoiceUnverified,
	}
	if invoice.InvoiceType == "" {
		invoice.InvoiceType = "VAT_SPECIAL"
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		return s.repo.CreateInvoice(ctx, invoice)
	}); err != nil {
		return nil, err
	}
	return s.repo.GetInvoice(ctx, id.TenantID, invoice.ID)
}

// ListInvoices 分页查询发票。 | ListInvoices Paginated query of invoices.
func (s *Service) ListInvoices(ctx context.Context, id *Identity, f InvoiceListFilter) (dbx.PageResp[model.Invoice], error) {
	if err := requireTenant(id); err != nil {
		return dbx.PageResp[model.Invoice]{}, err
	}
	list, total, err := s.repo.ListInvoices(ctx, id.TenantID, repo.InvoiceFilter{
		VerifyStatus: strings.ToUpper(strings.TrimSpace(f.VerifyStatus)),
		InvoiceNo:    strings.TrimSpace(f.InvoiceNo),
		StartTime:    f.StartTime,
		EndTime:      f.EndTime,
		Page:         f.Page,
		Scope:        id.Scope,
	})
	if err != nil {
		return dbx.PageResp[model.Invoice]{}, err
	}
	return dbx.NewPageResp(list, total, f.Page), nil
}

// VerifyInvoice 发票验真，仅 UNVERIFIED 可置为 PASSED/FAILED。 | VerifyInvoice invoice verification, only UNVERIFIED can be set to PASSED/FAILED.
func (s *Service) VerifyInvoice(ctx context.Context, id *Identity, invoiceID int64, in VerifyInvoiceInput) (*model.Invoice, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetInvoice(ctx, id.TenantID, invoiceID)
	if err != nil {
		return nil, err
	}
	status := strings.ToUpper(strings.TrimSpace(in.VerifyStatus))
	if status == "" {
		status = model.InvoicePassed
	}
	if status != model.InvoicePassed && status != model.InvoiceFailed {
		return nil, errcode.New(errcode.CodeInvalidArgument, "verification result can only be PASSED or FAILED")
	}
	if current.VerifyStatus == status {
		return current, nil
	}
	ok, err := s.repo.UpdateInvoiceVerify(ctx, id.TenantID, invoiceID, status)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "invoice status has changed; please refresh and retry")
	}
	return s.repo.GetInvoice(ctx, id.TenantID, invoiceID)
}

// parseIssueDate 解析开票日期，支持 2006-01-02 与 RFC3339，缺省为当天。 | parseIssueDate parses the invoice date, supports 2006-01-02 and RFC3339, default is the current day.
func parseIssueDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		now := time.Now()
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local), nil
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if ts, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return ts, nil
		}
	}
	return time.Time{}, errcode.Newf(errcode.CodeInvalidArgument, "invoice date must be in 2006-01-02 or RFC3339 format: %s", raw)
}
