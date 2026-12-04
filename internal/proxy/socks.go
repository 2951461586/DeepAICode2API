package proxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// SOCKS5 协议常量（RFC 1928 连接、RFC 1929 用户名/密码认证）。
const (
	socksVersion    = 0x05
	socksAuthNone   = 0x00
	socksAuthUserPw = 0x02
	socksAuthNoWay  = 0xff
	socksCmdConnect = 0x01
	socksATYPDomain = 0x03
)

// socksReplyError 把 CONNECT 应答码翻成可读原因。
//
// 线上排障只关心「为什么没通」：5 是出口自己拒绝，4 是域名解析不出来，
// 2 是出口侧的规则（多数住宅代理对敏感目标就是这一条）。
var socksReplyError = map[byte]string{
	1: "一般性失败",
	2: "出口规则不允许",
	3: "网络不可达",
	4: "主机不可达",
	5: "连接被拒绝",
	6: "TTL 过期",
	7: "命令不支持",
	8: "地址类型不支持",
}

// probeSOCKS5 在已连通的代理连接上完成 SOCKS5 握手 + CONNECT。
//
// socks5 与 socks5h 在这里等价：探活只关心「能不能把 target 打出去」，
// 而两种写法在实际请求里都由代理侧解析域名（网关的推理请求也送域名），
// 所以统一走 ATYP=DOMAIN，除非 target 本身就是 IP。
func probeSOCKS5(conn net.Conn, u *url.URL, target string) error {
	host, port, err := splitTarget(target)
	if err != nil {
		return err
	}

	methods := []byte{socksAuthNone}
	withAuth := u.User != nil && u.User.Username() != ""
	if withAuth {
		methods = append(methods, socksAuthUserPw)
	}
	if err := socksHandshake(conn, methods, u); err != nil {
		return err
	}
	return socksConnect(conn, host, port)
}

func socksHandshake(conn net.Conn, methods []byte, u *url.URL) error {
	greeting := append([]byte{socksVersion, byte(len(methods))}, methods...)
	if _, err := conn.Write(greeting); err != nil {
		return fmt.Errorf("proxy: SOCKS5 写握手失败: %w", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return fmt.Errorf("proxy: SOCKS5 读握手响应失败: %w", err)
	}
	if reply[0] != socksVersion {
		return fmt.Errorf("proxy: SOCKS5 版本不符（%d）", reply[0])
	}
	switch reply[1] {
	case socksAuthNone:
		return nil
	case socksAuthUserPw:
		return socksUserPassAuth(conn, u)
	case socksAuthNoWay:
		return errors.New("proxy: SOCKS5 要求认证，但代理串里没有用户名")
	default:
		return fmt.Errorf("proxy: SOCKS5 不支持的认证方式（%d）", reply[1])
	}
}

func socksUserPassAuth(conn net.Conn, u *url.URL) error {
	if u.User == nil || u.User.Username() == "" {
		return errors.New("proxy: SOCKS5 要求用户名/密码认证，但代理串里没有凭据")
	}
	user := u.User.Username()
	pass, _ := u.User.Password()
	if len(user) > 255 || len(pass) > 255 {
		return errors.New("proxy: SOCKS5 用户名或密码超过 255 字节")
	}
	buf := make([]byte, 0, 3+len(user)+len(pass))
	buf = append(buf, 0x01, byte(len(user)))
	buf = append(buf, user...)
	buf = append(buf, byte(len(pass)))
	buf = append(buf, pass...)
	if _, err := conn.Write(buf); err != nil {
		return fmt.Errorf("proxy: SOCKS5 写认证失败: %w", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return fmt.Errorf("proxy: SOCKS5 读认证响应失败: %w", err)
	}
	if reply[1] != 0x00 {
		return errors.New("proxy: SOCKS5 认证被拒（用户名/密码不对）")
	}
	return nil
}

func socksConnect(conn net.Conn, host string, port int) error {
	req := []byte{socksVersion, socksCmdConnect, 0x00, socksATYPDomain, byte(len(host))}
	req = append(req, host...)
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return fmt.Errorf("proxy: SOCKS5 写 CONNECT 失败: %w", err)
	}
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return fmt.Errorf("proxy: SOCKS5 读 CONNECT 响应失败: %w", err)
	}
	if head[0] != socksVersion {
		return fmt.Errorf("proxy: SOCKS5 应答版本不符（%d）", head[0])
	}
	if head[1] != 0x00 {
		reason, ok := socksReplyError[head[1]]
		if !ok {
			reason = "未知应答码"
		}
		return fmt.Errorf("proxy: SOCKS5 CONNECT 被拒（%s，code=%d）", reason, head[1])
	}
	// 消费 BND.ADDR/BND.PORT：探活不关心绑定地址，但留着会让连接处于半读状态。
	size := 0
	switch head[3] {
	case 0x01: // IPv4
		size = 4
	case 0x04: // IPv6
		size = 16
	case socksATYPDomain:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return fmt.Errorf("proxy: SOCKS5 读绑定地址失败: %w", err)
		}
		size = int(l[0])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(size+2)); err != nil {
		return fmt.Errorf("proxy: SOCKS5 读绑定地址失败: %w", err)
	}
	return nil
}

// splitTarget 把 "host:port" 拆开；域名里不允许出现空白或冒号。
func splitTarget(target string) (string, int, error) {
	host, portRaw, err := net.SplitHostPort(strings.TrimSpace(target))
	if err != nil {
		return "", 0, fmt.Errorf("proxy: 探活目标非法（%q）: %w", target, err)
	}
	port, err := strconv.Atoi(portRaw)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("proxy: 探活目标端口非法（%q）", target)
	}
	if host == "" || len(host) > 255 {
		return "", 0, fmt.Errorf("proxy: 探活目标主机非法（%q）", target)
	}
	return host, port, nil
}
