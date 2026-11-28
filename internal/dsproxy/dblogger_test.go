package dsproxy

import (
	"net/http/httptest"
	"testing"
)

func TestExtractClientIP(t *testing.T) {
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.RemoteAddr = "10.0.0.1:4321"
	if got := extractClientIP(req); got != "10.0.0.1" {
		t.Fatalf("RemoteAddr fallback = %q, want 10.0.0.1", got)
	}

	req.Header.Set("X-Real-IP", "203.0.113.9")
	if got := extractClientIP(req); got != "203.0.113.9" {
		t.Fatalf("X-Real-IP = %q, want 203.0.113.9", got)
	}

	req.Header.Set("X-Forwarded-For", "198.51.100.42, 10.0.0.2")
	if got := extractClientIP(req); got != "198.51.100.42" {
		t.Fatalf("X-Forwarded-For = %q, want 198.51.100.42", got)
	}

	req.Header.Set("CF-Connecting-IP", "192.0.2.77")
	if got := extractClientIP(req); got != "192.0.2.77" {
		t.Fatalf("CF-Connecting-IP = %q, want 192.0.2.77", got)
	}
}

func TestExtractUserQuestion(t *testing.T) {
	packed := "[Instruções do sistema]\nSeja direto\n\n[Histórico da conversa]\nUsuário: oi\n\n[Mensagem atual do usuário]\nQual a capital do Brasil?"
	if got := extractUserQuestion(packed); got != "Qual a capital do Brasil?" {
		t.Fatalf("packed question = %q", got)
	}
	if got := extractUserQuestion("  Olá mundo  "); got != "Olá mundo" {
		t.Fatalf("plain question = %q", got)
	}
}
