package ref

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

// maxCAFile bounds a PEM bundle without trusting the reported file size.
const maxCAFile = 1 << 20

func vaultTransport(caFile string) (http.RoundTripper, error) {
	if caFile == "" {
		return http.DefaultTransport, nil
	}
	roots, err := vaultRoots(caFile)
	if err != nil {
		return nil, err
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errs.New(errs.Config, "vault ca_file requires an HTTP transport with TLS support")
	}
	transport := base.Clone()
	// Custom TLS dialers bypass certificate and hostname verification in TLSClientConfig.
	transport.DialTLSContext = nil
	transport.DialTLS = nil //nolint:staticcheck // Legacy hooks also bypass TLS verification.
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	}
	transport.TLSClientConfig.RootCAs = roots
	transport.TLSClientConfig.InsecureSkipVerify = false
	transport.TLSClientConfig.ServerName = ""
	return transport, nil
}

func vaultRoots(name string) (*x509.CertPool, error) {
	file, err := openCAFile(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bundle, err := io.ReadAll(io.LimitReader(file, maxCAFile+1))
	if err != nil || len(bundle) > maxCAFile {
		return nil, invalidCAFile()
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, errs.New(errs.Config, "vault ca_file: system certificate roots are unavailable")
	}
	if !roots.AppendCertsFromPEM(bundle) {
		return nil, invalidCAFile()
	}
	return roots, nil
}

func invalidCAFile() error {
	return errs.New(errs.Config, "vault ca_file is unreadable, unsafe, oversized or not a regular PEM bundle")
}
