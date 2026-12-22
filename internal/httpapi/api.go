package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/dns"
	"frpc-go/internal/localports"
	"frpc-go/internal/model"
	"frpc-go/internal/monitor"
	"frpc-go/internal/notify"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/store"
	"frpc-go/internal/telemetry"
	"frpc-go/internal/tunnels"
)

const maxJSONBody = 1 << 20

// New 创建 Gin 引擎，挂载与具体 frp 服务商无关的 REST API，并托管 frontend/dist。
func New(data *store.Store, logger *log.Logger, distDir string, providers *provider.Manager, ruleService *rules.Service, tunnelService *tunnels.Service, telemetryService *telemetry.Service) *gin.Engine {
	return newRouter(data, logger, distDir, providers, ruleService, tunnelService, telemetryService, newLoginGate())
}

func newRouter(data *store.Store, logger *log.Logger, distDir string, providers *provider.Manager, ruleService *rules.Service, tunnelService *tunnels.Service, telemetryService *telemetry.Service, gate *loginGate) *gin.Engine {
	gin.EnableJsonDecoderDisallowUnknownFields()

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery(), securityHeaders(), originGuard(), authorize(data))
	router.HandleMethodNotAllowed = true

	api := &API{store: data, logger: logger, distDir: distDir, providers: providers, rules: ruleService, tunnels: tunnelService, telemetry: telemetryService}
	group := router.Group("/api")
	group.Use(limitJSONBody(maxJSONBody))
	api.registerAccounts(group, gate)
	api.registerOptions(group)
	{
		group.GET("/health", api.health)
		group.GET("/system", api.getSystem)
		group.GET("/service-status", api.getServiceStatus)
		group.POST("/service-status/:id/refresh", api.refreshServiceStatus)
		group.GET("/local-ports", api.listLocalPorts)
		group.GET("/clients", api.listClients)
		group.POST("/clients/:kind", api.installClient)
		group.DELETE("/clients/:kind", api.removeClient)
		group.GET("/clients/:kind/release", api.checkClientRelease)
		group.POST("/clients/:kind/update", api.updateClient)
		group.GET("/settings", api.getSettings)
		group.PATCH("/settings", api.updateSettings)
		group.POST("/settings/notifications/test", api.testNotification)
		group.GET("/provider-catalog", api.getProviderCatalog)

		group.GET("/providers", api.listProviders)
		group.POST("/providers", api.addProvider)
		group.GET("/providers/:id", api.getProvider)
		group.DELETE("/providers/:id", api.deleteProvider)
		group.GET("/providers/:id/profile", api.getProviderProfile)
		group.GET("/providers/:id/traffic", api.getProviderTraffic)
		group.GET("/providers/:id/tunnels", api.listProviderTunnels)
		group.POST("/providers/:id/tunnels/batch/start", api.batchStartProviderTunnels)
		group.POST("/providers/:id/tunnels/batch/stop", api.batchStopProviderTunnels)
		group.POST("/providers/:id/tunnels/:tunnelId/start", api.startProviderTunnel)
		group.POST("/providers/:id/tunnels/:tunnelId/stop", api.stopProviderTunnel)
		group.DELETE("/providers/:id/tunnels/:tunnelId", api.deleteProviderTunnel)
		group.GET("/providers/:id/nodes", api.listProviderNodes)
		group.GET("/traffic-overview", api.getTrafficOverview)
		group.GET("/dashboard/live", api.getDashboardLive)
		group.GET("/nodes", api.listNodes)

		group.POST("/provider-auth-requests", api.createProviderAuthRequest)
		group.GET("/provider-auth-requests/:id", api.pollProviderAuthRequest)
		group.DELETE("/provider-auth-requests/:id", api.cancelProviderAuthRequest)

		group.GET("/process", api.getProcess)
		group.POST("/process", api.startProcess)
		group.DELETE("/process", api.stopProcess)
		group.GET("/process/logs", api.listProcessLogs)
		group.DELETE("/process/logs", api.clearProcessLogs)

		group.GET("/domains", api.listDomains)
		group.POST("/domains", api.createDomain)
		group.POST("/domains/verify", api.verifyDomain)
		group.POST("/domains/zones", api.listDomainZones)
		group.GET("/domains/:id/records", api.listDomainRecords)
		group.POST("/domains/:id/records", api.createDomainRecord)
		group.PUT("/domains/:id/records/:recordId", api.updateDomainRecord)
		group.DELETE("/domains/:id/records/:recordId", api.deleteDomainRecord)
		group.GET("/domains/:id", api.getDomain)
		group.PATCH("/domains/:id", api.updateDomain)
		group.DELETE("/domains/:id", api.deleteDomain)

		group.GET("/selections", api.listSelections)
		group.GET("/selections/live", api.liveSelections)
		group.GET("/selections/:id", api.getSelection)
		group.DELETE("/selections/:id", api.deleteSelection)
		group.DELETE("/selections", api.clearSelections)

		group.GET("/notification-kinds", api.listNotificationKinds)
		group.GET("/notification-channels", api.listNotificationChannels)
		group.POST("/notification-channels", api.createNotificationChannel)
		group.PATCH("/notification-channels/:id", api.updateNotificationChannel)
		group.DELETE("/notification-channels/:id", api.deleteNotificationChannel)
		group.POST("/notification-channels/:id/test", api.testNotificationChannel)

		group.GET("/rules", api.listRules)
		group.POST("/rules", api.createRule)
		group.POST("/rules/node-preview", api.previewRuleNodes)
		group.GET("/rules/:id", api.getRule)
		group.PUT("/rules/:id", api.updateRule)
		group.DELETE("/rules/:id", api.deleteRule)
		group.POST("/rules/:id/refresh-nodes", api.refreshRuleNodes)

		group.GET("/tunnels", api.listTunnels)
		group.POST("/tunnels", api.createTunnel)
		group.POST("/tunnels/random-port", api.randomTunnelPort)
		group.POST("/tunnels/batch/start", api.batchStartTunnels)
		group.POST("/tunnels/batch/stop", api.batchStopTunnels)
		group.GET("/tunnels/:id", api.getTunnel)
		group.GET("/tunnels/:id/detail", api.getTunnelDetail)
		group.PATCH("/tunnels/:id", api.updateTunnel)
		group.PUT("/tunnels/:id", api.editTunnel)
		group.DELETE("/tunnels/:id", api.deleteTunnel)
		group.POST("/tunnels/:id/start", api.startTunnel)
		group.POST("/tunnels/:id/restart", api.restartTunnel)
		group.POST("/tunnels/:id/stop", api.stopTunnel)
		group.PATCH("/tunnels/:id/auto-start", api.setTunnelAutoStart)
	}

	router.NoRoute(api.serveNoRoute)
	router.NoMethod(api.methodNotAllowed)
	return router
}

type API struct {
	store     *store.Store
	logger    *log.Logger
	distDir   string
	providers *provider.Manager
	rules     *rules.Service
	tunnels   *tunnels.Service
	telemetry *telemetry.Service
}

func (a *API) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"time":   time.Now().UTC(),
	})
}

func (a *API) getSystem(c *gin.Context) {
	c.JSON(http.StatusOK, provider.CurrentSystem())
}

func (a *API) getServiceStatus(c *gin.Context) {
	c.JSON(http.StatusOK, monitor.Snapshot(a.store, a.providers))
}

func (a *API) refreshServiceStatus(c *gin.Context) {
	var req struct {
		DNS  bool `json:"dns"`
		Node bool `json:"node"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请指定要刷新的状态")
		return
	}
	if err := monitor.New(a.store, a.providers, a.logger).Refresh(c.Request.Context(), c.Param("id"), req.DNS, req.Node); err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.getServiceStatus(c)
}

func (a *API) getDashboardLive(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	c.JSON(http.StatusOK, a.telemetry.Snapshot(ctx))
}

func (a *API) listLocalPorts(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	ports, err := localports.List(ctx)
	if err != nil {
		abortError(c, http.StatusBadGateway, "local_ports_error", "读取本机监听端口失败")
		return
	}
	c.JSON(http.StatusOK, ports)
}

func (a *API) listClients(c *gin.Context) {
	c.JSON(http.StatusOK, a.providers.Clients())
}

func (a *API) installClient(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	client, err := a.providers.InstallClient(ctx, c.Param("kind"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, client)
}

func (a *API) removeClient(c *gin.Context) {
	if err := a.providers.RemoveClient(c.Param("kind")); err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *API) checkClientRelease(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	release, err := a.providers.CheckClientRelease(ctx, c.Param("kind"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, release)
}

func (a *API) updateClient(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	client, err := a.providers.UpdateClient(ctx, c.Param("kind"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, client)
}

func (a *API) getSettings(c *gin.Context) {
	c.JSON(http.StatusOK, a.store.Settings())
}

func (a *API) updateSettings(c *gin.Context) {
	var req model.UpdateSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	if (req.ServerChanEnabled != nil || req.ServerChanSendKey != nil) && !c.MustGet("user").(store.User).Allows("notifications") {
		abortError(c, 403, "forbidden", "当前账户没有推送渠道权限")
		return
	}
	settings, err := a.store.UpdateSettings(req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

func (a *API) testNotification(c *gin.Context) {
	key, _ := a.store.ServerChan()
	if key == "" {
		abortError(c, http.StatusBadRequest, "validation_error", "请先保存 Server 酱 Max SendKey")
		return
	}
	if err := notify.Send(c.Request.Context(), model.NotificationKindServerChan, key, "frpc-go 推送测试", "Server 酱 Max 推送已接通。"); err != nil {
		abortError(c, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *API) getProviderCatalog(c *gin.Context) {
	c.JSON(http.StatusOK, a.providers.Catalog())
}

func (a *API) listProviders(c *gin.Context) {
	c.JSON(http.StatusOK, a.store.Providers())
}

func (a *API) addProvider(c *gin.Context) {
	var req model.CreateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析添加提供商请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	account, err := a.providers.Login(c.Request.Context(), req.Provider, req.AuthType, req.Credentials)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已添加提供商账户: %s (%s/%s)", account.Name, account.Kind, account.ID)
	c.Header("Location", "/api/providers/"+account.ID)
	c.JSON(http.StatusCreated, account)
}

func (a *API) getProvider(c *gin.Context) {
	account, ok := a.store.ProviderByID(c.Param("id"))
	if !ok {
		abortError(c, http.StatusNotFound, "provider_not_found", "提供商账户不存在")
		return
	}
	c.JSON(http.StatusOK, account)
}

func (a *API) getProviderProfile(c *gin.Context) {
	detail, err := a.providers.AccountDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

func (a *API) getProviderTraffic(c *gin.Context) {
	days := 30
	if raw := strings.TrimSpace(c.Query("days")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 32 {
			abortError(c, http.StatusBadRequest, "validation_error", "days 必须是 1-32 之间的整数")
			return
		}
		days = parsed
	}
	history, err := a.providers.AccountTrafficHistory(c.Request.Context(), c.Param("id"), days)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, history)
}

// getTrafficOverview 汇总所有账户最近的每日流量。单个账户读取失败不会让整体请求失败，
// 错误只出现在对应账户的 error 字段，前端仍可展示其他账户的数据。
func (a *API) getTrafficOverview(c *gin.Context) {
	days := 7
	if raw := strings.TrimSpace(c.Query("days")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 32 {
			abortError(c, http.StatusBadRequest, "validation_error", "days 必须是 1-32 之间的整数")
			return
		}
		days = parsed
	}
	c.JSON(http.StatusOK, a.providers.TrafficOverview(c.Request.Context(), days))
}

func (a *API) deleteProvider(c *gin.Context) {
	id := c.Param("id")
	account, ok := a.store.ProviderByID(id)
	if !ok {
		abortError(c, http.StatusNotFound, "provider_not_found", "提供商账户不存在")
		return
	}
	if a.providers.IsProviderRunning(id) {
		abortError(c, http.StatusConflict, "conflict", "该账户的 frpc 正在运行，请先停止隧道")
		return
	}
	if err := a.store.DeleteProvider(id); err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已删除提供商账户: %s (%s/%s)", account.Name, account.Kind, account.ID)
	c.Status(http.StatusNoContent)
}

func (a *API) listProviderTunnels(c *gin.Context) {
	tunnels, err := a.tunnels.ExistingRemoteTunnels(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, tunnels)
}

func (a *API) startProviderTunnel(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Minute)
	defer cancel()
	status, err := a.tunnels.StartExistingRemoteTunnel(ctx, c.Param("id"), c.Param("tunnelId"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已启动服务商原有隧道: %s/%s", c.Param("id"), c.Param("tunnelId"))
	c.JSON(http.StatusOK, status)
}

func (a *API) batchStartProviderTunnels(c *gin.Context) {
	var req model.BatchProviderTunnelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Minute)
	defer cancel()
	status, err := a.tunnels.StartExistingRemoteTunnels(ctx, c.Param("id"), req.TunnelIDs)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已启动服务商原有隧道: %s (%d 条)", c.Param("id"), len(req.TunnelIDs))
	c.JSON(http.StatusOK, status)
}

func (a *API) stopProviderTunnel(c *gin.Context) {
	status, err := a.tunnels.StopExistingRemoteTunnel(c.Param("id"), c.Param("tunnelId"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已停止服务商原有隧道: %s/%s", c.Param("id"), c.Param("tunnelId"))
	c.JSON(http.StatusOK, status)
}

func (a *API) batchStopProviderTunnels(c *gin.Context) {
	var req model.BatchProviderTunnelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	status, err := a.tunnels.StopExistingRemoteTunnels(c.Param("id"), req.TunnelIDs)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已停止服务商原有隧道: %s (%d 条)", c.Param("id"), len(req.TunnelIDs))
	c.JSON(http.StatusOK, status)
}

func (a *API) deleteProviderTunnel(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	if err := a.tunnels.DeleteExistingRemoteTunnel(ctx, c.Param("id"), c.Param("tunnelId")); err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已删除服务商原有隧道: %s/%s", c.Param("id"), c.Param("tunnelId"))
	c.Status(http.StatusNoContent)
}

func (a *API) listProviderNodes(c *gin.Context) {
	nodes, err := a.providers.Nodes(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, nodes)
}

func (a *API) listNodes(c *gin.Context) {
	nodes, err := a.providers.AllNodes(c.Request.Context())
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, nodes)
}

func (a *API) createProviderAuthRequest(c *gin.Context) {
	var req model.CreateProviderAuthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析提供商授权请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	challenge, err := a.providers.BeginAuth(c.Request.Context(), req.Provider, req.Method, req.Credentials)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.Header("Location", "/api/provider-auth-requests/"+challenge.RequestID)
	c.JSON(http.StatusCreated, challenge)
}

func (a *API) pollProviderAuthRequest(c *gin.Context) {
	result, err := a.providers.PollAuth(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *API) cancelProviderAuthRequest(c *gin.Context) {
	a.providers.CancelAuth(c.Param("id"))
	c.Status(http.StatusNoContent)
}

func (a *API) getProcess(c *gin.Context) {
	c.JSON(http.StatusOK, a.providers.ProcessStatus())
}

func (a *API) startProcess(c *gin.Context) {
	var req model.StartProcessRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析进程启动请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	status, err := a.tunnels.StartProviderProcess(c.Request.Context(), req.ProviderID, req.TunnelIDs)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	a.logger.Printf("已启动 frpc 进程: %s (%s), PID %d", status.ProviderName, status.ProviderID, status.PID)
	c.Header("Location", "/api/process")
	c.JSON(http.StatusCreated, status)
}

func (a *API) stopProcess(c *gin.Context) {
	providerID := strings.TrimSpace(c.Query("providerId"))
	if providerID == "" {
		providerID = a.providers.ProcessStatus().ProviderID
	}
	if providerID == "" {
		abortError(c, http.StatusBadRequest, "validation_error", "providerId 为必填项")
		return
	}
	if err := a.tunnels.StopProviderProcess(providerID); err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("frpc 进程已停止: %s", providerID)
	c.Status(http.StatusNoContent)
}

func (a *API) listProcessLogs(c *gin.Context) {
	query := provider.LogQuery{}
	if raw := strings.TrimSpace(c.Query("after")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			abortError(c, http.StatusBadRequest, "validation_error", "after 必须是非负整数")
			return
		}
		query.After = parsed
	}
	query.Tunnel = strings.TrimSpace(c.Query("tunnel"))
	if raw := strings.TrimSpace(c.Query("general")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			abortError(c, http.StatusBadRequest, "validation_error", "general 必须是布尔值")
			return
		}
		query.General = parsed
	}
	if query.General && query.Tunnel != "" {
		abortError(c, http.StatusBadRequest, "validation_error", "tunnel 与 general 不能同时指定")
		return
	}
	c.JSON(http.StatusOK, a.providers.ProcessLogs(query))
}

func (a *API) clearProcessLogs(c *gin.Context) {
	a.providers.ClearProcessLogs()
	c.Status(http.StatusNoContent)
}

func (a *API) respondProviderError(c *gin.Context, err error) {
	var validation *provider.ValidationError
	if errors.As(err, &validation) {
		abortError(c, http.StatusBadRequest, "validation_error", validation.Message)
		return
	}

	var unauthorized *provider.UnauthorizedError
	if errors.As(err, &unauthorized) {
		abortError(c, http.StatusUnauthorized, "unauthorized", unauthorized.Message)
		return
	}

	var conflict *provider.ConflictError
	if errors.As(err, &conflict) {
		abortError(c, http.StatusConflict, "conflict", conflict.Message)
		return
	}

	var notFound *provider.NotFoundError
	if errors.As(err, &notFound) {
		abortError(c, http.StatusNotFound, "not_found", notFound.Message)
		return
	}

	var rateLimit *provider.RateLimitError
	if errors.As(err, &rateLimit) {
		abortError(c, http.StatusTooManyRequests, "rate_limited", rateLimit.Message)
		return
	}

	var upstream *provider.UpstreamError
	if errors.As(err, &upstream) {
		abortError(c, http.StatusBadGateway, "upstream_error", upstream.Message)
		return
	}

	var storeValidation *store.ValidationError
	if errors.As(err, &storeValidation) {
		abortError(c, http.StatusBadRequest, "validation_error", storeValidation.Message)
		return
	}

	a.logger.Printf("提供商操作失败: %v", err)
	abortError(c, http.StatusInternalServerError, "internal_error", "提供商操作失败，请查看后端日志")
}

func (a *API) listDomains(c *gin.Context) {
	c.JSON(http.StatusOK, a.store.Domains())
}

func (a *API) domainDNSAccess(c *gin.Context) (model.Domain, model.DNSCredentials, bool) {
	domain, credentials, ok := a.store.DomainDNSConfig(c.Param("id"))
	if !ok {
		abortError(c, http.StatusNotFound, "domain_not_found", "域名不存在")
		return model.Domain{}, model.DNSCredentials{}, false
	}
	return domain, credentials, true
}

func (a *API) listDomainRecords(c *gin.Context) {
	domain, credentials, ok := a.domainDNSAccess(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	records, err := dns.ListRecords(ctx, domain, credentials)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, records)
}

func (a *API) createDomainRecord(c *gin.Context) {
	domain, credentials, ok := a.domainDNSAccess(c)
	if !ok {
		return
	}
	var req dns.RecordInput
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	record, err := dns.SaveRecord(ctx, domain, credentials, req, "")
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.Header("Location", "/api/domains/"+domain.ID+"/records/"+record.ID)
	c.JSON(http.StatusCreated, record)
}

func (a *API) updateDomainRecord(c *gin.Context) {
	domain, credentials, ok := a.domainDNSAccess(c)
	if !ok {
		return
	}
	var req dns.RecordInput
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	record, err := dns.SaveRecord(ctx, domain, credentials, req, c.Param("recordId"))
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, record)
}

func (a *API) deleteDomainRecord(c *gin.Context) {
	domain, credentials, ok := a.domainDNSAccess(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	if err := dns.DeleteRecord(ctx, domain, credentials, c.Param("recordId")); err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// 读取区域和检查权限均可使用一次性凭据或域名原有的凭据。
// 已保存的凭据只能用于保存时的服务商。
func (a *API) domainAccess(c *gin.Context) (model.Domain, model.DNSCredentials, bool) {
	var req struct {
		DomainID         string  `json:"domainId"`
		Provider         string  `json:"provider"`
		Name             string  `json:"name"`
		ZoneID           *string `json:"zoneId"`
		APIToken         string  `json:"apiToken"`
		CredentialID     string  `json:"credentialId"`
		CredentialSecret string  `json:"credentialSecret"`
	}
	var domain model.Domain
	var credentials model.DNSCredentials
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON")
		return domain, credentials, false
	}
	kind := dns.ProviderName(req.Provider)
	if id := strings.TrimSpace(req.DomainID); id != "" {
		var found bool
		domain, credentials, found = a.store.DomainDNSConfig(id)
		if !found {
			abortError(c, http.StatusNotFound, "domain_not_found", "域名不存在")
			return domain, credentials, false
		}
		if strings.TrimSpace(req.Provider) != "" && kind != domain.Provider {
			abortError(c, http.StatusBadRequest, "validation_error", "请选择该域名已配置的 DNS 服务商")
			return domain, credentials, false
		}
	} else {
		domain.Provider = kind
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		domain.Name = name
	}
	if req.ZoneID != nil {
		domain.ZoneID = strings.TrimSpace(*req.ZoneID)
	}
	if domain.ID == "" || req.CredentialID != "" || req.CredentialSecret != "" || req.APIToken != "" {
		var err error
		credentials, err = dns.Credentials(domain.Provider, req.CredentialID, req.CredentialSecret, req.APIToken)
		if err != nil {
			a.respondProviderError(c, err)
			return domain, credentials, false
		}
	}
	return domain, credentials, true
}

func (a *API) listDomainZones(c *gin.Context) {
	domain, credentials, ok := a.domainAccess(c)
	if !ok {
		return
	}
	zones, err := dns.ListZones(c.Request.Context(), domain.Provider, credentials)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, zones)
}

func (a *API) createDomain(c *gin.Context) {
	var req model.CreateDomainRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Print("解析域名请求失败")
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	domain, err := a.store.CreateDomain(req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}

	c.Header("Location", "/api/domains/"+domain.ID)
	a.logger.Printf("已添加 %s 域名: %s (%s)", domain.Provider, domain.Name, domain.ID)
	c.JSON(http.StatusCreated, domain)
}

func (a *API) getDomain(c *gin.Context) {
	domain, ok := a.store.DomainByID(c.Param("id"))
	if !ok {
		abortError(c, http.StatusNotFound, "domain_not_found", "域名不存在")
		return
	}
	c.JSON(http.StatusOK, domain)
}

func (a *API) updateDomain(c *gin.Context) {
	var req model.UpdateDomainRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON")
		return
	}
	domain, err := a.tunnels.UpdateDomain(c.Param("id"), req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, domain)
}

func (a *API) verifyDomain(c *gin.Context) {
	domain, credentials, ok := a.domainAccess(c)
	if !ok {
		return
	}
	if domain.Name == "" && (domain.Provider != "cloudflare" || domain.ZoneID == "") {
		abortError(c, http.StatusBadRequest, "validation_error", "请填写域名")
		return
	}
	if err := dns.ValidateSettings(domain); err != nil {
		a.respondProviderError(c, err)
		return
	}
	report := dns.Verify(c.Request.Context(), domain, credentials)
	report.DomainID = domain.ID
	c.JSON(http.StatusOK, report)
}

func (a *API) deleteDomain(c *gin.Context) {
	id := c.Param("id")
	if err := a.store.DeleteDomain(id); err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已删除域名: %s", id)
	c.Status(http.StatusNoContent)
}

func (a *API) listRules(c *gin.Context) {
	c.JSON(http.StatusOK, a.store.Rules())
}

func (a *API) createRule(c *gin.Context) {
	var req model.CreateRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析规则请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	rule, err := a.rules.Create(c.Request.Context(), req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}

	a.logRule(rule)
	c.Header("Location", "/api/rules/"+rule.ID)
	c.JSON(http.StatusCreated, rule)
}

// previewRuleNodes 预览规则正则命中的节点。
// 传入 nodes 时按名称/标题/简介三个正则同时匹配，并返回请求中的 key；
// 只传 names 时保持旧行为，只按 pattern 匹配名称并返回名称列表。
func (a *API) previewRuleNodes(c *gin.Context) {
	var req struct {
		Pattern            string   `json:"pattern"`
		TitlePattern       string   `json:"titlePattern"`
		DescriptionPattern string   `json:"descriptionPattern"`
		Names              []string `json:"names"`
		Nodes              []struct {
			Key         string `json:"key"`
			Name        string `json:"name"`
			Comments    string `json:"comments"`
			Description string `json:"description"`
		} `json:"nodes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	// 新前端总是携带 nodes 字段（即使为空数组），旧接口只传 names，
	// 因此用 nil 判断请求模式，避免空候选时误走旧分支。
	if req.Nodes != nil {
		matcher, err := rules.NodeFieldMatcher(model.RuleNodeSelector{
			Pattern:            req.Pattern,
			TitlePattern:       req.TitlePattern,
			DescriptionPattern: req.DescriptionPattern,
		})
		if err != nil {
			a.respondStoreError(c, err)
			return
		}
		matched := make([]string, 0, len(req.Nodes))
		for _, node := range req.Nodes {
			if matcher(rules.NodeFields{Name: node.Name, Comments: node.Comments, Description: node.Description}) {
				matched = append(matched, node.Key)
			}
		}
		c.JSON(http.StatusOK, gin.H{"matched": matched})
		return
	}
	names, err := rules.PreviewNodeNames(req.Pattern, req.Names)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, names)
}

func (a *API) refreshRuleNodes(c *gin.Context) {
	rule, err := a.rules.Refresh(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, rule)
}

func (a *API) updateRule(c *gin.Context) {
	var req model.UpdateRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析规则请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	rule, err := a.rules.Update(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已更新节点调度规则: %s (%s)，当前 %d 个节点", rule.Name, rule.ID, len(rule.Nodes))
	c.JSON(http.StatusOK, rule)
}

func (a *API) deleteRule(c *gin.Context) {
	id := c.Param("id")
	if err := a.rules.Delete(id); err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已删除节点调度规则: %s", id)
	c.Status(http.StatusNoContent)
}

func (a *API) getRule(c *gin.Context) {
	rule, ok := a.store.RuleByID(c.Param("id"))
	if !ok {
		abortError(c, http.StatusNotFound, "rule_not_found", "规则不存在")
		return
	}
	c.JSON(http.StatusOK, rule)
}

func (a *API) listTunnels(c *gin.Context) {
	c.JSON(http.StatusOK, a.tunnels.List())
}

func (a *API) createTunnel(c *gin.Context) {
	var req model.CreateTunnelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析穿透请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	tunnel, err := a.store.CreateTunnel(req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}

	a.logTunnel(tunnel)
	c.Header("Location", "/api/tunnels/"+tunnel.ID)
	c.JSON(http.StatusCreated, tunnel)
}

func (a *API) randomTunnelPort(c *gin.Context) {
	var req struct {
		Protocol      string `json:"protocol"`
		TunnelID      string `json:"tunnelId"`
		RuleID        string `json:"ruleId"`
		NodeMode      string `json:"nodeMode"`
		ProviderID    string `json:"providerId"`
		NodeID        string `json:"nodeId"`
		MatchTunnelID string `json:"matchTunnelId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	port, err := a.tunnels.RandomRemotePort(ctx, req.Protocol, req.TunnelID, req.RuleID, req.NodeMode, req.ProviderID, req.NodeID, req.MatchTunnelID)
	if err != nil {
		a.respondProviderError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"port": port})
}

func (a *API) getTunnel(c *gin.Context) {
	tunnel, ok := a.tunnels.Get(c.Param("id"))
	if !ok {
		abortError(c, http.StatusNotFound, "tunnel_not_found", "穿透不存在")
		return
	}
	c.JSON(http.StatusOK, tunnel)
}

// getTunnelDetail 返回「隧道管理」详情抽屉的数据：运行状态、连接数、账户流量、
// frpc 配置文件与最近优选记录。附加信息单项失败只体现在对应字段的 error 上。
func (a *API) getTunnelDetail(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	detail, err := a.tunnels.Detail(ctx, c.Param("id"))
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	user := c.MustGet("user").(store.User)
	if !user.Allows("selections") {
		detail.Selections = []model.SelectionSummary{}
	}
	if !user.Allows("providers") && !user.Allows("dashboard") {
		detail.Traffic = tunnels.TunnelTraffic{Error: "当前账户没有流量查看权限"}
	}
	c.JSON(http.StatusOK, detail)
}

func (a *API) updateTunnel(c *gin.Context) {
	var req model.UpdateTunnelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.logger.Printf("解析穿透更新请求失败: %v", err)
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}

	tunnel, err := a.tunnels.AssignRule(c.Param("id"), req.RuleID)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}

	ruleName := "未分配"
	if tunnel.RuleName != "" {
		ruleName = tunnel.RuleName
	}
	a.logger.Printf("穿透调度规则已更新: %s (%s) -> %s", tunnel.Name, tunnel.ID, ruleName)
	c.JSON(http.StatusOK, tunnel)
}

func (a *API) editTunnel(c *gin.Context) {
	var body struct {
		model.EditTunnelRequest
		RuleID *string `json:"ruleId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	req := body.EditTunnelRequest
	if body.RuleID != nil {
		req.RuleID, req.RuleIDProvided = *body.RuleID, true
	}
	tunnel, err := a.tunnels.Update(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, tunnel)
}

func (a *API) startTunnel(c *gin.Context) {
	tunnel, err := a.tunnels.Start(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, tunnel)
}

func (a *API) restartTunnel(c *gin.Context) {
	var req struct {
		Mode string `json:"mode"`
	}
	if c.Request.ContentLength != 0 && c.ShouldBindJSON(&req) != nil ||
		req.Mode != "" && req.Mode != "current" && req.Mode != "reselect" {
		abortError(c, http.StatusBadRequest, "validation_error", "重启模式必须是 current 或 reselect")
		return
	}
	tunnel, err := a.tunnels.Restart(c.Request.Context(), c.Param("id"), req.Mode == "reselect")
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, tunnel)
}

func (a *API) stopTunnel(c *gin.Context) {
	tunnel, err := a.tunnels.Stop(c.Param("id"))
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, tunnel)
}

func (a *API) setTunnelAutoStart(c *gin.Context) {
	var req struct {
		AutoStart *bool `json:"autoStart"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.AutoStart == nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是包含 autoStart 布尔值的合法 JSON")
		return
	}
	tunnel, err := a.tunnels.SetAutoStart(c.Param("id"), *req.AutoStart)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("隧道自启动设置已更新: %s (%s) -> %v", tunnel.Name, tunnel.ID, tunnel.AutoStart)
	c.JSON(http.StatusOK, tunnel)
}

func (a *API) batchStartTunnels(c *gin.Context) {
	var req model.BatchTunnelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Minute)
	defer cancel()
	tunnels, err := a.tunnels.StartMany(ctx, req.IDs)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已批量启动受管隧道: %d 条", len(tunnels))
	c.JSON(http.StatusOK, tunnels)
}

func (a *API) batchStopTunnels(c *gin.Context) {
	var req model.BatchTunnelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortError(c, http.StatusBadRequest, "invalid_json", "请求体必须是合法的 JSON，且不能包含未知字段")
		return
	}
	tunnels, err := a.tunnels.StopMany(req.IDs)
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	a.logger.Printf("已批量停止受管隧道: %d 条", len(tunnels))
	c.JSON(http.StatusOK, tunnels)
}

func (a *API) deleteTunnel(c *gin.Context) {
	if err := a.tunnels.Delete(c.Request.Context(), c.Param("id")); err != nil {
		a.respondStoreError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *API) logTunnel(tunnel model.Tunnel) {
	a.logger.Printf("收到穿透创建请求: %s (%s)", tunnel.Name, tunnel.ID)
	a.logger.Printf("  协议: %s", strings.ToUpper(tunnel.Protocol))
	ruleLabel := "未分配（可在穿透卡片中选择）"
	if tunnel.RuleName != "" {
		ruleLabel = tunnel.RuleName
	}
	a.logger.Printf("  调度规则: %s", ruleLabel)
	a.logger.Printf("  内网目标: %s:%d", tunnel.LocalIP, tunnel.LocalPort)
	if tunnel.Hostname != "" {
		a.logger.Printf("  访问域名: %s://%s", tunnel.Protocol, tunnel.Hostname)
	}
	if tunnel.Description != "" {
		a.logger.Printf("  详情: %s", tunnel.Description)
	}
	a.logger.Printf("  创建时间: %s", tunnel.CreatedAt.Format(time.RFC3339))
}

func (a *API) logRule(rule model.Rule) {
	a.logger.Printf("已创建节点调度规则: %s (%s)", rule.Name, rule.ID)
	if rule.ScheduleEnabled {
		a.logger.Printf("  定时触发: %s", rule.Cron)
	} else {
		a.logger.Printf("  定时触发: 关闭")
	}
	if rule.LivenessEnabled {
		a.logger.Printf("  存活检测: %s", rule.LivenessCron)
	} else {
		a.logger.Printf("  存活检测: 关闭")
	}
	a.logger.Printf("  节点选择方式: %s", ruleStrategyLabel(rule.Strategy))
	if rule.Strategy == model.RuleStrategySpeed {
		a.logger.Printf("  速度检测方式: %s", speedProbeLabel(rule.EffectiveSpeedProbe()))
	}
	names := make([]string, 0, len(rule.Nodes))
	for _, node := range rule.Nodes {
		names = append(names, node.ProviderName+"/"+node.NodeName)
	}
	a.logger.Printf("  节点选择: %d 个（%s）", len(rule.Nodes), strings.Join(names, ", "))
	a.logger.Printf("  创建时间: %s", rule.CreatedAt.Format(time.RFC3339))
}

func ruleStrategyLabel(strategy string) string {
	switch strategy {
	case model.RuleStrategyRandom:
		return "随机选择"
	case model.RuleStrategySpeed:
		return "连接速度（选择延迟最低的节点）"
	default:
		return strategy
	}
}

func speedProbeLabel(probe string) string {
	if probe == model.RuleSpeedProbePing {
		return "Ping"
	}
	return "TCPing"
}

func (a *API) respondStoreError(c *gin.Context, err error) {
	var validation *store.ValidationError
	if errors.As(err, &validation) {
		abortError(c, http.StatusBadRequest, "validation_error", validation.Message)
		return
	}

	var conflict *store.ConflictError
	if errors.As(err, &conflict) {
		abortError(c, http.StatusConflict, "conflict", conflict.Message)
		return
	}

	var notFound *store.NotFoundError
	if errors.As(err, &notFound) {
		abortError(c, http.StatusNotFound, "not_found", notFound.Message)
		return
	}

	a.respondProviderError(c, err)
}

func (a *API) methodNotAllowed(c *gin.Context) {
	if isAPIPath(c.Request.URL.Path) {
		abortError(c, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不被允许")
		return
	}
	c.String(http.StatusMethodNotAllowed, "method not allowed")
}

func (a *API) serveNoRoute(c *gin.Context) {
	if isAPIPath(c.Request.URL.Path) {
		abortError(c, http.StatusNotFound, "not_found", "API 路径不存在")
		return
	}

	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.Header("Allow", "GET, HEAD")
		c.String(http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	indexPath := filepath.Join(a.distDir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		a.logger.Printf("未找到前端构建产物: %s", indexPath)
		c.Data(http.StatusServiceUnavailable, "text/html; charset=utf-8", []byte(notBuiltPage))
		return
	}

	relativePath := cleanRelativePath(c.Request.URL.Path)
	if relativePath != "" {
		filePath := filepath.Join(a.distDir, filepath.FromSlash(relativePath))
		if withinDir(a.distDir, filePath) {
			if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
				setCacheHeader(c, relativePath)
				c.File(filePath)
				return
			}
		}

		// 缺失的构建资源返回 404，不能让 index.html 冒充静态文件。
		if strings.HasPrefix(relativePath, "assets/") {
			c.Status(http.StatusNotFound)
			return
		}
	}

	c.Header("Cache-Control", "no-cache")
	c.File(indexPath)
}

func cleanRelativePath(requestPath string) string {
	normalized := strings.ReplaceAll(requestPath, `\`, "/")
	cleaned := path.Clean("/" + normalized)
	relative := strings.TrimPrefix(cleaned, "/")
	if relative == "." {
		return ""
	}
	return relative
}

func withinDir(baseDir, targetPath string) bool {
	base, err := filepath.Abs(baseDir)
	if err != nil {
		return false
	}
	target, err := filepath.Abs(targetPath)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func setCacheHeader(c *gin.Context, relativePath string) {
	if strings.HasPrefix(relativePath, "assets/") {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	c.Header("Cache-Control", "no-cache")
}

func isAPIPath(requestPath string) bool {
	return requestPath == "/api" || strings.HasPrefix(requestPath, "/api/")
}

func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "same-origin")
		c.Next()
	}
}

func limitJSONBody(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}

func abortError(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"error": gin.H{
			"code":    code,
			"message": message,
		},
	})
}

const notBuiltPage = `<!doctype html>
<html lang="zh-CN">
<head><meta charset="utf-8"><title>frpc 控制台尚未构建</title></head>
<body style="font-family:system-ui,sans-serif;max-width:720px;margin:80px auto;padding:0 24px;line-height:1.7">
  <h1>前端尚未构建</h1>
  <p>请先在 <code>frontend/</code> 目录执行：</p>
  <pre style="padding:16px;background:#f5f5f5;border-radius:8px"><code>npm install
npm run build</code></pre>
  <p>构建完成后重新访问本页面。API 服务仍运行在 <code>/api/</code>。</p>
</body>
</html>`
