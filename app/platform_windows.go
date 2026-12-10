//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var user = syscall.NewLazyDLL("user32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")

func wide(s string) *uint16        { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr(p *uint16) uintptr        { return uintptr(unsafe.Pointer(p)) }
func k(s string) *syscall.LazyProc { return kernel.NewProc(s) }
func u(s string) *syscall.LazyProc { return user.NewProc(s) }
func singleInstance() (func(), bool) {
	h, _, e := k("CreateMutexW").Call(0, 0, ptr(wide(`Local\PowerMonitorHWiNFO_v3`)))
	if h == 0 {
		return func() {}, false
	}
	if e == syscall.Errno(183) {
		syscall.CloseHandle(syscall.Handle(h))
		u("MessageBoxW").Call(0, ptr(wide("Power Monitor is already running. Open the overview from its tray icon.")), ptr(wide("Power Monitor")), 0x40)
		return func() {}, false
	}
	return func() { syscall.CloseHandle(syscall.Handle(h)) }, true
}
func cstr(b []byte) string {
	for i, v := range b {
		if v == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

type memoryInfo struct {
	Base, AllocationBase uintptr
	AllocationProtect    uint32
	PartitionID          uint16
	_                    uint16
	RegionSize           uintptr
	State, Protect, Type uint32
	_                    uint32
}

func readShared() ([]Sensor, time.Time, error) {
	h, _, _ := k("OpenFileMappingW").Call(4, 0, ptr(wide(`Global\HWiNFO_SENS_SM2`)))
	if h == 0 {
		return nil, time.Time{}, errors.New("Enable HWiNFO Shared Memory Support or select CSV mode")
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	m, _, _ := k("MapViewOfFile").Call(h, 4, 0, 0, 0)
	if m == 0 {
		return nil, time.Time{}, errors.New("Cannot map HWiNFO sensors")
	}
	defer k("UnmapViewOfFile").Call(m)
	var info memoryInfo
	n, _, _ := k("VirtualQuery").Call(m, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if n == 0 || info.RegionSize < 44 || info.RegionSize > 128<<20 {
		return nil, time.Time{}, errors.New("Invalid shared memory region")
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(m)), int(info.RegionSize))
	return parseShared(buf)
}
func parseShared(buf []byte) ([]Sensor, time.Time, error) {
	if len(buf) < 44 {
		return nil, time.Time{}, errors.New("Invalid sensor header")
	}
	v := func(p int) int { return int(binary.LittleEndian.Uint32(buf[p : p+4])) }
	stamp := int64(binary.LittleEndian.Uint64(buf[12:20]))
	t := time.Unix(stamp, 0)
	so, sz, sn, ro, rz, rn := v(20), v(24), v(28), v(32), v(36), v(40)
	if sz < 264 || rz < 292 || sn < 1 || rn < 1 || sn > 20000 || rn > 100000 || so < 44 || ro < 44 || so > len(buf) || ro > len(buf) || sn > (len(buf)-so)/sz || rn > (len(buf)-ro)/rz {
		return nil, t, errors.New("Invalid HWiNFO layout")
	}
	groups := make([]string, sn)
	keys := make([]string, sn)
	for i := 0; i < sn; i++ {
		p := so + i*sz
		groups[i] = cstr(buf[p+8 : p+136])
		keys[i] = fmt.Sprintf("%d:%d", v(p), v(p+4))
		if sz >= 392 {
			if s := cstr(buf[p+264 : p+392]); s != "" {
				groups[i] = s
			}
		}
	}
	ss := []Sensor{}
	for i := 0; i < rn; i++ {
		p := ro + i*rz
		gi := v(p + 4)
		if gi >= sn || gi < 0 {
			continue
		}
		unit := strings.TrimSpace(cstr(buf[p+268 : p+284]))
		if unit != "W" {
			continue
		}
		name := cstr(buf[p+12 : p+140])
		w := math.Float64frombits(binary.LittleEndian.Uint64(buf[p+284 : p+292]))
		if !valid(w) {
			continue
		}
		ss = append(ss, Sensor{keys[gi] + fmt.Sprintf(":%d", v(p+8)), name, groups[gi], w})
	}
	return ss, t, nil
}

type point struct{ X, Y int32 }
type msg struct {
	Hwnd           uintptr
	Message        uint32
	_              uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}
type wndclass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSmall                          uintptr
}
type notify struct {
	Size                uint32
	Hwnd                uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Timeout             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	Balloon             uintptr
}

const trayEvent = 0x8001
const stopEvent = 0x8002

func runTray(url string, done <-chan struct{}, stop func(), dir string, isNative func() bool) {
	cleanupHelpers()
	checkUpdate := updateController(dir, done, stop)
	startup := newStartupWorker(done, 5*time.Minute, func() (string, error) { return elevatedStartup("query") })
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ := k("GetModuleHandleW").Call(0)
	name := wide("PowerMonitorTrayV3")
	cx, _, _ := u("GetSystemMetrics").Call(49)
	cy, _, _ := u("GetSystemMetrics").Call(50)
	hicon, _, _ := u("LoadImageW").Call(instance, 1, 1, cx, cy, 0)
	if hicon == 0 {
		hicon, _, _ = u("LoadIconW").Call(instance, 1)
	}
	if hicon == 0 {
		hicon, _, _ = u("LoadIconW").Call(0, 32512)
	}
	var hwnd uintptr
	var nid notify
	taskbar, _, _ := u("RegisterWindowMessageW").Call(ptr(wide("TaskbarCreated")))
	shellNotify := shell.NewProc("Shell_NotifyIconW")
	addIcon := func() {
		r, _, _ := shellNotify.Call(0, uintptr(unsafe.Pointer(&nid)))
		if r == 0 {
			shellNotify.Call(1, uintptr(unsafe.Pointer(&nid)))
		}
	}
	open := func() { shell.NewProc("ShellExecuteW").Call(0, ptr(wide("open")), ptr(wide(url)), 0, 0, 1) }
	var callback uintptr
	callback = syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
		switch {
		case m == trayEvent:
			switch uint32(l) {
			case 0x205, 0x7b:
				menu, _, _ := u("CreatePopupMenu").Call()
				if menu != 0 {
					u("AppendMenuW").Call(menu, 0, 1, ptr(wide("Open overview")))
					u("AppendMenuW").Call(menu, 0, 7, ptr(wide("Open data folder")))
					u("SetMenuDefaultItem").Call(menu, 1, 0)
					u("AppendMenuW").Call(menu, 0x800, 0, 0)
					var bootFlag, updateFlag uintptr
					if startupEnabled() {
						bootFlag = 8
					}
					if startup.pending.Load() {
						bootFlag |= 1
					}
					if updateEnabled(dir) {
						updateFlag = 8
					}
					u("AppendMenuW").Call(menu, bootFlag, 3, ptr(wide("Start on boot (at sign-in)")))
					var elevatedFlag uintptr
					elevatedLabel := "Start on boot as administrator..."
					switch startup.status() {
					case "enabled":
						elevatedFlag = 8
					case "registered":
						elevatedLabel = "Repair elevated startup..."
					case "checking":
						elevatedLabel = "Elevated startup (checking...)"
					case "unavailable":
						elevatedLabel = "Elevated startup (status unavailable)..."
					}
					if startup.pending.Load() {
						elevatedFlag |= 1
						elevatedLabel = "Elevated startup (working...)"
					}
					u("AppendMenuW").Call(menu, elevatedFlag, 8, ptr(wide(elevatedLabel)))
					u("AppendMenuW").Call(menu, updateFlag, 4, ptr(wide("Automatically install updates")))
					u("AppendMenuW").Call(menu, 0, 5, ptr(wide("Check for updates now")))
					u("AppendMenuW").Call(menu, 0x800, 0, 0)
					access := "Privileges: standard user"
					if isElevated() {
						access = "Privileges: administrator"
					}
					u("AppendMenuW").Call(menu, 0x1, 0, ptr(wide(access)))
					label := pawnIOStatus()
					u("AppendMenuW").Call(menu, 0x1, 0, ptr(wide(label)))
					var pawnFlag uintptr
					if pawnBusy.Load() {
						pawnFlag = 1
					}
					u("AppendMenuW").Call(menu, pawnFlag, 6, ptr(wide("Install / update PawnIO...")))
					u("AppendMenuW").Call(menu, 0x800, 0, 0)
					u("AppendMenuW").Call(menu, 0x1, 0, ptr(wide("Version "+version)))
					u("AppendMenuW").Call(menu, 0, 2, ptr(wide("Exit Power Monitor")))
					var p point
					u("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
					u("SetForegroundWindow").Call(h)
					cmd, _, _ := u("TrackPopupMenu").Call(menu, 0x100|0x2, uintptr(p.X), uintptr(p.Y), 0, h, 0)
					u("DestroyMenu").Call(menu)
					u("PostMessageW").Call(h, 0, 0, 0)
					if cmd == 1 {
						open()
					} else if cmd == 2 {
						stop()
					} else if cmd == 3 {
						startup.submit(toggleNormalStartup)
					} else if cmd == 4 {
						enable := !updateEnabled(dir)
						if e := setUpdateEnabled(dir, enable); e != nil {
							message(e.Error(), 0x10)
						} else if enable {
							checkUpdate(false)
						}
					} else if cmd == 5 {
						checkUpdate(true)
					} else if cmd == 6 {
						go offerPawnIO(dir, false, isNative, done)
					} else if cmd == 7 {
						openDataFolder(dir)
					} else if cmd == 8 {
						startup.submit(toggleElevatedStartup)
					}
				}
			case 0x203:
				open()
			}
			return 0
		case m == 0x113: // retry registration if Explorer was not ready at sign-in
			if w == 1 {
				if shellNotifyResult, _, _ := shellNotify.Call(1, uintptr(unsafe.Pointer(&nid))); shellNotifyResult == 0 {
					addIcon()
				}
				go offerPawnIO(dir, true, isNative, done)
			}
			return 0
		case m == stopEvent || m == 0x10:
			u("DestroyWindow").Call(h)
			return 0
		case m == 2:
			shellNotify.Call(2, uintptr(unsafe.Pointer(&nid)))
			u("PostQuitMessage").Call(0)
			return 0
		case taskbar != 0 && m == taskbar:
			addIcon()
			return 0
		}
		r, _, _ := u("DefWindowProcW").Call(h, m, w, l)
		return r
	})
	wc := wndclass{Size: uint32(unsafe.Sizeof(wndclass{})), Proc: callback, Instance: instance, Icon: hicon, IconSmall: hicon, ClassName: name}
	atom, _, _ := u("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		u("MessageBoxW").Call(0, ptr(wide("Unable to create the tray window.")), ptr(wide("Power Monitor")), 0x10)
		return
	}
	hwnd, _, _ = u("CreateWindowExW").Call(0, ptr(name), ptr(wide("Power Monitor")), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return
	}
	nid = notify{Size: uint32(unsafe.Sizeof(notify{})), Hwnd: hwnd, ID: 1, Flags: 1 | 2 | 4, Callback: trayEvent, Icon: hicon}
	copy(nid.Tip[:], syscall.StringToUTF16("Power Monitor "+version+" — double-click for overview"))
	addIcon()
	u("SetTimer").Call(hwnd, 1, 10000, 0)
	go offerPawnIO(dir, true, isNative, done)
	go func() { <-done; u("PostMessageW").Call(hwnd, stopEvent, 0, 0) }()
	if !hasArg("--startup") {
		open()
	}
	var m msg
	for {
		r, _, _ := u("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		u("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		u("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	runtime.KeepAlive(callback)
}
