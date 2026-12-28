package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"time"
)

// configTLS carrega TLS_CERT/TLS_CHAVE ou, sem eles, gera em memória um certificado autoassinado para localhost.
func configTLS(cert, chave string, agora time.Time) (*tls.Config, error) {
	if cert != "" || chave != "" {
		par, err := tls.LoadX509KeyPair(cert, chave)
		if err != nil {
			return nil, fmt.Errorf("carregar TLS_CERT/TLS_CHAVE: %w", err)
		}
		return &tls.Config{Certificates: []tls.Certificate{par}, MinVersion: tls.VersionTLS12}, nil
	}
	par, err := certificadoAutoassinado(agora)
	if err != nil {
		return nil, err
	}
	return &tls.Config{Certificates: []tls.Certificate{par}, MinVersion: tls.VersionTLS12}, nil
}

func certificadoAutoassinado(agora time.Time) (tls.Certificate, error) {
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("gerar chave ECDSA: %w", err)
	}
	serie, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("gerar número de série: %w", err)
	}
	modelo := &x509.Certificate{
		SerialNumber: serie,
		Subject:      pkix.Name{CommonName: "localhost", Organization: []string{"TwinPark (desenvolvimento)"}},
		NotBefore:    agora.Add(-time.Hour),
		NotAfter:     agora.Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, &chave.PublicKey, chave)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("criar certificado: %w", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: chave}, nil
}
