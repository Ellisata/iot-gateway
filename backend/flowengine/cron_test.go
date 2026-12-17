// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"testing"
	"time"
)

func localTime(y int, m time.Month, d, hh, mm int) time.Time {
	return localTimeSec(y, m, d, hh, mm, 0)
}

func localTimeSec(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, time.Local)
}

func TestParseCronRejectsInvalid(t *testing.T) {
	bad := []string{
		"",
		"* * * *",
		"* * * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * * 13 *",
		"* * * * 8",
		"*/0 * * * *",
		"1-5/x * * * *",
		"5-1 * * * *",
		"foo * * * *",
	}
	for _, expr := range bad {
		if _, err := ParseCron(expr); err == nil {
			t.Errorf("ParseCron(%q) 期望报错，实际通过", expr)
		}
	}
}

func TestCronNext(t *testing.T) {
	tests := []struct {
		name  string
		expr  string
		after time.Time
		want  time.Time
	}{
		{"每分钟整点", "* * * * *", localTimeSec(2026, 1, 1, 10, 0, 30), localTime(2026, 1, 1, 10, 1)},
		{"每5分钟步长", "*/5 * * * *", localTime(2026, 1, 1, 10, 1), localTime(2026, 1, 1, 10, 5)},
		{"严格晚于", "0 9 * * *", localTime(2026, 1, 1, 9, 0), localTime(2026, 1, 2, 9, 0)},
		{"时段列表", "0 8,20 * * *", localTime(2026, 1, 1, 9, 0), localTime(2026, 1, 1, 20, 0)},
		{"每2小时起偏移", "30 1/2 * * *", localTime(2026, 1, 1, 1, 30), localTime(2026, 1, 1, 3, 30)},
		{"工作日", "15 8 * * MON-FRI", localTime(2026, 1, 2, 9, 0), localTime(2026, 1, 5, 8, 15)},
		{"周日7等价0", "0 0 * * 7", localTime(2026, 1, 2, 0, 0), localTime(2026, 1, 4, 0, 0)},
		{"日或周同时受限取或", "0 0 1 * MON", localTime(2026, 1, 1, 0, 0), localTime(2026, 1, 5, 0, 0)},
		{"月名", "0 6 1 JAN *", localTime(2026, 1, 1, 7, 0), localTime(2027, 1, 1, 6, 0)},
		{"闰年2月29日", "0 0 29 FEB *", localTime(2026, 3, 1, 0, 0), localTime(2028, 2, 29, 0, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := ParseCron(tt.expr)
			if err != nil {
				t.Fatalf("ParseCron(%q): %v", tt.expr, err)
			}
			got, ok := spec.Next(tt.after)
			if !ok {
				t.Fatalf("Next(%v) 无结果", tt.after)
			}
			if !got.Equal(tt.want) {
				t.Fatalf("Next = %v，期望 %v", got, tt.want)
			}
		})
	}
}

func TestCronNextNeverMatches(t *testing.T) {
	spec, err := ParseCron("0 0 31 2 *")
	if err != nil {
		t.Fatalf("ParseCron: %v", err)
	}
	if _, ok := spec.Next(localTime(2026, 1, 1, 0, 0)); ok {
		t.Fatal("2 月 31 日不应有触发时刻")
	}
}
