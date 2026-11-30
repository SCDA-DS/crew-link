package main

// Talking to SC Org Tools' Supabase. Only the crew.* functions are used, with the public (publishable) key;
// this PC is identified by its device token, never by your Discord or Supabase login.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultSupabaseURL = "https://qczklmiqqhdnwxjiendw.supabase.co"
	defaultAnonKey     = "sb_publishable_I_MGP4MeOAUNHH3nKWmdjA_BT6OK1wg"
	defaultWebURL      = "https://scda-crew.pages.dev"
)

type Supa struct {
	URL, Key string
	HTTP     *http.Client
}

func newSupa() *Supa {
	return &Supa{URL: defaultSupabaseURL, Key: defaultAnonKey, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// ErrUnlinked means the server no longer knows this PC's token.
var ErrUnlinked = errors.New("this PC isn't linked any more")

func (s *Supa) rpc(ctx context.Context, fn string, args any, out any) error {
	return s.rpcIn(ctx, "crew", fn, args, out)
}

func (s *Supa) rpcIn(ctx context.Context, schema, fn string, args any, out any) error {
	body, _ := json.Marshal(args)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/rest/v1/rpc/"+fn, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("apikey", s.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Profile", schema)
	req.Header.Set("Accept-Profile", schema)
	res, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Code == "28000" {
			return ErrUnlinked
		}
		if e.Message == "" {
			e.Message = strings.TrimSpace(string(b))
		}
		return fmt.Errorf("server: %s", e.Message)
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

const codeChars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O/1/I

func newLinkCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeChars[int(b[i])%len(codeChars)]
	}
	return string(b)
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func tokenHash(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Supa) StartLink(ctx context.Context, code, token, device string) error {
	return s.rpc(ctx, "start_link", map[string]any{"p_code": code, "p_secret_hash": tokenHash(token), "p_device_name": device}, nil)
}

type PollResult struct {
	State        string `json:"state"`
	DisplayName  string `json:"display_name"`
	ShareOrgName string `json:"share_org_name"`
}

func (s *Supa) PollLink(ctx context.Context, code, token string) (PollResult, error) {
	var rows []PollResult
	if err := s.rpc(ctx, "poll_link", map[string]any{"p_code": code, "p_secret_hash": tokenHash(token)}, &rows); err != nil {
		return PollResult{}, err
	}
	if len(rows) == 0 {
		return PollResult{State: "expired"}, nil
	}
	return rows[0], nil
}

type ReportResult struct {
	LinkedTo     string `json:"linked_to"`
	ShareOrgName string `json:"share_org_name"`
}

func (s *Supa) Report(ctx context.Context, token string, status map[string]any, events []Event) (ReportResult, error) {
	if events == nil {
		events = []Event{}
	}
	var rows []ReportResult
	err := s.rpc(ctx, "report", map[string]any{"p_token": token, "p_status": status, "p_events": events}, &rows)
	if err != nil || len(rows) == 0 {
		return ReportResult{}, err
	}
	return rows[0], nil
}

func (s *Supa) GoOffline(ctx context.Context, token string) error {
	return s.rpc(ctx, "go_offline", map[string]any{"p_token": token}, nil)
}

// LogGame saves contract results to your own contract log (Cargo Manifest). Re-sending is harmless.
func (s *Supa) LogGame(ctx context.Context, token string, entries []LogEntry) (int, error) {
	var n int
	err := s.rpcIn(ctx, "cargo", "log_game", map[string]any{"p_token": token, "p_entries": entries}, &n)
	return n, err
}
