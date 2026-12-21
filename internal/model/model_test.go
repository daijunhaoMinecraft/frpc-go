package model

import (
	"regexp"
	"testing"
)

func TestDefaultStartupPatternMatchesProviders(t *testing.T) {
	pattern := regexp.MustCompile(DefaultStartupPattern)
	lines := []string{
		"2026-12-19T01:45:13+08:00 INFO <client/control.go:176> LoliaFRP-CLI: [dfeefb543e453b9d] [084d82918e144a74882b5d50e76867e3] 成功启动隧道",
		"2026/12/16 19:08:34 [I] [68/681113/7667] 隧道启动成功: [WindowsMstsc, tcp]",
		"2026/12/16 19:08:34 [I] [RDP_UDP] start proxy success",
	}
	for _, line := range lines {
		if !pattern.MatchString(line) {
			t.Errorf("默认启动确认正则未匹配: %q", line)
		}
	}
	if pattern.MatchString("2026-12-19T01:45:13+08:00 INFO LoliaFRP-CLI: [client] 添加隧道: [id]") {
		t.Fatal("添加隧道日志不应被识别为启动成功")
	}
}
