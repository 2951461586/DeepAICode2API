package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"deepaicode2api/internal/deepai"
)

// TestAssignProxyPoolFileHotReload 固化 PROXY_POOL_FILE 的 mtime 热重载：
// 容器内自愈循环只原子改池文件、不重启网关，管理接口必须立即看到新出口。
func TestAssignProxyPoolFileHotReload(t *testing.T) {
	t.Setenv("PROXY_POOL", "")
	t.Setenv("DEEPAI_REGISTER_PROXY_POOL", "")
	poolFile := filepath.Join(t.TempDir(), "pool.txt")
	if err := os.WriteFile(poolFile, []byte("http://127.0.0.1:9101\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXY_POOL_FILE", poolFile)

	s := newEmptyServer(t)
	if !s.Store.UpsertAccount(&deepai.Account{ID: "a", Name: "a", APIKey: "k-a", Enabled: true, Status: "ok"}) {
		t.Fatal("写入账号失败")
	}

	rec := postAdmin(t, s, "/admin/api/accounts", `{"action":"assign-proxy","id":"a"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("首次从文件分配失败: %d %s", rec.Code, rec.Body.String())
	}
	if got := s.Store.Account("a").Proxy; got != "http://127.0.0.1:9101" {
		t.Fatalf("应分到文件里的 9101，实际 %q", got)
	}

	// 原子改池文件并推进 mtime；下一轮分配必须重载出新出口。
	if err := os.WriteFile(poolFile, []byte("http://127.0.0.1:9102\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(poolFile, now, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	rec = postAdmin(t, s, "/admin/api/accounts", `{"action":"assign-proxy","id":"a","reassign":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("改文件后重新分配失败: %d %s", rec.Code, rec.Body.String())
	}
	out := decodeJSON[proxyAssignResult](t, rec.Body.Bytes())
	if out.PoolSize != 1 || out.InUse != 1 {
		t.Fatalf("重载后 pool_size=%d in_use=%d，期望 1 / 1", out.PoolSize, out.InUse)
	}
	if got := s.Store.Account("a").Proxy; got != "http://127.0.0.1:9102" {
		t.Fatalf("应热重载分到 9102，实际 %q", got)
	}
}
