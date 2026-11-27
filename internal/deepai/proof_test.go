package deepai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestProofConfigFromEnvModes 锁住三档模式的解析与降级。
//
// 上游当前不校验该头，所以「发错」比「不发」更危险：未知模式必须归一到 off，
// 配了 helper 却没给路径也必须归一到 off，而不是发出一个看起来合法的垃圾值。
func TestProofConfigFromEnvModes(t *testing.T) {
	cases := []struct {
		mode, helper string
		wantMode     string
	}{
		{"", "", ProofModeOff},
		{"off", "/x", ProofModeOff},
		{"random", "", ProofModeRandom},
		{"helper", "/usr/local/bin/resource-monitor", ProofModeHelper},
		{"helper", "", ProofModeOff},     // 缺路径 → off
		{"HELPER", "", ProofModeOff},     // 大小写归一
		{"random ", "", ProofModeRandom}, // 去空白
		{"bogus", "", ProofModeOff},      // 未知 → off
	}
	for _, c := range cases {
		t.Setenv("DEEPAI_PROOF", c.mode)
		t.Setenv("DEEPAI_PROOF_HELPER", c.helper)
		got := ProofConfigFromEnv().normalize()
		if got.Mode != c.wantMode {
			t.Fatalf("mode=%q helper=%q → %q，期望 %q", c.mode, c.helper, got.Mode, c.wantMode)
		}
	}
}

// TestProofOffOmitsHeader 是默认行为：off 时不发头（与 v0.1.29 之前一致）。
func TestProofOffOmitsHeader(t *testing.T) {
	var got http.Header
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	c.Proof = ProofConfig{Mode: ProofModeOff}

	if _, err := c.OpenModel(context.Background(), &Account{APIKey: "k"}, PathChat, []byte(`{"model":"x"}`), ""); err != nil {
		t.Fatalf("OpenModel: %v", err)
	}
	if v, ok := got[HeaderProof]; ok {
		t.Fatalf("off 模式不应发 %s，实际 %v", HeaderProof, v)
	}
}

// TestProofCallOmitsHeaderWithoutCheckIn 锁住桌面端 0.3.53 语义：
// 尚未收到有效签到 nonce 时，模型调用必须省略 X-DeepAI-Code-Proof（不发空 n），
// 而 /theos 首次签到仍允许以 n="" 发送。
func TestProofCallOmitsHeaderWithoutCheckIn(t *testing.T) {
	var got http.Header
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"enabled":true,"balance":"1.00000","lane_version":8}`)
	})
	c.Proof = ProofConfig{Mode: ProofModeRandom}
	acct := &Account{APIKey: "k-no-checkin"}

	// 未签到前：模型调用必须省略 Proof 头。
	if _, err := c.OpenModel(context.Background(), acct, PathChat, []byte(`{"model":"x"}`), ""); err != nil {
		t.Fatalf("OpenModel: %v", err)
	}
	if v, ok := got[HeaderProof]; ok {
		t.Fatalf("无签到 nonce 时模型调用应省略 %s，实际 %v", HeaderProof, v)
	}

	// /theos 首次签到允许 n=""：random 模式仍应带上 Proof 头。
	if _, err := c.Theos(context.Background(), acct); err != nil {
		t.Fatalf("Theos: %v", err)
	}
	if v := got.Get(HeaderProof); !proofValuePattern.MatchString(v) {
		t.Fatalf("/theos 首次签到应带 %s，实际 %q", HeaderProof, v)
	}
}

// TestProofCallUsesLatestCheckInNonce 验证模型调用标签使用最新 /theos 下发的 checkIn.nonce，
// 而不是滞后一轮的 ackedNonce（Windows 与 Linux 均执行）。
func TestProofCallUsesLatestCheckInNonce(t *testing.T) {
	const (
		nonce1 = "11111111111111111111111111111111"
		nonce2 = "22222222222222222222222222222222"
	)
	theosCalls := 0
	var gotCallProof string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, PathTheos) {
			theosCalls++
			n := nonce1
			if theosCalls >= 2 {
				n = nonce2
			}
			_, _ = io.WriteString(w, `{"enabled":true,"lane_version":8,"check_in":{"nonce":"`+n+`","seconds":600}}`)
			return
		}
		gotCallProof = r.Header.Get(HeaderProof)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	c.Proof = ProofConfig{Mode: ProofModeRandom}
	acct := &Account{APIKey: "k-latest"}

	// 第 1 次 /theos 拿到 nonce1（尚未回传，ackedNonce 仍为空）。
	if _, err := c.Theos(context.Background(), acct); err != nil {
		t.Fatalf("Theos #1: %v", err)
	}
	if got := latestCheckInNonce(c, acct); got != nonce1 {
		t.Fatalf("首次 /theos 后 latestCheckInNonce = %q，期望 %q", got, nonce1)
	}
	if _, err := c.OpenModel(context.Background(), acct, PathChat, []byte(`{"model":"x"}`), ""); err != nil {
		t.Fatalf("OpenModel #1: %v", err)
	}
	if !proofValuePattern.MatchString(gotCallProof) {
		t.Fatalf("拿到 nonce1 后模型调用应带 %s，实际 %q", HeaderProof, gotCallProof)
	}

	// 第 2 次 /theos 回传 nonce1 并拿到新 nonce2：latestCheckInNonce 必须前进到 nonce2。
	if _, err := c.Theos(context.Background(), acct); err != nil {
		t.Fatalf("Theos #2: %v", err)
	}
	if got := latestCheckInNonce(c, acct); got != nonce2 {
		t.Fatalf("第二次 /theos 后 latestCheckInNonce = %q，期望最新 %q（而非旧 ackedNonce）", got, nonce2)
	}
}

// TestProofRandomSendsHex 是协议面对齐：拿到签到 nonce 后 random 模式发 32 位 hex（合法区间 24–64）。
func TestProofRandomSendsHex(t *testing.T) {
	var got http.Header
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	c.Proof = ProofConfig{Mode: ProofModeRandom}
	acct := &Account{APIKey: "k"}
	c.captureCheckIn(acct, []byte(`{"check_in":{"nonce":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","seconds":600}}`))

	if _, err := c.OpenModel(context.Background(), acct, PathChat, []byte(`{"model":"x"}`), ""); err != nil {
		t.Fatalf("OpenModel: %v", err)
	}
	v := got.Get(HeaderProof)
	if !proofValuePattern.MatchString(v) {
		t.Fatalf("%s = %q，期望 24–64 位小写 hex", HeaderProof, v)
	}

	// 两次调用不能是同一个值（否则就不是随机而是常量）。
	_, _ = c.OpenModel(context.Background(), acct, PathChat, []byte(`{"model":"x"}`), "")
	if again := got.Get(HeaderProof); again == v {
		t.Fatalf("两次随机值相同: %q", v)
	}
}

// --- 跨平台伪造 resource-monitor 二进制（Windows / Linux / macOS 均执行，零跳过） ---

type fakeHelperConfig struct {
	Mode      string `json:"mode"`       // loop | once | eof_no_nl | hang
	Out       string `json:"out"`        // 每行答复内容
	InputFile string `json:"input_file"` // 记录最近一次收到的请求行
	PIDFile   string `json:"pid_file"`   // 每次进程启动追加一行 PID，用于验证常驻复用 / 重启
}

const fakeHelperSrc = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type cfg struct {
	Mode      string ` + "`json:\"mode\"`" + `
	Out       string ` + "`json:\"out\"`" + `
	InputFile string ` + "`json:\"input_file\"`" + `
	PIDFile   string ` + "`json:\"pid_file\"`" + `
}

func main() {
	if len(os.Args) < 2 || os.Args[1] != "--attest" {
		os.Exit(2)
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(3)
	}
	raw, err := os.ReadFile(exe + ".cfg")
	if err != nil {
		os.Exit(4)
	}
	var c cfg
	if err := json.Unmarshal(raw, &c); err != nil {
		os.Exit(5)
	}
	if c.PIDFile != "" {
		f, err := os.OpenFile(c.PIDFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
		}
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := sc.Text()
		if c.InputFile != "" {
			_ = os.WriteFile(c.InputFile, []byte(line), 0o600)
		}
		switch c.Mode {
		case "hang":
			time.Sleep(30 * time.Second)
			return
		case "eof_no_nl":
			_, _ = os.Stdout.WriteString(c.Out)
			return
		case "once":
			_, _ = fmt.Fprintln(os.Stdout, c.Out)
			return
		default:
			_, _ = fmt.Fprintln(os.Stdout, c.Out)
		}
	}
}
`

var (
	fakeHelperOnce sync.Once
	fakeHelperDir  string
	fakeHelperBin  string
	fakeHelperErr  error
)

func ensureFakeHelperBin(t *testing.T) string {
	t.Helper()
	fakeHelperOnce.Do(func() {
		dir, err := os.MkdirTemp("", "deepai-fake-proof-*")
		if err != nil {
			fakeHelperErr = err
			return
		}
		fakeHelperDir = dir
		srcPath := filepath.Join(dir, "main.go")
		if err := os.WriteFile(srcPath, []byte(fakeHelperSrc), 0o600); err != nil {
			fakeHelperErr = err
			return
		}
		ext := ""
		if runtime.GOOS == "windows" {
			ext = ".exe"
		}
		binPath := filepath.Join(dir, "fake-helper"+ext)
		cmd := exec.Command("go", "build", "-o", binPath, srcPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			fakeHelperErr = &HTTPError{Op: "compile fake helper", Body: out}
			return
		}
		fakeHelperBin = binPath
	})
	if fakeHelperErr != nil {
		t.Fatalf("编译测试 helper 失败: %v", fakeHelperErr)
	}
	return fakeHelperBin
}

func cleanupProofTestHelpers() {
	CloseProofHelpers()
	if fakeHelperDir != "" {
		_ = os.RemoveAll(fakeHelperDir)
	}
}

// writeHelperWithConfig 复制编译好的跨平台测试 helper 到独立临时目录，并写入配置。
func writeHelperWithConfig(t *testing.T, mode, out string) (helperPath, inputFile, pidFile string) {
	t.Helper()
	base := ensureFakeHelperBin(t)
	dir := t.TempDir()
	// LIFO：确保先杀掉并回收子进程，t.TempDir 清理才不会在 Windows 上遇到文件占用。
	t.Cleanup(CloseProofHelpers)

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	helperPath = filepath.Join(dir, "fake-helper"+ext)
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, data, 0o700); err != nil {
		t.Fatal(err)
	}
	inputFile = filepath.Join(dir, "input.json")
	pidFile = filepath.Join(dir, "pids.txt")
	cfgRaw, err := json.Marshal(fakeHelperConfig{
		Mode:      mode,
		Out:       out,
		InputFile: inputFile,
		PIDFile:   pidFile,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath+".cfg", cfgRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	return helperPath, inputFile, pidFile
}

func writeHelper(t *testing.T, out string) string {
	t.Helper()
	p, _, _ := writeHelperWithConfig(t, "loop", out)
	return p
}

func readPIDLines(t *testing.T, pidFile string) []string {
	t.Helper()
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("读取 PID 日志失败: %v", err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// TestProofHelperUsesOutput 验证 helper 模式：把最新签到 nonce 与请求体摘要喂给 helper、采用它的输出。
func TestProofHelperUsesOutput(t *testing.T) {
	const (
		nonce1 = "11111111111111111111111111111111"
		nonce2 = "22222222222222222222222222222222"
	)
	helper, inputFile, _ := writeHelperWithConfig(t, "loop", "1383b80e3ea1b91f0dd76d74")
	theosCalls := 0
	var got http.Header
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		if strings.HasSuffix(r.URL.Path, PathTheos) {
			theosCalls++
			n := nonce1
			if theosCalls >= 2 {
				n = nonce2
			}
			_, _ = io.WriteString(w, `{"enabled":true,"lane_version":8,"check_in":{"nonce":"`+n+`","seconds":600}}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	c.Proof = ProofConfig{Mode: ProofModeHelper, Helper: helper}
	acct := &Account{APIKey: "k"}

	// 连续两次 /theos：第 2 次回传 nonce1、收到新 nonce2。
	if _, err := c.Theos(context.Background(), acct); err != nil {
		t.Fatalf("Theos #1: %v", err)
	}
	if _, err := c.Theos(context.Background(), acct); err != nil {
		t.Fatalf("Theos #2: %v", err)
	}

	if _, err := c.OpenModel(context.Background(), acct, PathChat, []byte(`{"model":"x"}`), ""); err != nil {
		t.Fatalf("OpenModel: %v", err)
	}
	if v := got.Get(HeaderProof); v != "1383b80e3ea1b91f0dd76d74" {
		t.Fatalf("%s = %q，期望 helper 的输出", HeaderProof, v)
	}

	// 输入必须是调用标签形态：{n=最新 nonce2, b=sha256(body)}。
	raw, err := os.ReadFile(inputFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `"n":"`+nonce2+`"`) {
		t.Fatalf("helper 收到的 n 应是最新 checkIn.nonce %s: %s", nonce2, text)
	}
	if want := sha256Hex([]byte(`{"model":"x"}`)); !strings.Contains(text, `"b":"`+want+`"`) {
		t.Fatalf("helper 输入里缺少 sha256(body) %s: %s", want, text)
	}
}

// TestProofHelperReusesPersistentProcess 验证常驻 JSONL 子进程跨多次调用复用同一 PID，
// 且 CloseProofHelpers 回收后下次调用会懒重启新进程。
func TestProofHelperReusesPersistentProcess(t *testing.T) {
	helper, _, pidFile := writeHelperWithConfig(t, "loop", "1383b80e3ea1b91f0dd76d74")
	for i := 0; i < 3; i++ {
		got := runProofHelper(helper, map[string]any{"n": "n1", "b": sha256Hex([]byte{byte(i)})})
		if got != "1383b80e3ea1b91f0dd76d74" {
			t.Fatalf("第 %d 次调用返回 %q", i+1, got)
		}
	}
	pids := readPIDLines(t, pidFile)
	if len(pids) != 1 {
		t.Fatalf("常驻 helper 应只启动 1 次，实际启动 %d 次: %v", len(pids), pids)
	}

	// 关闭回收后再调一次：应懒启动新子进程。
	CloseProofHelpers()
	if got := runProofHelper(helper, map[string]any{"n": "n2", "b": "00"}); got != "1383b80e3ea1b91f0dd76d74" {
		t.Fatalf("CloseProofHelpers 后懒重启返回 %q", got)
	}
	pids = readPIDLines(t, pidFile)
	if len(pids) != 2 {
		t.Fatalf("回收后再调用应累计启动 2 次，实际 %d 次: %v", len(pids), pids)
	}
}

// TestProofHelperRespawnsAfterExit 验证 helper 退出（含一次性无换行输出）后自动重启且不丢单次调用。
func TestProofHelperRespawnsAfterExit(t *testing.T) {
	for _, mode := range []string{"once", "eof_no_nl"} {
		t.Run(mode, func(t *testing.T) {
			helper, _, pidFile := writeHelperWithConfig(t, mode, "abcdefabcdefabcdefabcdef")
			if got := runProofHelper(helper, map[string]any{"n": "1"}); got != "abcdefabcdefabcdefabcdef" {
				t.Fatalf("第 1 次调用 = %q", got)
			}
			if got := runProofHelper(helper, map[string]any{"n": "2"}); got != "abcdefabcdefabcdefabcdef" {
				t.Fatalf("第 2 次调用（自动重启）= %q", got)
			}
			pids := readPIDLines(t, pidFile)
			if len(pids) != 2 {
				t.Fatalf("期望重启为 2 个进程，实际 %v", pids)
			}
		})
	}
}

// TestProofHelperTimeoutKillsAndOmitsHeader 验证 helper 卡住超过超时预算时立即杀进程并省略头。
func TestProofHelperTimeoutKillsAndOmitsHeader(t *testing.T) {
	helper, _, _ := writeHelperWithConfig(t, "hang", "abcdefabcdefabcdefabcdef")
	start := time.Now()
	got := runProofHelperWithTimeout(helper, map[string]any{"n": "hang"}, 150*time.Millisecond)
	elapsed := time.Since(start)
	if got != "" {
		t.Fatalf("超时应返回空串（省略头），实际 %q", got)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("超时杀进程耗时过长: %v", elapsed)
	}
}

// TestProofHelperFailuresOmitHeader 锁住「helper 不可用就省略该头」。
//
// 桌面端的三条失败语义（缺文件 / 超时 / 输出不合规）都必须退化成「不发头」，
// 绝不能因为自证失败把推理请求本身带崩。
func TestProofHelperFailuresOmitHeader(t *testing.T) {
	cases := []struct {
		name   string
		helper string
	}{
		{"helper 不存在", filepath.Join(t.TempDir(), "missing")},
		{"输出不是 hex", writeHelper(t, "not-a-hex-value")},
		{"输出过短", writeHelper(t, "abc")},
		{"相对路径", "fake-helper"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got http.Header
			cli, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			cli.Proof = ProofConfig{Mode: ProofModeHelper, Helper: c.helper}
			acct := &Account{APIKey: "k"}
			// 预先塞入有效签到 nonce，确保真正走到 helper 执行失败路径而非提前因空 nonce 省略。
			cli.captureCheckIn(acct, []byte(`{"check_in":{"nonce":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","seconds":600}}`))
			if _, err := cli.OpenModel(context.Background(), acct, PathChat, []byte(`{"model":"x"}`), ""); err != nil {
				t.Fatalf("OpenModel 不该因自证失败而报错: %v", err)
			}
			if v, ok := got[HeaderProof]; ok {
				t.Fatalf("应省略 %s，实际 %v", HeaderProof, v)
			}
		})
	}
}

// TestProofOnCheckIn 验证 /theos 也带自证，且输入是签到证明形态。
func TestProofOnCheckIn(t *testing.T) {
	helper, inputFile, _ := writeHelperWithConfig(t, "loop", "abcdefabcdefabcdefabcdef")
	var got http.Header
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"enabled":true,"balance":"1.00000","lane_version":8}`)
	})
	c.Proof = ProofConfig{Mode: ProofModeHelper, Helper: helper}
	if _, err := c.Theos(context.Background(), &Account{APIKey: "sk-x"}); err != nil {
		t.Fatalf("Theos: %v", err)
	}
	if v := got.Get(HeaderProof); v != "abcdefabcdefabcdefabcdef" {
		t.Fatalf("%s = %q", HeaderProof, v)
	}
	raw, err := os.ReadFile(inputFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// 签到证明的字段：n / a=sha256(apiKey) / m / i / v
	for _, key := range []string{`"n":`, `"a":"`, `"m":`, `"i":`, `"v":"`} {
		if !strings.Contains(text, key) {
			t.Fatalf("签到证明缺少字段 %s: %s", key, text)
		}
	}
	if !strings.Contains(text, sha256Hex([]byte("sk-x"))) {
		t.Fatalf("签到证明的 a 应是 sha256(apiKey): %s", text)
	}
}
