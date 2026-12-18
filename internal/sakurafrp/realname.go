package sakurafrp

import (
	"context"
	"time"
)

// SakuraFrp 的 /user/info.realname 是整数状态码，而不是布尔值或 1/0 开关：
// 0 表示未实名，1 表示认证中，2 及以上表示已实名。旧实现只把 1 当成已实名，
// 导致已认证账户（返回 2）在界面上显示为「未实名」。
const (
	realNameStatusPending  = 1
	realNameStatusVerified = 2
)

// realNameVerified 判断账户是否已经完成实名认证。只有认证通过的状态才算已实名，
// 审核中的账户仍不能使用要求实名的节点。
func realNameVerified(code int) bool {
	return code >= realNameStatusVerified
}

// realNameLabel 返回账户实名状态的展示文案。
func realNameLabel(code int) string {
	switch {
	case code >= realNameStatusVerified:
		return "已实名"
	case code == realNameStatusPending:
		return "认证中"
	default:
		return "未实名"
	}
}

const accountRefreshTimeout = 10 * time.Second

// RefreshAccounts 重新读取已保存的 SakuraFrp 账户资料，修正实名状态、流量和用户组摘要。
// 由后端启动时在后台调用。单个账户失败只写入日志，不影响其他账户。
func (s *Service) RefreshAccounts(ctx context.Context) {
	for _, item := range s.store.Providers() {
		if ctx.Err() != nil {
			return
		}
		if item.Kind != providerKind {
			continue
		}
		requestCtx, cancel := context.WithTimeout(ctx, accountRefreshTimeout)
		_, err := s.AccountDetail(requestCtx, item.ID)
		cancel()
		if err != nil && ctx.Err() == nil {
			s.logger.Printf("刷新 SakuraFrp 账户资料失败 (%s): %v", item.ID, err)
		}
	}
}
