package config

import (
	"os"
	"time"
)

// StartHotReload 启动轻量级配置文件热加载监听循环。
// 无论用户在外部编辑器还是在 mdMygo 内直接编辑并保存 settings.json，
// 都会在毫秒级自动重新解析、校验并推送热更新给所有窗口（无需重启）。
func (s *Store) StartHotReload(interval time.Duration, stop <-chan struct{}, onReload func(Config), onError func(error)) {
	if s == nil {
		return
	}
	if interval <= 0 {
		interval = 450 * time.Millisecond
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		var lastMod time.Time
		var lastSize int64
		if info, err := os.Stat(s.Path()); err == nil {
			lastMod = info.ModTime()
			lastSize = info.Size()
		}

		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				info, err := os.Stat(s.Path())
				if err != nil {
					continue
				}
				if info.ModTime().Equal(lastMod) && info.Size() == lastSize {
					continue
				}
				lastMod = info.ModTime()
				lastSize = info.Size()

				changed, err := s.ReloadFromDisk()
				if err != nil {
					if onError != nil {
						onError(err)
					}
					continue
				}
				if changed && onReload != nil {
					onReload(s.Get())
				}
			}
		}
	}()
}
