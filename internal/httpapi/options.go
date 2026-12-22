package httpapi

import (
	"github.com/gin-gonic/gin"

	"frpc-go/internal/store"
)

// 跨页面的下拉框和名称映射只返回必要字段，不授予完整资源列表的权限。
func (a *API) registerOptions(group *gin.RouterGroup) {
	group.GET("/options/providers", func(c *gin.Context) {
		result := []gin.H{}
		for _, p := range a.store.Providers() {
			result = append(result, gin.H{"id": p.ID, "name": p.Name, "kind": p.Kind, "accountName": p.AccountName})
		}
		c.JSON(200, result)
	})
	group.GET("/options/domains", func(c *gin.Context) {
		result := []gin.H{}
		for _, d := range a.store.Domains() {
			result = append(result, gin.H{"id": d.ID, "name": d.Name, "provider": d.Provider, "autoSwitch": d.AutoSwitch, "dnsProxied": d.DNSProxied})
		}
		c.JSON(200, result)
	})
	group.GET("/options/rules", func(c *gin.Context) {
		result := []gin.H{}
		for _, r := range a.store.Rules() {
			nodes := []gin.H{}
			seen := map[string]bool{}
			for _, n := range r.Nodes {
				if !seen[n.ProviderID] {
					seen[n.ProviderID] = true
					nodes = append(nodes, gin.H{"providerId": n.ProviderID, "providerKind": n.ProviderKind})
				}
			}
			item := gin.H{"id": r.ID, "name": r.Name, "nodes": nodes}
			if sel := r.NodeSelector; sel != nil {
				item["nodeSelector"] = gin.H{"providerIds": sel.ProviderIDs, "providerId": sel.ProviderID}
			}
			result = append(result, item)
		}
		c.JSON(200, result)
	})
	group.GET("/options/tunnels", func(c *gin.Context) {
		user := c.MustGet("user").(store.User)
		result := []gin.H{}
		for _, t := range a.store.Tunnels() {
			item := gin.H{"id": t.ID, "name": t.Name}
			if user.Allows("domains") {
				if t.DomainID == "" && !user.Allows("logs") {
					continue
				}
				item["domainId"] = t.DomainID
			}
			if user.Allows("logs") {
				item["remoteName"], item["remoteId"], item["providerName"], item["nodeName"] = t.RemoteName, t.RemoteID, t.ProviderName, t.NodeName
			}
			result = append(result, item)
		}
		c.JSON(200, result)
	})
	group.GET("/options/remote/:id", func(c *gin.Context) {
		tunnels, err := a.tunnels.ExistingRemoteTunnels(c.Request.Context(), c.Param("id"))
		if err != nil {
			a.respondProviderError(c, err)
			return
		}
		result := []gin.H{}
		for _, t := range tunnels {
			result = append(result, gin.H{"id": t.ID, "name": t.Name, "displayName": t.DisplayName, "node": t.Node})
		}
		c.JSON(200, result)
	})
}
