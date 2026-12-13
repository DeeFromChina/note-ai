package plugin

import (
	"sync"
	"time"
)

// ComposerMode 描述插件往输入框写文本的方式。
const (
	ComposerAppend         = "append"
	ComposerPrepend        = "prepend"
	ComposerReplaceIfEmpty = "replace_if_empty"
)

// ComposerInsert 是插件投递给输入框的一段文本。
// Marker 由插件自己生成，宿主只原样转发，不解析也不剥离，
// 这样插件能在读回历史时用同一个标记剔除自己注入过的段落。
type ComposerInsert struct {
	PluginID  string `json:"plugin_id"`
	Text      string `json:"text"`
	Mode      string `json:"mode"`
	Marker    string `json:"marker,omitempty"`
	CreatedAt string `json:"created_at"`
}

// ComposerHub 是宿主侧的输入框注入队列与「会话需要刷新」信号。
// 队列按 owner 隔离，插件投递后由前端轮询取走；
// 宿主不在发送路径上调用插件，因此这里只做被动缓存。
type ComposerHub struct {
	mu     sync.Mutex
	queues map[string][]ComposerInsert
	dirty  map[string]bool
}

func NewComposerHub() *ComposerHub {
	return &ComposerHub{
		queues: map[string][]ComposerInsert{},
		dirty:  map[string]bool{},
	}
}

// Enqueue 把一段注入文本放进该 owner 的队列。
func (h *ComposerHub) Enqueue(owner string, insert ComposerInsert) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if insert.Mode == "" {
		insert.Mode = ComposerAppend
	}
	if insert.CreatedAt == "" {
		insert.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	h.queues[owner] = append(h.queues[owner], insert)
}

// MarkSessionsDirty 标记该 owner 的会话列表需要刷新（主题文档被写回时调用）。
func (h *ComposerHub) MarkSessionsDirty(owner string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dirty[owner] = true
}

// Drain 取走该 owner 的全部待投递文本，并返回并清空会话刷新标记。
// 一次取走而不是逐条确认，避免前端轮询两次之间出现空窗。
func (h *ComposerHub) Drain(owner string) ([]ComposerInsert, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	inserts := h.queues[owner]
	delete(h.queues, owner)
	sessionsDirty := h.dirty[owner]
	delete(h.dirty, owner)
	if inserts == nil {
		inserts = []ComposerInsert{}
	}
	return inserts, sessionsDirty
}
