//go:build windows && !server

package main

import (
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const trayEvent = 0x8001

type trayData struct {
	Size                uint32
	HWND                uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Timeout             uint32
	Title               [64]uint16
	InfoFlags           uint32
	Guid                windows.GUID
	Balloon             uintptr
}

var (
	user32         = windows.NewLazySystemDLL("user32.dll")
	notifyIcon     = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	windowProc     = user32.NewProc("SetWindowLongPtrW")
	callWindowProc = user32.NewProc("CallWindowProcW")
	showWindow     = user32.NewProc("ShowWindow")
	foreground     = user32.NewProc("SetForegroundWindow")
)

func installTray(view webview2.WebView) {
	hwnd := uintptr(view.Window())
	// Load the embedded group icon at the notification area's native size.
	const imageIcon, smallIconWidth, smallIconHeight, sharedIcon = 1, 49, 50, 0x8000
	module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	metrics := user32.NewProc("GetSystemMetrics")
	width, _, _ := metrics.Call(smallIconWidth)
	height, _, _ := metrics.Call(smallIconHeight)
	icon, _, _ := user32.NewProc("LoadImageW").Call(module, 1, imageIcon, width, height, sharedIcon)
	if icon == 0 {
		icon, _, _ = user32.NewProc("LoadIconW").Call(module, 1)
	}
	if icon == 0 {
		return
	}
	iconData := trayData{HWND: hwnd, ID: 1, Flags: 0x1 | 0x2 | 0x4, Callback: trayEvent, Icon: icon}
	iconData.Size = uint32(unsafe.Sizeof(iconData))
	title, _ := windows.UTF16FromString("Rocket Ladder Studio")
	copy(iconData.Tip[:], title)
	taskbarCreated, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	addIcon := func() uintptr {
		added, _, _ := notifyIcon.Call(0, uintptr(unsafe.Pointer(&iconData)))
		return added
	}
	trayAvailable := addIcon()
	var previous uintptr
	open := func() {
		showWindow.Call(hwnd, 9)
		foreground.Call(hwnd)
	}
	callback := syscall.NewCallback(func(handle, msg, w, l uintptr) uintptr {
		if taskbarCreated != 0 && msg == taskbarCreated {
			trayAvailable = addIcon()
			return 0
		}
		switch msg {
		case 0x0010:
			if trayAvailable != 0 {
				showWindow.Call(handle, 0)
				return 0
			}
		case 0x0312:
			if w == hotkeyID && hotkeySave != nil {
				go hotkeySave()
				return 0
			}
		case 0x0002: // WM_DESTROY
			notifyIcon.Call(2, uintptr(unsafe.Pointer(&iconData)))
		case trayEvent:
			switch l & 0xFFFF {
			case 0x0202, 0x0203:
				open()
			case 0x0205, 0x007B:
				command := trayMenu(handle)
				if command == 1 {
					open()
				} else if command == 2 {
					notifyIcon.Call(2, uintptr(unsafe.Pointer(&iconData)))
					view.Terminate()
				}
			}
			return 0
		}
		result, _, _ := callWindowProc.Call(previous, handle, msg, w, l)
		return result
	})
	previous, _, _ = windowProc.Call(hwnd, ^uintptr(3), callback)
	if previous == 0 {
		notifyIcon.Call(2, uintptr(unsafe.Pointer(&iconData)))
	}
}

func trayMenu(hwnd uintptr) uintptr {
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	add := user32.NewProc("AppendMenuW")
	add.Call(menu, 0, 1, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Ouvrir Rocket Ladder"))))
	add.Call(menu, 0, 2, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Quitter"))))
	var point struct{ X, Y int32 }
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&point)))
	foreground.Call(hwnd)
	command, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x0102, uintptr(point.X), uintptr(point.Y), 0, hwnd, 0)
	return command
}

func notifyMatch(hwnd uintptr) {
	info := trayData{HWND: hwnd, ID: 1, Flags: 0x10, InfoFlags: 1}
	info.Size = uint32(unsafe.Sizeof(info))
	title, _ := windows.UTF16FromString("Match Rocket Ladder trouvé")
	body, _ := windows.UTF16FromString("Ouvre l’application pour consulter les accès au lobby.")
	copy(info.Title[:], title)
	copy(info.Info[:], body)
	notifyIcon.Call(1, uintptr(unsafe.Pointer(&info)))
}
