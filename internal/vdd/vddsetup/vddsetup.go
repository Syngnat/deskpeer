package vddsetup

import (
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/vdd"
)

// IsAcceptablePnpUtilInstallExitCode reports whether a pnputil /add-driver exit
// code indicates success (0), already staged / no matching device yet (259 =
// ERROR_NO_MORE_ITEMS), or staged pending reboot (3010 = ERROR_SUCCESS_REBOOT_REQUIRED).
func IsAcceptablePnpUtilInstallExitCode(code int) bool {
	return code == 0 || code == 259 || code == 3010
}

// ValidateDriverCertificate ensures a bundled driver certificate is a valid,
// unexpired Code-Signing-only certificate for DeskPeer Virtual Display Driver
// before it can be trusted in LocalMachine\Root and LocalMachine\TrustedPublisher.
// Rejecting ServerAuth/ClientAuth/Any EKU prevents any TLS MITM root abuse.
func ValidateDriverCertificate(certDER []byte, now time.Time) error {
	if len(certDER) == 0 {
		return errors.New("empty driver certificate")
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return fmt.Errorf("parse driver certificate: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(cert.Subject.CommonName), vdd.CertSubjectMatch) {
		return fmt.Errorf("unexpected driver certificate subject CN %q", cert.Subject.CommonName)
	}
	if !now.IsZero() && now.After(cert.NotAfter) {
		return fmt.Errorf("driver certificate expired at %s", cert.NotAfter.Format(time.RFC3339))
	}
	hasCodeSigning := false
	for _, eku := range cert.ExtKeyUsage {
		switch eku {
		case x509.ExtKeyUsageCodeSigning:
			hasCodeSigning = true
		case x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageAny:
			return fmt.Errorf("driver certificate contains forbidden EKU %d", eku)
		}
	}
	if !hasCodeSigning {
		return errors.New("driver certificate missing CodeSigning EKU")
	}
	return nil
}

// ValidateDriverINFContent performs basic sanity checks on DeskPeerIddDriver.inf
// before staging it into the Windows Driver Store.
func ValidateDriverINFContent(inf []byte) error {
	text := string(inf)
	for _, required := range []string{vdd.HardwareID, vdd.DLLFileName, "IddCx0102"} {
		if !strings.Contains(text, required) {
			return fmt.Errorf("driver INF missing required entry %q", required)
		}
	}
	return nil
}

// ParseOEMInfNamesFromPnpUtil parses `pnputil /enum-drivers` output and returns
// all published `oemXX.inf` names whose Original Name matches DeskPeerIddDriver.inf.
// Handles English, UTF-8 localized, and CP936/GBK localized Windows console output.
func ParseOEMInfNamesFromPnpUtil(output string) []string {
	var published string
	var matches []string
	seen := make(map[string]struct{})
	flush := func(orig string) {
		if published == "" {
			return
		}
		if strings.EqualFold(strings.TrimSpace(orig), vdd.INFFileName) {
			key := strings.ToLower(published)
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				matches = append(matches, published)
			}
		}
	}
	extractValue := func(line string) string {
		if idx := strings.IndexByte(line, ':'); idx >= 0 {
			return strings.TrimSpace(line[idx+1:])
		}
		// UTF-8 full-width colon `：` (EF BC 9A) and CP936/GBK full-width colon (A3 BA).
		if idx := strings.Index(line, "："); idx >= 0 {
			return strings.TrimSpace(line[idx+len("："):])
		}
		if idx := strings.Index(line, "\xa3\xba"); idx >= 0 {
			return strings.TrimSpace(line[idx+2:])
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			return fields[len(fields)-1]
		}
		return ""
	}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			published = ""
			continue
		}
		val := extractValue(line)
		if val == "" {
			continue
		}
		lowerVal := strings.ToLower(val)
		if strings.HasPrefix(lowerVal, "oem") && strings.HasSuffix(lowerVal, ".inf") {
			published = val
			continue
		}
		if strings.EqualFold(val, vdd.INFFileName) {
			flush(val)
		}
	}
	return matches
}
