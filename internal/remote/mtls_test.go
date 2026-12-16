package remote

import (
	"testing"
	"time"
)

func TestNewHTTPClient(t *testing.T) {
	c, err := NewHTTPClient(TLSConfig{}, 10*time.Second)
	if err != nil {
		t.Fatalf("esperava sucesso sem TLS customizado, obteve %v", err)
	}
	if c.Timeout != 10*time.Second {
		t.Fatalf("timeout esperado 10s, obteve %v", c.Timeout)
	}
	if _, err := NewHTTPClient(TLSConfig{CertFile: "/tmp/nao-existe.crt"}, 0); err == nil {
		t.Fatal("esperava erro quando cert sem key")
	}
	if _, err := NewHTTPClient(TLSConfig{CAFile: "/tmp/ca-nao-existe.crt"}, 0); err == nil {
		t.Fatal("esperava erro quando CA inexistente")
	}
}
