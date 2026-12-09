package respstate

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// perModelContextWindow 是实测得出的「例外」上限：少数模型的可靠窗口
// 低于目录标称值，不能跟其他模型一样一律用 320k。
//
// 2026-11-20 11 个免费模型实测：
//   - mimo-2.6-flash：140k 完整，170k 起上游静默截断，保守取 140000；
//   - glyph-cluster：260k 完整，320k 硬拒绝，与目录 256k 一致，取 256000；
//   - 其余 9 个免费模型：320k 完整，等于目录标称值。
//
// 2026-12-04 目录复核：`mimo-2.6-flash` 下线（表项保留）；`ergo-1.0` 改为付费，走通用 cap。
// 2026-12-09 目录复核：`mimo-2.6-flash` 重新上线，140k 表项继续生效；`mimo-2.6-pro` 转付费、
// `muse-ember` 标称抬到 1,048,576，但两者实测仍只吃 320k，所以不进例外表。
//
// 未列在此表的模型（含付费模型）走 min(标称值, catalogContextCap)。
var perModelContextWindow = map[string]int{
	"mimo-2.6-flash": 140000,
	"glyph-cluster":  256000,
}

// catalogContextCap 是目录标称值的通用上限；目前所有模型标称值皆 ≤ 320k。
const catalogContextCap = 320000

// defaultContextBodyBytes 是上游请求体体积的保守上限（字节）。
//
// 2026-11-22 issue #7 实测：上游在请求体约 196 KB 处静默截断开头
// （system / 最初几轮），usage.prompt_tokens 钉在 ~40k。单靠 token 估算在
// 纯英文下会晚 2.5 倍才触发，因此单独设字节闸门。
const defaultContextBodyBytes = 196608

// bodyLimitOverride 是控制台设置下发的运行期上限（0 = 未覆盖，回退看环境变量）。
//
// 本包不依赖 internal/store（保持可脱离 HTTP 层单测），由 server 在每个请求的
// 设置快照里调 SetBodyLimit 推入。原子读写，热路径无锁。
var bodyLimitOverride atomic.Int64

// SetBodyLimit 设置运行期请求体上限（n <= 0 表示清除覆盖）。
func SetBodyLimit(n int) {
	if n < 0 {
		n = 0
	}
	bodyLimitOverride.Store(int64(n))
}

// ContextBodyBytes 返回单次请求允许发往上游的请求体上限（字节）。
//
// 优先顺序：SetBodyLimit 推入的运行期值 > DEEPAI2API_CONTEXT_BODY_BYTES > 默认。
// 环境变量为 0 / 负数表示关闭这道闸门（回到只看 token 估算的旧行为）。
func ContextBodyBytes() int {
	if n := bodyLimitOverride.Load(); n > 0 {
		return int(n)
	}
	if raw := strings.TrimSpace(os.Getenv("DEEPAI2API_CONTEXT_BODY_BYTES")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			if n <= 0 {
				return 0
			}
			return n
		}
	}
	return defaultContextBodyBytes
}

// tooLongMessage 生成超限错误：同时交代 token 估算与请求体字节，
// 让调用方能判断撞的是哪一道闸门。
func tooLongMessage(limit, byteLimit, catalog, tokens, bytes, reserve int) string {
	msg := "重放後的請求（對話歷史 + 工具定義）約 " + itoaApprox(tokens) + " tokens" + reserveNote(reserve)
	if byteLimit > 0 {
		msg += "、請求體約 " + itoaApprox(bytes) + " 位元組"
	}
	msg += "，超過"
	switch {
	case limit > 0 && byteLimit > 0:
		msg += "模型有效上下文 contextWindow " + itoaApprox(limit) + "（目錄標示 " + itoaApprox(catalog) +
			"）與請求體安全上限 " + itoaApprox(byteLimit) + " 位元組（上游實測約 " +
			itoaApprox(defaultContextBodyBytes) + " 位元組起會靜默截斷開頭，見 issue #7）"
	case limit > 0:
		msg += "模型有效上下文 contextWindow " + itoaApprox(limit) + "（目錄標示 " + itoaApprox(catalog) + "）"
	default:
		msg += "請求體安全上限 " + itoaApprox(byteLimit) + " 位元組（上游實測約 " +
			itoaApprox(defaultContextBodyBytes) + " 位元組起會靜默截斷開頭，見 issue #7）"
	}
	msg += "；請由客戶端壓縮歷史，或於請求設定 \"truncation\":\"auto\" 由網關自動裁減最舊中段。"
	return msg
}

var (
	ctxOverridesMu  sync.Mutex
	ctxOverridesRaw string
	ctxOverridesMap map[string]int
)

// contextWindowOverrides 解析并缓存 DEEPAI2API_CONTEXT_WINDOWS。
//
// 缓存以原始字符串为 key：改环境变量（含单测 t.Setenv）会自动失效。
// 返回的 map 只读，永不就地修改。
func contextWindowOverrides() map[string]int {
	raw := strings.TrimSpace(os.Getenv("DEEPAI2API_CONTEXT_WINDOWS"))
	if raw == "" {
		return nil
	}
	ctxOverridesMu.Lock()
	defer ctxOverridesMu.Unlock()
	if raw == ctxOverridesRaw {
		return ctxOverridesMap
	}
	ctxOverridesRaw = raw
	ctxOverridesMap = nil
	var m map[string]int
	if err := json.Unmarshal([]byte(raw), &m); err == nil {
		ctxOverridesMap = m
	}
	// 格式错误时保持 nil：等于忽略整项。
	return ctxOverridesMap
}

// EffectiveContextWindow 返回重放时真正可用的上下文上限（按模型）。
//
// 优先顺序（高 → 低）：
//  1. DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW：全局覆写（0/负数 = 不设上限）；
//  2. DEEPAI2API_CONTEXT_WINDOWS：按 model id JSON 覆写；
//  3. perModelContextWindow：实测例外表；
//  4. min(标称值, catalogContextCap)；标称值 ≤ 0 时用 catalogContextCap。
func EffectiveContextWindow(modelID string, catalog int) int {
	if raw := strings.TrimSpace(os.Getenv("DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			if n <= 0 {
				return 0
			}
			return n
		}
	}
	if raw := strings.TrimSpace(os.Getenv("DEEPAI2API_CONTEXT_WINDOWS")); raw != "" {
		if n, ok := contextWindowOverrides()[modelID]; ok {
			if n <= 0 {
				return 0
			}
			return n
		}
	}
	if n, ok := perModelContextWindow[modelID]; ok {
		return n
	}
	if catalog <= 0 || catalog > catalogContextCap {
		return catalogContextCap
	}
	return catalog
}

// ItemApproxTokens 粗估 item 的 token 数：非 ASCII 约 1 token/字，ASCII 约 1.6 bytes/token。
// 只在上限判断时调用，正常情况零额外开销。
func ItemApproxTokens(item any) int {
	raw, err := json.Marshal(item)
	if err != nil {
		return 0
	}
	tokens := 0
	asciiRun := 0
	flush := func() {
		if asciiRun > 0 {
			tokens += (asciiRun*10 + 15) / 16 // ceil(run / 1.6)
			asciiRun = 0
		}
	}
	for _, r := range string(raw) {
		if r < 0x80 {
			asciiRun++
			continue
		}
		flush()
		tokens++ // 一个非 ASCII 字符约 1 token（中文、emoji 等同量级）
	}
	flush()
	return tokens
}

// ItemApproxBytes 返回 item 序列化后的字节数（与 ItemApproxTokens 互补）。
func ItemApproxBytes(item any) int {
	raw, err := json.Marshal(item)
	if err != nil {
		return 0
	}
	return len(raw)
}

func itoaApprox(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
