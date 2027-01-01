package tinvest

import (
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"errors"

	"google.golang.org/grpc/credentials"
)

// Russian Trusted Root CA from https://gu-st.ru/content/lending/russian_trusted_root_ca_pem.crt
//
//go:embed root.pem
var rootPEM []byte

func Credentials() (credentials.TransportCredentials, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}

	if !roots.AppendCertsFromPEM(rootPEM) {
		return nil, errors.New("invalid T-Invest CA certificate")
	}

	return credentials.NewTLS(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}), nil
}
