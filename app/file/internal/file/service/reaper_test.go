package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"platform/app/file/internal/file/model"
)

// fakeStorage 是对象存储替身，按需返回预设结果并记录删除动作。 | fakeStorage is an object storage substitute that returns preset results on demand and records deletion actions.
type fakeStorage struct {
	// statErr 是 StatObject 的返回错误；nil 表示对象存在。 | statErr is the error returned by StatObject; nil indicates that the object exists.
	statErr error
	// removeErr 是 RemoveObject 的返回错误。 | removeErr is the return error from RemoveObject.
	removeErr error
	// removed 记录被删除的对象键。 | removed records deleted object keys.
	removed []string
	// statCalls 记录 StatObject 调用次数。 | statCalls records the number of StatObject calls.
	statCalls int
}

func (f *fakeStorage) EnsureBuckets(context.Context, ...string) error { return nil }

func (f *fakeStorage) PutObject(context.Context, string, string, io.Reader, int64, string) error {
	return nil
}

func (f *fakeStorage) StatObject(_ context.Context, _, key string) (*ObjectInfo, error) {
	f.statCalls++
	if f.statErr != nil {
		return nil, f.statErr
	}
	return &ObjectInfo{Size: 10, ContentType: "text/plain"}, nil
}

func (f *fakeStorage) GetObject(context.Context, string, string) (io.ReadCloser, *ObjectInfo, error) {
	return nil, nil, errors.New("not implemented")
}

func (f *fakeStorage) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return "", nil
}

func (f *fakeStorage) PresignPut(context.Context, string, string, time.Duration, string) (string, http.Header, error) {
	return "", nil, nil
}

func (f *fakeStorage) RemoveObject(_ context.Context, _, key string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removed = append(f.removed, key)
	return nil
}

// fakeReapStore 是回收任务的仓储替身。 | fakeReapStore is a warehouse stand-in for recycling tasks.
type fakeReapStore struct {
	pending []*model.File
	listErr error
	markErr error
	// affectedZero 为真时标记操作返回 0 行，模拟并发更新导致的未命中。 | affectedZero is true when marking operation returns 0 rows, simulating a missed update due to concurrent operations.
	affectedZero bool
	marked       []int64
}

func (f *fakeReapStore) ListStalePendingAllTenants(_ context.Context, _ time.Time, _ int) ([]*model.File, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.pending, nil
}

func (f *fakeReapStore) MarkUploadExpired(_ context.Context, _, id int64, _ time.Time) (int64, error) {
	if f.markErr != nil {
		return 0, f.markErr
	}
	f.marked = append(f.marked, id)
	if f.affectedZero {
		return 0, nil
	}
	return 1, nil
}

// fixedReapNow 是测试用固定时钟。 | fixedReapNow is a fixed clock for testing.
func fixedReapNow() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }

// staleFile 构造一条超期未完成的直传记录。 | staleFile constructs an overdue direct transmission record.
func staleFile(id int64, key string) *model.File {
	return &model.File{
		ID:           id,
		TenantID:     1,
		FileName:     "a.txt",
		ObjectKey:    key,
		UploadStatus: model.UploadStatusPending,
		CreateTime:   fixedReapNow().Add(-48 * time.Hour),
	}
}

// newTestReaper 构造测试用回收任务。 | newTestReaper constructs a test recovery task.
func newTestReaper(t *testing.T, store ReapStore, storage Storage, opts ReaperOptions) *Reaper {
	t.Helper()
	if opts.Now == nil {
		opts.Now = fixedReapNow
	}
	r, err := NewReaper(store, storage, "platform-file", opts)
	if err != nil {
		t.Fatalf("创建回收任务失败: %v", err)
	}
	return r
}

// TestReapRemovesObjectAndMarksRecord 校验对象存在时删除对象并标记记录。 | TestReapRemovesObjectAndMarksRecord verifies object deletion and record marking when the object exists.
func TestReapRemovesObjectAndMarksRecord(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{staleFile(101, "tenant1/101/a.txt")}}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Scanned != 1 || report.Removed != 1 || report.Failed != 0 {
		t.Fatalf("统计 = %+v", report)
	}
	if len(storage.removed) != 1 || storage.removed[0] != "tenant1/101/a.txt" {
		t.Errorf("删除的对象 = %v", storage.removed)
	}
	if len(store.marked) != 1 || store.marked[0] != 101 {
		t.Errorf("标记的记录 = %v", store.marked)
	}
	if report.Details[0].Result != ReapResultRemoved {
		t.Errorf("明细结果 = %q", report.Details[0].Result)
	}
}

// TestReapObjectMissing 校验对象本就不存在时只标记记录，不重复删除。 | TestReapObjectMissing validates that if the object does not exist, only the record is marked without repeated deletion.
func TestReapObjectMissing(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{staleFile(102, "tenant1/102/b.txt")}}
	storage := &fakeStorage{statErr: fmt.Errorf("file: 对象 %s 不存在: %w", "b.txt", errObjectNotFound)}
	r := newTestReaper(t, store, storage, ReaperOptions{})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.ObjectMissing != 1 || report.Removed != 0 {
		t.Fatalf("统计 = %+v", report)
	}
	if len(storage.removed) != 0 {
		t.Errorf("对象不存在时不应调用删除，实际 %v", storage.removed)
	}
	if len(store.marked) != 1 {
		t.Errorf("应标记记录，实际 %v", store.marked)
	}
}

// TestReapFailsKeepsRecord 校验删除失败时保持记录原状等待重试。 | TestReapFailsKeepsRecord: When deletion fails, keep the record as is and wait for retry.
func TestReapFailsKeepsRecord(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{staleFile(103, "tenant1/103/c.txt")}}
	storage := &fakeStorage{removeErr: errors.New("MinIO 拒绝访问")}
	r := newTestReaper(t, store, storage, ReaperOptions{})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Failed != 1 {
		t.Fatalf("统计 = %+v", report)
	}
	if len(store.marked) != 0 {
		t.Errorf("删除失败时不应标记记录，实际 %v", store.marked)
	}
	if report.Details[0].Reason == "" {
		t.Error("失败明细应记录原因")
	}
}

// TestReapSkipsOnStatFailure 校验读取元数据报存储故障时不删除也不标记。 | TestReapSkipsOnStatFailure verifies that reading metadata does not delete or mark it when a storage failure occurs.
func TestReapSkipsOnStatFailure(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{staleFile(104, "tenant1/104/d.txt")}}
	storage := &fakeStorage{statErr: errors.New("connection refused")}
	r := newTestReaper(t, store, storage, ReaperOptions{})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Failed != 1 || len(storage.removed) != 0 || len(store.marked) != 0 {
		t.Fatalf("统计 = %+v, removed = %v, marked = %v", report, storage.removed, store.marked)
	}
}

// TestReapDryRun 校验演练模式不产生任何写入。 | TestReapDryRun verifies that dry-run mode performs no writes.
func TestReapDryRun(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{
		staleFile(105, "tenant1/105/e.txt"),
		staleFile(106, ""),
	}}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{DryRun: true})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !report.DryRun {
		t.Error("报告应标记演练模式")
	}
	if len(storage.removed) != 0 {
		t.Errorf("演练模式不应删除对象，实际 %v", storage.removed)
	}
	if len(store.marked) != 0 {
		t.Errorf("演练模式不应标记记录，实际 %v", store.marked)
	}
	if report.Skipped != 2 {
		t.Errorf("统计 = %+v", report)
	}
}

// TestReapEmptyObjectKey 校验缺少对象键时仅标记记录。 | TestReapEmptyObjectKey validates that missing object key only marks the record.
func TestReapEmptyObjectKey(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{staleFile(107, "  ")}}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Skipped != 1 || len(storage.removed) != 0 {
		t.Fatalf("统计 = %+v, removed = %v", report, storage.removed)
	}
	if len(store.marked) != 1 {
		t.Errorf("应标记记录，实际 %v", store.marked)
	}
	if storage.statCalls != 0 {
		t.Errorf("空对象键不应查询元数据，实际调用 %d 次", storage.statCalls)
	}
}

// TestReapConcurrentUpdate 校验记录被并发更新（更新 0 行）时记为跳过而非失败。 | The TestReapConcurrentUpdate validation log is recorded as skipped rather than failed when concurrently updated (updating line 0).
func TestReapConcurrentUpdate(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{staleFile(108, "tenant1/108/f.txt")}, affectedZero: true}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{})

	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Skipped != 1 || report.Removed != 0 || report.Failed != 0 {
		t.Fatalf("统计 = %+v", report)
	}
	if len(store.marked) != 1 {
		t.Error("应尝试标记记录")
	}
	if report.Details[0].Reason == "" {
		t.Error("跳过明细应说明原因")
	}
}

// TestReapListError 校验扫描失败向上返回错误。 | TestReapListError validation scan failed and returned an error upward.
func TestReapListError(t *testing.T) {
	store := &fakeReapStore{listErr: errors.New("db down")}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{})
	if _, err := r.ReapOnce(context.Background()); err == nil {
		t.Fatal("期望返回扫描错误")
	}
}

// TestReapMixed 校验同批记录互不影响。 | TestReapMixed verifies that records in the same batch do not affect each other.
func TestReapMixed(t *testing.T) {
	store := &fakeReapStore{pending: []*model.File{
		staleFile(201, "tenant1/201/ok.txt"),
		staleFile(202, "tenant1/202/ok2.txt"),
	}}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{})
	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Scanned != 2 || report.Removed != 2 {
		t.Fatalf("统计 = %+v", report)
	}
	if len(storage.removed) != 2 || len(store.marked) != 2 {
		t.Errorf("removed = %v, marked = %v", storage.removed, store.marked)
	}
}

// TestReapEmpty 校验空列表不产生副作用。 | TestReapEmpty validates that an empty list produces no side effects.
func TestReapEmpty(t *testing.T) {
	store := &fakeReapStore{}
	storage := &fakeStorage{}
	r := newTestReaper(t, store, storage, ReaperOptions{})
	report, err := r.ReapOnce(context.Background())
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if report.Scanned != 0 || len(store.marked) != 0 {
		t.Fatalf("报告 = %+v", report)
	}
}

// TestNewReaperDefaults 校验默认参数与必填校验。 | TestNewReaperDefaults validates default parameters and required validations.
func TestNewReaperDefaults(t *testing.T) {
	r, err := NewReaper(&fakeReapStore{}, &fakeStorage{}, "", ReaperOptions{})
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	if r.Interval() != DefaultReapInterval {
		t.Errorf("默认间隔 = %v, 期望 %v", r.Interval(), DefaultReapInterval)
	}
	if r.TTL() != PendingUploadTTL {
		t.Errorf("默认 TTL = %v, 期望 %v", r.TTL(), PendingUploadTTL)
	}
	if r.bucket != DefaultBucketFile {
		t.Errorf("默认 bucket = %q", r.bucket)
	}
	if r.batchSize != DefaultReapBatch || r.DryRun() {
		t.Errorf("默认批量/dry_run = %d/%v", r.batchSize, r.DryRun())
	}
	if _, err := NewReaper(nil, &fakeStorage{}, "b", ReaperOptions{}); err == nil {
		t.Error("空仓储应报错")
	}
	if _, err := NewReaper(&fakeReapStore{}, nil, "b", ReaperOptions{}); err == nil {
		t.Error("空对象存储应报错")
	}
}

// TestReapCutoffUsesTTL 校验扫描截止时间按 TTL 计算。 | TestReapCutoffUsesTTL validates that the scan cutoff time is calculated according to the TTL.
func TestReapCutoffUsesTTL(t *testing.T) {
	var gotBefore time.Time
	store := &captureReapStore{capture: &gotBefore}
	r := newTestReaper(t, store, &fakeStorage{}, ReaperOptions{TTL: 6 * time.Hour})
	if _, err := r.ReapOnce(context.Background()); err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	want := fixedReapNow().Add(-6 * time.Hour)
	if !gotBefore.Equal(want) {
		t.Errorf("截止时间 = %v, 期望 %v", gotBefore, want)
	}
}

// captureReapStore 记录扫描时使用的截止时间。 | captureReapStore records the cutoff time used in scanning.
type captureReapStore struct {
	capture *time.Time
}

func (c *captureReapStore) ListStalePendingAllTenants(_ context.Context, before time.Time, _ int) ([]*model.File, error) {
	*c.capture = before
	return nil, nil
}

func (c *captureReapStore) MarkUploadExpired(context.Context, int64, int64, time.Time) (int64, error) {
	return 0, nil
}
