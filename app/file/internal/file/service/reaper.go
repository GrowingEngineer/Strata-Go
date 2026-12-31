// Package service 中的本文件实现直传超期记录的回收任务： | This file in the package service implements the recovery task for expired direct upload records:
// 扫描 upload_status=0 且创建时间超过阈值的记录，删除 MinIO 对象并回写记录状态。 | Scan records with upload_status=0 and creation time exceeding the threshold, delete MinIO objects, and update record status.
package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"platform/app/file/internal/file/model"
	"platform/app/file/internal/file/repo"
)

// 回收任务默认参数与结论取值。 | Default parameters and conclusions for the reaper task.
const (
	// DefaultReapInterval 是回收任务的默认扫描间隔：24 小时。 | DefaultReapInterval is the default scan interval for reclaimed tasks: 24 hours.
	DefaultReapInterval = 24 * time.Hour
	// DefaultReapBatch 是单轮扫描的默认批量。 | DefaultReapBatch is the default batch size for a single scan.
	DefaultReapBatch = 200
)

// 单条记录的处理结论。 | Processing result of a single record.
const (
	// ReapResultRemoved 表示对象已删除且记录已标记回收。 | ReapResultRemoved indicates the object has been deleted and the record marked as recovered.
	ReapResultRemoved = "removed"
	// ReapResultObjectMissing 表示对象本就不存在，仅标记记录回收。 | ReapResultObjectMissing means the object does not exist in the first place; only the record is marked for recycling.
	ReapResultObjectMissing = "object_missing"
	// ReapResultFailed 表示删除对象或回写状态失败，记录保持原状等待下轮重试。 | ReapResultFailed indicates that deleting the object or writing back the status failed, and the record remains unchanged, waiting for the next retry.
	ReapResultFailed = "failed"
	// ReapResultSkipped 表示不满足回收条件被跳过（如空 object_key）。 | ReapResultSkipped indicates skipped records that do not meet recovery conditions (e.g., empty object_key).
	ReapResultSkipped = "skipped"
)

// ReapStore 是回收任务依赖的存储能力，便于替换实现与测试。 | ReapStore is the storage capability that the reaper task depends on, allowing replacement implementation and testing.
type ReapStore interface {
	// ListStalePendingAllTenants 跨租户扫描超期未完成的直传记录。 | ListStalePendingAllTenants scans overdue passthrough records across tenants.
	ListStalePendingAllTenants(ctx context.Context, before time.Time, limit int) ([]*model.File, error)
	// MarkUploadExpired 把记录标记为已回收，返回受影响行数。 | MarkUploadExpired marks the record as recycled and returns the number of affected rows.
	MarkUploadExpired(ctx context.Context, tenantID, id int64, now time.Time) (int64, error)
}

// 编译期断言：仓储实现回收任务所需能力。 | Compile-time assertion: required capabilities for the storage implementation of reaper tasks.
var _ ReapStore = (*repo.Repo)(nil)

// ReapDetail 是单条记录的处理明细。 | ReapDetail is the processing detail for a single record.
type ReapDetail struct {
	FileID    int64  `json:"file_id"`
	TenantID  int64  `json:"tenant_id"`
	ObjectKey string `json:"object_key"`
	Result    string `json:"result"`
	Reason    string `json:"reason,omitempty"`
}

// ReapReport 是一轮回收的处理统计。 | ReapReport is a processing statistics for a round of reclamation.
type ReapReport struct {
	Scanned       int          `json:"scanned"`
	Removed       int          `json:"removed"`
	ObjectMissing int          `json:"object_missing"`
	Failed        int          `json:"failed"`
	Skipped       int          `json:"skipped"`
	DryRun        bool         `json:"dry_run"`
	Details       []ReapDetail `json:"details,omitempty"`
}

// ReaperOptions 是回收任务装配参数。 | ReaperOptions are configuration parameters for the reclamation task.
type ReaperOptions struct {
	// Interval 是扫描间隔，非正数时用默认 24 小时。 | Interval is the scan interval, defaulting to 24 hours if non-positive.
	Interval time.Duration
	// TTL 是直传记录未完成的回收阈值，非正数时用 PendingUploadTTL。 | TTL is the recovery threshold for unfinished direct upload records; use PendingUploadTTL if non-positive.
	TTL time.Duration
	// BatchSize 是单轮扫描批量，非正数时用默认 200。 | BatchSize is a single-round scan batch; the default is 200 for non-positive numbers.
	BatchSize int
	// DryRun 为真时只扫描不删除，用于上线前确认影响面。 | When DryRun is true, it only scans without deleting, used to confirm the impact before going live.
	DryRun bool
	// Now 注入时钟。 | Now injects the clock.
	Now func() time.Time
	// Logger 注入日志器。 | Logger injected logger.
	Logger *slog.Logger
}

// Reaper 是直传超期记录回收任务。 | Reaper is a direct transmission of overdue record recovery tasks.
// 只有对象删除成功（或对象本不存在）才回写记录状态；删除失败保持原状，下轮重试。 | The record status is only updated if the object is successfully deleted (or the object does not exist); if deletion fails, the original state is maintained and will be retried in the next round.
type Reaper struct {
	store     ReapStore
	storage   Storage
	bucket    string
	log       *slog.Logger
	now       func() time.Time
	interval  time.Duration
	ttl       time.Duration
	batchSize int
	dryRun    bool
}

// NewReaper 创建回收任务。 | NewReaper creates a recovery task.
func NewReaper(store ReapStore, storage Storage, bucket string, opts ReaperOptions) (*Reaper, error) {
	if store == nil {
		return nil, errors.New("file: 回收任务缺少仓储")
	}
	if storage == nil {
		return nil, errors.New("file: 回收任务缺少对象存储")
	}
	if strings.TrimSpace(bucket) == "" {
		bucket = DefaultBucketFile
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultReapInterval
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = PendingUploadTTL
	}
	batch := opts.BatchSize
	if batch <= 0 {
		batch = DefaultReapBatch
	}
	return &Reaper{
		store:     store,
		storage:   storage,
		bucket:    bucket,
		log:       log,
		now:       now,
		interval:  interval,
		ttl:       ttl,
		batchSize: batch,
		dryRun:    opts.DryRun,
	}, nil
}

// Interval 返回扫描间隔。 | Interval returns scanning interval.
func (r *Reaper) Interval() time.Duration { return r.interval }

// TTL 返回回收阈值。 | TTL returns the recall threshold.
func (r *Reaper) TTL() time.Duration { return r.ttl }

// DryRun 返回是否为演练模式。 | DryRun returns whether it is in simulation mode.
func (r *Reaper) DryRun() bool { return r.dryRun }

// ReapOnce 扫描一轮超期未完成的直传记录并回收对象。 | ReapOnce scans one round of overdue unfinished direct upload records and recovers objects.
// 单条记录失败不影响同批其它记录；只有扫描失败才返回 error。 | Failure of a single record does not affect other records in the same batch; only scanning failure returns error.
func (r *Reaper) ReapOnce(ctx context.Context) (*ReapReport, error) {
	cutoff := r.now().Add(-r.ttl)
	pending, err := r.store.ListStalePendingAllTenants(ctx, cutoff, r.batchSize)
	if err != nil {
		return nil, err
	}
	report := &ReapReport{Scanned: len(pending), DryRun: r.dryRun}
	if len(pending) == 0 {
		return report, nil
	}
	for _, f := range pending {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return report, ctxErr
		}
		detail := r.reapOne(ctx, f)
		report.Details = append(report.Details, detail)
		switch detail.Result {
		case ReapResultRemoved:
			report.Removed++
		case ReapResultObjectMissing:
			report.ObjectMissing++
		case ReapResultFailed:
			report.Failed++
		default:
			report.Skipped++
		}
	}
	return report, nil
}

// Run 周期执行回收任务，直到 ctx 取消。 | The Run cycle executes the reclamation task until ctx cancels.
func (r *Reaper) Run(ctx context.Context) {
	if r == nil {
		return
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			report, err := r.ReapOnce(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return
				}
				r.log.Error("直传回收任务执行失败", "err", err)
				continue
			}
			r.logReport(report)
		}
	}
}

// logReport 输出本轮统计，无命中时降噪。 | logReport outputs the statistics of this round and reduces noise when there are no hits.
func (r *Reaper) logReport(report *ReapReport) {
	if report == nil || report.Scanned == 0 {
		return
	}
	if report.Failed > 0 {
		r.log.Warn("直传回收任务完成一轮（存在失败项）", "scanned", report.Scanned,
			"removed", report.Removed, "object_missing", report.ObjectMissing,
			"failed", report.Failed, "skipped", report.Skipped, "dry_run", report.DryRun)
		return
	}
	r.log.Info("直传回收任务完成一轮", "scanned", report.Scanned, "removed", report.Removed,
		"object_missing", report.ObjectMissing, "skipped", report.Skipped, "dry_run", report.DryRun)
}

// reapOne 处理单条超期记录：删除对象后回写状态。 | reapOne processes a single overdue record: deletes the object and updates the status.
func (r *Reaper) reapOne(ctx context.Context, f *model.File) ReapDetail {
	detail := ReapDetail{FileID: f.ID, TenantID: f.TenantID, ObjectKey: f.ObjectKey}
	key := strings.TrimSpace(f.ObjectKey)
	if key == "" {
		// 没有对象键说明直传地址未真正下发，直接标记回收即可。 | No object key indicates the direct upload URL was not really issued; can directly mark as recovered.
		if r.dryRun {
			detail.Result = ReapResultSkipped
			detail.Reason = "演练模式：object_key 为空，将直接标记回收"
			return detail
		}
		if _, err := r.store.MarkUploadExpired(ctx, f.TenantID, f.ID, r.now()); err != nil {
			detail.Result = ReapResultFailed
			detail.Reason = "标记回收失败：" + err.Error()
			return detail
		}
		detail.Result = ReapResultSkipped
		detail.Reason = "object_key 为空，仅标记记录回收"
		return detail
	}

	// 先确认对象是否存在，区分「删了对象」与「对象本就不存在」。 | First, confirm whether the object exists, distinguishing between "deleted object" and "object does not exist in the first place."
	missing := false
	if _, err := r.storage.StatObject(ctx, r.bucket, key); err != nil {
		if !isStorageNotFound(err) {
			detail.Result = ReapResultFailed
			detail.Reason = "读取对象元数据失败：" + err.Error()
			return detail
		}
		missing = true
	}

	if r.dryRun {
		detail.Result = ReapResultSkipped
		if missing {
			detail.Reason = "演练模式：对象不存在，将标记回收"
		} else {
			detail.Reason = "演练模式：对象存在，将删除对象并标记回收"
		}
		return detail
	}

	if !missing {
		if err := r.storage.RemoveObject(ctx, r.bucket, key); err != nil {
			// 删除失败不改记录状态，下轮重试，避免出现「记录已回收但对象仍在」。 | If deletion fails, do not change the record status; retry in the next round to avoid the situation where 'the record has been recycled but the object still exists'.
			detail.Result = ReapResultFailed
			detail.Reason = "删除对象失败：" + err.Error()
			return detail
		}
	}

	affected, err := r.store.MarkUploadExpired(ctx, f.TenantID, f.ID, r.now())
	if err != nil {
		detail.Result = ReapResultFailed
		detail.Reason = "标记回收失败：" + err.Error()
		return detail
	}
	if affected == 0 {
		detail.Result = ReapResultSkipped
		detail.Reason = "记录状态已被并发更新，跳过"
		return detail
	}
	if missing {
		detail.Result = ReapResultObjectMissing
		detail.Reason = "对象不存在，仅标记记录回收"
		return detail
	}
	detail.Result = ReapResultRemoved
	return detail
}

// isStorageNotFound 判断对象存储错误是否为对象不存在。 | isStorageNotFound determines whether storage error is due to object not existing.
func isStorageNotFound(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errObjectNotFound) {
		return true
	}
	// MinIO 实现把 NoSuchKey 包装为文本，这里按错误文本兜底识别。 | MinIO implementation wraps NoSuchKey as text; here the error text is used for fallback recognition.
	msg := err.Error()
	return strings.Contains(msg, "NoSuchKey") || strings.Contains(msg, "NoSuchObject") ||
		strings.Contains(msg, "The specified key does not exist")
}
