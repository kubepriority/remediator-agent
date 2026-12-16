package remote

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// TLSConfig define arquivos opcionais para verificacao de CA privada e mTLS
// na comunicacao de saida do agente remoto com o coordenador.
type TLSConfig struct {
	CAFile   string
	CertFile string
	KeyFile  string
}

// NewHTTPClient constroi um cliente HTTP seguro (TLS >= 1.2). Quando CAFile
// ou CertFile/KeyFile sao informados, habilita CA privada e autenticacao mTLS.
func NewHTTPClient(cfg TLSConfig, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	caFile := strings.TrimSpace(cfg.CAFile)
	certFile := strings.TrimSpace(cfg.CertFile)
	keyFile := strings.TrimSpace(cfg.KeyFile)
	if (certFile == "") != (keyFile == "") {
		return nil, fmt.Errorf("mTLS exige cert e key configurados juntos")
	}
	if caFile == "" && certFile == "" {
		return &http.Client{Timeout: timeout}, nil
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pemBytes, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("ler CA TLS %s: %w", caFile, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("CA TLS invalida em %s", caFile)
		}
		tlsCfg.RootCAs = pool
	}
	if certFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("carregar certificado cliente mTLS: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tlsCfg
	return &http.Client{Timeout: timeout, Transport: tr}, nil
}
