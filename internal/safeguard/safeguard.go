// Package safeguard 提供模块级故障隔离与异常恢复能力。
//
// 设计原则：
//   - 任何非核心子模块（如即时渲染装饰、大纲解析、侧边栏、配置面板、导出等）
//     发生 panic 时，都必须被隔离在该模块边界内，绝不导致整个编辑器进程崩溃。
//   - 每个模块维护独立的健康状态与最近错误信息，便于在 UI 中优雅降级、
//     在配置面板中查看故障日志，并允许用户一键重置恢复。
package safeguard

import (
	"fmt"
	"runtime/debug"
	"sort"
	"sync"
	"time"
)

// ModuleHealth 描述单个模块的运行健康状态。
type ModuleHealth struct {
	Name       string    // 模块名称
	Healthy    bool      // 当前是否健康
	PanicCount int       // 累计捕获的 panic 次数
	LastError  string    // 最近一次错误信息
	LastStack  string    // 最近一次堆栈摘要
	UpdatedAt  time.Time // 最近一次状态更新时间
}

// Guard 管理整个应用的模块健康注册表与故障隔离边界。
type Guard struct {
	mu      sync.RWMutex
	modules map[string]*ModuleHealth
}

// New 创建新的模块故障隔离管理器。
func New() *Guard {
	return &Guard{
		modules: make(map[string]*ModuleHealth),
	}
}

// Register 预注册模块为健康状态（可选；首次 Run 时也会自动注册）。
func (g *Guard) Register(module string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.modules[module]; !ok {
		g.modules[module] = &ModuleHealth{
			Name:      module,
			Healthy:   true,
			UpdatedAt: time.Now(),
		}
	}
}

// Run 安全执行指定模块的逻辑，捕获任意 panic 并返回 error。
// 若模块执行成功，会将其标记为健康（但保留历史 PanicCount 供排查）。
func (g *Guard) Run(module string, fn func()) (err error) {
	if fn == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			stack := string(debug.Stack())
			err = fmt.Errorf("module %q panic: %v", module, r)
			g.recordFailure(module, err.Error(), stack)
		}
	}()
	fn()
	g.recordHealthy(module)
	return nil
}

// RunWithError 安全执行可能返回 error 的模块函数，同时捕获 panic。
func (g *Guard) RunWithError(module string, fn func() error) (err error) {
	if fn == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			stack := string(debug.Stack())
			err = fmt.Errorf("module %q panic: %v", module, r)
			g.recordFailure(module, err.Error(), stack)
		}
	}()
	err = fn()
	if err != nil {
		g.recordFailure(module, err.Error(), "")
		return err
	}
	g.recordHealthy(module)
	return nil
}

// RunWithFallback 安全执行带返回值的模块函数；若 panic 则返回 fallback。
func RunWithFallback[T any](g *Guard, module string, fallback T, fn func() T) (result T, err error) {
	result = fallback
	if fn == nil {
		return result, nil
	}
	defer func() {
		if r := recover(); r != nil {
			stack := string(debug.Stack())
			err = fmt.Errorf("module %q panic: %v", module, r)
			if g != nil {
				g.recordFailure(module, err.Error(), stack)
			}
			result = fallback
		}
	}()
	result = fn()
	if g != nil {
		g.recordHealthy(module)
	}
	return result, nil
}

// IsHealthy 返回模块当前是否处于健康状态。
func (g *Guard) IsHealthy(module string) bool {
	if g == nil {
		return true
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	m, ok := g.modules[module]
	if !ok {
		return true
	}
	return m.Healthy
}

// Reset 重置单个模块的故障状态，允许其恢复运行。
func (g *Guard) Reset(module string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if m, ok := g.modules[module]; ok {
		m.Healthy = true
		m.LastError = ""
		m.LastStack = ""
		m.UpdatedAt = time.Now()
	}
}

// ResetAll 重置所有模块的故障状态。
func (g *Guard) ResetAll() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for _, m := range g.modules {
		m.Healthy = true
		m.LastError = ""
		m.LastStack = ""
		m.UpdatedAt = now
	}
}

// Snapshot 返回按模块名排序的健康状态快照，供状态栏和配置面板展示。
func (g *Guard) Snapshot() []ModuleHealth {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]ModuleHealth, 0, len(g.modules))
	for _, m := range g.modules {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// UnhealthyCount 返回当前处于异常/降级状态的模块数量。
func (g *Guard) UnhealthyCount() int {
	if g == nil {
		return 0
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	n := 0
	for _, m := range g.modules {
		if !m.Healthy {
			n++
		}
	}
	return n
}

func (g *Guard) recordFailure(module, msg, stack string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.modules[module]
	if !ok {
		m = &ModuleHealth{Name: module}
		g.modules[module] = m
	}
	m.Healthy = false
	m.PanicCount++
	m.LastError = msg
	m.LastStack = stack
	m.UpdatedAt = time.Now()
}

func (g *Guard) recordHealthy(module string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.modules[module]
	if !ok {
		g.modules[module] = &ModuleHealth{
			Name:      module,
			Healthy:   true,
			UpdatedAt: time.Now(),
		}
		return
	}
	if !m.Healthy {
		m.Healthy = true
		m.UpdatedAt = time.Now()
	}
}
