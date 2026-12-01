package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/Liubruh/mdMygo/internal/config"
	"github.com/Liubruh/mdMygo/internal/i18n"
	"github.com/Liubruh/mdMygo/internal/icons"
	"github.com/Liubruh/mdMygo/internal/uianim"
	"github.com/Liubruh/mdMygo/internal/updater"
	"github.com/Liubruh/mdMygo/internal/version"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (w *WindowController) updaterClient() *updater.Client {
	w.updateMu.Lock()
	defer w.updateMu.Unlock()
	if w.Updater == nil {
		w.Updater = updater.NewClient(version.RepoOwner, version.RepoName, version.Display())
	}
	return w.Updater
}

// UpdateSnapshot 返回当前应用更新器的并发安全状态快照。
func (w *WindowController) UpdateSnapshot() updater.Snapshot {
	w.updateMu.Lock()
	defer w.updateMu.Unlock()
	snap := w.updateSnap
	if snap.CurrentVersion == "" {
		snap.CurrentVersion = version.Display()
	}
	if snap.Release != nil {
		relCopy := *snap.Release
		snap.Release = &relCopy
	}
	return snap
}

func (w *WindowController) shouldShowUpdatePill(cfg config.Config) (bool, updater.Snapshot) {
	snap := w.UpdateSnapshot()
	switch snap.Status {
	case updater.StatusDownloading, updater.StatusReadyToRestart:
		return true, snap
	case updater.StatusAvailable:
		if snap.Release == nil {
			return false, snap
		}
		if updater.SameVersion(cfg.IgnoredVersion, snap.Release.Version) {
			return false, snap
		}
		return true, snap
	default:
		return false, snap
	}
}

// CheckForUpdatesAsync 在后台协程查询 GitHub Releases 最新版本；silent=true 时仅在发现未忽略的新版本时轻提示。
func (w *WindowController) CheckForUpdatesAsync(silent bool) {
	client := w.updaterClient()

	w.updateMu.Lock()
	switch w.updateSnap.Status {
	case updater.StatusChecking:
		w.updateMu.Unlock()
		return
	case updater.StatusDownloading, updater.StatusReadyToRestart:
		w.updateMu.Unlock()
		if !silent {
			w.updateDialogOpen = true
		}
		return
	}
	w.updateSnap.CurrentVersion = client.CurrentVersion
	w.updateSnap.Status = updater.StatusChecking
	w.updateSnap.Error = ""
	w.updateSnap.NoReleaseYet = false
	w.updateMu.Unlock()

	w.runOnUI(func() {})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		rel, hasNew, err := client.CheckLatest(ctx)
		now := time.Now()
		cfg := w.currentConfig()

		w.updateMu.Lock()
		w.updateSnap.CheckedAt = now
		switch {
		case err != nil:
			if errors.Is(err, updater.ErrNoReleases) {
				w.updateSnap.Status = updater.StatusUpToDate
				w.updateSnap.NoReleaseYet = true
				w.updateSnap.Release = nil
				w.updateSnap.Error = ""
				w.updateMu.Unlock()
				if !silent {
					w.runOnUI(func() {
						w.notify(
							i18n.T("暂无已发布版本", "No Releases Yet"),
							i18n.T("GitHub 仓库尚未发布任何 Release，推送 v* 标签即可触发自动发布。", "No GitHub Releases published yet. Push a v* tag to trigger a release."),
							"info",
						)
					})
				} else {
					w.runOnUI(func() {})
				}
				return
			}
			errMsg := friendlyUpdateError(err)
			if silent {
				w.updateSnap.Status = updater.StatusIdle
				w.updateSnap.Error = ""
				w.updateMu.Unlock()
				w.runOnUI(func() {})
				return
			}
			w.updateSnap.Status = updater.StatusError
			w.updateSnap.Error = errMsg
			w.updateMu.Unlock()
			w.runOnUI(func() {
				w.notify(i18n.T("检查更新失败", "Update Check Failed"), errMsg, "error")
			})

		case hasNew && rel != nil:
			w.updateSnap.Status = updater.StatusAvailable
			w.updateSnap.Release = rel
			w.updateSnap.Error = ""
			w.updateSnap.NoReleaseYet = false
			w.updateMu.Unlock()
			ignored := updater.SameVersion(cfg.IgnoredVersion, rel.Version)
			w.runOnUI(func() {
				if !silent {
					w.updateDialogOpen = true
				} else if !ignored {
					w.notify(
						i18n.Tf("发现新版本 %s", "Update %s Available", rel.Version),
						i18n.T("点击底部状态栏更新胶囊或「设置 → 系统与文件」即可一键拉取更新。", "Click the status bar update pill or open Settings to install."),
						"info",
					)
				}
			})

		default:
			w.updateSnap.Status = updater.StatusUpToDate
			w.updateSnap.Release = rel
			w.updateSnap.Error = ""
			w.updateSnap.NoReleaseYet = false
			curVer := w.updateSnap.CurrentVersion
			w.updateMu.Unlock()
			w.runOnUI(func() {
				if !silent {
					w.notify(
						i18n.T("已是最新版本", "Up to Date"),
						i18n.Tf("当前 %s 已是 GitHub 上的最新版本。", "Current version %s is up to date.", curVer),
						"success",
					)
				}
			})
		}
	}()
}

// StartUpdateInstall 在后台下载、校验 SHA-256 并原子替换当前可执行文件后平滑重启。
func (w *WindowController) StartUpdateInstall() {
	client := w.updaterClient()

	w.updateMu.Lock()
	if w.updateSnap.Status == updater.StatusDownloading || w.updateSnap.Status == updater.StatusReadyToRestart {
		w.updateMu.Unlock()
		return
	}
	if w.updateSnap.Release == nil {
		w.updateMu.Unlock()
		w.CheckForUpdatesAsync(false)
		return
	}
	rel := *w.updateSnap.Release
	ctx, cancel := context.WithCancel(context.Background())
	w.updateCancel = cancel
	w.updateSnap.Status = updater.StatusDownloading
	w.updateSnap.Progress = updater.Progress{Stage: "downloading"}
	w.updateSnap.Error = ""
	w.lastUpdateProgressAt = time.Time{}
	w.updateMu.Unlock()

	w.updateDialogOpen = true
	w.runOnUI(func() {})

	proxy := w.currentConfig().UpdateProxy

	go func() {
		exePath, err := client.DownloadAndInstall(ctx, rel, proxy, func(p updater.Progress) {
			now := time.Now()
			w.updateMu.Lock()
			prevStage := w.updateSnap.Progress.Stage
			w.updateSnap.Progress = p
			shouldNotify := prevStage != p.Stage || p.Percent >= 1 || now.Sub(w.lastUpdateProgressAt) >= 80*time.Millisecond
			if shouldNotify {
				w.lastUpdateProgressAt = now
			}
			w.updateMu.Unlock()
			if shouldNotify {
				w.runOnUI(func() {})
			}
		})

		if err != nil {
			w.updateMu.Lock()
			w.updateCancel = nil
			if errors.Is(err, context.Canceled) {
				w.updateSnap.Status = updater.StatusAvailable
				w.updateSnap.Progress = updater.Progress{}
				w.updateSnap.Error = ""
				w.updateMu.Unlock()
				w.runOnUI(func() {})
				return
			}
			msg := friendlyUpdateError(err)
			w.updateSnap.Status = updater.StatusError
			w.updateSnap.Error = msg
			w.updateMu.Unlock()
			w.runOnUI(func() {
				w.notify(i18n.T("更新安装失败", "Update Failed"), msg, "error")
			})
			return
		}

		w.updateMu.Lock()
		w.updateCancel = nil
		w.updateSnap.Status = updater.StatusReadyToRestart
		w.updateSnap.Progress = updater.Progress{Percent: 1, Stage: "installing"}
		w.updateMu.Unlock()

		w.runOnUI(func() {
			w.SaveAllModified()
			w.FlushDraftBackupsSync()
			w.flushConfigSave()

			var extraArgs []string
			if tab := w.activeTab(); tab != nil && tab.Host != nil {
				if p := strings.TrimSpace(tab.Host.State().Path); p != "" {
					extraArgs = append(extraArgs, p)
				}
			}
			if err := updater.RelaunchAfterExit(exePath, os.Getpid(), extraArgs); err != nil {
				w.updateMu.Lock()
				w.updateSnap.Status = updater.StatusError
				w.updateSnap.Error = err.Error()
				w.updateMu.Unlock()
				w.notify(i18n.T("重启新版本失败", "Relaunch Failed"), err.Error(), "error")
				return
			}
			mygo.App.Quit()
		})
	}()
}

// CancelUpdateDownload 取消正在进行的更新包下载。
func (w *WindowController) CancelUpdateDownload() {
	w.updateMu.Lock()
	cancel := w.updateCancel
	w.updateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// IgnoreAvailableUpdate 将当前发现的新版本记录为跳过提醒并关闭弹窗。
func (w *WindowController) IgnoreAvailableUpdate() {
	snap := w.UpdateSnapshot()
	if snap.Release != nil && snap.Release.Version != "" {
		ver := snap.Release.Version
		w.updateConfig(func(c *config.Config) {
			c.IgnoredVersion = ver
		})
	}
	w.updateDialogOpen = false
}

// OpenUpdateDialog 打开更新详情与安装弹窗。
func (w *WindowController) OpenUpdateDialog() {
	w.updateDialogOpen = true
}

// OpenReleasesPage 在系统默认浏览器中打开当前 Release 或 GitHub Releases 列表页。
func (w *WindowController) OpenReleasesPage() {
	urlStr := version.ReleasesPageURL()
	snap := w.UpdateSnapshot()
	if snap.Release != nil && strings.TrimSpace(snap.Release.HTMLURL) != "" {
		urlStr = strings.TrimSpace(snap.Release.HTMLURL)
	}
	w.openWithDefaultApp(urlStr)
}

func friendlyUpdateError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, updater.ErrRateLimited):
		return i18n.T("GitHub API 请求受限，请稍后再试或配置加速代理。", "GitHub API rate limit exceeded. Please try again later.")
	case errors.Is(err, updater.ErrAssetNotFound):
		return i18n.T("该版本未提供适配当前系统的安装包，请点击「在浏览器中查看」手动下载。", "No release asset matches your platform. Please open GitHub Releases in browser.")
	case errors.Is(err, updater.ErrChecksumMismatch):
		return i18n.T("安装包 SHA-256 校验失败，已中止安装以保护程序安全。", "SHA-256 checksum mismatch; installation aborted.")
	case errors.Is(err, updater.ErrPermissionDenied):
		return i18n.T("当前程序目录没有写入权限，无法直接替换；请移至用户目录或以管理员权限运行。", "Permission denied writing to the executable directory.")
	default:
		return err.Error()
	}
}

func (w *WindowController) renderUpdateDialog(c *ui.Context, cfg config.Config) {
	if !w.updateDialogOpen {
		return
	}
	t := c.Theme()
	fs := float32(cfg.UIFontSize)
	if fs < 11 {
		fs = 12
	}
	snap := w.UpdateSnapshot()

	backdropBg := ui.RGBA(15, 23, 42, 0.28)
	shadowCol := ui.RGBA(15, 23, 42, 0.24)
	if t.Dark {
		backdropBg = ui.RGBA(0, 0, 0, 0.52)
		shadowCol = ui.RGBA(0, 0, 0, 0.62)
	}

	_, _ = uianim.Dialog(c, "upd-dialog", &w.updateDialogOpen, backdropBg, uianim.Backdrop(), uianim.ModalPop(), func(modal, panel ui.Element) {
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			w.updateDialogOpen = false
			return
		}

		modal.Padding(24)
		panel.Width(540).MaxWidthPercent(92).MaxHeightPercent(82).Radius(14).
			Background(t.Surface).Border(1, t.Border).Shadow(0, 18, 48, 0, shadowCol).Clip()

		// 顶部标题栏
		ui.Row(c).FillWidth().Padding(14, 18).Gap(10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Icon(c, icons.Update).FontSize(fs + 3).TextColor(t.Accent)
			ui.Text(c, i18n.T("软件更新", "Software Update")).FontSize(fs + 2).Bold().TextColor(t.Text)
			if snap.Release != nil {
				ui.Text(c, fmt.Sprintf("%s → %s", snap.CurrentVersion, snap.Release.Version)).
					FontSize(fs - 1).Bold().Padding(2, 9).Radius(999).
					Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
			}
			ui.Spacer(c)
			closeBtn := ui.Button(c.Key("upd-dlg-close"), "").Label(i18n.T("关闭", "Close")).Padding(4, 6).Radius(7).
				Border(0, ui.Transparent).Background(ui.Transparent).TextColor(t.TextMuted).Children(func() {
				ui.Icon(c, icons.Close).FontSize(fs + 1)
			})
			if closeBtn.Clicked() {
				w.updateDialogOpen = false
			}
		})

		// 主体内容：Release Notes 与下载状态
		ui.Column(c).FillWidth().Grow(1).Padding(16, 18).Gap(12).Children(func() {
			if snap.Release != nil {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					title := snap.Release.Name
					if title == "" {
						title = snap.Release.Version
					}
					ui.Text(c, title).FontSize(fs + 1).Bold().TextColor(t.Text).Grow(1)
					if snap.Release.AssetSize > 0 {
						ui.Text(c, fmt.Sprintf("%.1f MB", float64(snap.Release.AssetSize)/(1024*1024))).
							FontSize(fs - 1).TextColor(t.TextMuted)
					}
				})

				notes := strings.TrimSpace(snap.Release.Notes)
				if notes == "" {
					notes = i18n.T("该版本未提供详细更新说明。", "No release notes provided for this version.")
				}
				ui.Scroll(c.Key("upd-notes-scroll")).FillWidth().Height(210).Padding(12).Radius(10).
					Background(t.Background).Border(1, t.Border.Alpha(0.75)).Children(func() {
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						for _, line := range strings.Split(notes, "\n") {
							if strings.TrimSpace(line) == "" {
								ui.Box(c).Height(4)
								continue
							}
							ui.Text(c, line).FontSize(fs - 0.5).TextColor(t.Text.Alpha(0.9))
						}
					})
				})
			} else {
				ui.Text(c, i18n.Tf("当前版本：%s", "Current version: %s", snap.CurrentVersion)).
					FontSize(fs).TextColor(t.TextMuted)
			}

			if snap.Status == updater.StatusDownloading || snap.Status == updater.StatusReadyToRestart {
				pct := snap.Progress.Percent
				if pct < 0 {
					pct = 0
				} else if pct > 1 {
					pct = 1
				}
				stageLabel := i18n.Tf("正在下载更新包 (%d%%)…", "Downloading update (%d%%)…", int(math.Round(float64(pct*100))))
				switch snap.Progress.Stage {
				case "verifying":
					stageLabel = i18n.T("正在校验 SHA-256 完整性…", "Verifying SHA-256 checksum…")
				case "extracting":
					stageLabel = i18n.T("正在解压新版程序…", "Extracting binary…")
				case "installing":
					stageLabel = i18n.T("正在原地替换并准备重启…", "Installing update and restarting…")
				}
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, stageLabel).FontSize(fs - 0.5).Bold().TextColor(t.Accent).Grow(1)
						if snap.Progress.Total > 0 && snap.Progress.Stage == "downloading" {
							ui.Text(c, fmt.Sprintf("%.1f / %.1f MB",
								float64(snap.Progress.Downloaded)/(1024*1024),
								float64(snap.Progress.Total)/(1024*1024))).FontSize(fs - 1).TextColor(t.TextMuted)
						}
					})
					ui.Box(c.Key("upd-dlg-progress-track")).FillWidth().Height(7).Radius(4).Background(t.Border.Alpha(0.45)).Clip().Children(func() {
						if pct > 0 {
							ui.Box(c.Key("upd-dlg-progress-fill")).WidthPercent(pct * 100).FillHeight().Radius(4).Background(t.Accent)
						}
					})
				})
			}

			if snap.Status == updater.StatusError && snap.Error != "" {
				ui.Row(c).FillWidth().Padding(10, 12).Radius(9).Background(t.Danger.Alpha(0.10)).
					Border(1, t.Danger.Alpha(0.35)).Children(func() {
					ui.Text(c, snap.Error).FontSize(fs - 0.5).TextColor(t.Danger)
				})
			}
		})

		// 底部按钮栏
		ui.Row(c).FillWidth().Padding(12, 18).Gap(8).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			if ui.Button(c.Key("upd-dlg-gh"), i18n.T("在浏览器中查看", "View on GitHub")).FontSize(fs - 0.5).Padding(6, 11).Radius(8).Clicked() {
				w.OpenReleasesPage()
			}
			ui.Spacer(c)

			if snap.Status == updater.StatusDownloading {
				if ui.Button(c.Key("upd-dlg-cancel"), i18n.T("取消下载", "Cancel Download")).FontSize(fs - 0.5).Padding(6, 12).Radius(8).Clicked() {
					w.CancelUpdateDownload()
				}
				return
			}

			if snap.Status == updater.StatusAvailable || snap.Status == updater.StatusError {
				if snap.Release != nil && snap.Status == updater.StatusAvailable {
					if ui.Button(c.Key("upd-dlg-skip"), i18n.T("跳过此版本", "Skip Version")).FontSize(fs - 0.5).Padding(6, 11).Radius(8).Clicked() {
						w.IgnoreAvailableUpdate()
					}
				}
				if ui.Button(c.Key("upd-dlg-later"), i18n.T("稍后提醒", "Later")).FontSize(fs - 0.5).Padding(6, 11).Radius(8).Clicked() {
					w.updateDialogOpen = false
				}
				if snap.Release != nil && snap.Release.AssetURL != "" {
					if ui.PrimaryButton(c.Key("upd-dlg-install"), i18n.T("立即下载并安装", "Download & Install")).FontSize(fs - 0.5).Padding(6, 14).Radius(8).Clicked() {
						w.StartUpdateInstall()
					}
				}
			} else {
				if ui.PrimaryButton(c.Key("upd-dlg-check"), i18n.T("重新检查", "Check Again")).FontSize(fs - 0.5).Padding(6, 13).Radius(8).Clicked() {
					w.CheckForUpdatesAsync(false)
				}
			}
		})
	})
}
