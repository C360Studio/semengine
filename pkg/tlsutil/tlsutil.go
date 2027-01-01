// Package tlsutil provides TLS configuration utilities for secure connections.
package tlsutil

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/security"
)

// LoadServerTLSConfig builds the tls.Config for a server from its security settings, applying
// cfg.MTLS when it is enabled. SemEngine's own servers use it, and a product's server gets the
// same rules by calling it with component.Dependencies.Security.TLS.Server.
//
// With server TLS and mTLS both off it returns nil and no error, which means plain HTTP: check
// for nil before serving TLS.
//
// Enabling mTLS while server TLS is disabled is refused with errs.ErrInvalidConfig: a plain HTTP
// server cannot verify a client certificate, so there is no config that honours both. An enabled
// server asking for ACME is refused too, and one whose every client needs a certificate with no
// ClientCAFiles to check it by.
func LoadServerTLSConfig(cfg security.ServerTLSConfig) (*tls.Config, error) {
	if cfg.MTLS.Enabled && !cfg.Enabled {
		return nil, errs.WrapInvalid(errs.ErrInvalidConfig, "tlsutil", "LoadServerTLSConfig",
			"mTLS is enabled but server TLS is not")
	}
	if !cfg.Enabled {
		return nil, nil
	}
	if err := checkManualMode(cfg.Mode, cfg.ACME, "LoadServerTLSConfig"); err != nil {
		return nil, err
	}

	minVersion, err := parseTLSVersion(cfg.MinVersion)
	if err != nil {
		return nil, errs.WrapInvalid(err, "tlsutil", "LoadServerTLSConfig", "parse min_version")
	}

	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, errs.WrapFatal(err, "tlsutil", "LoadServerTLSConfig", "load certificate")
	}

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   minVersion,
	}

	if cfg.MTLS.Enabled {
		if err := applyMTLSConfig(tlsConfig, cfg.MTLS); err != nil {
			return nil, err
		}
	}

	return tlsConfig, nil
}

// LoadClientTLSConfig builds the tls.Config for a client from its security settings. A product's
// client calls it with component.Dependencies.Security.TLS.Client.
//
// The CAs in CAFiles are trusted in addition to the system's. If the system's cannot be read, only
// those in CAFiles are trusted. When cfg.MTLS is enabled, its key pair is the client certificate.
// A configuration asking for ACME is refused with errs.ErrInvalidConfig. The result is never nil
// without an error.
func LoadClientTLSConfig(cfg security.ClientTLSConfig) (*tls.Config, error) {
	if err := checkManualMode(cfg.Mode, cfg.ACME, "LoadClientTLSConfig"); err != nil {
		return nil, err
	}
	minVersion, err := parseTLSVersion(cfg.MinVersion)
	if err != nil {
		return nil, errs.WrapInvalid(err, "tlsutil", "LoadClientTLSConfig", "parse min_version")
	}

	tlsConfig := &tls.Config{
		MinVersion: minVersion,
	}

	// Start with system CA pool
	rootCAs, err := x509.SystemCertPool()
	if err != nil {
		// If system pool unavailable, create empty pool
		rootCAs = x509.NewCertPool()
	}

	// Add additional CAs from config
	if err := appendCAFiles(rootCAs, cfg.CAFiles, "LoadClientTLSConfig", "CA"); err != nil {
		return nil, err
	}

	tlsConfig.RootCAs = rootCAs

	// Handle InsecureSkipVerify
	// Note: Setting this is intentional via config - operators know the security implications
	if cfg.InsecureSkipVerify {
		tlsConfig.InsecureSkipVerify = true
	}

	if cfg.MTLS.Enabled {
		clientCert, err := tls.LoadX509KeyPair(cfg.MTLS.CertFile, cfg.MTLS.KeyFile)
		if err != nil {
			return nil, errs.WrapFatal(err, "tlsutil", "LoadClientTLSConfig",
				fmt.Sprintf("load client certificate %s with key %s", cfg.MTLS.CertFile, cfg.MTLS.KeyFile))
		}
		tlsConfig.Certificates = []tls.Certificate{clientCert}
	}

	return tlsConfig, nil
}

// checkManualMode refuses a mode other than empty or "manual", and an enabled ACME block, with
// errs.ErrInvalidConfig naming the key. SemEngine has no ACME loader yet, so serving the
// certificate files instead would ignore what the operator asked for (security-config spec,
// "Settings no SemEngine code applies yet are refused"). The other ACME settings act only
// under acme.enabled, so refusing it covers them.
func checkManualMode(mode string, acme security.ACMEConfig, method string) error {
	if mode != "" && mode != "manual" {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "tlsutil", method,
			fmt.Sprintf("mode %q is not supported (must be \"\" or \"manual\")", mode))
	}
	if acme.Enabled {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "tlsutil", method,
			"acme.enabled is true but ACME is not supported")
	}
	return nil
}

// appendCAFiles adds the PEM certificates in files to pool. A file that cannot be read or
// holds no certificate is fatal and named; label ("CA" or "client CA") keeps each caller's text.
func appendCAFiles(pool *x509.CertPool, files []string, method, label string) error {
	for _, caFile := range files {
		caPEM, err := os.ReadFile(caFile)
		if err != nil {
			return errs.WrapFatal(err, "tlsutil", method, fmt.Sprintf("read %s file %s", label, caFile))
		}
		if !pool.AppendCertsFromPEM(caPEM) {
			return errs.WrapFatal(fmt.Errorf("invalid PEM data"), "tlsutil", method,
				fmt.Sprintf("parse %s certificate from %s", label, caFile))
		}
	}
	return nil
}

// applyMTLSConfig applies mTLS settings to existing tls.Config. With no client CA no client
// certificate can be verified, so settings under which every client needs one (it is not optional,
// or a list of names is set) are refused: a server started with them would refuse everyone.
func applyMTLSConfig(tlsConfig *tls.Config, mtlsCfg security.ServerMTLSConfig) error {
	if len(mtlsCfg.ClientCAFiles) == 0 && (!mtlsCfg.ClientCertOptional || len(mtlsCfg.AllowedClientCNs) > 0) {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "tlsutil", "applyMTLSConfig",
			"client certificates are required but client_ca_files names no CA to check them")
	}

	// Load client CA certificates for validation
	clientCAs := x509.NewCertPool()
	if err := appendCAFiles(clientCAs, mtlsCfg.ClientCAFiles, "applyMTLSConfig", "client CA"); err != nil {
		return err
	}

	tlsConfig.ClientCAs = clientCAs
	// A client certificate is required unless the configuration says otherwise, so the
	// zero value fails closed.
	if mtlsCfg.ClientCertOptional {
		tlsConfig.ClientAuth = tls.VerifyClientCertIfGiven
	} else {
		tlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
	}

	// Optional: CN whitelist verification
	if len(mtlsCfg.AllowedClientCNs) > 0 {
		tlsConfig.VerifyPeerCertificate = func(_ [][]byte, verifiedChains [][]*x509.Certificate) error {
			return verifyAllowedClientCN(verifiedChains, mtlsCfg.AllowedClientCNs)
		}
	}

	return nil
}

// verifyAllowedClientCN checks if client certificate CN is in whitelist
func verifyAllowedClientCN(chains [][]*x509.Certificate, allowedCNs []string) error {
	if len(chains) == 0 {
		return fmt.Errorf("no verified certificate chains")
	}

	leafCert := chains[0][0]
	for _, allowedCN := range allowedCNs {
		if leafCert.Subject.CommonName == allowedCN {
			return nil
		}
	}

	return fmt.Errorf("client certificate CN '%s' not in allowed list",
		leafCert.Subject.CommonName)
}

// parseTLSVersion converts version string to crypto/tls constant.
// Empty means the default, TLS 1.2. Any other value is refused, as the config
// package refuses it at boot: a typo must not silently become TLS 1.2.
func parseTLSVersion(version string) (uint16, error) {
	switch version {
	case "1.3":
		return tls.VersionTLS13, nil
	case "1.2", "":
		return tls.VersionTLS12, nil
	default:
		return 0, fmt.Errorf("invalid TLS version %q (must be \"1.2\" or \"1.3\")", version)
	}
}
