//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const repo = "https://github.com/blankode/csv-power-monitor-hwinfo"
const releaseAPI = "https://api.github.com/repos/blankode/csv-power-monitor-hwinfo/releases/latest"
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const runValue = "PowerMonitorHWiNFO"

func message(s string, flags uintptr) {
	u("MessageBoxW").Call(0, ptr(wide(s)), ptr(wide("Power Monitor "+version)), flags)
}
func startupCommand() string {
	p, e := os.Executable()
	if e != nil {
		return ""
	}
	return `"` + p + `" --startup`
}
func startupEnabled() bool {
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(runKey), 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	var typ, n uint32
	if syscall.RegQueryValueEx(key, wide(runValue), nil, &typ, nil, &n) != nil || typ != syscall.REG_SZ || n > 65536 {
		return false
	}
	b := make([]uint16, n/2+1)
	if syscall.RegQueryValueEx(key, wide(runValue), nil, &typ, (*byte)(unsafe.Pointer(&b[0])), &n) != nil {
		return false
	}
	return strings.EqualFold(syscall.UTF16ToString(b), startupCommand())
}
func setStartup(on bool) error {
	var key syscall.Handle
	if e := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(runKey), 0, syscall.KEY_SET_VALUE, &key); e != nil {
		return e
	}
	defer syscall.RegCloseKey(key)
	a := syscall.NewLazyDLL("advapi32.dll")
	if !on {
		r, _, _ := a.NewProc("RegDeleteValueW").Call(uintptr(key), ptr(wide(runValue)))
		if r != 0 && r != 2 {
			return syscall.Errno(r)
		}
		return nil
	}
	cmd := startupCommand()
	if cmd == "" {
		return errors.New("Cannot determine executable path")
	}
	v, _ := syscall.UTF16FromString(cmd)
	r, _, _ := a.NewProc("RegSetValueExW").Call(uintptr(key), ptr(wide(runValue)), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
func hasArg(arg string) bool {
	for _, s := range os.Args[1:] {
		if s == arg {
			return true
		}
	}
	return false
}
func updateEnabled(dir string) bool {
	_, e := os.Stat(filepath.Join(dir, "auto-update.enabled"))
	return e == nil
}
func setUpdateEnabled(dir string, on bool) error {
	p := filepath.Join(dir, "auto-update.enabled")
	if on {
		return os.WriteFile(p, []byte("enabled\n"), 0600)
	}
	e := os.Remove(p)
	if os.IsNotExist(e) {
		return nil
	}
	return e
}

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}
type releaseInfo struct {
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

func versionParts(s string) ([3]int, bool) {
	var a [3]int
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 {
		return a, false
	}
	for i, p := range parts {
		n, e := strconv.Atoi(p)
		if e != nil || n < 0 || strconv.Itoa(n) != p {
			return a, false
		}
		a[i] = n
	}
	return a, true
}
func newer(s string) bool {
	a, ok := versionParts(s)
	b, _ := versionParts(version)
	if !ok {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

var updateClient = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 8 || r.URL.Scheme != "https" {
		return errors.New("Unsafe release redirect")
	}
	h := r.URL.Hostname()
	if h != "github.com" && h != "api.github.com" && h != "release-assets.githubusercontent.com" && h != "objects.githubusercontent.com" {
		return errors.New("Unexpected release host")
	}
	return nil
}}

func getRelease() (releaseInfo, error) {
	var out releaseInfo
	req, e := http.NewRequest("GET", releaseAPI, nil)
	if e != nil {
		return out, e
	}
	req.Header.Set("User-Agent", "PowerMonitor/"+version)
	req.Header.Set("Accept", "application/vnd.github+json")
	r, e := updateClient.Do(req)
	if e != nil {
		return out, e
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return out, nil
	}
	if r.StatusCode != 200 {
		return out, fmt.Errorf("GitHub returned HTTP %d", r.StatusCode)
	}
	e = json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&out)
	return out, e
}
func downloadUpdate(r releaseInfo, target string) (string, error) {
	var a asset
	for _, x := range r.Assets {
		if x.Name == "PowerMonitor.exe" {
			a = x
			break
		}
	}
	if !strings.HasPrefix(a.URL, repo+"/releases/download/"+r.Tag+"/") || a.Size <= 0 || a.Size > 100<<20 {
		return "", errors.New("Missing valid PowerMonitor.exe release asset")
	}
	hash, err := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
	if err != nil || len(hash) != 32 || !strings.HasPrefix(a.Digest, "sha256:") {
		return "", errors.New("Release has no valid SHA-256 digest; refusing update")
	}
	f, e := os.CreateTemp(filepath.Dir(target), ".PowerMonitor-update-*.exe")
	if e != nil {
		return "", e
	}
	name := f.Name()
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(name)
		}
	}()
	req, e := http.NewRequest("GET", a.URL, nil)
	if e != nil {
		return "", e
	}
	req.Header.Set("User-Agent", "PowerMonitor/"+version)
	res, e := updateClient.Do(req)
	if e != nil {
		return "", e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Download HTTP %d", res.StatusCode)
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, a.Size+1))
	if e != nil {
		return "", e
	}
	if n != a.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), hex.EncodeToString(hash)) {
		return "", errors.New("Release size or SHA-256 mismatch")
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	ok = true
	return name, nil
}
func hiddenCommand(p string, args ...string) *exec.Cmd {
	c := exec.Command(p, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}
func launchDetached(p string, args ...string) error {
	c := hiddenCommand(p, args...)
	if e := c.Start(); e != nil {
		return e
	}
	return c.Process.Release()
}
func scheduleUpdate(staged, target string) error {
	// Separate helper executable waits for the current process to exit before replacing it.
	f, e := os.CreateTemp(filepath.Dir(target), ".PowerMonitor-helper-*.exe")
	if e != nil {
		return e
	}
	helper := f.Name()
	old, e := os.Open(target)
	if e != nil {
		f.Close()
		os.Remove(helper)
		return e
	}
	_, e = io.Copy(f, old)
	old.Close()
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		os.Remove(helper)
		return e
	}
	if e = launchDetached(helper, "--apply-update", strconv.Itoa(os.Getpid()), target, staged); e != nil {
		os.Remove(helper)
		return e
	}
	return nil
}
func handleUpdateHelper() bool {
	if len(os.Args) != 5 || os.Args[1] != "--apply-update" {
		return false
	}
	pid, e := strconv.Atoi(os.Args[2])
	target, staged := os.Args[3], os.Args[4]
	self, _ := os.Executable()
	if e != nil || pid <= 0 || filepath.Dir(target) != filepath.Dir(staged) || filepath.Dir(target) != filepath.Dir(self) || !strings.HasPrefix(filepath.Base(staged), ".PowerMonitor-update-") || !strings.HasPrefix(filepath.Base(self), ".PowerMonitor-helper-") {
		return true
	}
	// Only install after the old server has fully shut down. Never terminate it forcibly.
	h, _, openErr := k("OpenProcess").Call(0x00100000, 0, uintptr(pid))
	if h == 0 && openErr != syscall.Errno(87) {
		message("Cannot verify old process exit: "+openErr.Error(), 0x10)
		return true
	}
	if h != 0 {
		r, _, _ := k("WaitForSingleObject").Call(h, 30000)
		syscall.CloseHandle(syscall.Handle(h))
		if r != 0 {
			message("Update cancelled: original process did not exit.", 0x10)
			return true
		}
	}
	backup := target + ".previous"
	if _, err := os.Stat(backup); err == nil {
		if err = os.Remove(backup); err != nil {
			message("Cannot remove previous update backup: "+err.Error(), 0x10)
			return true
		}
	}
	if e = os.Rename(target, backup); e != nil {
		message("Update failed: "+e.Error(), 0x10)
		_ = launchDetached(target, "--startup")
		return true
	}
	if e = os.Rename(staged, target); e != nil {
		_ = os.Rename(backup, target)
		_ = launchDetached(target, "--startup")
		message("Update failed: "+e.Error(), 0x10)
		return true
	}
	if e = launchDetached(target, "--startup"); e != nil {
		_ = os.Remove(target)
		_ = os.Rename(backup, target)
		_ = launchDetached(target, "--startup")
		message("Update rolled back: "+e.Error(), 0x10)
	}
	// The next normal launch removes abandoned helpers; the previous executable is kept as a backup.
	return true
}
func cleanupHelpers() {
	p, e := os.Executable()
	if e != nil {
		return
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".PowerMonitor-helper-*.exe"))
	for _, f := range files {
		if st, e := os.Stat(f); e == nil && time.Since(st.ModTime()) > time.Minute {
			_ = os.Remove(f)
		}
	}
}
func updateController(dir string, done <-chan struct{}, stop func()) func(bool) {
	var busy atomic.Bool
	check := func(manual bool) {
		if !busy.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer busy.Store(false)
			if !manual && !updateEnabled(dir) {
				return
			}
			report := func(s string) {
				log.Print(s)
				if manual {
					message(s, 0x40)
				}
			}
			r, e := getRelease()
			if e != nil {
				report("Update check failed: " + e.Error())
				return
			}
			if r.Draft || r.Prerelease || !newer(r.Tag) {
				report("No newer stable release found. Current version: " + version)
				return
			}
			if manual {
				v, _, _ := u("MessageBoxW").Call(0, ptr(wide("Install Power Monitor "+r.Tag+"? Monitoring will restart.")), ptr(wide("Power Monitor update")), 0x24)
				if v != 6 {
					return
				}
			}
			target, e := os.Executable()
			if e != nil {
				report(e.Error())
				return
			}
			staged, e := downloadUpdate(r, target)
			if e != nil {
				report("Update not installed: " + e.Error())
				return
			}
			select {
			case <-done:
				os.Remove(staged)
				return
			default:
			}
			if !manual && !updateEnabled(dir) {
				os.Remove(staged)
				return
			}
			if e = scheduleUpdate(staged, target); e != nil {
				os.Remove(staged)
				report("Update not installed: " + e.Error())
				return
			}
			log.Print("Installing ", r.Tag)
			stop()
		}()
	}
	go func() {
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
			return
		case <-timer.C:
			check(false)
		}
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				check(false)
			}
		}
	}()
	return check
}
