// Package schedule 实现规则检测计划使用的精简 cron 解析器（不引入第三方依赖）。
//
// 支持 6 段格式：秒 分 时 日 月 周，每段支持 *、*/N、a、a-b、a-b/N 及逗号组合；
// 周取值 0-7（0 和 7 都表示周日）。另支持 @every <duration>、@hourly、@daily、
// @weekly、@monthly。日与周同时受限时按标准 cron 语义取“或”。
package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MinInterval 是相邻两次检测允许的最短间隔。
const MinInterval = 30 * time.Second

// Schedule 计算给定时刻之后的下一次触发时间。
type Schedule interface {
	Next(time.Time) time.Time
}

// Plan 是一条规则的生效时间和检测计划。节点池和隧道共用相同的时间基准。
type Plan struct {
	Cron  string
	Start time.Time
}

// Next 按服务端本地时区计算下次执行时间。固定间隔从规则保存时起算，
// 避免节点刷新和隧道检测因各自执行耗时不同而逐渐错开。
func (p Plan) Next(after time.Time) time.Time {
	sched, err := Parse(p.Cron)
	if err != nil {
		return time.Time{}
	}
	if after.Before(p.Start) {
		after = p.Start
	}
	if interval, ok := sched.(every); ok && !p.Start.IsZero() && interval.d > 0 {
		elapsed := after.Sub(p.Start.Truncate(time.Second))
		return after.Local().Add(interval.d - elapsed%interval.d)
	}
	return sched.Next(after.Local())
}

type every struct{ d time.Duration }

func (e every) Next(t time.Time) time.Time {
	return t.Truncate(time.Second).Add(e.d)
}

type spec struct {
	sec, min, hour, dom, month, dow uint64
	domStar, dowStar                bool
}

var descriptors = map[string]string{
	"@hourly":  "0 0 * * * *",
	"@daily":   "0 0 0 * * *",
	"@weekly":  "0 0 0 * * 0",
	"@monthly": "0 0 0 1 * *",
}

// Parse 解析 cron 表达式。
func Parse(expr string) (Schedule, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("检测计划不能为空")
	}
	if strings.HasPrefix(expr, "@every ") {
		d, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(expr, "@every ")))
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("@every 间隔不合法")
		}
		return every{d: d.Truncate(time.Second)}, nil
	}
	if d, ok := descriptors[expr]; ok {
		expr = d
	}
	fields := strings.Fields(expr)
	if len(fields) != 6 {
		return nil, fmt.Errorf("cron 表达式需要 6 段（秒 分 时 日 月 周），实际 %d 段", len(fields))
	}
	var s spec
	var err error
	bounds := [6][2]int{{0, 59}, {0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	names := [6]string{"秒", "分", "时", "日", "月", "周"}
	targets := [6]*uint64{&s.sec, &s.min, &s.hour, &s.dom, &s.month, &s.dow}
	for i, f := range fields {
		var star bool
		*targets[i], star, err = parseField(f, bounds[i][0], bounds[i][1])
		if err != nil {
			return nil, fmt.Errorf("%s字段不合法: %w", names[i], err)
		}
		switch i {
		case 3:
			s.domStar = star
		case 5:
			s.dowStar = star
		}
	}
	if s.dow&(1<<7) != 0 {
		s.dow |= 1
	}
	return &s, nil
}

func parseField(field string, lo, hi int) (uint64, bool, error) {
	var bits uint64
	star := false
	for _, part := range strings.Split(field, ",") {
		rangePart, step := part, 1
		if i := strings.IndexByte(part, '/'); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n <= 0 {
				return 0, false, fmt.Errorf("步长 %q 不合法", part)
			}
			rangePart, step = part[:i], n
		}
		start, end := lo, hi
		switch {
		case rangePart == "*" || rangePart == "?":
			if step == 1 {
				star = true
			}
		case strings.Contains(rangePart, "-"):
			ab := strings.SplitN(rangePart, "-", 2)
			a, err1 := strconv.Atoi(ab[0])
			b, err2 := strconv.Atoi(ab[1])
			if err1 != nil || err2 != nil || a > b {
				return 0, false, fmt.Errorf("范围 %q 不合法", rangePart)
			}
			start, end = a, b
		default:
			n, err := strconv.Atoi(rangePart)
			if err != nil {
				return 0, false, fmt.Errorf("值 %q 不合法", rangePart)
			}
			start = n
			if step == 1 {
				end = n
			}
		}
		if start < lo || end > hi {
			return 0, false, fmt.Errorf("%q 超出 %d-%d", part, lo, hi)
		}
		for v := start; v <= end; v += step {
			bits |= 1 << uint(v)
		}
	}
	return bits, star, nil
}

func has(bits uint64, v int) bool { return bits&(1<<uint(v)) != 0 }

func (s *spec) dayMatches(t time.Time) bool {
	d, w := has(s.dom, t.Day()), has(s.dow, int(t.Weekday()))
	if s.domStar || s.dowStar {
		return d && w
	}
	return d || w
}

// Next 返回严格晚于 t 的下一次触发时间；5 年内无触发（如 2 月 30 日）返回零值。
func (s *spec) Next(t time.Time) time.Time {
	loc := t.Location()
	t = t.Truncate(time.Second).Add(time.Second)
	limit := t.Year() + 5
	for t.Year() <= limit {
		if !has(s.month, int(t.Month())) {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.dayMatches(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !has(s.hour, t.Hour()) {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !has(s.min, t.Minute()) {
			t = t.Truncate(time.Minute).Add(time.Minute)
			continue
		}
		if !has(s.sec, t.Second()) {
			t = t.Add(time.Second)
			continue
		}
		return t
	}
	return time.Time{}
}

// Validate 解析表达式，并检查从 now 起连续几次触发的间隔不少于 MinInterval。
func Validate(expr string, now time.Time) (Schedule, error) {
	sched, err := Parse(expr)
	if err != nil {
		return nil, err
	}
	prev := sched.Next(now)
	if prev.IsZero() {
		return nil, fmt.Errorf("检测计划永远不会触发")
	}
	for i := 0; i < 3; i++ {
		next := sched.Next(prev)
		if next.IsZero() {
			break
		}
		if next.Sub(prev) < MinInterval {
			return nil, fmt.Errorf("检测间隔不能少于 %d 秒", int(MinInterval/time.Second))
		}
		prev = next
	}
	return sched, nil
}

// FromHours 把旧版 intervalHours 转换为等价表达式。
func FromHours(hours int) string {
	if hours <= 0 {
		hours = 6
	}
	if 24%hours == 0 {
		return fmt.Sprintf("0 0 */%d * * *", hours)
	}
	return fmt.Sprintf("@every %dh", hours)
}
