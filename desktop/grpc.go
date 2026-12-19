package main

// A minimal gRPC client for the game's local telemetry server (plain HTTP/2 on 127.0.0.1, no TLS).
// Go 1.24's net/http speaks unencrypted HTTP/2 natively, so no gRPC library is needed.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

const streamPath = "/sc.game.telemetry.v1.GameTelemetryService/TelemetryStream"

func newH2CClient() *http.Client {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	return &http.Client{Transport: &http.Transport{
		Protocols:   &p,
		DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
	}}
}

// portOpen is a cheap check before attempting a stream.
func portOpen(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// errNeedPassphrase means the game refused the stream: 5.0+ asks apps for the passphrase shown in its settings menu.
var errNeedPassphrase = errors.New("the game asked for its telemetry passphrase")

// requestBody frames the (empty) TelemetryStreamRequest.
func requestBody() []byte { return []byte{0, 0, 0, 0, 0} }

// authHeaders: the game checks the gRPC metadata entry "authorization: Bearer <passphrase>" (SDK 5.0; "Bearer" is
// case-sensitive). 4.10 has no passphrase, so nothing is sent.
func authHeaders(pass string) map[string]string {
	if pass == "" {
		return map[string]string{}
	}
	return map[string]string{"authorization": "Bearer " + pass}
}

func grpcErr(where, status, message string) error {
	if status == "16" || status == "7" { // UNAUTHENTICATED, PERMISSION_DENIED
		return errNeedPassphrase
	}
	switch status {
	case "14": // UNAVAILABLE
		return fmt.Errorf("the game has no telemetry passphrase yet — switch Game Telemetry on in Options → FOIP (%s)", message)
	case "8": // RESOURCE_EXHAUSTED
		return fmt.Errorf("the game is briefly refusing connections after wrong passphrases (%s)", message)
	}
	return fmt.Errorf("%s: grpc-status %s %s", where, status, message)
}

// streamTelemetry opens TelemetryStream and calls onFrame for each message until ctx ends or the stream breaks.
func streamTelemetry(ctx context.Context, client *http.Client, port int, pass string, onFrame func([]byte)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", port, streamPath), bytes.NewReader(requestBody()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	for k, v := range authHeaders(pass) {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("telemetry server answered HTTP %d", res.StatusCode)
	}
	if s := res.Header.Get("Grpc-Status"); s != "" && s != "0" {
		return grpcErr("telemetry server", s, res.Header.Get("Grpc-Message"))
	}
	return readGRPCMessages(res.Body, onFrame, func() error {
		if s := res.Trailer.Get("Grpc-Status"); s != "" && s != "0" {
			return grpcErr("telemetry stream ended", s, res.Trailer.Get("Grpc-Message"))
		}
		return io.EOF
	})
}

// readGRPCMessages splits a gRPC body into length-prefixed messages.
func readGRPCMessages(body io.Reader, onMsg func([]byte), atEnd func() error) error {
	r := bufio.NewReaderSize(body, 64<<10)
	hdr := make([]byte, 5)
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if errors.Is(err, io.EOF) {
				return atEnd()
			}
			return err
		}
		if hdr[0] != 0 {
			return errors.New("compressed telemetry frames aren't supported")
		}
		n := binary.BigEndian.Uint32(hdr[1:])
		if n > 8<<20 {
			return errors.New("telemetry frame too large")
		}
		msg := make([]byte, n)
		if _, err := io.ReadFull(r, msg); err != nil {
			return err
		}
		onMsg(msg)
	}
}
