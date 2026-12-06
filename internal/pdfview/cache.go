package pdfview

import (
	"container/list"
	"image"
	"sync"

	"github.com/Liubruh/mdMygo/internal/pdfannot"
	"github.com/egoist/mygo/ui"
)

// CacheKey 唯一标识一帧缓存的 PDF 页面光栅位图。
type CacheKey struct {
	PageUID string
	Width   int
	Height  int
	Rot     int
	Filter  pdfannot.PaperFilter
	Thumb   bool
}

type cacheEntry struct {
	key   CacheKey
	bmp   *ui.Bitmap
	bytes int64
	elem  *list.Element
}

type renderTask struct {
	gen uint64
	key CacheKey
	fn  func() (*image.RGBA, error)
}

// PageCache 为 PDF 主页面与缩略图提供后台异步光栅化协程池与有界 LRU GPU 位图缓存。
// 主 UI 线程仅查缓存或入队任务，绝不执行阻塞光栅化 I/O。
type PageCache struct {
	mu        sync.Mutex
	maxBytes  int64
	curBytes  int64
	gen       uint64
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

// NewPageCache 创建 PDF 页面异步缓存（默认上限 192 MiB，2 个后台渲染工作协程）。
func NewPageCache(maxBytes int64, onReady func()) *PageCache {
	if maxBytes <= 0 {
		maxBytes = 192 << 20
	}
	pc := &PageCache{
		maxBytes: maxBytes,
		entries:  make(map[CacheKey]*cacheEntry),
		lru:      list.New(),
		inflight: make(map[CacheKey]bool),
		failed:   make(map[CacheKey]int),
		queue:    make(chan renderTask, 64),
		done:     make(chan struct{}),
		onReady:  onReady,
	}
	for i := 0; i < 2; i++ {
		go pc.worker()
	}
	return pc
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
		closed := pc.closed
		curGen := pc.gen
		pc.mu.Unlock()
		if closed || task.gen != curGen {
			pc.mu.Lock()
			delete(pc.inflight, task.key)
			pc.mu.Unlock()
			continue
		}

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
			delete(pc.inflight, task.key)
			if !pc.closed {
				pc.failed[task.key]++
			}
			pc.mu.Unlock()
			continue
		}
		filtered := ApplyPaperFilter(img, task.key.Filter)
		bmp := ui.NewBitmap(filtered)
		sz := int64(filtered.Bounds().Dx()) * int64(filtered.Bounds().Dy()) * 4

		pc.mu.Lock()
		delete(pc.inflight, task.key)
		var cb func()
		if !pc.closed && task.gen == pc.gen {
			if old, ok := pc.entries[task.key]; ok {
				pc.curBytes -= old.bytes
				pc.lru.Remove(old.elem)
			}
			ent := &cacheEntry{key: task.key, bmp: bmp, bytes: sz}
			ent.elem = pc.lru.PushFront(ent)
			pc.entries[task.key] = ent
			pc.curBytes += sz
			pc.evictLocked()
			cb = pc.onReady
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
	}
}

// GetOrRequest 查询指定页面的 GPU 位图缓存；未命中时立即异步入队（不阻塞调用线程）。
func (pc *PageCache) GetOrRequest(key CacheKey, fn func() (*image.RGBA, error)) (*ui.Bitmap, bool) {
	if pc == nil {
		return nil, false
	}
	if pc.maxBytes >= 4<<20 && int64(key.Width)*int64(key.Height)*4 > pc.maxBytes/4 {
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
	taskGen := pc.gen
	pc.mu.Unlock()

	select {
	case <-pc.done:
		pc.mu.Lock()
		delete(pc.inflight, key)
		pc.mu.Unlock()
	case pc.queue <- renderTask{gen: taskGen, key: key, fn: fn}:
	default:
		pc.mu.Lock()
		delete(pc.inflight, key)
		pc.mu.Unlock()
	}
	return nil, false
}

// FindAnyForPage 返回同一页任意已缓存分辨率的位图（供缩放拖拽期间平滑拉伸占位，避免闪烁黑屏）。
func (pc *PageCache) FindAnyForPage(pageUID string, rot int, filter pdfannot.PaperFilter) *ui.Bitmap {
	if pc == nil {
		return nil
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	for el := pc.lru.Front(); el != nil; el = el.Next() {
		ent := el.Value.(*cacheEntry)
		if ent.key.PageUID == pageUID && ent.key.Rot == rot && ent.key.Filter == filter && !ent.key.Thumb {
			return ent.bmp
		}
	}
	return nil
}

// InvalidateAll 清空所有缓存位图（例如切换主题或全局刷新时），并递增代际计数防止在途过期帧回填。
func (pc *PageCache) InvalidateAll() {
	if pc == nil {
		return
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.gen++
	pc.entries = make(map[CacheKey]*cacheEntry)
	pc.lru.Init()
	pc.failed = make(map[CacheKey]int)
	pc.curBytes = 0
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
		pc.entries = make(map[CacheKey]*cacheEntry)
		pc.inflight = make(map[CacheKey]bool)
		pc.failed = make(map[CacheKey]int)
		pc.lru.Init()
		pc.curBytes = 0
		pc.mu.Unlock()
		close(pc.done)
	})
}
