// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

// Package compat 读取并校验仓库根的 compatibility.json——官方发行配对矩阵的
// 唯一真源。cmd/compatdoc 用它生成文档表格，cmd/manifest 用它校验发行构建的
// 输入与最新一行一致。两条路径共享同一套解析与不变量，避免规则各写一份后漂移。
package compat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/Ellisata/iot-gateway-sdk/pluginwire"
)

// semverRe 只接受正式发行版本：配对矩阵里每一行对应一次真实发版，不允许
// rc / 构建元数据，免得同一个网关版本出现多行。
var semverRe = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// Compatibility compatibility.json 的结构。字段名即 JSON 键；releases 是
// 追加式历史，不要重排或修改已发布的条目。
type Compatibility struct {
	// FrameMagic 插件流层魔数，必须与当前 SDK 的 pluginwire.FrameMagic 一致。
	FrameMagic string `json:"frameMagic"`
	// Releases 按网关版本升序排列的发行历史。
	Releases []Release `json:"releases"`
}

// Release 一次网关发行对应的官方组件配对。
type Release struct {
	Gateway    string `json:"gateway"`    // 网关发行版本
	Drivers    string `json:"drivers"`    // 官方驱动集版本（drivers.version）
	SDK        string `json:"sdk"`        // 构建所用 SDK 版本
	APIVersion int    `json:"apiVersion"` // 线协议版本，兼容性的唯一硬判据
	Plugins    int    `json:"plugins"`    // 随包插件数
	Protocols  int    `json:"protocols"`  // 插件声明的协议数
	Notes      string `json:"notes"`      // 一句话发行说明
}

// Latest 返回最新一行（官方当前发行配对）。调用前应已通过 Validate。
func (c *Compatibility) Latest() Release {
	return c.Releases[len(c.Releases)-1]
}

// Load 读取并严格解析 compatibility.json：未知字段直接报错，免得拼错字段名
// 后静默取零值。
func Load(path string) (*Compatibility, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Compatibility
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("解析 %s 失败: JSON 顶层只能有一个对象", path)
	}
	return &c, nil
}

// Validate 守住追加式历史的几条不变量：frameMagic 与 SDK 一致、版本号必须是
// 正式发行版、网关版本唯一且升序、APIVersion 单调不减。
func Validate(c *Compatibility) error {
	if want := FrameMagicString(pluginwire.FrameMagic); c.FrameMagic != want {
		return fmt.Errorf("frameMagic = %q，SDK 的 pluginwire.FrameMagic 为 %q", c.FrameMagic, want)
	}
	if len(c.Releases) == 0 {
		return errors.New("releases 不能为空")
	}
	seen := make(map[string]bool, len(c.Releases))
	var prev semver
	for i, r := range c.Releases {
		where := fmt.Sprintf("releases[%d]", i)
		for field, v := range map[string]string{
			"gateway": r.Gateway,
			"drivers": r.Drivers,
			"sdk":     r.SDK,
		} {
			if !semverRe.MatchString(v) {
				return fmt.Errorf("%s.%s = %q，不是形如 v1.2.3 的正式发行版本", where, field, v)
			}
		}
		if seen[r.Gateway] {
			return fmt.Errorf("%s.gateway = %q 重复", where, r.Gateway)
		}
		seen[r.Gateway] = true

		v, err := parseSemver(r.Gateway)
		if err != nil {
			return fmt.Errorf("%s.gateway: %w", where, err)
		}
		if i > 0 && v.compare(prev) <= 0 {
			return fmt.Errorf("%s.gateway = %q 必须大于上一行 %q（releases 按版本升序追加）", where, r.Gateway, c.Releases[i-1].Gateway)
		}
		prev = v

		if r.APIVersion < 1 {
			return fmt.Errorf("%s.apiVersion = %d，必须为正整数", where, r.APIVersion)
		}
		if i > 0 && r.APIVersion < c.Releases[i-1].APIVersion {
			return fmt.Errorf("%s.apiVersion = %d 小于上一行 %d（线协议版本单调不减）", where, r.APIVersion, c.Releases[i-1].APIVersion)
		}
		if r.Plugins < 1 || r.Protocols < 1 {
			return fmt.Errorf("%s 的 plugins/protocols 必须为正整数", where)
		}
		if strings.TrimSpace(r.Notes) == "" {
			return fmt.Errorf("%s.notes 不能为空", where)
		}
		if strings.ContainsAny(r.Notes, "|\n") {
			return fmt.Errorf("%s.notes 不能包含 '|' 或换行（会破坏 Markdown 表格）", where)
		}
	}
	return nil
}

// FrameMagicString 把 uint32 魔数渲染成可读 ASCII；出现不可打印字节时退回
// 0x 形式。文档、MANIFEST 与校验都用它，保证三处展示一致。
func FrameMagicString(v uint32) string {
	b := []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return fmt.Sprintf("0x%08X", v)
		}
	}
	return string(b)
}

// semver 只保留比较所需的数字段；配对矩阵不接受预发布版本。
type semver struct {
	major, minor, patch int
}

func parseSemver(s string) (semver, error) {
	if !semverRe.MatchString(s) {
		return semver{}, fmt.Errorf("%q 不是形如 v1.2.3 的正式发行版本", s)
	}
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	n := make([]int, 3)
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return semver{}, fmt.Errorf("%q 无法解析: %w", s, err)
		}
		n[i] = v
	}
	return semver{major: n[0], minor: n[1], patch: n[2]}, nil
}

func (v semver) compare(o semver) int {
	for _, d := range [][2]int{{v.major, o.major}, {v.minor, o.minor}, {v.patch, o.patch}} {
		if d[0] < d[1] {
			return -1
		}
		if d[0] > d[1] {
			return 1
		}
	}
	return 0
}
