package app

import (
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Liubruh/mdMygo/internal/livepreview"
)

const (
	defaultGCPercent       = 50
	markdownMemLimitBytes  = int64(160 << 20)
	pdfMemLimitBytes       = int64(448 << 20)
	tabCloseImageKeepBytes = int64(16 << 20)
	memReclaimMinInterval  = 5 * time.Second
)

var (
	memPolicyMu     sync.Mutex
	managedMemLimit bool
	currentMemLimit int64
)

// ConfigureRuntimeMemory sets a tighter GC target and soft heap limit for Markdown editing
// unless the user explicitly configured GOGC or GOMEMLIMIT.
func ConfigureRuntimeMemory() {
	if strings.TrimSpace(os.Getenv("GOGC")) == "" {
		debug.SetGCPercent(defaultGCPercent)
	}
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) == "" {
		memPolicyMu.Lock()
		managedMemLimit = true
		currentMemLimit = markdownMemLimitBytes
		memPolicyMu.Unlock()
		debug.SetMemoryLimit(markdownMemLimitBytes)
	}
}

// SyncMemoryLimit adjusts the managed soft heap limit between Markdown and PDF modes.
func SyncMemoryLimit(hasOpenPDF bool) {
	memPolicyMu.Lock()
	defer memPolicyMu.Unlock()
	if !managedMemLimit {
		return
	}
	target := markdownMemLimitBytes
	if hasOpenPDF {
		target = pdfMemLimitBytes
	}
	if target == currentMemLimit {
		return
	}
	currentMemLimit = target
	debug.SetMemoryLimit(target)
}

func (w *WindowController) hasAnyOpenPDFTab() bool {
	for _, pane := range w.Panes {
		if pane == nil {
			continue
		}
		for _, tab := range pane.Tabs {
			if tab != nil && tab.IsPDF && tab.PDF != nil {
				return true
			}
		}
	}
	return false
}

// ScheduleMemoryReclaim syncs the heap limit, optionally trims decoded images,
// and triggers a throttled background FreeOSMemory in real GUI windows.
// Must be called on the UI thread (use ScheduleMemoryReclaimAsync from background goroutines).
func (w *WindowController) ScheduleMemoryReclaim(trimImages bool) {
	w.scheduleMemoryReclaimWithPDF(trimImages, w.hasAnyOpenPDFTab())
}

// ScheduleMemoryReclaimAsync dispatches ScheduleMemoryReclaim onto the UI thread safely.
func (w *WindowController) ScheduleMemoryReclaimAsync(trimImages bool) {
	w.runOnUI(func() {
		w.ScheduleMemoryReclaim(trimImages)
	})
}

func (w *WindowController) scheduleMemoryReclaimWithPDF(trimImages, hasOpenPDF bool) {
	SyncMemoryLimit(hasOpenPDF)
	if trimImages {
		livepreview.TrimImageCache(tabCloseImageKeepBytes)
	}
	if w.window() == nil {
		return
	}
	now := time.Now().Unix()
	prev := w.lastMemReclaimUnix.Load()
	if now-prev < int64(memReclaimMinInterval/time.Second) {
		return
	}
	if !w.lastMemReclaimUnix.CompareAndSwap(prev, now) {
		return
	}
	go debug.FreeOSMemory()
}
