package deepai

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"deepaicode2api/internal/configenv"
	"deepaicode2api/internal/logx"
)

// X-DeepAI-Code-Proof 的生成（0.3.52 / 车道 8 新增的第 6 个 X-DeepAI-Code-* 头）。
//
// 桌面端（0.3.53 src/deepai/laneProof.ts）常驻一个随包原生 helper
// `t3-resource-monitor --attest`，通过 stdin/stdout 走串行 JSONL（一行请求 JSON
// 换一行 24–64 位 hex 签名；5s 超时、异常退出或输出不合规一律省略该头并在下次请求
// 时懒重启）。两种输入形态：
//
//	签到证明（/theos）：{"n": 即将回传的签到 nonce | "", "a": sha256(apiKey), "m": 机器指纹,
//	                     "i": 实例号, "v": 应用版本}
//	调用标签（模型调用）：{"n": 最近一次 /theos 下发的 checkIn.nonce, "b": sha256(请求体)}
//	                      （未拿到有效签到 nonce 时省略该头）
//
// 网关没有那个构建密钥，所以**能不能产出自证取决于运维有没有把 helper 放到
// 这台机器上**。因此这里做成三档显式模式（DEEPAI_PROOF），而不是偷偷伪造：
//
//	off    不发该头（历史行为，上游 2026-11-25 实测不校验，缺头照样 200）
//	random 发 32 位随机 hex：只对齐「协议面」，不声称任何自证
//	helper 调用 DEEPAI_PROOF_HELPER 指向的 resource-monitor，产出真实自证；
//	       任何失败（缺文件 / 超时 / 输出不合规）都**省略该头** —— 与桌面端
//	       「helper 不可用就省略」的行为一致
//
// 为什么要把 random 单独列出来：上游当前不校验，但「伪造一个看起来合法的自证」
// 与「明确声明我们在做协议面模拟」是两件事；把模式写进环境变量，日志与文档
// 才对得上。
const (
	ProofModeOff    = "off"
	ProofModeRandom = "random"
	ProofModeHelper = "helper"
)

// proofTimeout 是 helper 的单次调用预算。
//
// 桌面端同样是 5s（超时杀子进程并省略该头）；这里与它对齐，且**必须**有预算：
// 这是推理热路径上的进程间调用。
const proofTimeout = 5 * time.Second

// proofValuePattern 是上游接受的 hex 长度区间（24–64）。
var proofValuePattern = regexp.MustCompile(`^[0-9a-f]{24,64}$`)

// ProofConfig 决定网关是否、以及如何生成 X-DeepAI-Code-Proof。
type ProofConfig struct {
	Mode   string // off | random | helper（空串等价 off）
	Helper string // Mode=helper 时的二进制路径
}

// ProofConfigFromEnv 读取 DEEPAI_PROOF / DEEPAI_PROOF_HELPER。
func ProofConfigFromEnv() ProofConfig {
	return ProofConfig{
		Mode:   strings.ToLower(strings.TrimSpace(configenv.Or("DEEPAI_PROOF", ProofModeOff))),
		Helper: strings.TrimSpace(configenv.Or("DEEPAI_PROOF_HELPER", "")),
	}
}

// normalize 把未知模式归一成 off（宁可少发一个头，也不要发出看不懂的东西）。
func (p ProofConfig) normalize() ProofConfig {
	switch p.Mode {
	case ProofModeRandom:
		return p
	case ProofModeHelper:
		if p.Helper != "" {
			return p
		}
		// 配了 helper 却没给路径：降级成 off，并把这件事说出来（配置错误不该静默）。
		logx.Warn("DEEPAI_PROOF=helper 但未设置 DEEPAI_PROOF_HELPER，已按 off 处理")
		return ProofConfig{Mode: ProofModeOff}
	default:
		if p.Mode != "" && p.Mode != ProofModeOff {
			logx.Warn("未知的 DEEPAI_PROOF 模式，已按 off 处理", "mode", p.Mode)
		}
		return ProofConfig{Mode: ProofModeOff}
	}
}

// enabled 报告是否需要生成该头。
func (p ProofConfig) enabled() bool {
	m := p.normalize().Mode
	return m == ProofModeRandom || m == ProofModeHelper
}

// signProof 按模式产出一个自证值；空串表示「省略该头」。
func (c *Client) signProof(input map[string]any) string {
	cfg := c.Proof.normalize()
	switch cfg.Mode {
	case ProofModeRandom:
		// 16 字节 = 32 位 hex，落在 24–64 的合法区间里。
		var buf [16]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return ""
		}
		return hex.EncodeToString(buf[:])
	case ProofModeHelper:
		return runProofHelper(cfg.Helper, input)
	default:
		return ""
	}
}

// proofPool 按规范化后的绝对路径复用常驻 helper 子进程。
//
// 多个出口代理 Client 共享同一个 helper 路径时只维持一个子进程，避免热路径反复
// fork/exec 或按代理数倍增常驻子进程；进程退出时由 CloseProofHelpers 统一回收。
var proofPool = struct {
	mu      sync.Mutex
	workers map[string]*proofWorker
}{
	workers: map[string]*proofWorker{},
}

type proofChild struct {
	cmd    *exec.Cmd
	stdin  *os.File
	stdout *os.File
	reader *bufio.Reader
}

type proofWorker struct {
	target string
	mu     sync.Mutex
	child  *proofChild
	closed bool
}

func getProofWorker(target string) *proofWorker {
	proofPool.mu.Lock()
	defer proofPool.mu.Unlock()
	if w, ok := proofPool.workers[target]; ok {
		return w
	}
	w := &proofWorker{target: target}
	proofPool.workers[target] = w
	return w
}

// CloseProofHelpers 关闭并回收所有常驻 proof helper 子进程（优雅停服与测试收尾调用）。
func CloseProofHelpers() {
	proofPool.mu.Lock()
	workers := proofPool.workers
	proofPool.workers = map[string]*proofWorker{}
	proofPool.mu.Unlock()
	for _, w := range workers {
		w.close()
	}
}

func startProofChild(target string) (*proofChild, error) {
	// 自建 os.Pipe 而不是 cmd.StdoutPipe：父进程持有独立读端，超时杀进程并回收
	// 读协程后才调 Wait，彻底避免 os/exec.StdoutPipe 与 Wait 并发的竞态条件。
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}

	// 固定参数（只多一个 --attest），stdin/stdout 走 JSONL：不可注入。
	// 路径来自运维配置（绝对路径 + Clean），不来自请求数据，故对
	// "non-static command" 的静态告警按已审阅处置。
	// pi-lens-ignore: go.lang.security.audit.dangerous-exec-command
	cmd := exec.Command(target, "--attest")
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	// stderr 留空（等价桌面端 stdio: ['pipe', 'pipe', 'ignore']），避免缓冲区写满卡死子进程。
	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}
	// 子进程已继承各自一端；父进程立即关闭不需要的端，确保子进程退出时 stdoutR 立刻收到 EOF。
	_ = stdinR.Close()
	_ = stdoutW.Close()

	return &proofChild{
		cmd:    cmd,
		stdin:  stdinW,
		stdout: stdoutR,
		reader: bufio.NewReader(stdoutR),
	}, nil
}

func (ch *proofChild) closeIdle() {
	if ch == nil {
		return
	}
	_ = ch.stdin.Close()
	if ch.cmd.Process != nil {
		_ = ch.cmd.Process.Kill()
	}
	_ = ch.cmd.Wait()
	_ = ch.stdout.Close()
}

func (w *proofWorker) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.child != nil {
		w.child.closeIdle()
		w.child = nil
	}
}

func (w *proofWorker) ask(raw []byte, timeout time.Duration) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ""
	}

	line := make([]byte, len(raw)+1)
	copy(line, raw)
	line[len(raw)] = '\n'
	deadline := time.Now().Add(timeout)

	// 最多两轮：若复用的常驻子进程在两次调用间隙已退出，立刻丢弃并懒重启一次；
	// 新启子进程失败或超时不再重试，直接省略该头。
	for attempt := 0; attempt < 2; attempt++ {
		reused := w.child != nil
		if w.child == nil {
			ch, err := startProofChild(w.target)
			if err != nil {
				return ""
			}
			w.child = ch
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return ""
		}
		ans, retry := w.exchangeLocked(line, rem, reused)
		if retry {
			continue
		}
		return ans
	}
	return ""
}

type proofReadResult struct {
	line string
	err  error
}

// exchangeLocked 在持锁状态下向当前子进程发一行并读一行。
//
// 返回值 retry=true 仅发生在「复用的旧子进程已死（写管道失败或读到空 EOF）」时，
// 提示上层懒重启一次。
func (w *proofWorker) exchangeLocked(line []byte, timeout time.Duration, reused bool) (string, bool) {
	ch := w.child
	if _, err := ch.stdin.Write(line); err != nil {
		ch.closeIdle()
		w.child = nil
		return "", reused
	}

	resCh := make(chan proofReadResult, 1)
	go func(r *bufio.Reader) {
		out, err := r.ReadString('\n')
		resCh <- proofReadResult{line: out, err: err}
	}(ch.reader)

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-resCh:
		if res.err != nil {
			ch.closeIdle()
			w.child = nil
			// 兼容一次性 helper：输出合法 hex 后直接关闭 stdout（无尾部换行）。
			if res.err == io.EOF && strings.TrimSpace(res.line) != "" {
				return parseProofValue(res.line), false
			}
			if res.err == io.EOF && reused {
				return "", true
			}
			return "", false
		}
		return parseProofValue(res.line), false

	case <-timer.C:
		// 先关 stdin 并杀子进程，操作系统随之关闭子进程持有的 stdout 写端，
		// 读协程在 Windows 与 Unix 上都会立刻收到 EOF 退出，再回收 stdout 与 Wait。
		_ = ch.stdin.Close()
		if ch.cmd.Process != nil {
			_ = ch.cmd.Process.Kill()
		}
		select {
		case <-resCh:
		case <-time.After(2 * time.Second):
		}
		_ = ch.stdout.Close()
		_ = ch.cmd.Wait()
		w.child = nil
		return "", false
	}
}

func parseProofValue(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if !proofValuePattern.MatchString(value) {
		return ""
	}
	return value
}

// runProofHelper 调用随包常驻 helper 产出真实自证。
//
// 与桌面端一致的三条失败语义：helper 不存在 / 5s 内没输出 / 输出不是 24–64 位
// hex —— 一律返回空串（省略该头），绝不影响请求本身。
func runProofHelper(path string, input map[string]any) string {
	return runProofHelperWithTimeout(path, input, proofTimeout)
}

func runProofHelperWithTimeout(path string, input map[string]any, timeout time.Duration) string {
	// 只接受绝对路径，并用 filepath.Clean 规范化：这个路径来自运维配置
	// （DEEPAI_PROOF_HELPER），不是请求数据，但也没有理由让相对路径 / `..`
	// 在这里被解析——越界执行是最不该出现在推理热路径上的事故。
	if !filepath.IsAbs(path) {
		logx.Warn("DEEPAI_PROOF_HELPER 必须是绝对路径，已省略 Proof 头", "path", path)
		return ""
	}
	target := filepath.Clean(path)
	raw, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	return getProofWorker(target).ask(raw, timeout)
}

// sha256Hex 是自证输入里的 a / b 字段。
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// proofCheckInValue 生成 /theos 上的签到证明；空串表示省略。
func (c *Client) proofCheckInValue(acct *Account, nonce string) string {
	if c == nil || !c.Proof.enabled() {
		return ""
	}
	apiKey := ""
	if acct != nil {
		apiKey = acct.APIKey
	}
	return c.signProof(map[string]any{
		"n": nonce,
		"a": sha256Hex([]byte(apiKey)),
		"m": c.machineFingerprint(acct),
		"i": c.Instance,
		"v": AppVersion,
	})
}

// proofCallValue 生成模型调用上的请求标签；空串表示省略。
//
// 与桌面端 0.3.53（DeepAIAccount.ts: callProof）对齐：
//   - n 取最近一次 /theos 响应下发的有效 checkIn.nonce（而不是上一次回传的旧 nonce）；
//   - 尚未拿到有效签到 nonce 时直接省略该头（不调用 helper，也不发空 n）。
func (c *Client) proofCallValue(acct *Account, body []byte) string {
	if c == nil || !c.Proof.enabled() {
		return ""
	}
	nonce := latestCheckInNonce(c, acct)
	if nonce == "" {
		return ""
	}
	return c.signProof(map[string]any{
		"n": nonce,
		"b": sha256Hex(body),
	})
}

// latestCheckInNonce 返回该账号最近一次 /theos 响应下发的有效签到 nonce（没有就是空串）。
//
// 桌面端 noteCheckIn 在每次收到 /theos 响应（含 403 拒绝）后立即更新 checkIn，
// 紧随其后的模型调用用最新的 checkIn.nonce 生成调用标签；此前取 st.ackedNonce
// 会导致首轮签到后为空、第二轮起始终滞后一个周期。
func latestCheckInNonce(c *Client, acct *Account) string {
	if c == nil || acct == nil {
		return ""
	}
	st := c.stateFor(acct)
	c.checkIns.mu.Lock()
	defer c.checkIns.mu.Unlock()
	if st.checkIn == nil || !st.checkIn.Valid() {
		return ""
	}
	return st.checkIn.Nonce
}
