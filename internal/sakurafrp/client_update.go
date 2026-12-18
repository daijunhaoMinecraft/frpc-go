package sakurafrp

import (
	"context"

	"frpc-go/internal/provider"
)

func (s *Service) CheckClientRelease(ctx context.Context) (provider.ClientRelease, error) {
	return s.runtime.CheckRelease(ctx)
}

func (s *Service) UpdateClient(ctx context.Context) (provider.ClientRuntime, error) {
	if s.runner.Running() {
		return provider.ClientRuntime{}, &provider.ConflictError{Message: "请先停止正在运行的 frpc 再更新"}
	}
	if _, err := s.runtime.Update(ctx); err != nil {
		return provider.ClientRuntime{}, err
	}
	return s.ClientStatus(), nil
}
