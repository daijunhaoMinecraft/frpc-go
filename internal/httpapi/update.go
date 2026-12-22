package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/update"
)

// 开发环境允许项目默认的本机 Vite 页面，发布包使用同源 API。
var updateOrigins = func() *http.CrossOriginProtection {
	guard := http.NewCrossOriginProtection()
	for _, origin := range []string{"http://localhost:5173", "http://127.0.0.1:5173", "http://[::1]:5173"} {
		if err := guard.AddTrustedOrigin(origin); err != nil {
			panic(err)
		}
	}
	return guard
}()

func allowUpdateWrite(c *gin.Context) bool {
	if updateOrigins.Check(c.Request) != nil {
		abortError(c, http.StatusForbidden, "cross_origin", "请从控制台同源页面操作更新")
		return false
	}
	return true
}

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
		if allowUpdateWrite(c) {
			submit(c, "")
		}
	})
	group.POST("/install", func(c *gin.Context) {
		if !allowUpdateWrite(c) {
			return
		}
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
