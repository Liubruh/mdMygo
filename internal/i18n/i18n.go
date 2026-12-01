// Package i18n 提供轻量化、并发安全、零热点分配的界面双语（简体中文 / English）切换支持。
package i18n

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// Lang 表示受支持的界面语言代码。
type Lang string

const (
	ZH Lang = "zh"
	EN Lang = "en"
)

var current atomic.Int32 // 0 = ZH, 1 = EN

// Normalize 将任意语言标识规范化为 ZH 或 EN（无法识别时回退 ZH）。
func Normalize(raw string) Lang {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en", "en-us", "en_us", "en-gb", "en_gb", "english":
		return EN
	default:
		return ZH
	}
}

// Set 更新全局当前界面语言并返回规范化后的语言代码。
func Set(raw string) Lang {
	l := Normalize(raw)
	if l == EN {
		current.Store(1)
	} else {
		current.Store(0)
	}
	return l
}

// Current 返回全局当前界面语言。
func Current() Lang {
	if current.Load() == 1 {
		return EN
	}
	return ZH
}

// Resolve 若 raw 非空则返回规范化后的语言，否则回退当前全局语言。
func Resolve(raw string) Lang {
	if strings.TrimSpace(raw) == "" {
		return Current()
	}
	return Normalize(raw)
}

// IsEN 返回当前全局语言是否为英文。
func IsEN() bool {
	return Current() == EN
}

// T 按当前全局语言返回中文或英文文案。
func T(zh, en string) string {
	return Current().T(zh, en)
}

// Tf 按当前全局语言格式化中文或英文文案。
func Tf(zhFmt, enFmt string, args ...any) string {
	return Current().Tf(zhFmt, enFmt, args...)
}

// T 按指定语言返回中文或英文文案。
func (l Lang) T(zh, en string) string {
	if l == EN {
		return en
	}
	return zh
}

// Tf 按指定语言格式化中文或英文文案。
func (l Lang) Tf(zhFmt, enFmt string, args ...any) string {
	if l == EN {
		return fmt.Sprintf(enFmt, args...)
	}
	return fmt.Sprintf(zhFmt, args...)
}

// DisplayName 返回语言代码对应的原生展示名称。
func DisplayName(raw string) string {
	if Normalize(raw) == EN {
		return "English"
	}
	return "简体中文"
}
