// Package idgen 实现雪花算法 ID 生成器。平台主键统一使用 BIGINT， | The idgen package implements the Snowflake ID generator. Platform primary keys uniformly use BIGINT.
// 禁止 UUID 主键；节点号通过环境变量或显式参数配置。 | Prohibit UUID primary keys; node numbers are configured through environment variables or explicit parameters.
package idgen

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	// Epoch 是自定义起始时间戳（2025-01-01T00:00:00Z），毫秒。 | Epoch is a custom start timestamp (2025-01-01T00:00:00Z), in milliseconds.
	Epoch int64 = 1735689600000
	// NodeBits 节点号位数。 | NodeBits Node number bit length.
	NodeBits uint = 10
	// StepBits 序列号位数。 | StepBits is the number of bits for the sequence.
	StepBits uint = 12
	// MaxNodeID 节点号上限。 | Maximum node number for MaxNodeID.
	MaxNodeID int64 = -1 ^ (-1 << NodeBits)
	// MaxStep 序列号上限。 | Maximum serial number for MaxStep.
	MaxStep int64 = -1 ^ (-1 << StepBits)

	nodeShift = StepBits
	timeShift = NodeBits + StepBits
)

// ErrInvalidNode 表示节点号越界。 | ErrInvalidNode indicates that the node number is out of bounds.
var ErrInvalidNode = fmt.Errorf("idgen: 节点号必须在 0 到 %d 之间", MaxNodeID)

// Generator 是线程安全的雪花 ID 生成器。 | Generator is a thread-safe Snowflake ID generator.
type Generator struct {
	mu     sync.Mutex
	nodeID int64
	lastMs int64
	step   int64
	now    func() time.Time
}

// New 按节点号创建生成器。 | Create a generator by node number.
func New(nodeID int64) (*Generator, error) {
	if nodeID < 0 || nodeID > MaxNodeID {
		return nil, ErrInvalidNode
	}
	return &Generator{nodeID: nodeID, now: time.Now}, nil
}

// NodeID 返回生成器节点号。 | NodeID returns the generator node number.
func (g *Generator) NodeID() int64 { return g.nodeID }

// NextID 生成下一个 ID。时钟回拨时复用上次时间戳继续自增，避免主键冲突。 | NextID generates the next ID. When the clock is rolled back, it reuses the previous timestamp to continue incrementing, avoiding primary key conflicts.
func (g *Generator) NextID() (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	nowMs := g.now().UnixMilli()
	if nowMs < g.lastMs {
		nowMs = g.lastMs
	}
	if nowMs == g.lastMs {
		g.step = (g.step + 1) & MaxStep
		if g.step == 0 {
			// 当前毫秒序列号耗尽，等待下一毫秒。 | When the current millisecond sequence is exhausted, wait for the next millisecond.
			for nowMs <= g.lastMs {
				nowMs = g.now().UnixMilli()
			}
		}
	} else {
		g.step = 0
	}
	g.lastMs = nowMs

	id := ((nowMs - Epoch) << timeShift) | (g.nodeID << nodeShift) | g.step
	if id <= 0 {
		return 0, errors.New("idgen: 生成的 ID 非法")
	}
	return id, nil
}

// Decompose 反解 ID 中的时间戳、节点号与序列号。 | Decompose the timestamp, node number, and sequence number in the reverse-engineered ID.
func Decompose(id int64) (ts time.Time, nodeID int64, step int64) {
	ms := (id >> timeShift) + Epoch
	nodeID = (id >> nodeShift) & MaxNodeID
	step = id & MaxStep
	return time.UnixMilli(ms), nodeID, step
}

var (
	defaultMu  sync.RWMutex
	defaultGen *Generator
)

// SetDefault 注入进程级默认生成器。 | SetDefault injects a process-level default generator.
func SetDefault(g *Generator) {
	defaultMu.Lock()
	defaultGen = g
	defaultMu.Unlock()
}

// Default 返回进程级默认生成器。首次调用时按环境变量 IDGEN_NODE_ID | Default returns the process-level default generator. On the first call, it uses the environment variable IDGEN_NODE_ID.
// （缺省 1）初始化，便于单机多实例部署时区分节点。 | (Default 1) Initializes, facilitating differentiation of nodes in single-machine multi-instance deployment.
func Default() (*Generator, error) {
	defaultMu.RLock()
	g := defaultGen
	defaultMu.RUnlock()
	if g != nil {
		return g, nil
	}

	nodeID := int64(1)
	if raw := os.Getenv("IDGEN_NODE_ID"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("idgen: 环境变量 IDGEN_NODE_ID=%q 非法: %w", raw, err)
		}
		nodeID = parsed
	}
	created, err := New(nodeID)
	if err != nil {
		return nil, err
	}

	defaultMu.Lock()
	if defaultGen == nil {
		defaultGen = created
	}
	g = defaultGen
	defaultMu.Unlock()
	return g, nil
}

// NextID 使用默认生成器生成 ID。 | NextID generates IDs using the default generator.
func NextID() (int64, error) {
	g, err := Default()
	if err != nil {
		return 0, err
	}
	return g.NextID()
}
