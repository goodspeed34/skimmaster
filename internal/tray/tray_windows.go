//go:build windows

package tray

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var user = syscall.NewLazyDLL("user32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")

func ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

type point struct{ X, Y int32 }
type message struct {
	window  uintptr
	code    uint32
	w, l    uintptr
	time    uint32
	pos     point
	private uint32
}
type windowClass struct {
	style                         uint32
	proc                          uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
}
type iconData struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, mask         uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloon             uintptr
}

func Start(ctx context.Context, url string, status func() string, quit context.CancelFunc) error {
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		open := func() {
			if url != "" {
				shell.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(ptr("open"))), uintptr(unsafe.Pointer(ptr(url))), 0, 0, 1)
			}
		}
		const callback = 0x8001
		proc := syscall.NewCallback(func(hwnd, msg, w, l uintptr) uintptr {
			switch msg {
			case callback:
				if l == 0x203 {
					open()
				}
				if l == 0x205 {
					menu, _, _ := user.NewProc("CreatePopupMenu").Call()
					defer user.NewProc("DestroyMenu").Call(menu)
					disabled := uintptr(0)
					if url == "" {
						disabled = 1
					}
					user.NewProc("AppendMenuW").Call(menu, disabled, 1, uintptr(unsafe.Pointer(ptr("Open Web Console"))))
					user.NewProc("AppendMenuW").Call(menu, 0, 2, uintptr(unsafe.Pointer(ptr("Status Summary"))))
					user.NewProc("AppendMenuW").Call(menu, 0, 3, uintptr(unsafe.Pointer(ptr("Quit"))))
					var p point
					user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
					user.NewProc("SetForegroundWindow").Call(hwnd)
					selected, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
					switch selected {
					case 1:
						open()
					case 2:
						user.NewProc("MessageBoxW").Call(hwnd, uintptr(unsafe.Pointer(ptr(status()))), uintptr(unsafe.Pointer(ptr("Skim Master"))), 0)
					case 3:
						quit()
					}
				}
				return 0
			case 0x10:
				user.NewProc("PostQuitMessage").Call(0)
				return 0
			}
			ret, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, msg, w, l)
			return ret
		})
		inst, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		cls := windowClass{proc: proc, instance: inst, name: ptr("SkimMasterTray")}
		if registered, _, _ := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&cls))); registered == 0 {
			ready <- fmt.Errorf("tray registration failed")
			return
		}
		hwnd, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(cls.name)), 0, 0, 0, 0, 0, 0, 0, 0, inst, 0)
		if hwnd == 0 {
			ready <- fmt.Errorf("tray window failed")
			return
		}
		defer user.NewProc("DestroyWindow").Call(hwnd)
		handle, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
		icon := iconData{window: hwnd, id: 1, flags: 7, callback: callback, icon: handle}
		icon.size = uint32(unsafe.Sizeof(icon))
		copy(icon.tip[:], syscall.StringToUTF16("Skim Master"))
		notify := shell.NewProc("Shell_NotifyIconW")
		if ok, _, err := notify.Call(0, uintptr(unsafe.Pointer(&icon))); ok == 0 {
			ready <- fmt.Errorf("tray icon: %w", err)
			return
		}
		defer notify.Call(2, uintptr(unsafe.Pointer(&icon)))
		ready <- nil
		go func() { <-ctx.Done(); user.NewProc("PostMessageW").Call(hwnd, 0x10, 0, 0) }()
		var m message
		for {
			r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return <-ready
}
