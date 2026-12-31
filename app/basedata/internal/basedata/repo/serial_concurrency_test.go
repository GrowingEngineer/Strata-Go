package repo_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"platform/app/basedata/internal/basedata/repo"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
)

// defaultTestDSN 是平台开发环境的 platform_base 连接串，可用 BASEDATA_TEST_DSN 覆盖。 | defaultTestDSN is the platform_base connection string for the platform development environment and can be overridden by BASEDATA_TEST_DSN.
const defaultTestDSN = "platform:Platform@2026@tcp(127.0.0.1:3306)/platform_base?charset=utf8mb4&parseTime=true&loc=Local"

// testTenantID 使用独立的测试租户，避免与演示数据混淆。 | testTenantID uses a separate test tenant to avoid confusion with demo data.
const testTenantID int64 = 990001

// openTestDB 打开真实数据库连接，连不上则跳过测试（不掩盖环境缺失，但也不阻塞 CI）。 | openTestDB opens a real database connection; if it cannot connect, the test is skipped (it does not conceal missing environment, but also does not block CI).
func openTestDB(t *testing.T) dbx.DB {
	t.Helper()
	dsn := os.Getenv("BASEDATA_TEST_DSN")
	if dsn == "" {
		dsn = defaultTestDSN
	}
	db, err := dbx.Open(dbx.Options{Driver: "mysql", DSN: dsn, MaxOpenConns: 32, MaxIdleConns: 16, ConnMaxLifetime: time.Hour})
	if err != nil {
		t.Skipf("跳过并发测试：无法打开数据库连接: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := dbx.Ping(ctx, db); err != nil {
		_ = db.Close()
		t.Skipf("跳过并发测试：数据库不可达: %v", err)
	}
	return db
}

// TestAllocateSerialConcurrent 校验统一单号在多 goroutine 并发取号下不重号、不断号。 | TestAllocateSerialConcurrent verifies that a unified serial number does not repeat or run out under concurrent retrieval by multiple goroutines.
// 场景：50 个 goroutine × 每个取 20 个号 = 1000 个号。 | Scenario: 50 goroutines × 20 numbers each = 1000 numbers.
func TestAllocateSerialConcurrent(t *testing.T) {
	db := openTestDB(t)
	defer func() { _ = db.Close() }()
	if _, err := idgen.Default(); err != nil {
		t.Fatalf("初始化 ID 生成器失败: %v", err)
	}

	ctx := context.Background()
	r := repo.New(db)
	bizType := fmt.Sprintf("TTC%02d", time.Now().UnixNano()%100)
	datePart := time.Now().Format("20060102")

	if err := r.EnsureSerial(ctx, nil, testTenantID, bizType, "TC", datePart, 100); err != nil {
		t.Fatalf("初始化序列失败: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(),
			"DELETE FROM sys_serial WHERE tenant_id = ? AND biz_type = ?", testTenantID, bizType)
	}()

	const (
		workers       = 50
		perWorker     = 20
		expectedTotal = workers * perWorker
	)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		seen    = make(map[int64]struct{}, expectedTotal)
		failErr error
	)

	start := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				value, err := r.AllocateSerial(ctx, testTenantID, bizType, datePart, 1)
				if err != nil {
					mu.Lock()
					if failErr == nil {
						failErr = fmt.Errorf("取号失败: %w", err)
					}
					mu.Unlock()
					return
				}
				mu.Lock()
				if _, dup := seen[value]; dup {
					if failErr == nil {
						failErr = fmt.Errorf("出现重复单号序号: %d", value)
					}
				}
				seen[value] = struct{}{}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	if failErr != nil {
		t.Fatalf("%v", failErr)
	}
	if len(seen) != expectedTotal {
		t.Fatalf("号码数量不符：期望 %d，实际 %d", expectedTotal, len(seen))
	}
	// 无断号校验：1..1000 必须全部出现。 | No missing number check: 1..1000 must all appear.
	for want := int64(1); want <= int64(expectedTotal); want++ {
		if _, ok := seen[want]; !ok {
			t.Fatalf("号码不连续，缺少 %d", want)
		}
	}

	serial, err := r.GetSerial(ctx, nil, testTenantID, bizType, datePart)
	if err != nil {
		t.Fatalf("读取序列失败: %v", err)
	}
	if serial.CurrentVal != int64(expectedTotal) {
		t.Fatalf("序列当前值不符：期望 %d，实际 %d", expectedTotal, serial.CurrentVal)
	}
	t.Logf("并发取号通过：%d 个 goroutine × %d 次 = %d 个号，无重复、无断号，耗时 %s，current_val=%d",
		workers, perWorker, expectedTotal, elapsed.Round(time.Millisecond), serial.CurrentVal)
}

// TestAllocateSerialBatchConcurrent 校验批量取号在并发下号段互不重叠。 | TestAllocateSerialBatchConcurrent verifies that number segments do not overlap under concurrent batch number allocation.
func TestAllocateSerialBatchConcurrent(t *testing.T) {
	db := openTestDB(t)
	defer func() { _ = db.Close() }()
	if _, err := idgen.Default(); err != nil {
		t.Fatalf("初始化 ID 生成器失败: %v", err)
	}

	ctx := context.Background()
	r := repo.New(db)
	bizType := fmt.Sprintf("TTB%02d", time.Now().UnixNano()%100)
	datePart := time.Now().Format("20060102")
	if err := r.EnsureSerial(ctx, nil, testTenantID, bizType, "TB", datePart, 100); err != nil {
		t.Fatalf("初始化序列失败: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(),
			"DELETE FROM sys_serial WHERE tenant_id = ? AND biz_type = ?", testTenantID, bizType)
	}()

	const (
		workers   = 20
		batchSize = 5
	)
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		ends    = make([]int64, 0, workers)
		failErr error
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			end, err := r.AllocateSerial(ctx, testTenantID, bizType, datePart, batchSize)
			if err != nil {
				mu.Lock()
				if failErr == nil {
					failErr = err
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			ends = append(ends, end)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if failErr != nil {
		t.Fatalf("批量取号失败: %v", failErr)
	}
	if len(ends) != workers {
		t.Fatalf("批量取号次数不符：期望 %d，实际 %d", workers, len(ends))
	}
	covered := make(map[int64]struct{}, workers*batchSize)
	for _, end := range ends {
		for v := end - batchSize + 1; v <= end; v++ {
			if _, dup := covered[v]; dup {
				t.Fatalf("批量号段重叠，重复序号 %d", v)
			}
			covered[v] = struct{}{}
		}
	}
	if len(covered) != workers*batchSize {
		t.Fatalf("批量号段覆盖数量不符：期望 %d，实际 %d", workers*batchSize, len(covered))
	}
	t.Logf("并发批量取号通过：%d × %d = %d 个号，号段互不重叠", workers, batchSize, workers*batchSize)
}
