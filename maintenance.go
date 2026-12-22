package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"frpc-go/internal/store"
)

const helpText = `frpc-go  本地隧道控制台

  frpc-go                                  启动服务
  frpc-go --version                        显示版本
  frpc-go user list                        列出控制台账户
  frpc-go user reset-password <用户名>      交互重置密码（不回显）
  frpc-go user delete <用户名>              确认后删除账户
  frpc-go security list                    查看登录风控记录
  frpc-go security unban <IP>               解除登录封禁

在发布目录运行，或设置 FRPC_DB_PATH 指向已有数据库。
脚本可在重置密码时追加 --password-stdin 从标准输入读取一行，
删除时追加 --yes 跳过确认。维护命令不启动服务或隧道。`

func runMaintenance(args []string, path string, in *os.File, out io.Writer) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, helpText)
		return nil
	}
	if len(args) < 2 {
		return errors.New(helpText)
	}
	command := args[0] + " " + args[1]
	switch command {
	case "user list", "security list":
		if len(args) != 2 {
			return errors.New(helpText)
		}
	case "user reset-password", "user delete", "security unban":
		if len(args) != 3 && !(len(args) == 4 && (command == "user delete" && args[3] == "--yes" || command == "user reset-password" && args[3] == "--password-stdin")) {
			return errors.New(helpText)
		}
	default:
		return errors.New(helpText)
	}
	s, err := store.OpenMaintenance(path)
	if err != nil {
		return err
	}
	defer s.Close()
	table := tabwriter.NewWriter(out, 0, 4, 3, ' ', 0)
	switch command {
	case "user list":
		fmt.Fprintln(table, "用户名\t角色\t状态\t作用域")
		for _, u := range s.Users() {
			role, scope, state := "普通账户", strings.Join(u.Scopes, ","), "启用"
			if u.Admin {
				role, scope = "管理员", "全部"
			}
			if u.Disabled {
				state = "禁用"
			}
			fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", u.Username, role, state, scope)
		}
		return table.Flush()
	case "user reset-password":
		password, err := readNewPassword(in, out, len(args) == 4)
		if err != nil {
			return err
		}
		if err = s.ResetPassword(args[2], password); err != nil {
			return err
		}
		fmt.Fprintln(out, "密码已重置，原有会话已失效。")
	case "user delete":
		if len(args) != 4 {
			fmt.Fprintf(out, "删除控制台账户 %q 不会删除隧道。请再次输入用户名确认：", args[2])
			scanner := bufio.NewScanner(in)
			if !scanner.Scan() || scanner.Text() != args[2] {
				return errors.New("已取消删除")
			}
		}
		if err = s.RemoveAccount(args[2]); err != nil {
			return err
		}
		fmt.Fprintln(out, "已删除控制台账户。")
	case "security list":
		now := time.Now()
		records, err := s.LoginRisks(now)
		if err != nil {
			return err
		}
		fmt.Fprintln(table, "IP\t最近失败\t失败次数\t封禁至\t原因")
		for _, r := range records {
			until := "—"
			if r.BlockedUntil.After(now) {
				until = r.BlockedUntil.Local().Format(time.DateTime)
			}
			fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n", r.IP, r.LastFailure.Local().Format(time.DateTime), r.Failures, until, r.Reason)
		}
		return table.Flush()
	case "security unban":
		if err := s.UnbanLogin(args[2], time.Now().UTC()); err != nil {
			return err
		}
		fmt.Fprintln(out, "已解除登录封禁。")
	}
	return nil
}

func readNewPassword(in *os.File, out io.Writer, piped bool) (string, error) {
	fd := int(in.Fd())
	if piped {
		if term.IsTerminal(fd) {
			return "", errors.New("--password-stdin 仅适用于管道输入")
		}
		scanner := bufio.NewScanner(io.LimitReader(in, 256))
		if !scanner.Scan() {
			return "", errors.New("未读取到新密码")
		}
		return scanner.Text(), nil
	}
	if !term.IsTerminal(fd) {
		return "", errors.New("请在交互终端重置密码，或使用 --password-stdin")
	}
	fmt.Fprint(out, "新密码（至少 10 个字符，最多 72 字节）：")
	first, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	fmt.Fprint(out, "再次输入新密码：")
	next, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	if string(first) != string(next) {
		return "", errors.New("两次输入的密码不一致")
	}
	return string(first), nil
}
