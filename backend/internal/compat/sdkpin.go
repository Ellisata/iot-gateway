// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package compat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// sdkModulePath 是驱动 SDK 的模块路径；网关仓库内每个 Go 模块都必须 pin 同一个版本。
const sdkModulePath = "github.com/Ellisata/iot-gateway-sdk"

// internalModules 是网关仓库内依赖 SDK 的 Go 模块（相对仓库根）。新增内部模块时
// 补进来；漏掉的最坏后果只是少一条一致性检查，不会影响构建。
var internalModules = []string{
	"backend/go.mod",
	"tsdb/go.mod",
}

// CheckSDKPins 校验仓库内所有内部 Go 模块声明了同一个 SDK 版本。
//
// 版本不一致时 release 构建的 MVS 仍可能碰巧对外报告一个统一版本（取较高者），
// 但文档、tsdb 的独立测试与将来的局部升级都会各自看到不同的 pin —— 这类漂移不会
// 报错，只会让「这次构建到底用的哪版 SDK」变成需要考古的问题。这里直接拒绝。
func CheckSDKPins(root string) error {
	pins := make(map[string]string, len(internalModules))
	for _, rel := range internalModules {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return fmt.Errorf("读取 %s 失败: %w", rel, err)
		}
		v, err := sdkRequire(data)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		pins[rel] = v
	}

	first := internalModules[0]
	for _, rel := range internalModules[1:] {
		if pins[rel] != pins[first] {
			return fmt.Errorf("内部模块的 SDK 版本不一致：%s = %s，%s = %s；请统一后再提交",
				first, pins[first], rel, pins[rel])
		}
	}
	return nil
}

// sdkRequire 从 go.mod 文本里取 SDK 的 require 版本。只认 require 指令
// （单行或 require ( ) 块），replace/exclude 不参与 —— 这里校验的是声明值。
func sdkRequire(gomod []byte) (string, error) {
	inBlock := false
	for _, raw := range strings.Split(string(gomod), "\n") {
		line := strings.TrimSpace(raw)
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			if v := requireVersion(line); v != "" {
				return v, nil
			}
			continue
		}
		if line == "require (" {
			inBlock = true
			continue
		}
		if rest, ok := strings.CutPrefix(line, "require "); ok {
			if v := requireVersion(strings.TrimSpace(rest)); v != "" {
				return v, nil
			}
		}
	}
	return "", fmt.Errorf("没有 require %s", sdkModulePath)
}

// requireVersion 解析一行 require（不含 require 关键字）里的模块版本。
func requireVersion(fields string) string {
	f := strings.Fields(fields)
	if len(f) >= 2 && f[0] == sdkModulePath {
		return f[1]
	}
	return ""
}
