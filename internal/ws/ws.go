package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	OpContinuation byte = 0x0
	OpText         byte = 0x1
	OpBinary       byte = 0x2
	OpClose        byte = 0x8
	OpPing         byte = 0x9
	OpPong         byte = 0xA

	wsGUID                 = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	defaultMaxMessageBytes = 256 * 1024
	defaultWriteTimeout    = 10 * time.Second
)

var (
	ErrBadHandshake    = errors.New("websocket handshake failed")
	ErrMessageTooLarge = errors.New("websocket message too large")
	ErrProtocol        = errors.New("websocket protocol error")
)

// Conn 是一个基于标准库实现的 RFC 6455 WebSocket 连接，支持并发安全写入与控制帧自动响应。
type Conn struct {
	netConn         net.Conn
	br              *bufio.Reader
	bw              *bufio.Writer
	isServer        bool
	maxMessageBytes int64
	writeTimeout    time.Duration

	writeMu   sync.Mutex
	closeOnce sync.Once
	pongMu    sync.RWMutex
	onPong    func([]byte)
}

// Upgrade 将 HTTP 请求升级为服务端 WebSocket 连接。
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return nil, ErrBadHandshake
	}
	if !headerContainsToken(r.Header.Get("Connection"), "upgrade") ||
		!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") ||
		strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) != "13" {
		http.Error(w, "bad websocket upgrade request", http.StatusBadRequest)
		return nil, ErrBadHandshake
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		http.Error(w, "missing Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, ErrBadHandshake
	}

	var (
		netConn net.Conn
		rw      *bufio.ReadWriter
		err     error
	)
	if hj, ok := w.(http.Hijacker); ok {
		netConn, rw, err = hj.Hijack()
	} else {
		rc := http.NewResponseController(w)
		netConn, rw, err = rc.Hijack()
	}
	if err != nil {
		return nil, err
	}
	_ = netConn.SetDeadline(time.Time{})

	accept := computeAccept(key)
	var resp strings.Builder
	resp.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	resp.WriteString("Upgrade: websocket\r\n")
	resp.WriteString("Connection: Upgrade\r\n")
	resp.WriteString("Sec-WebSocket-Accept: ")
	resp.WriteString(accept)
	resp.WriteString("\r\n")
	if proto := firstToken(r.Header.Get("Sec-WebSocket-Protocol")); proto != "" {
		resp.WriteString("Sec-WebSocket-Protocol: ")
		resp.WriteString(proto)
		resp.WriteString("\r\n")
	}
	resp.WriteString("\r\n")

	if _, err := rw.WriteString(resp.String()); err != nil {
		_ = netConn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = netConn.Close()
		return nil, err
	}

	return &Conn{
		netConn:         netConn,
		br:              rw.Reader,
		bw:              rw.Writer,
		isServer:        true,
		maxMessageBytes: defaultMaxMessageBytes,
		writeTimeout:    defaultWriteTimeout,
	}, nil
}

// Dial 建立客户端 WebSocket 连接（用于测试及服务端互联）。
func Dial(rawURL string, header http.Header) (*Conn, *http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil, err
	}
	var (
		netConn net.Conn
		addr    = u.Host
	)
	switch strings.ToLower(u.Scheme) {
	case "ws":
		if !strings.Contains(addr, ":") {
			addr += ":80"
		}
		netConn, err = net.DialTimeout("tcp", addr, 10*time.Second)
	case "wss":
		if !strings.Contains(addr, ":") {
			addr += ":443"
		}
		netConn, err = tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", addr, &tls.Config{
			ServerName: u.Hostname(),
		})
	default:
		return nil, nil, fmt.Errorf("unsupported websocket scheme: %s", u.Scheme)
	}
	if err != nil {
		return nil, nil, err
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = netConn.Close()
		return nil, nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(keyBytes)

	reqPath := u.RequestURI()
	if reqPath == "" {
		reqPath = "/"
	}
	var reqBuf strings.Builder
	reqBuf.WriteString("GET ")
	reqBuf.WriteString(reqPath)
	reqBuf.WriteString(" HTTP/1.1\r\n")
	reqBuf.WriteString("Host: ")
	reqBuf.WriteString(u.Host)
	reqBuf.WriteString("\r\n")
	reqBuf.WriteString("Upgrade: websocket\r\n")
	reqBuf.WriteString("Connection: Upgrade\r\n")
	reqBuf.WriteString("Sec-WebSocket-Key: ")
	reqBuf.WriteString(secKey)
	reqBuf.WriteString("\r\n")
	reqBuf.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, vals := range header {
		for _, v := range vals {
			reqBuf.WriteString(k)
			reqBuf.WriteString(": ")
			reqBuf.WriteString(v)
			reqBuf.WriteString("\r\n")
		}
	}
	reqBuf.WriteString("\r\n")

	bw := bufio.NewWriter(netConn)
	br := bufio.NewReader(netConn)
	if _, err := bw.WriteString(reqBuf.String()); err != nil {
		_ = netConn.Close()
		return nil, nil, err
	}
	if err := bw.Flush(); err != nil {
		_ = netConn.Close()
		return nil, nil, err
	}

	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = netConn.Close()
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = netConn.Close()
		return nil, resp, ErrBadHandshake
	}
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")) != computeAccept(secKey) {
		_ = netConn.Close()
		return nil, resp, ErrBadHandshake
	}

	return &Conn{
		netConn:         netConn,
		br:              br,
		bw:              bw,
		isServer:        false,
		maxMessageBytes: defaultMaxMessageBytes,
		writeTimeout:    defaultWriteTimeout,
	}, resp, nil
}

func (c *Conn) SetReadDeadline(t time.Time) error {
	return c.netConn.SetReadDeadline(t)
}

func (c *Conn) SetPongHandler(fn func([]byte)) {
	c.pongMu.Lock()
	c.onPong = fn
	c.pongMu.Unlock()
}

func (c *Conn) ReadMessage() (byte, []byte, error) {
	var (
		msgOp byte
		buf   []byte
	)
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case OpPing:
			_ = c.WritePong(payload)
			continue
		case OpPong:
			c.pongMu.RLock()
			fn := c.onPong
			c.pongMu.RUnlock()
			if fn != nil {
				fn(payload)
			}
			continue
		case OpClose:
			_ = c.WriteClose(1000, "")
			return 0, nil, io.EOF
		case OpText, OpBinary:
			if msgOp != 0 {
				return 0, nil, ErrProtocol
			}
			msgOp = op
			if int64(len(payload)) > c.maxMessageBytes {
				return 0, nil, ErrMessageTooLarge
			}
			buf = append(buf, payload...)
		case OpContinuation:
			if msgOp == 0 {
				return 0, nil, ErrProtocol
			}
			if int64(len(buf)+len(payload)) > c.maxMessageBytes {
				return 0, nil, ErrMessageTooLarge
			}
			buf = append(buf, payload...)
		default:
			return 0, nil, ErrProtocol
		}
		if fin {
			return msgOp, buf, nil
		}
	}
}

func (c *Conn) readFrame() (bool, byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(c.br, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin := (head[0] & 0x80) != 0
	op := head[0] & 0x0f
	masked := (head[1] & 0x80) != 0
	length := uint64(head[1] & 0x7f)

	if c.isServer && !masked {
		return false, 0, nil, ErrProtocol
	}
	if op >= 0x8 && (!fin || length > 125) {
		return false, 0, nil, ErrProtocol
	}

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
		if length&(1<<63) != 0 {
			return false, 0, nil, ErrProtocol
		}
	}

	if length > uint64(c.maxMessageBytes) {
		return false, 0, nil, ErrMessageTooLarge
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}

	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return fin, op, payload, nil
}

func (c *Conn) WriteText(payload []byte) error {
	return c.writeFrame(OpText, payload)
}

func (c *Conn) WriteJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeFrame(OpText, raw)
}

func (c *Conn) WritePing(payload []byte) error {
	if len(payload) > 125 {
		payload = payload[:125]
	}
	return c.writeFrame(OpPing, payload)
}

func (c *Conn) WritePong(payload []byte) error {
	if len(payload) > 125 {
		payload = payload[:125]
	}
	return c.writeFrame(OpPong, payload)
}

func (c *Conn) WriteClose(code uint16, reason string) error {
	if len(reason) > 123 {
		reason = reason[:123]
	}
	payload := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(payload[:2], code)
	copy(payload[2:], reason)
	return c.writeFrame(OpClose, payload)
}

func (c *Conn) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.writeTimeout > 0 {
		_ = c.netConn.SetWriteDeadline(time.Now().Add(c.writeTimeout))
	}

	var head [14]byte
	head[0] = 0x80 | (opcode & 0x0f)
	n := len(payload)
	idx := 2
	switch {
	case n < 126:
		head[1] = byte(n)
	case n <= 65535:
		head[1] = 126
		binary.BigEndian.PutUint16(head[2:4], uint16(n))
		idx = 4
	default:
		head[1] = 127
		binary.BigEndian.PutUint64(head[2:10], uint64(n))
		idx = 10
	}

	if !c.isServer {
		head[1] |= 0x80
		var maskKey [4]byte
		if _, err := rand.Read(maskKey[:]); err != nil {
			return err
		}
		copy(head[idx:idx+4], maskKey[:])
		idx += 4
		if _, err := c.bw.Write(head[:idx]); err != nil {
			return err
		}
		if n > 0 {
			masked := make([]byte, n)
			for i := 0; i < n; i++ {
				masked[i] = payload[i] ^ maskKey[i%4]
			}
			if _, err := c.bw.Write(masked); err != nil {
				return err
			}
		}
		return c.bw.Flush()
	}

	if _, err := c.bw.Write(head[:idx]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.bw.Write(payload); err != nil {
			return err
		}
	}
	return c.bw.Flush()
}

func (c *Conn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		err = c.netConn.Close()
	})
	return err
}

func computeAccept(key string) string {
	sum := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func headerContainsToken(headerVal, target string) bool {
	for _, part := range strings.Split(headerVal, ",") {
		if strings.EqualFold(strings.TrimSpace(part), target) {
			return true
		}
	}
	return false
}

func firstToken(headerVal string) string {
	for _, part := range strings.Split(headerVal, ",") {
		token := strings.TrimSpace(part)
		if token != "" {
			return token
		}
	}
	return ""
}
