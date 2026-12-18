package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/model"
	"frpc-go/internal/notify"
)

// listNotificationKinds 返回支持的推送渠道类型，供前端渲染类型选择与密钥标签。
func (a *API) listNotificationKinds(c *gin.Context) {
	c.JSON(http.StatusOK, notify.Catalog())
}

// listNotificationChannels 返回全部推送渠道；SendKey / Token 只以 configured 表示是否已配置。
func (a *API) listNotificationChannels(c *gin.Context) {
	c.JSON(http.StatusOK, a.store.NotificationChannels())
}

func (a *API) createNotificationChannel(c *gin.Context) {
	var req model.CreateNotificationChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析推送渠道请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	channel, err := a.store.CreateNotificationChannel(req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已创建推送渠道: %s (%s)", channel.Name, channel.ID)
	c.Header("Location", "/api/notification-channels/"+channel.ID)
	c.JSON(http.StatusCreated, channel)
}

func (a *API) updateNotificationChannel(c *gin.Context) {
	var req model.UpdateNotificationChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	channel, err := a.store.UpdateNotificationChannel(c.Param("id"), req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, channel)
}

func (a *API) deleteNotificationChannel(c *gin.Context) {
	if err := a.store.DeleteNotificationChannel(c.Param("id")); err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// testNotificationChannel 使用渠道已保存的密钥发送一条测试消息。
// 未配置密钥时提示先保存，推送失败按上游错误处理。
func (a *API) testNotificationChannel(c *gin.Context) {
	id := c.Param("id")
	channel, ok := a.store.NotificationChannelByID(id)
	if !ok {
		abortError(c, http.StatusNotFound, "not_found", "推送渠道不存在")
		return
	}
	key := strings.TrimSpace(a.store.NotificationChannelSecret(id))
	if key == "" {
		abortError(c, http.StatusBadRequest, "validation_error", "请先保存 "+notify.SecretLabel(channel.Kind))
		return
	}
	if err := notify.Send(c.Request.Context(), channel.Kind, key, "frpc-go 推送测试", "推送渠道「"+channel.Name+"」已接通。"); err != nil {
		abortError(c, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}
