package proxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// TestParseNormalizesScheme 固化「缺 scheme 时补 http://」这条线上事故的修复：
// 账号里存的是 `host:port`，url.Parse 会把主机名当 scheme，导致代理被静默忽略。
func TestParseNormalizesScheme(t *testing.T) {
	cases := []struct {
		raw      string
		wantHost string
		wantErr  bool
	}{
		{"06gvja.example.com:7161", "06gvja.example.com:7161", false},
		{"http://u:p@10.0.0.1:8080", "10.0.0.1:8080", false},
		{"https://proxy.example:443", "proxy.example:443", false},
		{"socks5://127.0.0.1:1080", "127.0.0.1:1080", false},
		{"", "", true},
		{"   ", "", true},
		{"example.com", "", true},   // 没有端口
		{"ftp://host:21", "", true}, // scheme 不支持
	}
	for _, c := range cases {
		u, err := Parse(c.raw)
		if c.wantErr {
			if err == nil {
				t.Fatalf("%q 应当解析失败，实际 %+v", c.raw, u)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%q 解析失败: %v", c.raw, err)
		}
		if u.Host != c.wantHost {
			t.Fatalf("%q → host=%q，期望 %q", c.raw, u.Host, c.wantHost)
		}
	}
}

// fakeConnectProxy 起一个只会应答 CONNECT 的假代理。
func fakeConnectProxy(t *testing.T, status string) (addr string, gotAuth chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	gotAuth = make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				var auth string
				for {
					line, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if strings.HasPrefix(strings.ToLower(line), "proxy-authorization:") {
						auth = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
					}
					if line == "\r\n" {
						break
					}
				}
				select {
				case gotAuth <- auth:
				default:
				}
				_, _ = fmt.Fprintf(c, "HTTP/1.1 %s\r\n\r\n", status)
			}(conn)
		}
	}()
	return ln.Addr().String(), gotAuth
}

// TestProbeAcceptsConnect200 固化「2xx 即认为出口可用」。
func TestProbeAcceptsConnect200(t *testing.T) {
	addr, _ := fakeConnectProxy(t, "200 Connection established")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := Probe(ctx, addr, "api.deepai.org:443"); err != nil {
		t.Fatalf("探测应当成功: %v", err)
	}
}

// TestProbeSendsBasicAuth 固化「代理带凭据时发 Proxy-Authorization」：
// 住宅代理几乎都要鉴权，不发就只能看到 407。
func TestProbeSendsBasicAuth(t *testing.T) {
	addr, gotAuth := fakeConnectProxy(t, "200 OK")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := Probe(ctx, "http://user:pass@"+addr, "api.deepai.org:443"); err != nil {
		t.Fatalf("探测应当成功: %v", err)
	}
	select {
	case auth := <-gotAuth:
		if auth != "Basic dXNlcjpwYXNz" { // base64("user:pass")
			t.Fatalf("Proxy-Authorization = %q", auth)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("假代理没有收到 Proxy-Authorization")
	}
}

// TestProbeRejectsNon2xx 固化「CONNECT 被拒即不可用」。
func TestProbeRejectsNon2xx(t *testing.T) {
	addr, _ := fakeConnectProxy(t, "407 Proxy Authentication Required")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := Probe(ctx, addr, "api.deepai.org:443"); err == nil {
		t.Fatal("407 时探测应当失败")
	}
}

// TestProbeSocks5DialFailure 固化「连不上 socks5 代理不会静默成功」。
func TestProbeSocks5DialFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := Probe(ctx, "socks5://127.0.0.1:1", "api.deepai.org:443")
	if err == nil || errors.Is(err, ErrUnsupportedScheme) {
		t.Fatalf("连不上时应报连接失败，实际 %v", err)
	}
}

// socks5Seen 是假 SOCKS5 代理观察到的握手细节。
type socks5Seen struct {
	target string
	user   string
	pass   string
	method byte
}

// fakeSocks5Proxy 起一个最小 SOCKS5 服务端（RFC 1928 握手 + CONNECT）。
//
// requireAuth=true 时只接受用户名/密码（RFC 1929）；reply 是 CONNECT 应答码，
// 0 表示成功。观察到的握手细节通过 channel 交回测试，避免数据竞争。
func fakeSocks5Proxy(t *testing.T, requireAuth bool, reply byte) (string, chan socks5Seen) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	seen := make(chan socks5Seen, 1)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				var out socks5Seen
				var head [2]byte
				if _, err := io.ReadFull(c, head[:]); err != nil {
					return
				}
				methods := make([]byte, head[1])
				if _, err := io.ReadFull(c, methods); err != nil {
					return
				}
				method := byte(0x00)
				if requireAuth {
					method = 0xff
					for _, m := range methods {
						if m == 0x02 {
							method = 0x02
						}
					}
				}
				out.method = method
				if _, err := c.Write([]byte{0x05, method}); err != nil {
					return
				}
				if method == 0xff {
					return
				}
				if method == 0x02 {
					var sub [2]byte
					if _, err := io.ReadFull(c, sub[:]); err != nil {
						return
					}
					user := make([]byte, sub[1])
					if _, err := io.ReadFull(c, user); err != nil {
						return
					}
					if _, err := io.ReadFull(c, head[:1]); err != nil {
						return
					}
					pass := make([]byte, head[0])
					if _, err := io.ReadFull(c, pass); err != nil {
						return
					}
					out.user, out.pass = string(user), string(pass)
					_, _ = c.Write([]byte{0x01, 0x00})
				}
				var req [5]byte
				if _, err := io.ReadFull(c, req[:]); err != nil {
					return
				}
				host := make([]byte, req[4])
				if _, err := io.ReadFull(c, host); err != nil {
					return
				}
				var port [2]byte
				if _, err := io.ReadFull(c, port[:]); err != nil {
					return
				}
				out.target = fmt.Sprintf("%s:%d", host, int(port[0])<<8|int(port[1]))
				select {
				case seen <- out:
				default:
				}
				_, _ = c.Write([]byte{0x05, reply, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			}(conn)
		}
	}()
	return ln.Addr().String(), seen
}

// TestProbeSOCKS5NoAuth 固化「socks5 无认证出口能探通」：URnetwork 的 socks 口
// 就是这样，而且 CONNECT 的 ATYP 必须是域名（网关推理请求也送域名）。
func TestProbeSOCKS5NoAuth(t *testing.T) {
	addr, seen := fakeSocks5Proxy(t, false, 0x00)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := Probe(ctx, "socks5://"+addr, "api.deepai.org:443"); err != nil {
		t.Fatalf("探测应当成功: %v", err)
	}
	select {
	case got := <-seen:
		if got.target != "api.deepai.org:443" {
			t.Fatalf("CONNECT 目标 = %q", got.target)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("假 SOCKS5 服务端没有收到 CONNECT")
	}
}

// TestProbeSOCKS5UserPass 固化「用户名+空密码」这种住宅代理常见写法：
// `socks5://token:@host:port` 必须走 RFC 1929 子协商并把 token 当用户名。
func TestProbeSOCKS5UserPass(t *testing.T) {
	addr, seen := fakeSocks5Proxy(t, true, 0x00)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := Probe(ctx, "socks5h://token@"+addr, "api.deepai.org:443"); err != nil {
		t.Fatalf("探测应当成功: %v", err)
	}
	select {
	case got := <-seen:
		if got.method != 0x02 {
			t.Fatalf("应选择用户名/密码认证，实际 method=%d", got.method)
		}
		if got.user != "token" || got.pass != "" {
			t.Fatalf("认证凭据 = %q/%q", got.user, got.pass)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("假 SOCKS5 服务端没有收到认证")
	}
}

// TestProbeSOCKS5AuthRejected 固化「认证失败要说得出来」：
// 把 0x02 当成功会让一大批死出口假装可用。
func TestProbeSOCKS5AuthRejected(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var head [2]byte
		_, _ = io.ReadFull(c, head[:])
		_, _ = io.CopyN(io.Discard, c, int64(head[1]))
		_, _ = c.Write([]byte{0x05, 0x02})
		var sub [2]byte
		_, _ = io.ReadFull(c, sub[:])
		_, _ = io.CopyN(io.Discard, c, int64(sub[1]))
		var plen [1]byte
		_, _ = io.ReadFull(c, plen[:])
		_, _ = io.CopyN(io.Discard, c, int64(plen[0]))
		_, _ = c.Write([]byte{0x01, 0x01}) // 认证失败
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = Probe(ctx, "socks5://bad@"+ln.Addr().String(), "api.deepai.org:443")
	if err == nil || !strings.Contains(err.Error(), "认证被拒") {
		t.Fatalf("认证失败应报“认证被拒”，实际 %v", err)
	}
}

// TestProbeSOCKS5ConnectRefused 固化「CONNECT 应答码要翻译成人话」。
func TestProbeSOCKS5ConnectRefused(t *testing.T) {
	addr, _ := fakeSocks5Proxy(t, false, 0x05) // 5 = connection refused
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := Probe(ctx, "socks5://"+addr, "api.deepai.org:443")
	if err == nil || !strings.Contains(err.Error(), "连接被拒绝") {
		t.Fatalf("应报连接被拒绝，实际 %v", err)
	}
}

// TestProbeSOCKS5RejectsBadTarget 固化「目标必须是 host:port」。
func TestProbeSOCKS5RejectsBadTarget(t *testing.T) {
	addr, _ := fakeSocks5Proxy(t, false, 0x00)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := Probe(ctx, "socks5://"+addr, "api.deepai.org"); err == nil {
		t.Fatal("缺少端口的 target 应当探测失败")
	}
}
