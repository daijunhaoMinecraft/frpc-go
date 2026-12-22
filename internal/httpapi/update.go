package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/update"
)

func RegisterUpdates(router *gin.Engine, service *update.Service) {
	group := router.Group("/api/update", limitJSONBody(maxJSONBody))
	group.GET("", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, service.Status())
	})
	submit := func(c *gin.Context, version string) {
		if err := service.Request(version); err != nil {
			abortError(c, http.StatusConflict, "update_conflict", err.Error())
			return
		}
		c.JSON(http.StatusAccepted, service.Status())
	}
	group.POST("/check", func(c *gin.Context) {
		submit(c, "")
	})
	group.POST("/install", func(c *gin.Context) {
		var req struct {
			Version string `json:"version"`
		}
		if c.ShouldBindJSON(&req) != nil || req.Version == "" {
			abortError(c, http.StatusBadRequest, "invalid_json", "请指定已检查的更新版本")
			return
		}
		submit(c, req.Version)
	})
}
