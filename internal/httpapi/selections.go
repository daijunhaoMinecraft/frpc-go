package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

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
