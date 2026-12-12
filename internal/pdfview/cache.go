package pdfview

import (
	"container/list"
	"image"
	"sync"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/egoist/mygo/ui"
)

// CacheKey 唯一标识一帧缓存的 PDF 页面或切片光栅位图。
type CacheKey struct {
	PageUID  string
	Width    int
	Height   int
	Rot      int
	Filter   pdfannot.PaperFilter
	Thumb    bool
	TileCols int
	TileRows int
	TileX    int
	TileY    int
}

type cacheEntry struct {
	key   CacheKey
	bmp   *ui.Bitmap
	bytes int64
	elem  *list.Element
}

type renderTask struct {
	gen     uint64
	taskGen uint64
	key     CacheKey
	fn      func() (*image.RGBA, error)
}

// PageCache 为 PDF 主页面与缩略图提供后台异步光栅化协程与有界 LRU GPU 位图缓存。
// 主 UI 线程仅查缓存或入队任务，绝不执行阻塞光栅化 I/O。
type PageCache struct {
	mu        sync.Mutex
	maxBytes  int64
	curBytes  int64
	gen       uint64
	taskGen   uint64
	entries   map[CacheKey]*cacheEntry
	lru       *list.List
	inflight  map[CacheKey]bool
	failed    map[CacheKey]int
	queue     chan renderTask
	done      chan struct{}
	onReady   func()
	closed    bool
	closeOnce sync.Once
}

// NewPageCache 创建 PDF 页面异步缓存（默认上限 64 MiB，单后台渲染工作协程串行匹配 PDFium 锁）。
func NewPageCache(maxBytes int64, onReady func()) *PageCache {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	pc := &PageCache{
		maxBytes: maxBytes,
		entries:  make(map[CacheKey]*cacheEntry),
		lru:      list.New(),
		inflight: make(map[CacheKey]bool),
		failed:   make(map[CacheKey]int),
		queue:    make(chan renderTask, 24),
		done:     make(chan struct{}),
		onReady:  onReady,
	}
	go pc.worker()
	return pc
}

func (pc *PageCache) drainQueueLocked() {
	for {
		select {
		case <-pc.queue:
		default:
			return
		}
	}
}

func (pc *PageCache) worker() {
	for {
		var task renderTask
		select {
		case <-pc.done:
			return
		case task = <-pc.queue:
		}
		pc.mu.Lock()
		stale := pc.closed || task.gen != pc.gen || task.taskGen != pc.taskGen
		if stale {
			if task.gen == pc.gen && task.taskGen == pc.taskGen {
				delete(pc.inflight, task.key)
			}
			pc.mu.Unlock()
			continue
		}
		pc.mu.Unlock()

		var img *image.RGBA
		var err error
		panicked := false
		func() {
			defer func() {
				if recover() != nil {
					panicked = true
				}
			}()
			img, err = task.fn()
		}()
		if panicked || err != nil || img == nil {
			pc.mu.Lock()
			if task.gen == pc.gen && task.taskGen == pc.taskGen {
				delete(pc.inflight, task.key)
				if !pc.closed {
					pc.failed[task.key]++
				}
			}
			pc.mu.Unlock()
			continue
		}
		filtered := ApplyPaperFilterInPlace(img, task.key.Filter)
		bmp := ui.NewBitmap(filtered)
		sz := int64(filtered.Bounds().Dx()) * int64(filtered.Bounds().Dy()) * 4

		pc.mu.Lock()
		var cb func()
		if task.gen == pc.gen && task.taskGen == pc.taskGen {
			delete(pc.inflight, task.key)
			if !pc.closed {
				if old, ok := pc.entries[task.key]; ok {
					pc.curBytes -= old.bytes
					pc.lru.Remove(old.elem)
					old.bmp = nil
				}
				ent := &cacheEntry{key: task.key, bmp: bmp, bytes: sz}
				ent.elem = pc.lru.PushFront(ent)
				pc.entries[task.key] = ent
				pc.curBytes += sz
				pc.evictLocked()
				cb = pc.onReady
			}
		}
		pc.mu.Unlock()

		if cb != nil {
			cb()
		}
	}
}

func (pc *PageCache) evictLocked() {
	for pc.curBytes > pc.maxBytes && pc.lru.Len() > 1 {
		back := pc.lru.Back()
		if back == nil {
			break
		}
		ent := back.Value.(*cacheEntry)
		pc.lru.Remove(back)
		delete(pc.entries, ent.key)
		pc.curBytes -= ent.bytes
		ent.bmp = nil
	}
}

// GetOrRequest 查询指定页面的 GPU 位图缓存；未命中时立即异步入队（不阻塞调用线程）。
func (pc *PageCache) GetOrRequest(key CacheKey, fn func() (*image.RGBA, error)) (*ui.Bitmap, bool) {
	if pc == nil {
		return nil, false
	}
	estW, estH := key.Width, key.Height
	if key.TileCols > 0 {
		estW = key.Width/max(1, key.TileCols) + 1
	}
	if key.TileRows > 0 {
		estH = key.Height/max(1, key.TileRows) + 1
	}
	if pc.maxBytes >= 4<<20 && int64(estW)*int64(estH)*4 > pc.maxBytes/2 {
		return nil, false
	}
	pc.mu.Lock()
	if pc.closed {
		pc.mu.Unlock()
		return nil, false
	}
	if ent, ok := pc.entries[key]; ok {
		pc.lru.MoveToFront(ent.elem)
		bmp := ent.bmp
		pc.mu.Unlock()
		return bmp, true
	}
	if pc.inflight[key] || pc.failed[key] >= 3 || fn == nil {
		pc.mu.Unlock()
		return nil, false
	}
	pc.inflight[key] = true
	gen := pc.gen
	taskGen := pc.taskGen
	pc.mu.Unlock()

	select {
	case <-pc.done:
		pc.mu.Lock()
		if gen == pc.gen && taskGen == pc.taskGen {
			delete(pc.inflight, key)
		}
		pc.mu.Unlock()
	case pc.queue <- renderTask{gen: gen, taskGen: taskGen, key: key, fn: fn}:
	default:
		pc.mu.Lock()
		if gen == pc.gen && taskGen == pc.taskGen {
			delete(pc.inflight, key)
		}
		pc.mu.Unlock()
	}
	return nil, false
}

// FindAnyForPage 返回同一页任意已缓存分辨率的整页位图（供缩放拖拽期间平滑拉伸占位，避免闪烁黑屏）。
func (pc *PageCache) FindAnyForPage(pageUID string, rot int, filter pdfannot.PaperFilter) *ui.Bitmap {
	if pc == nil {
		return nil
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	for el := pc.lru.Front(); el != nil; el = el.Next() {
		ent := el.Value.(*cacheEntry)
		if ent.key.PageUID == pageUID && ent.key.Rot == rot && ent.key.Filter == filter && !ent.key.Thumb && ent.key.TileCols == 0 {
			return ent.bmp
		}
	}
	return nil
}

// CancelPending 取消队列中尚未完成的渲染任务（保留已缓存位图用于缩放占位）。
func (pc *PageCache) CancelPending() {
	if pc == nil {
		return
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.taskGen++
	pc.inflight = make(map[CacheKey]bool)
	pc.drainQueueLocked()
}

// InvalidateAll 清空所有缓存位图（例如切换纸面滤镜或标签页失活释放时），并递增代际计数防止在途过期帧回填。
func (pc *PageCache) InvalidateAll() {
	if pc == nil {
		return
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.gen++
	pc.taskGen++
	for _, ent := range pc.entries {
		ent.bmp = nil
	}
	pc.entries = make(map[CacheKey]*cacheEntry)
	pc.inflight = make(map[CacheKey]bool)
	pc.lru.Init()
	pc.failed = make(map[CacheKey]int)
	pc.curBytes = 0
	pc.drainQueueLocked()
}

// Close 关闭缓存工作协程并释放资源。
func (pc *PageCache) Close() {
	if pc == nil {
		return
	}
	pc.closeOnce.Do(func() {
		pc.mu.Lock()
		pc.closed = true
		pc.gen++
		pc.taskGen++
		for _, ent := range pc.entries {
			ent.bmp = nil
		}
		pc.entries = make(map[CacheKey]*cacheEntry)
		pc.inflight = make(map[CacheKey]bool)
		pc.failed = make(map[CacheKey]int)
		pc.lru.Init()
		pc.curBytes = 0
		pc.drainQueueLocked()
		pc.mu.Unlock()
		close(pc.done)
	})
}
