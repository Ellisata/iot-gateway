// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"iot-gateway/enums"
)

// TestGetProfileWithoutJWTUserReturnsTokenInvalid 钉住回归：/agentApi 镜像不经过
// AuthMiddleware，上下文里没有 userId。老实现直接 `userId.(string)` 会 panic，
// 由 gin.Recovery 兜成 500；现在必须返回「无效的令牌」业务错误。
func TestGetProfileWithoutJWTUserReturnsTokenInvalid(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// userService 传 nil 是安全的：缺少用户身份时 handler 在触达 service 之前返回。
	r.GET("/profile", NewUserController(nil).GetProfile)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/profile", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200（不应 panic 成 500）", w.Code)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v（body=%s）", err, w.Body.String())
	}
	if body.Code != enums.TokenInvalidErr.GetCode() {
		t.Errorf("code = %q，期望 %q（body=%s）",
			body.Code, enums.TokenInvalidErr.GetCode(), w.Body.String())
	}
}
