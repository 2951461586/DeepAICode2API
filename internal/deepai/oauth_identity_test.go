package deepai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// 0.3.56 起兑换响应可以带回 account_id / legacy_account_ids。
// 网关不做历史账号迁移，但形状非法说明响应被篡改或上游改了契约：拒登录。
func TestExchangeCodeValidatesIdentity(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr string
	}{
		{"无身份字段", `{"api_key":"sk-1","username":"u"}`, ""},
		{"合法身份", `{"api_key":"sk-1","username":"u","account_id":"42","legacy_account_ids":["` + strings.Repeat("a", 64) + `"]}`, ""},
		{"account_id 非数字", `{"api_key":"sk-1","account_id":"abc"}`, "account_id 格式非法"},
		{"account_id 前导零", `{"api_key":"sk-1","account_id":"042"}`, "account_id 格式非法"},
		{"legacy 缺 account_id", `{"api_key":"sk-1","legacy_account_ids":["` + strings.Repeat("a", 64) + `"]}`, "缺少 account_id"},
		{"legacy 空数组", `{"api_key":"sk-1","account_id":"42","legacy_account_ids":[]}`, "为空"},
		{"legacy 非 64 hex", `{"api_key":"sk-1","account_id":"42","legacy_account_ids":["zz"]}`, "含非法项"},
		{"legacy 大写 hex", `{"api_key":"sk-1","account_id":"42","legacy_account_ids":["` + strings.Repeat("A", 64) + `"]}`, "含非法项"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			})
			cred, err := c.ExchangeCode(context.Background(), "code-1", "")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("应当通过，实际 %v", err)
				}
				if cred.APIKey != "sk-1" {
					t.Fatalf("APIKey = %q", cred.APIKey)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("应报 %q，实际 %v", tc.wantErr, err)
			}
		})
	}
}
