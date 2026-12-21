package provider

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"

	"frpc-go/internal/model"
)

func (m *Manager) CanProvisionTunnel(accountID string) bool {
	_, adapter, err := m.adapterForProvider(accountID)
	if err != nil || !adapter.Capabilities().Process {
		return false
	}
	if client, ok := adapter.(ClientManager); ok {
		if !client.ClientStatus().Supported {
			return false
		}
	} else if !adapter.ProcessStatus().ClientReady {
		return false
	}
	_, ok := adapter.(TunnelProvisioner)
	return ok
}

// DeployTunnel 串行执行停止、删除、创建、启动，并在失败时返回最后已知的远程绑定。
func (m *Manager) DeployTunnel(ctx context.Context, tunnel model.Tunnel, node NodeWithProvider, saveBinding func(model.Tunnel) error, syncDNS func(context.Context) error, readyPattern *regexp.Regexp, onReady func(model.Tunnel)) (model.Tunnel, error) {
	m.processMu.Lock()
	defer m.processMu.Unlock()

	if err := ctx.Err(); err != nil {
		return tunnel, err
	}
	ownProcess := m.IsLocalTunnelRunning(tunnel.ID) || m.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID)
	sameNode := tunnel.ProviderID == node.ProviderID && tunnel.NodeID == node.ID
	if ownProcess && sameNode {
		if syncDNS != nil {
			if err := syncDNS(ctx); err != nil {
				return tunnel, err
			}
		}
		if tunnel.Hostname != "" && node.Hostname != "" {
			tunnel.NodeHostname = node.Hostname
		}
		return tunnel, nil
	}

	account, provisioner, err := m.tunnelProvisioner(node.ProviderID)
	if err != nil {
		return tunnel, err
	}
	if adapter, ok := m.adapterForKind(account.Kind); ok {
		if client, ok := adapter.(ClientManager); ok {
			if _, err := client.InstallClient(ctx); err != nil {
				return tunnel, err
			}
		}
	}
	spec := tunnelSpec(tunnel)
	spec.Node = node.Node
	autoRemotePort := (tunnel.Protocol == "tcp" || tunnel.Protocol == "udp") && tunnel.RemotePortMode == model.RemotePortAuto
	var previous TunnelProvisioner
	if tunnel.ProviderID != "" && (!sameNode || autoRemotePort) {
		_, previous, err = m.tunnelProvisioner(tunnel.ProviderID)
		if err != nil {
			return tunnel, err
		}
	}
	if ownProcess {
		if err := m.stopManagedProcessLocked(tunnel.ID, tunnel.ProviderID, []string{tunnel.RemoteID}); err != nil {
			return tunnel, err
		}
		tunnel.Status = "stopped"
	}
	if previous != nil {
		// 上一次候选创建失败时 RemoteID 为空，清理失败不应阻塞切换到下一个账户或节点。
		if err := previous.RemoveTunnel(ctx, tunnel.ProviderID, tunnelSpec(tunnel), tunnel.RemoteID); err != nil && tunnel.RemoteID != "" {
			return tunnel, err
		}
		tunnel.RemoteID = ""
		tunnel.RemoteAddress = ""
		tunnel.RemoteName = ""
		spec.LegacyName = ""
	}
	if autoRemotePort {
		// 每次启动随机端口隧道时清空上次端口，让适配器在选定节点后重新分配。
		tunnel.RemotePort = 0
		spec.RemotePort = 0
	}
	if tunnel.RemoteName == "" || tunnel.RemoteName == spec.LegacyName {
		var name [6]byte
		if _, err := rand.Read(name[:]); err != nil {
			return tunnel, err
		}
		tunnel.RemoteName = "frp" + hex.EncodeToString(name[:])
	}
	spec.Name = tunnel.RemoteName
	// 保存目标账户。即使创建请求超时，重试也能按稳定名称找回远程记录。
	tunnel.ProviderID, tunnel.ProviderName = account.ID, account.Name
	tunnel.NodeID, tunnel.NodeName = node.ID, node.Name
	tunnel.NodeHostname = ""
	if err := saveBinding(tunnel); err != nil {
		return tunnel, err
	}
	remote, err := provisioner.EnsureTunnel(ctx, account.ID, spec)
	if err != nil {
		return tunnel, &ProvisionError{AccountID: account.ID, NodeID: node.ID, Err: err}
	}
	tunnel.RemoteID, tunnel.RemoteAddress = remote.ID, remote.RemoteAddress
	if tunnel.Hostname != "" {
		tunnel.NodeHostname = cmp.Or(node.Hostname, remote.NodeHostname)
	}
	tunnel.RemotePort = remote.RemotePort
	if tunnel.RemotePort == 0 {
		tunnel.RemotePort = spec.RemotePort
	}
	if remote.Name != "" {
		tunnel.RemoteName = remote.Name
	}
	if err := saveBinding(tunnel); err != nil {
		return tunnel, err
	}
	if syncDNS != nil {
		if err := syncDNS(ctx); err != nil {
			return tunnel, err
		}
	}
	options := ProcessStartOptions{
		ReadyPattern: readyPattern,
		LogTunnels:   []LogTunnel{{ID: remote.ID, Name: tunnel.RemoteName}},
	}
	options.ProxyProtocolV2 = tunnel.ProxyProtocol
	if onReady != nil {
		confirmedTunnel := tunnel
		options.OnReady = func() { onReady(confirmedTunnel) }
	}
	if _, err := m.startProcess(ctx, account.ID, []string{remote.ID}, tunnel.ID, options); err != nil {
		return tunnel, err
	}
	tunnel.Status = "running"
	return tunnel, nil
}

// DeployTunnelGroup 在同一节点上准备一组隧道（节点跟随组或端口跟随组），并用一次 frpc
// 配置同时启动它们。组内隧道可以各自使用独立的公网端口策略；端口跟随成员复用组长的端口。
func (m *Manager) DeployTunnelGroup(ctx context.Context, tunnels []model.Tunnel, node NodeWithProvider, saveBinding func(model.Tunnel) error, syncDNS map[string]func(context.Context) error, readyPattern *regexp.Regexp, onReady func(model.Tunnel)) ([]model.Tunnel, error) {
	if len(tunnels) == 0 {
		return nil, &ValidationError{Message: "没有可部署的隧道"}
	}
	m.processMu.Lock()
	defer m.processMu.Unlock()
	wasRunning := make(map[string]bool, len(tunnels))
	for _, tunnel := range tunnels {
		wasRunning[tunnel.ID] = m.IsLocalTunnelRunning(tunnel.ID) ||
			m.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID)
	}
	account, provisioner, err := m.tunnelProvisioner(node.ProviderID)
	if err != nil {
		return tunnels, err
	}
	if adapter, ok := m.adapterForKind(account.Kind); ok {
		if client, ok := adapter.(ClientManager); ok {
			if _, err := client.InstallClient(ctx); err != nil {
				return tunnels, err
			}
		}
	}
	stoppedBindings := make(map[*managedBinding]bool)
	for _, tunnel := range tunnels {
		binding := m.bindingForLocal(tunnel.ID)
		if binding != nil {
			if stoppedBindings[binding] {
				continue
			}
			stoppedBindings[binding] = true
			if err := m.stopTunnelProcessLocked(binding.providerID, binding.tunnelIDs); err != nil {
				return tunnels, err
			}
			m.clearBindingsForTunnels(binding.providerID, binding.tunnelIDs)
			continue
		}
		if wasRunning[tunnel.ID] && tunnel.ProviderID != "" && tunnel.RemoteID != "" {
			if err := m.stopTunnelProcessLocked(tunnel.ProviderID, []string{tunnel.RemoteID}); err != nil {
				return tunnels, err
			}
			m.clearBindingsForTunnels(tunnel.ProviderID, []string{tunnel.RemoteID})
		}
	}
	if len(stoppedBindings) > 0 {
		if err := ctx.Err(); err != nil {
			return tunnels, err
		}
	}
	remoteIDs := make([]string, 0, len(tunnels))
	leaderPort := 0
	for index := range tunnels {
		tunnel := tunnels[index]
		isLeader := index == 0
		running := wasRunning[tunnel.ID]
		autoRemotePort := (tunnel.Protocol == "tcp" || tunnel.Protocol == "udp") && tunnel.RemotePortMode == model.RemotePortAuto
		sameNode := tunnel.ProviderID == node.ProviderID && tunnel.NodeID == node.ID
		rerandomize := autoRemotePort && (!running || !sameNode)
		previousPort := tunnel.RemotePort
		desiredPort := tunnel.RemotePort
		if tunnel.RemotePortMode == model.RemotePortMatch {
			if leaderPort > 0 {
				desiredPort = leaderPort
			}
		} else if rerandomize {
			desiredPort = 0
		}
		tunnel.RemotePort = desiredPort
		portChanged := sameNode && (tunnel.Protocol == "tcp" || tunnel.Protocol == "udp") && previousPort != desiredPort
		if tunnel.ProviderID != "" && (!sameNode || portChanged || rerandomize) {
			previousAccount, previous, previousErr := m.tunnelProvisioner(tunnel.ProviderID)
			if previousErr != nil {
				return tunnels, previousErr
			}
			// 部分候选已完成创建、部分失败的场景下，清理失败允许继续尝试下一个候选。
			removeSpec := tunnelSpec(tunnel)
			removeSpec.RemotePort = previousPort
			if err := previous.RemoveTunnel(ctx, previousAccount.ID, removeSpec, tunnel.RemoteID); err != nil && tunnel.RemoteID != "" {
				return tunnels, err
			}
			tunnel.RemoteID, tunnel.RemoteAddress, tunnel.RemoteName, tunnel.RemotePort = "", "", "", 0
			if desiredPort > 0 {
				tunnel.RemotePort = desiredPort
			}
		}
		spec := tunnelSpec(tunnel)
		spec.RemotePort = desiredPort
		spec.Node = node.Node
		if tunnel.RemoteName == "" || tunnel.RemoteName == spec.LegacyName {
			var name [6]byte
			if _, err := rand.Read(name[:]); err != nil {
				return tunnels, err
			}
			tunnel.RemoteName = "frp" + hex.EncodeToString(name[:])
		}
		spec.Name = tunnel.RemoteName
		tunnel.ProviderID, tunnel.ProviderName = account.ID, account.Name
		tunnel.NodeID, tunnel.NodeName = node.ID, node.Name
		tunnel.NodeHostname = ""
		if err := saveBinding(tunnel); err != nil {
			return tunnels, err
		}
		// 先记录本次目标绑定，创建失败或超时后下一次尝试才能继续清理和回退。
		tunnels[index] = tunnel
		remote, ensureErr := provisioner.EnsureTunnel(ctx, account.ID, spec)
		if ensureErr != nil {
			return tunnels, &ProvisionError{AccountID: account.ID, NodeID: node.ID, Err: ensureErr}
		}
		tunnel.RemoteID, tunnel.RemoteAddress, tunnel.RemotePort = remote.ID, remote.RemoteAddress, remote.RemotePort
		if tunnel.Hostname != "" {
			tunnel.NodeHostname = cmp.Or(node.Hostname, remote.NodeHostname)
		}
		if remote.Name != "" {
			tunnel.RemoteName = remote.Name
		}
		if tunnel.RemotePort == 0 {
			tunnel.RemotePort = spec.RemotePort
		}
		if isLeader {
			leaderPort = tunnel.RemotePort
		}
		if err := saveBinding(tunnel); err != nil {
			return tunnels, err
		}
		tunnels[index] = tunnel
		remoteIDs = append(remoteIDs, remote.ID)
	}
	for _, tunnel := range tunnels {
		sync := syncDNS[tunnel.ID]
		if sync == nil {
			continue
		}
		if err := sync(ctx); err != nil {
			return tunnels, err
		}
	}
	logTunnels := make([]LogTunnel, 0, len(tunnels))
	for _, tunnel := range tunnels {
		logTunnels = append(logTunnels, LogTunnel{ID: tunnel.RemoteID, Name: tunnel.RemoteName})
	}
	options := ProcessStartOptions{ReadyPattern: readyPattern, LogTunnels: logTunnels}
	for _, tunnel := range tunnels {
		options.LocalTunnelIDs = append(options.LocalTunnelIDs, tunnel.ID)
	}
	if onReady != nil {
		confirmed := tunnels[0]
		options.OnReady = func() { onReady(confirmed) }
	}
	if _, err := m.startProcess(ctx, account.ID, remoteIDs, tunnels[0].ID, options); err != nil {
		return tunnels, err
	}
	for index := range tunnels {
		tunnels[index].Status = "running"
		if err := saveBinding(tunnels[index]); err != nil {
			return tunnels, err
		}
	}
	return tunnels, nil
}

func tunnelSpec(tunnel model.Tunnel) TunnelSpec {
	return TunnelSpec{
		Name: tunnel.RemoteName, LegacyName: strings.ReplaceAll(tunnel.ID, "_", "-"), LocalIP: tunnel.LocalIP,
		LocalPort: tunnel.LocalPort, RemotePort: tunnel.RemotePort, Protocol: tunnel.Protocol, Hostname: tunnel.Hostname,
		DomainName:    tunnel.DomainName,
		ProxyProtocol: tunnel.ProxyProtocol,
		Options:       tunnel.Options,
		Node:          Node{ID: tunnel.NodeID, Name: tunnel.NodeName},
	}
}

// BuildTunnelConfig 生成隧道当前绑定的 frpc 配置文件文本，密钥已脱敏。
// format 为 toml 或 ini；服务商不支持生成配置文件时返回 ValidationError。
func (m *Manager) BuildTunnelConfig(ctx context.Context, providerID string, tunnelIDs []string) (string, string, error) {
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return "", "", err
	}
	configProvider, ok := adapter.(ConfigProvider)
	if !ok {
		return "", "", &ValidationError{Message: "该服务商不支持生成 frpc 配置文件"}
	}
	text, format, err := configProvider.BuildConfig(ctx, providerID, tunnelIDs)
	if err != nil {
		return "", "", err
	}
	return MaskConfigSecrets(text), format, nil
}

func (m *Manager) RemoveTunnel(ctx context.Context, tunnel model.Tunnel) error {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	if m.IsLocalTunnelRunning(tunnel.ID) || m.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID) {
		return &ConflictError{Message: "请先停止正在使用该隧道的 frpc"}
	}
	if tunnel.ProviderID == "" {
		return nil
	}
	_, provisioner, err := m.tunnelProvisioner(tunnel.ProviderID)
	if err != nil {
		return err
	}
	return provisioner.RemoveTunnel(ctx, tunnel.ProviderID, tunnelSpec(tunnel), tunnel.RemoteID)
}

// DeleteRemoteTunnel 删除服务商上的任意一条原有隧道，不涉及本地隧道记录。
func (m *Manager) DeleteRemoteTunnel(ctx context.Context, providerID, remoteID string) error {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	remoteID = strings.TrimSpace(remoteID)
	if remoteID == "" {
		return &ValidationError{Message: "远端隧道 ID 为必填项"}
	}
	if m.IsTunnelProcessRunning(providerID, remoteID) {
		return &ConflictError{Message: "请先停止正在使用该隧道的 frpc"}
	}
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return err
	}
	deleter, ok := adapter.(RemoteTunnelDeleter)
	if !ok {
		return &ValidationError{Message: "该服务商不支持删除远程隧道"}
	}
	return deleter.DeleteTunnel(ctx, providerID, remoteID)
}

func (m *Manager) StopTunnel(id string) error {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	binding := m.bindingForLocal(id)
	if binding == nil {
		return nil
	}
	if err := m.stopTunnelProcessLocked(binding.providerID, binding.tunnelIDs); err != nil {
		return err
	}
	m.clearBindingsForTunnels(binding.providerID, binding.tunnelIDs)
	return nil
}

// RestartBound 只重启已绑定的 frpc，保留远端 ID、随机端口和 DNS 记录。
func (m *Manager) RestartBound(ctx context.Context, group []model.Tunnel, pattern *regexp.Regexp, ready func(model.Tunnel)) error {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	if len(group) == 0 {
		return &ValidationError{Message: "没有可重启的隧道"}
	}
	leader := group[0]
	ids := make([]string, 0, len(group))
	options := ProcessStartOptions{ReadyPattern: pattern, ProxyProtocolV2: leader.ProxyProtocol}
	for _, item := range group {
		if item.ProviderID != leader.ProviderID || item.RemoteID == "" {
			return &ConflictError{Message: "隧道组远端绑定不完整，请重新启动"}
		}
		ids = append(ids, item.RemoteID)
		options.LocalTunnelIDs = append(options.LocalTunnelIDs, item.ID)
		options.LogTunnels = append(options.LogTunnels, LogTunnel{ID: item.RemoteID, Name: item.RemoteName})
	}
	if ready != nil {
		options.OnReady = func() { ready(leader) }
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.stopTunnelProcessLocked(leader.ProviderID, ids); err != nil {
		return err
	}
	m.clearBindingsForTunnels(leader.ProviderID, ids)
	_, err := m.startProcess(ctx, leader.ProviderID, ids, leader.ID, options)
	return err
}

func (m *Manager) tunnelProvisioner(accountID string) (model.Provider, TunnelProvisioner, error) {
	account, adapter, err := m.adapterForProvider(accountID)
	if err != nil {
		return account, nil, err
	}
	provisioner, ok := adapter.(TunnelProvisioner)
	if !ok {
		return account, nil, &ValidationError{Message: "该服务商不支持管理远程隧道"}
	}
	return account, provisioner, nil
}
