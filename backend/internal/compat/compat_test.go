// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package compat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func valid() *Compatibility {
	return &Compatibility{
		FrameMagic: "IGP2",
		Releases: []Release{
			{Gateway: "v0.8.6", Drivers: "v0.6.1", SDK: "v0.6.0", APIVersion: 5, Plugins: 10, Protocols: 16, Notes: "旧版"},
			{Gateway: "v0.8.7", Drivers: "v0.6.2", SDK: "v0.6.0", APIVersion: 5, Plugins: 11, Protocols: 17, Notes: "新版"},
		},
	}
}

func TestValidateAcceptsHistory(t *testing.T) {
	if err := Validate(valid()); err != nil {
		t.Fatalf("合法历史被拒: %v", err)
	}
}

func TestValidateRejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Compatibility)
		want   string
	}{
		{"frameMagic 与 SDK 不符", func(c *Compatibility) { c.FrameMagic = "IGP9" }, "pluginwire.FrameMagic"},
		{"空 releases", func(c *Compatibility) { c.Releases = nil }, "releases"},
		{"重复网关版本", func(c *Compatibility) { c.Releases[1].Gateway = c.Releases[0].Gateway }, "重复"},
		{"版本降序", func(c *Compatibility) { c.Releases[0], c.Releases[1] = c.Releases[1], c.Releases[0] }, "必须大于上一行"},
		{"非正式版本", func(c *Compatibility) { c.Releases[1].Gateway = "v0.8.8-rc.1" }, "正式发行版本"},
		{"APIVersion 回落", func(c *Compatibility) { c.Releases[1].APIVersion = 4 }, "单调不减"},
		{"插件数为零", func(c *Compatibility) { c.Releases[1].Plugins = 0 }, "plugins/protocols"},
		{"说明为空", func(c *Compatibility) { c.Releases[1].Notes = "" }, "notes"},
		{"说明含竖线", func(c *Compatibility) { c.Releases[1].Notes = "a|b" }, "Markdown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid()
			tt.mutate(c)
			err := Validate(c)
			if err == nil {
				t.Fatal("期望报错，实际通过")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("错误信息 %q 不含 %q", err, tt.want)
			}
		})
	}
}

func TestLatestReturnsLastRow(t *testing.T) {
	if got := valid().Latest().Gateway; got != "v0.8.7" {
		t.Fatalf("Latest().Gateway = %q, want v0.8.7", got)
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compatibility.json")
	if err := os.WriteFile(path, []byte(`{"frameMagic":"IGP2","releases":[],"typo":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("期望未知字段报错，实际 %v", err)
	}
}

func TestLoadRejectsTrailingJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compatibility.json")
	if err := os.WriteFile(path, []byte(`{"frameMagic":"IGP2","releases":[]}{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("顶层两个对象应报错")
	}
}

func TestFrameMagicString(t *testing.T) {
	if got := FrameMagicString(0x49475032); got != "IGP2" {
		t.Errorf("FrameMagicString = %q, want IGP2", got)
	}
	if got := FrameMagicString(0x00010203); got != "0x00010203" {
		t.Errorf("不可打印魔数应退回十六进制，got %q", got)
	}
}
