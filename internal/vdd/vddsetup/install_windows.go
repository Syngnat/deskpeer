//go:build windows

package vddsetup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/vdd"
)

const (
	certStoreProvSystemW      = 10
	certSystemStoreLocalMach  = 0x00020000
	certStoreOpenExistingFlag = 0x00004000
	x509ASNENCODING           = 0x00000001
	pkcs7ASNENCODING          = 0x00010000
	certStoreAddReplaceExist  = 3
	certNameSimpleDisplayType = 4
)

var (
	modCrypt32                           = windows.NewLazySystemDLL("crypt32.dll")
	procCertOpenStore                    = modCrypt32.NewProc("CertOpenStore")
	procCertCloseStore                   = modCrypt32.NewProc("CertCloseStore")
	procCertAddEncodedCertificateToStore = modCrypt32.NewProc("CertAddEncodedCertificateToStore")
	procCertEnumCertificatesInStore      = modCrypt32.NewProc("CertEnumCertificatesInStore")
	procCertGetNameStringW               = modCrypt32.NewProc("CertGetNameStringW")
	procCertDeleteCertificateFromStore   = modCrypt32.NewProc("CertDeleteCertificateFromStore")
	procCertDuplicateCertificateContext  = modCrypt32.NewProc("CertDuplicateCertificateContext")
)

// ValidateTrustedDriverDir verifies that candidateDir (or the default bundled
// directory when empty) resolves cleanly to a complete, non-reparse vdd bundle
// anchored beside the current executable. Used by elevated deskpeer-service
// `vdd-install` to prevent arbitrary caller-supplied certificate/INF injection.
func ValidateTrustedDriverDir(candidateDir string) (string, error) {
	bundled := vdd.FindBundledDriverDir()
	if bundled == "" {
		return "", errors.New("bundled DeskPeer Virtual Display Driver directory not found next to executable")
	}
	bundledReal, err := filepath.EvalSymlinks(bundled)
	if err != nil {
		return "", fmt.Errorf("resolve bundled driver dir: %w", err)
	}
	candidateDir = strings.TrimSpace(candidateDir)
	if candidateDir == "" {
		return bundledReal, nil
	}
	if vdd.IsReparsePath(candidateDir) {
		return "", fmt.Errorf("refusing reparse-point driver directory %q", candidateDir)
	}
	candReal, err := filepath.EvalSymlinks(candidateDir)
	if err != nil {
		return "", fmt.Errorf("resolve driver dir %q: %w", candidateDir, err)
	}
	if !strings.EqualFold(filepath.Clean(candReal), filepath.Clean(bundledReal)) {
		return "", fmt.Errorf("refusing untrusted driver directory outside DeskPeer install folder: %q", candidateDir)
	}
	if !vdd.HasCompleteDriverBundle(candReal) {
		return "", fmt.Errorf("incomplete or unsafe driver bundle in %q", candReal)
	}
	return candReal, nil
}

// InstallDriver imports the DeskPeer VDD public certificate into LocalMachine\Root
// and LocalMachine\TrustedPublisher and stages DeskPeerIddDriver.inf via pnputil.
// Must be invoked with Administrator or LocalSystem privileges (deskpeer-service only).
func InstallDriver(driverDir string) error {
	if !vdd.SupportsHostOS() {
		return vdd.ErrUnsupported
	}
	driverDir = filepath.Clean(strings.TrimSpace(driverDir))
	if driverDir == "" || driverDir == "." {
		driverDir = vdd.FindBundledDriverDir()
	}
	if !vdd.HasCompleteDriverBundle(driverDir) {
		return fmt.Errorf("DeskPeer Virtual Display Driver files missing or unsafe in %q", driverDir)
	}

	certBytes, err := os.ReadFile(filepath.Join(driverDir, vdd.CertFileName))
	if err != nil {
		return fmt.Errorf("read driver certificate: %w", err)
	}
	if err := ValidateDriverCertificate(certBytes, time.Now()); err != nil {
		return fmt.Errorf("validate driver certificate: %w", err)
	}
	infPath := filepath.Join(driverDir, vdd.INFFileName)
	infBytes, err := os.ReadFile(infPath)
	if err != nil {
		return fmt.Errorf("read driver INF: %w", err)
	}
	if err := ValidateDriverINFContent(infBytes); err != nil {
		return fmt.Errorf("validate driver INF: %w", err)
	}

	for _, storeName := range []string{"Root", "TrustedPublisher"} {
		if err := importCertificateToMachineStore(storeName, certBytes); err != nil {
			return fmt.Errorf("trust driver certificate in LocalMachine\\%s: %w", storeName, err)
		}
	}

	pnpUtil := system32Exe("pnputil.exe")
	cmd := exec.Command(pnpUtil, "/add-driver", infPath, "/install")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) || !IsAcceptablePnpUtilInstallExitCode(exitErr.ExitCode()) {
			msg := strings.TrimSpace(string(bytes.TrimSpace(out)))
			if msg != "" {
				return fmt.Errorf("pnputil /add-driver failed (%w): %s", runErr, msg)
			}
			return fmt.Errorf("pnputil /add-driver failed: %w", runErr)
		}
	}
	if !vdd.IsDriverInstalled() {
		return errors.New("DeskPeerIddDriver did not appear in Windows Driver Store after installation")
	}
	return nil
}

// UninstallDriver removes all staged DeskPeerIddDriver.inf packages from the
// Driver Store and cleans up the DeskPeer Virtual Display Driver certificate.
// Must be invoked with Administrator or LocalSystem privileges (deskpeer-service only).
func UninstallDriver() error {
	pnpUtil := system32Exe("pnputil.exe")
	enumCmd := exec.Command(pnpUtil, "/enum-drivers")
	enumCmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	out, enumErr := enumCmd.CombinedOutput()
	var deleteErr error
	if enumErr == nil {
		for _, oemInf := range ParseOEMInfNamesFromPnpUtil(string(out)) {
			delCmd := exec.Command(pnpUtil, "/delete-driver", oemInf, "/uninstall", "/force")
			delCmd.SysProcAttr = &syscall.SysProcAttr{
				HideWindow:    true,
				CreationFlags: windows.CREATE_NO_WINDOW,
			}
			if delOut, err := delCmd.CombinedOutput(); err != nil && deleteErr == nil {
				deleteErr = fmt.Errorf("pnputil /delete-driver %s: %w (%s)", oemInf, err, strings.TrimSpace(string(delOut)))
			}
		}
	}

	for _, storeName := range []string{"TrustedPublisher", "Root"} {
		_ = removeDeskPeerCertsFromMachineStore(storeName)
	}
	if vdd.IsDriverInstalled() {
		if deleteErr != nil {
			return deleteErr
		}
		if enumErr != nil {
			return fmt.Errorf("pnputil /enum-drivers failed: %w", enumErr)
		}
		return errors.New("DeskPeerIddDriver is still present in Windows Driver Store after uninstall")
	}
	return nil
}

func system32Exe(name string) string {
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	return filepath.Join(sysRoot, "System32", name)
}

func importCertificateToMachineStore(storeName string, certDER []byte) error {
	if len(certDER) == 0 {
		return errors.New("empty certificate")
	}
	storeUTF16, err := windows.UTF16PtrFromString(storeName)
	if err != nil {
		return err
	}
	hStore, _, openErr := procCertOpenStore.Call(
		certStoreProvSystemW,
		0,
		0,
		certSystemStoreLocalMach|certStoreOpenExistingFlag,
		uintptr(unsafe.Pointer(storeUTF16)),
	)
	if hStore == 0 {
		return fmt.Errorf("CertOpenStore(%s): %w", storeName, openErr)
	}
	defer procCertCloseStore.Call(hStore, 0)

	ok, _, addErr := procCertAddEncodedCertificateToStore.Call(
		hStore,
		x509ASNENCODING|pkcs7ASNENCODING,
		uintptr(unsafe.Pointer(&certDER[0])),
		uintptr(len(certDER)),
		certStoreAddReplaceExist,
		0,
	)
	if ok == 0 {
		return fmt.Errorf("CertAddEncodedCertificateToStore(%s): %w", storeName, addErr)
	}
	return nil
}

func removeDeskPeerCertsFromMachineStore(storeName string) error {
	storeUTF16, err := windows.UTF16PtrFromString(storeName)
	if err != nil {
		return err
	}
	hStore, _, openErr := procCertOpenStore.Call(
		certStoreProvSystemW,
		0,
		0,
		certSystemStoreLocalMach|certStoreOpenExistingFlag,
		uintptr(unsafe.Pointer(storeUTF16)),
	)
	if hStore == 0 {
		return openErr
	}
	defer procCertCloseStore.Call(hStore, 0)

	var toDelete []uintptr
	var prev uintptr
	for {
		ctx, _, _ := procCertEnumCertificatesInStore.Call(hStore, prev)
		if ctx == 0 {
			break
		}
		var nameBuf [256]uint16
		n, _, _ := procCertGetNameStringW.Call(
			ctx,
			certNameSimpleDisplayType,
			0,
			0,
			uintptr(unsafe.Pointer(&nameBuf[0])),
			uintptr(len(nameBuf)),
		)
		if n > 1 {
			subj := windows.UTF16ToString(nameBuf[:n])
			if strings.EqualFold(strings.TrimSpace(subj), vdd.CertSubjectMatch) {
				dup, _, _ := procCertDuplicateCertificateContext.Call(ctx)
				if dup != 0 {
					toDelete = append(toDelete, dup)
				}
			}
		}
		prev = ctx
	}
	for _, dup := range toDelete {
		// CertDeleteCertificateFromStore always frees the duplicated context.
		_, _, _ = procCertDeleteCertificateFromStore.Call(dup)
	}
	return nil
}
