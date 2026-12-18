package loliafrp

import "frpc-go/internal/provider"

// LoliaFrp 适配器复用通用提供商错误类型，HTTP 层不需要感知具体服务商。
type ValidationError = provider.ValidationError
type ConflictError = provider.ConflictError
type UnauthorizedError = provider.UnauthorizedError
type NotFoundError = provider.NotFoundError
type RateLimitError = provider.RateLimitError
type UpstreamError = provider.UpstreamError
