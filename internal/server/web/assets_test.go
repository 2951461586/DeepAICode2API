package web

import (
	"strings"
	"testing"
)

// versioned 是绕开 CDN 长缓存的手段：路径不变、缓存键随版本变化。
// 覆盖三类真实写法，并保证「已经带 ?v= 的不会被重复追加」。
func TestVersionedRewritesAssets(t *testing.T) {
	js := `import { a } from './dom.js';
import {
  b,
  c,
} from "./table.js";
const lazy = () => import('./render/row.js');
const s = "from './not-an-import.js'";`
	got := string(versioned([]byte(js), "js/app.js", "v1.2.3"))
	for _, want := range []string{
		`from './dom.js?v=v1.2.3'`,
		`from "./table.js?v=v1.2.3"`,
		`import('./render/row.js?v=v1.2.3')`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺少 %q：\n%s", want, got)
		}
	}
	// 普通字符串里的 "from './…'" 不是导入语句：不改写不会出错，
	// 改写也不会改变语义，但必须保证只改一次（见下面的幂等断言）。
	if strings.Count(got, "?v=v1.2.3") != 3 {
		t.Fatalf("改写次数不对（应为 3 处导入）：\n%s", got)
	}

	html := `<link rel="stylesheet" href="/style.css"><script type="module" src="/js/app.js"></script>`
	h := string(versioned([]byte(html), "index.html", "v1.2.3"))
	if !strings.Contains(h, `href="/style.css?v=v1.2.3"`) || !strings.Contains(h, `src="/js/app.js?v=v1.2.3"`) {
		t.Fatalf("HTML 引用未版本化：%s", h)
	}

	// 已带 ?v= 的引用不再追加（拷贝 HTML 模板时常见）。
	again := string(versioned([]byte(h), "index.html", "v1.2.3"))
	if again != h {
		t.Fatalf("重复改写：%s", again)
	}

	// 未提供版本（单元测试 / 本地调试）时原样返回。
	if raw := string(versioned([]byte(js), "js/app.js", "")); raw != js {
		t.Fatal("ver 为空时不应改写")
	}
}
