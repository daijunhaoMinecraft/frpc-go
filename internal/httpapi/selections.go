package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// liveSelections 合并短时间内的并发探测事件，慢客户端只接收最新快照。
func (a *API) liveSelections(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	token, _ := c.Cookie(sessionCookie)
	var version uint64
	first := true
	for {
		if _, ok := a.store.Session(token); !ok {
			return
		}
		update := a.tunnels.SelectionProgress(version)
		if first || update.Version != version {
			first, version = false, update.Version
			c.SSEvent("progress", update)
			c.Writer.Flush()
		}
		select {
		case <-c.Request.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := c.Writer.WriteString(": keep-alive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case <-tick.C:
		}
	}
}

// listSelections 返回按时间倒序排列的优选摘要，供「优选结果」时间列表使用。
func (a *API) listSelections(c *gin.Context) {
	c.JSON(http.StatusOK, a.store.SelectionSummaries())
}

// getSelection 返回一条完整的优选记录，包含每个候选节点的延迟数据。
func (a *API) getSelection(c *gin.Context) {
	record, ok := a.store.SelectionByID(c.Param("id"))
	if !ok {
		abortError(c, http.StatusNotFound, "not_found", "优选记录不存在")
		return
	}
	c.JSON(http.StatusOK, record)
}

// clearSelections 清空全部优选记录。
func (a *API) clearSelections(c *gin.Context) {
	if err := a.store.ClearSelections(); err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// deleteSelection 删除单条优选记录。
func (a *API) deleteSelection(c *gin.Context) {
	if err := a.store.DeleteSelection(c.Param("id")); err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
