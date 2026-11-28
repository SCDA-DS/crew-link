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

// streamTelemetry opens TelemetryStream and calls onFrame for each message until ctx ends or the stream breaks.
func streamTelemetry(ctx context.Context, client *http.Client, port int, onFrame func([]byte)) error {
	empty := []byte{0, 0, 0, 0, 0} // uncompressed, zero-length TelemetryStreamRequest
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", port, streamPath), bytes.NewReader(empty))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("telemetry server answered HTTP %d", res.StatusCode)
	}
	if s := res.Header.Get("Grpc-Status"); s != "" && s != "0" {
		return fmt.Errorf("telemetry server: grpc-status %s %s", s, res.Header.Get("Grpc-Message"))
	}
	return readGRPCMessages(res.Body, onFrame, func() error {
		if s := res.Trailer.Get("Grpc-Status"); s != "" && s != "0" {
			return fmt.Errorf("telemetry stream ended: grpc-status %s %s", s, res.Trailer.Get("Grpc-Message"))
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
