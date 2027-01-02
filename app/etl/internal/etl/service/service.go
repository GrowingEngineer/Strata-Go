// Package service 是 ETL 服务的用例层：任务定义维护、增量抽取、幂等落库、 | Package service is the use case layer of the ETL service: task definition maintenance, incremental extraction, idempotent database writing,
// 预聚合重算与定时调度。 | Pre-aggregation recalculation and scheduled execution.
//
// 抽取口径： | Extraction rules:
//   - 只对业务库执行 SELECT，绝不写入 MySQL； | - Perform SELECT only on business databases and never write to MySQL;
//   - 增量水位保存在 ClickHouse bi.etl_watermark，按源表主键 id 单调前进； | - Incremental water levels are stored in ClickHouse bi.etl_watermark, progressing monotonically according to the source table's primary key id;
//   - 明细写入 bi.bi_detail，按 src_table + src_id 幂等，重复跑不重复入库； | - Details are written into bi.bi_detail; idempotent by src_table + src_id, running repeatedly does not duplicate data entry;
//   - 每轮写 bi.etl_run_log，并重算 bi.bi_agg 的 DAY 与 MONTH（SUM）聚合。 | - Each round writes to bi.etl_run_log and recalculates DAY and MONTH (SUM) aggregation in bi.bi_agg.
package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"strata/app/etl/internal/etl/model"
	"strata/app/etl/internal/etl/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// 默认参数。 | Default parameters.
const (
	// DefaultTokenIssuer 是令牌签发方默认值。 | DefaultTokenIssuer is the default value for the token issuer.
	DefaultTokenIssuer = "strata"
	// DefaultJobTimeout 是单个任务单轮抽取的超时时间。 | DefaultJobTimeout is the timeout time for a single task to pull in a single round.
	DefaultJobTimeout = 2 * time.Minute
	// maxPageSize 是运行记录分页上限。 | maxPageSize is the maximum limit for pagination of operation records.
	maxPageSize = 200
)

// Options 是 ETL 服务的装配参数。 | Options are the assembly parameters for the ETL service.
type Options struct {
	// TokenSecret 是 JWT 校验密钥，为空时不启用鉴权（仅用于本地探活）。 | TokenSecret is the JWT verification key. If it is empty, authentication is not enabled (used only for local health checks).
	TokenSecret string
	// TokenIssuer 是 JWT 签发方。 | TokenIssuer is the JWT issuer.
	TokenIssuer string
	// Interval 是定时调度间隔，0 表示不启用定时。 | Interval is the scheduled interval, 0 means the schedule is disabled.
	Interval time.Duration
	// JobTimeout 是单任务超时。 | JobTimeout is a single-task timeout.
	JobTimeout time.Duration
	// BootstrapTenantID 是启动时补写内置任务定义的租户。 | BootstrapTenantID is the tenant that supplements the built-in task definitions at startup.
	BootstrapTenantID int64
	// Logger 是日志器。 | Logger is the logger.
	Logger *slog.Logger
}

// Identity 是一次请求的调用者身份。 | Identity is the caller identity of a request.
type Identity struct {
	TenantID int64
	UserID   int64
	OrgID    int64
	Token    string
}

// Service 是 ETL 服务的核心用例层。 | Service is the core use case layer of ETL services.
type Service struct {
	meta *repo.MySQL
	ch   *repo.ClickHouse
	auth *authx.Authenticator
	opts Options

	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// New 装配 ETL 服务。 | New assembly ETL service.
func New(meta *repo.MySQL, ch *repo.ClickHouse, opts Options) (*Service, error) {
	if meta == nil {
		return nil, errcode.New(errcode.CodeInternal, "etl: missing MySQL repository implementation")
	}
	if ch == nil {
		return nil, errcode.New(errcode.CodeInternal, "etl: missing ClickHouse connection")
	}
	if opts.TokenIssuer == "" {
		opts.TokenIssuer = DefaultTokenIssuer
	}
	if opts.JobTimeout <= 0 {
		opts.JobTimeout = DefaultJobTimeout
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	var auth *authx.Authenticator
	if strings.TrimSpace(opts.TokenSecret) != "" {
		built, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer)
		if err != nil {
			return nil, errcode.New(errcode.CodeInternal, "etl: failed to initialize authenticator")
		}
		auth = built
	}
	return &Service{meta: meta, ch: ch, auth: auth, opts: opts, stopCh: make(chan struct{})}, nil
}

// Authenticator 返回鉴权器（供 HTTP 中间件使用）。 | Authenticator returns the authenticator (used by HTTP middleware).
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// CurrentIdentity 从令牌解析调用者身份。 | CurrentIdentity parses the caller identity from the token.
func (s *Service) CurrentIdentity(ctx context.Context, token string, claims *authx.Claims) (*Identity, error) {
	_ = ctx
	if claims == nil || claims.UserID <= 0 || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	return &Identity{
		TenantID: claims.CompanyID,
		UserID:   claims.UserID,
		OrgID:    claims.OrgID,
		Token:    token,
	}, nil
}

// Bootstrap 幂等补写内置任务定义（4 个固定任务）。 | Bootstrap idempotent completion built-in task definitions (4 fixed tasks).
func (s *Service) Bootstrap(ctx context.Context) error {
	tenantID := s.opts.BootstrapTenantID
	if tenantID <= 0 {
		return nil
	}
	if err := s.meta.EnsureBuiltinJobs(ctx, tenantID, idgen.NextID); err != nil {
		return err
	}
	s.opts.Logger.Info("etl: 内置任务定义就绪", "tenant_id", tenantID)
	return nil
}

// CreateJob 新建抽取任务。 | CreateJob Create a new extraction task.
func (s *Service) CreateJob(ctx context.Context, id *Identity, in model.JobInput) (*model.Job, error) {
	if err := in.Validate(); err != nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, err.Error())
	}
	dup, err := s.meta.CountByCode(ctx, id.TenantID, in.JobCode, 0)
	if err != nil {
		return nil, errcode.From(err)
	}
	if dup > 0 {
		return nil, errcode.Newf(errcode.CodeConflict, "job_code already exists: %v", in.JobCode)
	}
	newID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to generate task primary key")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	job := &model.Job{
		ID: newID, TenantID: id.TenantID, JobCode: in.JobCode, Name: in.Name,
		SourceTable: in.SourceTable, IDColumn: in.IDColumn, ValueColumn: in.ValueColumn,
		DateColumn: in.DateColumn, OrgColumn: in.OrgColumn, StatusColumn: in.StatusColumn,
		StatusValue: in.StatusValue, DeletedColumn: in.DeletedColumn, DimColumn: in.DimColumn,
		MetricColumn: in.MetricColumn, MetricCode: in.MetricCode, Domain: in.Domain,
		BatchSize: in.BatchSize, Enabled: enabled,
	}
	if err := s.meta.CreateJob(ctx, job); err != nil {
		return nil, errcode.From(err)
	}
	stored, err := s.meta.GetJob(ctx, id.TenantID, job.ID)
	if err != nil {
		return nil, errcode.From(err)
	}
	return stored, nil
}

// UpdateJob 修改抽取任务（job_code 不可改）。 | UpdateJob modifies an extraction task (job_code cannot be changed).
func (s *Service) UpdateJob(ctx context.Context, id *Identity, jobID int64, in model.JobInput) (*model.Job, error) {
	current, err := s.meta.GetJob(ctx, id.TenantID, jobID)
	if err != nil {
		return nil, errcode.From(err)
	}
	if err := in.Validate(); err != nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, err.Error())
	}
	if in.JobCode != "" && in.JobCode != current.JobCode {
		return nil, errcode.New(errcode.CodeInvalidArgument, "job_code cannot be modified")
	}
	enabled := current.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	current.Name = in.Name
	current.SourceTable = in.SourceTable
	current.IDColumn = in.IDColumn
	current.ValueColumn = in.ValueColumn
	current.DateColumn = in.DateColumn
	current.OrgColumn = in.OrgColumn
	current.StatusColumn = in.StatusColumn
	current.StatusValue = in.StatusValue
	current.DeletedColumn = in.DeletedColumn
	current.DimColumn = in.DimColumn
	current.MetricColumn = in.MetricColumn
	current.MetricCode = in.MetricCode
	current.Domain = in.Domain
	current.BatchSize = in.BatchSize
	current.Enabled = enabled
	if err := s.meta.UpdateJob(ctx, current); err != nil {
		return nil, errcode.From(err)
	}
	return s.meta.GetJob(ctx, id.TenantID, jobID)
}

// GetJob 读取单个任务。 | GetJob reads a single task.
func (s *Service) GetJob(ctx context.Context, id *Identity, jobID int64) (*model.Job, error) {
	job, err := s.meta.GetJob(ctx, id.TenantID, jobID)
	if err != nil {
		return nil, errcode.From(err)
	}
	return job, nil
}

// ListJobs 分页查询任务定义。 | ListJobs paginates the query of job definitions.
func (s *Service) ListJobs(ctx context.Context, id *Identity, keyword string, enabled *bool, page, size int) (*dbx.PageResp[model.Job], error) {
	req := dbx.PageReq{Page: page, PageSize: size}.Normalize()
	list, total, err := s.meta.ListJobs(ctx, id.TenantID, keyword, enabled, req.PageSize, req.Offset())
	if err != nil {
		return nil, errcode.From(err)
	}
	resp := dbx.NewPageResp(list, int64(total), req)
	return &resp, nil
}

// RunJob 手动触发单个任务。 | RunJob manually triggers a single task.
func (s *Service) RunJob(ctx context.Context, id *Identity, jobID int64) (*model.RunResult, error) {
	job, err := s.meta.GetJob(ctx, id.TenantID, jobID)
	if err != nil {
		return nil, errcode.From(err)
	}
	if !job.Enabled {
		return nil, errcode.Newf(errcode.CodeFailedPrecondition, "task is disabled: %v", job.JobCode)
	}
	result, err := s.runOnce(ctx, job)
	if err != nil {
		return nil, errcode.From(err)
	}
	return result, nil
}

// runOnce 执行一轮抽取：读水位 → 读源表 → 幂等写明细 → 前进水位 → 重算聚合 → 写运行日志。 | runOnce executes one round of extraction: read water level → read source table → idempotently write details → advance water level → recalculate aggregates → write run log.
func (s *Service) runOnce(ctx context.Context, job *model.Job) (*model.RunResult, error) {
	runID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to generate run ID")
	}
	start := time.Now()
	result := &model.RunResult{
		JobCode:   job.JobCode,
		RunID:     fmt.Sprintf("%d", runID),
		StartTime: start,
	}
	runCtx, cancel := repo.TimeoutContext(ctx, s.opts.JobTimeout)
	defer cancel()

	finish := func(status, errMsg string) *model.RunResult {
		result.Status = status
		result.ErrMsg = errMsg
		result.EndTime = time.Now()
		log := model.RunLog{
			JobCode: job.JobCode, RunID: result.RunID, StartTime: result.StartTime,
			EndTime: result.EndTime, Status: status, RowsRead: result.RowsRead,
			RowsWritten: result.RowsWritten, ErrMsg: errMsg,
		}
		// 运行日志单独用父上下文写，避免抽取超时导致日志丢失。 | Run logs are written with a separate parent context to avoid log loss due to extraction timeout.
		logCtx, logCancel := repo.TimeoutContext(context.WithoutCancel(ctx), 15*time.Second)
		defer logCancel()
		if writeErr := s.ch.InsertRunLog(logCtx, log); writeErr != nil {
			s.opts.Logger.Error("etl: 写运行记录失败", "job", job.JobCode, "run_id", result.RunID, "err", writeErr)
		}
		return result
	}

	watermark, err := s.ch.LoadWatermark(runCtx, job.JobCode)
	if err != nil {
		return finish(model.RunStatusFailed, err.Error()), nil
	}
	afterID := int64(0)
	if watermark != "" {
		parsed, convErr := parseWatermark(watermark)
		if convErr != nil {
			return finish(model.RunStatusFailed, "水位不是合法主键: "+watermark), nil
		}
		afterID = parsed
	}
	result.Watermark = watermark

	sourceRows, err := s.meta.ReadSourceRows(runCtx, job, afterID, job.BatchSize)
	if err != nil {
		return finish(model.RunStatusFailed, err.Error()), nil
	}
	result.RowsRead = int64(len(sourceRows))
	if len(sourceRows) == 0 {
		result.Watermark = watermark
		return finish(model.RunStatusSuccess, ""), nil
	}

	// 组装待写明细，同时计算本轮区间与新的水位。 | Assemble the details to be written while calculating the current round range and the new watermark.
	srcIDs := make([]string, 0, len(sourceRows))
	pending := make([]model.Detail, 0, len(sourceRows))
	maxID := afterID
	minDate := time.Time{}
	maxDate := time.Time{}
	now := time.Now()
	for _, row := range sourceRows {
		srcID := repo.FormatID(row.ID)
		srcIDs = append(srcIDs, srcID)
		if row.ID > maxID {
			maxID = row.ID
		}
		metric := strings.TrimSpace(job.MetricCode)
		if job.MetricColumn != "" {
			metric = strings.TrimSpace(row.Metric)
		}
		if metric == "" {
			continue
		}
		bizDate, dateErr := model.ParseBizDate(row.DateRaw)
		if dateErr != nil {
			s.opts.Logger.Warn("etl: 跳过业务日期非法的源数据", "job", job.JobCode, "src_id", srcID, "raw", row.DateRaw)
			continue
		}
		tenantID := row.TenantID
		if tenantID <= 0 {
			tenantID = job.TenantID
		}
		pending = append(pending, model.Detail{
			TenantID: tenantID,
			OrgID:    row.OrgID,
			Domain:   job.Domain,
			Metric:   metric,
			BizDate:  bizDate,
			Value:    model.NormalizeAmount(row.Value),
			DimJSON:  row.DimJSON,
			SrcTable: job.SourceTable,
			SrcID:    srcID,
			ETLTime:  now,
		})
		if minDate.IsZero() || bizDate.Before(minDate) {
			minDate = bizDate
		}
		if maxDate.IsZero() || bizDate.After(maxDate) {
			maxDate = bizDate
		}
	}

	existing, err := s.ch.ExistingSrcIDs(runCtx, job.SourceTable, srcIDs)
	if err != nil {
		return finish(model.RunStatusFailed, err.Error()), nil
	}
	fresh := make([]model.Detail, 0, len(pending))
	for _, row := range pending {
		if existing[row.SrcID] {
			continue
		}
		fresh = append(fresh, row)
	}
	written, err := s.ch.InsertDetails(runCtx, fresh)
	result.RowsWritten = written
	if err != nil {
		return finish(model.RunStatusFailed, err.Error()), nil
	}

	// 水位前进：即使本轮全部是重复数据，也按主键最大值推进，避免反复扫描同一批。 | Water level advance: Even if this round contains all duplicate data, press the main key to push forward to the maximum value to avoid repeatedly scanning the same batch.
	newWatermark := watermark
	if maxID > afterID {
		newWatermark = repo.FormatID(maxID)
		if err := s.ch.SaveWatermark(runCtx, job.JobCode, newWatermark); err != nil {
			return finish(model.RunStatusFailed, err.Error()), nil
		}
	}
	result.Watermark = newWatermark

	// 重算本轮涉及的日期区间聚合。 | Recalculate the date range aggregation involved in this round.
	if !minDate.IsZero() && !maxDate.IsZero() {
		metrics := make(map[string]bool, 4)
		for _, row := range fresh {
			metrics[row.Metric] = true
		}
		for metric := range metrics {
			if err := s.ch.RebuildAgg(runCtx, job.TenantID, metric, minDate, maxDate); err != nil {
				return finish(model.RunStatusFailed, err.Error()), nil
			}
		}
	}
	return finish(model.RunStatusSuccess, ""), nil
}

// RunAll 依次执行某租户下全部启用任务（定时调度与手动兜底使用）。 | RunAll sequentially executes all enabled tasks under a tenant (used for scheduled tasks and manual fallback).
func (s *Service) RunAll(ctx context.Context, tenantID int64) ([]model.RunResult, error) {
	jobs, err := s.meta.ListRunnable(ctx, tenantID)
	if err != nil {
		return nil, errcode.From(err)
	}
	results := make([]model.RunResult, 0, len(jobs))
	for i := range jobs {
		result, runErr := s.runOnce(ctx, &jobs[i])
		if runErr != nil {
			s.opts.Logger.Error("etl: 任务执行异常", "job", jobs[i].JobCode, "err", runErr)
			continue
		}
		results = append(results, *result)
	}
	return results, nil
}

// StartScheduler 启动定时调度：默认每 60 秒跑一轮全部启用任务。 | StartScheduler starts the scheduled task: by default, all enabled tasks run every 60 seconds.
func (s *Service) StartScheduler() {
	if s.opts.Interval <= 0 {
		s.opts.Logger.Info("etl: 未启用定时调度（ETL_INTERVAL_SECONDS<=0）")
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(s.opts.Interval)
		defer ticker.Stop()
		s.opts.Logger.Info("etl: 定时调度已启动", "interval", s.opts.Interval.String())
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				s.tick()
			}
		}
	}()
}

func (s *Service) tick() {
	ctx, cancel := repo.TimeoutContext(context.Background(), s.opts.Interval+s.opts.JobTimeout)
	defer cancel()
	tenants, err := s.meta.ListTenants(ctx)
	if err != nil {
		s.opts.Logger.Error("etl: 查询待调度租户失败", "err", err)
		return
	}
	for _, tenantID := range tenants {
		results, runErr := s.RunAll(ctx, tenantID)
		if runErr != nil {
			s.opts.Logger.Error("etl: 调度执行失败", "tenant_id", tenantID, "err", runErr)
			continue
		}
		for _, result := range results {
			if result.RowsWritten > 0 || result.Status != model.RunStatusSuccess {
				s.opts.Logger.Info("etl: 调度结果", "job", result.JobCode, "status", result.Status,
					"read", result.RowsRead, "written", result.RowsWritten, "watermark", result.Watermark)
			}
		}
	}
}

// Stop 停止定时调度。 | Stop scheduled scheduling.
func (s *Service) Stop() {
	s.stopOnce.Do(func() { close(s.stopCh) })
	s.wg.Wait()
}

// ListRunLogs 分页查询运行记录。 | ListRunLogs paginates and queries run records.
func (s *Service) ListRunLogs(ctx context.Context, id *Identity, jobCode string, page, size int) (*dbx.PageResp[model.RunLog], error) {
	req := dbx.PageReq{Page: page, PageSize: size}.Normalize()
	list, total, err := s.ch.ListRunLogs(ctx, jobCode, req.PageSize, req.Offset())
	if err != nil {
		return nil, errcode.From(err)
	}
	resp := dbx.NewPageResp(list, total, req)
	return &resp, nil
}

// Watermark 读取任务当前水位。 | Watermark reads the current watermark of a task.
func (s *Service) Watermark(ctx context.Context, id *Identity, jobID int64) (*model.Watermark, error) {
	job, err := s.meta.GetJob(ctx, id.TenantID, jobID)
	if err != nil {
		return nil, errcode.From(err)
	}
	lastValue, err := s.ch.LoadWatermark(ctx, job.JobCode)
	if err != nil {
		return nil, errcode.From(err)
	}
	item := &model.Watermark{JobCode: job.JobCode, LastValue: lastValue, UpdateTime: time.Now()}
	if lastValue == "" {
		item.LastValue = "0"
	}
	return item, nil
}

// Summary 返回 ETL 侧的整体统计，供运维面板使用。 | Summary returns overall ETL statistics for operations panel use.
func (s *Service) Summary(ctx context.Context) (map[string]string, error) {
	total, err := s.ch.CountDetails(ctx, "")
	if err != nil {
		return nil, errcode.From(err)
	}
	return map[string]string{"bi_detail_rows": fmt.Sprintf("%d", total)}, nil
}

func parseWatermark(raw string) (int64, error) {
	var value int64
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &value); err != nil {
		return 0, err
	}
	return value, nil
}
