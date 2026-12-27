package vddsetup

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/vdd"
)

func TestParseOEMInfNamesFromPnpUtilSupportsEnglishAndChinese(t *testing.T) {
	en := `Microsoft PnP Utility

Published Name:     oem12.inf
Original Name:      other.inf
Provider Name:      Other

Published Name:     oem47.inf
Original Name:      DeskPeerIddDriver.inf
Provider Name:      DeskPeer
`
	if got := ParseOEMInfNamesFromPnpUtil(en); len(got) != 1 || got[0] != "oem47.inf" {
		t.Fatalf("English parse got %v, want [oem47.inf]", got)
	}

	zh := `Microsoft PnP 工具

发布名称:     oem88.inf
原始名称:     deskpeeridddriver.inf
提供程序名称: DeskPeer
`
	if got := ParseOEMInfNamesFromPnpUtil(zh); len(got) != 1 || got[0] != "oem88.inf" {
		t.Fatalf("Chinese parse got %v, want [oem88.inf]", got)
	}

	// CP936/GBK full-width colon (0xA3 0xBA) as emitted when pnputil runs on zh-CN Windows.
	gbk := "Microsoft PnP\r\n\r\n\xb7\xa2\xb2\xbc\xa3\xba oem91.inf\r\n\xd4\xad\xca\xbc\xa3\xba DeskPeerIddDriver.inf\r\n"
	if got := ParseOEMInfNamesFromPnpUtil(gbk); len(got) != 1 || got[0] != "oem91.inf" {
		t.Fatalf("GBK parse got %v, want [oem91.inf]", got)
	}
}

func makeTestCertDER(t *testing.T, cn string, notAfter time.Time, ekus []x509.ExtKeyUsage) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
		ExtKeyUsage:  ekus,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestValidateDriverCertificateEnforcesCodeSigningScope(t *testing.T) {
	now := time.Now()
	valid := makeTestCertDER(t, vdd.CertSubjectMatch, now.Add(24*time.Hour), []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning})
	if err := ValidateDriverCertificate(valid, now); err != nil {
		t.Fatalf("valid driver cert rejected: %v", err)
	}

	wrongCN := makeTestCertDER(t, "Evil Root CA", now.Add(24*time.Hour), []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning})
	if err := ValidateDriverCertificate(wrongCN, now); err == nil {
		t.Fatal("certificate with wrong CN must be rejected")
	}

	tlsMITM := makeTestCertDER(t, vdd.CertSubjectMatch, now.Add(24*time.Hour), []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning, x509.ExtKeyUsageServerAuth})
	if err := ValidateDriverCertificate(tlsMITM, now); err == nil {
		t.Fatal("certificate carrying ServerAuth EKU must be rejected to prevent TLS root abuse")
	}

	noCodeSign := makeTestCertDER(t, vdd.CertSubjectMatch, now.Add(24*time.Hour), nil)
	if err := ValidateDriverCertificate(noCodeSign, now); err == nil {
		t.Fatal("certificate without CodeSigning EKU must be rejected")
	}

	expired := makeTestCertDER(t, vdd.CertSubjectMatch, now.Add(-time.Minute), []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning})
	if err := ValidateDriverCertificate(expired, now); err == nil {
		t.Fatal("expired driver certificate must be rejected")
	}
}

func TestPnpUtilExitCodesAndINFValidation(t *testing.T) {
	for _, okCode := range []int{0, 259, 3010} {
		if !IsAcceptablePnpUtilInstallExitCode(okCode) {
			t.Fatalf("exit code %d should be accepted", okCode)
		}
	}
	for _, badCode := range []int{1, 2, 5, 1603} {
		if IsAcceptablePnpUtilInstallExitCode(badCode) {
			t.Fatalf("exit code %d must be rejected", badCode)
		}
	}
	validINF := []byte("[Standard.NTamd64]\n%DeviceName%=DeskPeerDevice_Install, DeskPeerIddDriver\nServiceBinary=%12%\\UMDF\\DeskPeerIddDriver.dll\nUmdfExtensions = IddCx0102\n")
	if err := ValidateDriverINFContent(validINF); err != nil {
		t.Fatalf("valid INF rejected: %v", err)
	}
	if err := ValidateDriverINFContent([]byte("unrelated inf")); err == nil {
		t.Fatal("unrelated INF must be rejected")
	}
}
