package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func binaryName() string {
	if runtime.GOOS == "windows" {
		return "frpc-go.exe"
	}
	return "frpc-go"
}

// 只更新标准解压目录，避免覆盖 go run、源码工作区或外部托管的网页。
func installation(dist, current string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	if filepath.Base(exe) != binaryName() || filepath.Clean(dist) != filepath.Join(dir, "frontend", "dist") {
		return "", errors.New("仅支持在标准发布包目录内更新，请手动升级")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		return "", errors.New("源码目录请使用 Git 更新")
	}
	for _, name := range []string{binaryName(), "VERSION", "frontend", "frontend/dist", "frontend/dist/index.html"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		folder := name == "frontend" || name == "frontend/dist"
		if err != nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() != folder || (!folder && !info.Mode().IsRegular()) {
			return "", fmt.Errorf("发布目录缺少正常的 %s，请手动升级", name)
		}
	}
	v, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if err != nil || strings.TrimSpace(string(v)) != current {
		return "", errors.New("运行版本与磁盘上的 VERSION 不一致，请手动升级")
	}
	return dir, nil
}

func (s *Service) install(ctx context.Context, r release, automatic bool) error {
	dir, err := installation(s.dist, s.current)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".frpc-go-stage-")
	if err != nil {
		return fmt.Errorf("创建临时目录失败，请检查写入权限: %w", err)
	}
	defer os.RemoveAll(stage)
	file := filepath.Join(stage, "archive")
	if err := r.download(ctx, s.client, s.settings(), file); err != nil {
		return err
	}
	if err := unpack(file, stage, r); err != nil {
		return fmt.Errorf("解压更新失败: %w", err)
	}
	// 在关闭服务前检查目标平台是否可以实际执行新程序。
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(probe, filepath.Join(stage, binaryName()), "--version").Output()
	if err != nil || strings.TrimSpace(string(output)) != "frpc-go "+r.version {
		return errors.New("新程序无法运行或版本不符，已保留当前版本")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if automatic && !s.settings().AutoUpdate {
		return errors.New("已关闭自动更新，取消安装")
	}
	if _, err := installation(s.dist, s.current); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(dir, ".frpc-go-backup-"+s.current+"-")
	if err != nil {
		return err
	}
	undo, err := swap(dir, stage, backup)
	if err != nil {
		return fmt.Errorf("替换文件失败，请检查目录权限和文件占用: %w", err)
	}
	s.logger.Printf("已安装 frpc-go %s，旧版备份在 %s", r.version, backup)
	s.restart = func() {
		path := filepath.Join(dir, binaryName())
		if err := relaunch(path); err != nil {
			s.logger.Printf("启动新版本失败: %v，正在还原", err)
			if err := undo(); err != nil {
				s.logger.Printf("还原失败，请从 %s 手动恢复: %v", backup, err)
				return
			}
			if err := relaunch(path); err != nil {
				s.logger.Printf("启动旧版本失败: %v", err)
			}
		}
	}
	return nil
}

// 备份与目标在同一文件系统。每次移动成功才记入撤销列表，失败时逆序恢复。
func swap(dir, stage, backup string) (func() error, error) {
	if err := os.Mkdir(filepath.Join(backup, "frontend"), 0755); err != nil {
		return nil, err
	}
	var moved []string
	undo := func() error {
		var failures []error
		for i := len(moved) - 1; i >= 0; i-- {
			name := moved[i]
			target := filepath.Join(dir, name)
			if err := os.Rename(target, filepath.Join(backup, name+".failed")); err != nil && !os.IsNotExist(err) {
				failures = append(failures, err)
				continue
			}
			if err := os.Rename(filepath.Join(backup, name), target); err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	}
	for _, name := range []string{binaryName(), "frontend/dist", "VERSION"} {
		target := filepath.Join(dir, name)
		if err := os.Rename(target, filepath.Join(backup, name)); err != nil {
			return nil, errors.Join(err, undo())
		}
		moved = append(moved, name)
		if err := os.Rename(filepath.Join(stage, name), target); err != nil {
			return nil, errors.Join(err, undo())
		}
	}
	return undo, nil
}
