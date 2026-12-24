package ssologin

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ブラウザはコールバックとは別に予備の接続を張ることがある
// 何も送らない接続が残っていても 承認のあとすぐに終わること
func TestCallbackServer_ClosesWithoutWaitingForSpareConnection(t *testing.T) {
	t.Parallel()

	server, err := startCallbackServer("127.0.0.1:0", "state")
	if err != nil {
		t.Fatal(err)
	}
	spare, err := new(net.Dialer).DialContext(t.Context(), "tcp", server.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = spare.Close() }()

	// 承認を受け取った時点でサーバーを閉じても ブラウザには画面が最後まで届くこと
	closed := make(chan time.Duration, 1)
	go func() {
		<-server.resultCh
		start := time.Now()
		server.close()
		closed <- time.Since(start)
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.redirectURIWithPort()+"?code=abc&state=state", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("画面が途中で切れた: %v", err)
	}
	if !strings.HasSuffix(strings.TrimSpace(string(body)), "</html>") {
		t.Fatalf("画面が最後まで届いていない: %d バイト", len(body))
	}
	if took := <-closed; took > time.Second {
		t.Fatalf("予備の接続を待っている: %v", took)
	}
}
