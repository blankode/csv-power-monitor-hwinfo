//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var pawnBusy atomic.Bool
var pawnOffered atomic.Bool

func pawnRegistryVersion() string {
	var key syscall.Handle
	// Match the uninstall registry key used by LibreHardwareMonitor v0.9.6.
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, wide(`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\PawnIO`), 0, syscall.KEY_QUERY_VALUE|0x100, &key) != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	var kind, n uint32
	if syscall.RegQueryValueEx(key, wide("DisplayVersion"), nil, &kind, nil, &n) != nil || kind != syscall.REG_SZ || n < 2 || n > 4096 {
		return ""
	}
	b := make([]uint16, n/2+1)
	if syscall.RegQueryValueEx(key, wide("DisplayVersion"), nil, &kind, (*byte)(unsafe.Pointer(&b[0])), &n) != nil {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(b))
}
func pawnServiceExists() bool {
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, wide(`SYSTEM\CurrentControlSet\Services\PawnIO`), 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return false
	}
	syscall.RegCloseKey(key)
	return true
}
func pawnIOStatus() string {
	if pawnBusy.Load() {
		return "PawnIO: setup / confirmation in progress"
	}
	v := pawnRegistryVersion()
	if v == "" {
		return "PawnIO: not detected"
	}
	if !pawnServiceExists() {
		return "PawnIO: service not detected"
	}
	if !pawnAtLeast(v, pawnMinimum) {
		return "PawnIO: update required (" + v + ")"
	}
	return "PawnIO: installed (" + v + ")"
}
func pawnNeedsSetup() bool {
	return !pawnAtLeast(pawnRegistryVersion(), pawnMinimum) || !pawnServiceExists()
}

func offerPawnIO(dir string, automatic bool, isNative func() bool, done <-chan struct{}) {
	select {
	case <-done:
		return
	default:
	}
	marker := filepath.Join(dir, "pawnio-offer-"+pawnVersion+".answered")
	if automatic {
		if pawnOffered.Load() || !isNative() || !pawnNeedsSetup() {
			return
		}
		if _, err := os.Stat(marker); err == nil {
			return
		}
	}
	if !pawnBusy.CompareAndSwap(false, true) {
		return
	}
	defer pawnBusy.Store(false)
	if automatic && !pawnOffered.CompareAndSwap(false, true) {
		return
	}
	v := pawnRegistryVersion()
	if pawnAtLeast(v, pawnVersion) && pawnServiceExists() {
		if !automatic {
			message("PawnIO "+v+" is already installed. No update is needed. If sensor readings are missing, try running Power Monitor as administrator.", 0x40)
		}
		return
	}
	if pawnAtLeast(v, pawnVersion) && v != pawnVersion && !pawnServiceExists() {
		message("A newer PawnIO version is registered but its service is missing. Repair it using the official installer at https://pawnio.eu/ rather than downgrading.", 0x30)
		return
	}
	prompt := "PawnIO enables low-level CPU and other hardware power readings for integrated LibreHardwareMonitor.\n\nDownload and install the official signed PawnIO " + pawnVersion + " driver? Windows will ask for administrator approval. Choose the official signed edition in the installer.\n\nYou can skip this and install later from the tray; readings may be incomplete."
	r, _, _ := u("MessageBoxW").Call(0, ptr(wide(prompt)), ptr(wide("Power Monitor — PawnIO setup")), 0x4|0x20|0x100|0x10000)
	// Remember both Yes and No; manual tray action always remains available.
	if r == 6 || r == 7 {
		_ = os.WriteFile(marker, []byte("answered\n"), 0600)
	}
	if r != 6 {
		return
	}
	select {
	case <-done:
		return
	default:
	}
	driverSetupActive.Store(true)
	defer func() { driverRefresh.Store(true); driverSetupActive.Store(false) }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	go func() {
		select {
		case <-done:
			cancel()
		case <-ctx.Done():
		}
	}()
	tmp, err := os.MkdirTemp("", "PowerMonitor-PawnIO-")
	if err != nil {
		message("PawnIO setup failed: "+err.Error(), 0x10)
		return
	}
	defer os.RemoveAll(tmp)
	installer := filepath.Join(tmp, "PawnIO_setup.exe")
	if err = downloadPawnIO(ctx, installer); err != nil {
		message("PawnIO download failed: "+err.Error()+"\nYou can retry from the tray or visit https://pawnio.eu/.", 0x10)
		return
	}
	select {
	case <-done:
		return
	default:
	}
	code, err := launchPawnInstaller(installer)
	if err != nil {
		message("PawnIO setup failed or was cancelled: "+err.Error()+"\nYou can retry from the tray.", 0x30)
		return
	}
	if code == 3010 || code == 1641 {
		message("PawnIO setup requests a Windows restart. Restart Windows to complete hardware driver installation.", 0x40)
		return
	}
	if code != 0 {
		message(fmt.Sprintf("PawnIO installer returned code %d. Check setup or retry from the tray.", code), 0x30)
		return
	}
	if pawnNeedsSetup() {
		message("PawnIO setup finished, but a compatible installation was not detected. A Windows restart or manual repair may be needed.", 0x30)
		return
	}
	message("PawnIO "+pawnRegistryVersion()+" detected. Integrated sensors will refresh automatically. If readings are still missing, restart Windows or run Power Monitor as administrator.", 0x40)
}

func downloadPawnIO(ctx context.Context, dst string) error {
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		host := r.URL.Hostname()
		if len(via) > 5 || r.URL.Scheme != "https" || (host != "github.com" && host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
			return errors.New("Unexpected PawnIO download redirect")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pawnURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 16<<20))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 || n >= 16<<20 || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), pawnDigest) {
		return errors.New("PawnIO release SHA-256 mismatch; installer refused")
	}
	return nil
}
func launchPawnInstaller(path string) (int, error) {
	// Check the pinned digest again immediately before requesting elevation; require a valid Windows Authenticode signature.
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	script := `$ErrorActionPreference='Stop'; $p=$env:PM_PAWNIO_SETUP; if ((Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash -ne $env:PM_PAWNIO_SHA) { throw 'SHA-256 mismatch' }; if ((Get-AuthenticodeSignature -LiteralPath $p).Status -ne 'Valid') { throw 'PawnIO signature is not valid' }; $proc=Start-Process -FilePath $p -ArgumentList '-install' -Verb RunAs -Wait -PassThru; exit $proc.ExitCode`
	cmd := hiddenCommand(ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "PM_PAWNIO_SETUP="+path, "PM_PAWNIO_SHA="+pawnDigest)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() != 1 {
			return cmd.ProcessState.ExitCode(), nil
		}
		return -1, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return 0, nil
}
