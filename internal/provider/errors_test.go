package provider

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckTunnelLimit(t *testing.T) {
	cases := []struct {
		name    string
		current int
		limit   int
		full    bool
	}{
		{name: "still has quota", current: 1, limit: 2},
		{name: "reaches quota", current: 2, limit: 2, full: true},
		{name: "already over quota", current: 3, limit: 2, full: true},
		{name: "unknown limit", current: 5, limit: 0},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			err := CheckTunnelLimit(item.current, item.limit)
			if !item.full {
				if err != nil {
					t.Fatalf("CheckTunnelLimit(%d, %d) = %v, want nil", item.current, item.limit, err)
				}
				return
			}
			var limit *TunnelLimitError
			if !errors.As(err, &limit) {
				t.Fatalf("CheckTunnelLimit(%d, %d) = %T %v, want TunnelLimitError", item.current, item.limit, err, err)
			}
			if !strings.Contains(limit.Error(), "已跳过创建请求") {
				t.Fatalf("本地预检错误消息未说明跳过创建: %q", limit.Error())
			}
		})
	}
}
