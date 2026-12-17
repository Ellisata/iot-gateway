// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSpec 解析后的 5 段 cron 表达式（分 时 日 月 周），按网关本地时区计算。
//
// 支持语法：
//   - `*`、`a`、`a-b`、`a,b,c`、`a-b/n`、`*/n`、`a/n`（从 a 起每 n 步到上界）；
//   - 月份可用 JAN-DEC、星期可用 SUN-SAT，星期日写作 0 或 7；
//   - 日与周同时受限（都不是 `*`）时按经典 cron 语义取「或」，否则取「与」。
type CronSpec struct {
	minute  uint64
	hour    uint64
	dom     uint64
	month   uint64
	dow     uint64
	domStar bool
	dowStar bool
}

// cronMaxYears 查找下一次触发时刻时最多向后检索的年数（覆盖闰年 2/29）。
const cronMaxYears = 5

var cronMonthNames = map[string]int{
	"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4, "MAY": 5, "JUN": 6,
	"JUL": 7, "AUG": 8, "SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12,
}

var cronDowNames = map[string]int{
	"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6,
}

// ParseCron 解析并校验 5 段 cron 表达式。
func ParseCron(expr string) (*CronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron 表达式必须是 5 段（分 时 日 月 周）: %q", expr)
	}
	spec := &CronSpec{}
	var err error
	if spec.minute, _, err = cronField(fields[0], 0, 59, nil); err != nil {
		return nil, fmt.Errorf("分钟段不合法: %v", err)
	}
	if spec.hour, _, err = cronField(fields[1], 0, 23, nil); err != nil {
		return nil, fmt.Errorf("小时段不合法: %v", err)
	}
	if spec.dom, spec.domStar, err = cronField(fields[2], 1, 31, nil); err != nil {
		return nil, fmt.Errorf("日段不合法: %v", err)
	}
	if spec.month, _, err = cronField(fields[3], 1, 12, cronMonthNames); err != nil {
		return nil, fmt.Errorf("月段不合法: %v", err)
	}
	if spec.dow, spec.dowStar, err = cronField(fields[4], 0, 7, cronDowNames); err != nil {
		return nil, fmt.Errorf("周段不合法: %v", err)
	}
	// 星期字段 7 等价于 0（周日）。
	if spec.dow&(1<<7) != 0 {
		spec.dow |= 1 << 0
		spec.dow &^= 1 << 7
	}
	return spec, nil
}

// ValidateCron 校验 cron 表达式。
func ValidateCron(expr string) error {
	_, err := ParseCron(expr)
	return err
}

func cronField(field string, min, max int, names map[string]int) (uint64, bool, error) {
	field = strings.TrimSpace(field)
	if field == "" {
		return 0, false, fmt.Errorf("字段为空")
	}
	star := field == "*" || field == "*/1"
	var mask uint64
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return 0, false, fmt.Errorf("存在空项")
		}
		step := 1
		rangePart := part
		if i := strings.IndexByte(part, '/'); i >= 0 {
			rangePart = strings.TrimSpace(part[:i])
			stepStr := strings.TrimSpace(part[i+1:])
			n, err := strconv.Atoi(stepStr)
			if err != nil || n <= 0 {
				return 0, false, fmt.Errorf("步长 %q 不合法", stepStr)
			}
			step = n
		}
		var lo, hi int
		switch {
		case rangePart == "*":
			lo, hi = min, max
		case strings.Contains(rangePart, "-"):
			bounds := strings.SplitN(rangePart, "-", 2)
			a, err := cronValue(bounds[0], names)
			if err != nil {
				return 0, false, err
			}
			b, err := cronValue(bounds[1], names)
			if err != nil {
				return 0, false, err
			}
			lo, hi = a, b
		default:
			a, err := cronValue(rangePart, names)
			if err != nil {
				return 0, false, err
			}
			lo = a
			if step > 1 || strings.Contains(part, "/") {
				hi = max
			} else {
				hi = a
			}
		}
		if lo < min || hi > max || lo > hi {
			return 0, false, fmt.Errorf("取值 %s 超出范围 [%d,%d]", part, min, max)
		}
		for v := lo; v <= hi; v += step {
			mask |= 1 << uint(v)
		}
	}
	if mask == 0 {
		return 0, false, fmt.Errorf("没有任何有效取值")
	}
	return mask, star, nil
}

func cronValue(raw string, names map[string]int) (int, error) {
	raw = strings.TrimSpace(raw)
	if names != nil {
		if v, ok := names[strings.ToUpper(raw)]; ok {
			return v, nil
		}
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("取值 %q 不是整数", raw)
	}
	return v, nil
}

// matchDay 判断某天是否满足月/日/周字段。
func (s *CronSpec) matchDay(day time.Time) bool {
	if s.month&(1<<uint(day.Month())) == 0 {
		return false
	}
	domOK := s.dom&(1<<uint(day.Day())) != 0
	dowOK := s.dow&(1<<uint(int(day.Weekday()))) != 0
	switch {
	case s.domStar && s.dowStar:
		return true
	case s.domStar:
		return dowOK
	case s.dowStar:
		return domOK
	default:
		return domOK || dowOK
	}
}

// Next 返回严格晚于 after 的下一次触发时刻（本地时区）。不存在时返回 false。
func (s *CronSpec) Next(after time.Time) (time.Time, bool) {
	loc := time.Local
	t := after.In(loc)
	start := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc).Add(time.Minute)
	startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	for d := 0; d <= 366*cronMaxYears; d++ {
		day := startDay.AddDate(0, 0, d)
		if !s.matchDay(day) {
			continue
		}
		hStart, mStart := 0, 0
		if d == 0 {
			hStart, mStart = start.Hour(), start.Minute()
		}
		for h := hStart; h < 24; h++ {
			if s.hour&(1<<uint(h)) == 0 {
				continue
			}
			ms := 0
			if d == 0 && h == hStart {
				ms = mStart
			}
			for m := ms; m < 60; m++ {
				if s.minute&(1<<uint(m)) != 0 {
					return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc), true
				}
			}
		}
	}
	return time.Time{}, false
}
