package main

import (
	"bytes"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

// deviceCertificatePeerAuth validates the device identity for the in-process
// NATS certificate-rotation handler. It is never registered as an HTTP route.
func (s *Server) deviceCertificatePeerAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r == nil || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 ||
			len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) < 2 {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_required"})
			return
		}
		leaf := r.TLS.PeerCertificates[0]
		verifiedLeaf := r.TLS.VerifiedChains[0][0]
		if leaf == nil || verifiedLeaf == nil || !bytes.Equal(leaf.Raw, verifiedLeaf.Raw) {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_unverified"})
			return
		}
		deviceID, err := endpointDeviceIDFromCertificate(leaf)
		if err != nil || r.PathValue("id") != deviceID {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_identity_mismatch"})
			return
		}
		issuer := r.TLS.VerifiedChains[0][1]
		if issuer == nil {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_issuer_missing"})
			return
		}
		issuerPEM, crlPEM, err := s.currentDeviceCertificateRevocationMaterial()
		if err != nil {
			log.Printf("NATS device certificate revocation material unavailable: %v", err)
			write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_revocation_unavailable"})
			return
		}
		installedIssuer, err := parseSingleCertificate(issuerPEM)
		if err != nil || !bytes.Equal(installedIssuer.Raw, issuer.Raw) {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_untrusted_issuer"})
			return
		}
		leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
		if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, time.Now().UTC()); err != nil {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_revoked_or_crl_invalid"})
			return
		}
		if err := s.validateDeviceCertificateRecordContext(r.Context(), deviceID, leaf); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				log.Printf("NATS device database validation unavailable for %s: %v", deviceID, err)
				write(w, http.StatusServiceUnavailable, response{"error": "device_identity_validation_unavailable"})
				return
			}
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_not_authorized"})
			return
		}
		next(w, r)
	}
}
