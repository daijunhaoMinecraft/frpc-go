package monitor

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/store"
)

const dnsTimeout = 4 * time.Second

func isWebTunnel(tunnel model.Tunnel) bool {
	return (tunnel.Protocol == "http" || tunnel.Protocol == "https") && tunnel.Hostname != ""
}

// 快照和调度使用相同的失效条件。只读快照不发起网络请求。
func currentDNSCheck(data *store.Store, tunnel model.Tunnel, runtime tunnelRuntimeState, server string) model.ServiceDNSCheck {
	domain, _ := data.DomainByID(tunnel.DomainID)
	last, ok := data.DNSCheck(tunnel.ID)
	if ok && last.Hostname == tunnel.Hostname && last.Target == tunnel.NodeHostname &&
		last.Server == server && last.Proxied == domain.DNSProxied &&
		(runtime.startedAt == nil || !last.CheckedAt.Before(*runtime.startedAt)) {
		return last
	}
	return model.ServiceDNSCheck{
		Hostname: tunnel.Hostname, Target: tunnel.NodeHostname,
		Server: server, Proxied: domain.DNSProxied,
	}
}

func (s *Service) checkDNSDue(ctx context.Context, now time.Time) {
	settings := s.store.Settings()
	interval := time.Duration(settings.DNSCheckIntervalSeconds) * time.Second
	runtimes := runningTunnels(s.providers)
	resolver := dnsResolver(settings.DNSCheckServer)
	slots := make(chan struct{}, probeWorkers)
	var workers sync.WaitGroup
	defer workers.Wait()
	for _, tunnel := range s.store.Tunnels() {
		runtime := runtimes[tunnelRuntimeKey(tunnel)]
		if !runtime.active || !isWebTunnel(tunnel) {
			continue
		}
		check := currentDNSCheck(s.store, tunnel, runtime, settings.DNSCheckServer)
		if !check.CheckedAt.IsZero() && now.Before(check.CheckedAt.Add(interval)) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		workers.Go(func() {
			defer func() { <-slots }()
			refreshDNS(ctx, s.store, resolver, tunnel, check, now)
		})
	}
}

func refreshDNS(ctx context.Context, data *store.Store, resolver *net.Resolver, tunnel model.Tunnel, check model.ServiceDNSCheck, now time.Time) {
	queryCtx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	check.CheckedAt = now.UTC()
	check.Synced, check.Message = checkDNS(queryCtx, resolver, &check)
	if ctx.Err() == nil {
		data.SaveDNSCheck(tunnel, check)
	}
}

func dnsResolver(server string) *net.Resolver {
	if server == "" {
		return net.DefaultResolver
	}
	if _, err := netip.ParseAddr(server); err == nil {
		server = net.JoinHostPort(server, "53")
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, server)
		},
	}
}

func checkDNS(ctx context.Context, resolver *net.Resolver, check *model.ServiceDNSCheck) (bool, string) {
	// 使用绝对域名，避免系统搜索后缀影响结果。
	actual, err := resolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(check.Hostname, ".")+".")
	if err != nil || len(actual) == 0 {
		return false, "尚未解析到地址或 DNS 服务器未响应"
	}
	if check.Target == "" {
		check.ResolvedIP = actual[0].Unmap().String()
		return true, "节点未提供地址，仅检查域名能否解析"
	}
	if check.Proxied {
		return true, "代理已开启，仅确认域名可解析，无法核对源站"
	}
	// 节点可能是 A/AAAA 地址或 CNAME 目标。后者使用同一服务器比较最终地址，
	// 也兼容根域名的 CNAME 展平。
	var expected []netip.Addr
	if ip, err := netip.ParseAddr(check.Target); err == nil {
		expected = []netip.Addr{ip}
	} else {
		expected, err = resolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(check.Target, ".")+".")
		if err != nil || len(expected) == 0 {
			return false, "暂时无法解析节点域名"
		}
	}
	for _, got := range actual {
		for _, want := range expected {
			if got.Unmap() == want.Unmap() {
				return true, ""
			}
		}
	}
	return false, "域名解析结果与当前节点地址不一致"
}
