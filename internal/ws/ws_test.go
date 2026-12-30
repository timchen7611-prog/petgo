package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebSocketRoundTripAndPing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			op, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if op == OpText {
				_ = conn.WriteText([]byte("echo:" + string(msg)))
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer client.Close()

	pongCh := make(chan string, 1)
	client.SetPongHandler(func(b []byte) {
		pongCh <- string(b)
	})

	if err := client.WritePing([]byte("hb")); err != nil {
		t.Fatalf("WritePing failed: %v", err)
	}
	if err := client.WriteText([]byte("hello-petgo")); err != nil {
		t.Fatalf("WriteText failed: %v", err)
	}

	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	op, payload, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage failed: %v", err)
	}
	if op != OpText || string(payload) != "echo:hello-petgo" {
		t.Fatalf("unexpected message: op=%d payload=%q", op, string(payload))
	}

	select {
	case p := <-pongCh:
		if p != "hb" {
			t.Fatalf("unexpected pong payload: %q", p)
		}
	case <-time.After(time.Second):
		t.Fatal("expected pong reply")
	}
}
