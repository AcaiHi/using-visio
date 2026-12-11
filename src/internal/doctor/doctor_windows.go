//go:build windows

package doctor

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/AcaiHi/using-visio/internal/visio"
	"golang.org/x/sys/windows/registry"
)

const (
	printerAttributeNetwork     = 0x00000010
	printerAttributeWorkOffline = 0x00000400
	uoiName                     = 2
)

type progIDSpec struct {
	ID       string
	Required bool
	Purpose  string
}

var progIDs = []progIDSpec{
	{ID: "Visio.InvisibleApp", Required: true, Purpose: "headless Visio automation server"},
	{ID: "Visio.Application", Required: true, Purpose: "Microsoft Visio desktop application"},
	{ID: "Visio.Drawing.15", Required: false, Purpose: "Office embedded .vsdx OLE class"},
	{ID: "Visio.Drawing.11", Required: false, Purpose: "Office embedded .vsd OLE class"},
	{ID: "PowerPoint.Application", Required: false, Purpose: "optional Office embedding target"},
	{ID: "Word.Application", Required: false, Purpose: "optional Office embedding target"},
}

var (
	modWinspool         = syscall.NewLazyDLL("winspool.drv")
	procGetDefPrinterW  = modWinspool.NewProc("GetDefaultPrinterW")
	procOpenPrinterW    = modWinspool.NewProc("OpenPrinterW")
	procGetPrinterW     = modWinspool.NewProc("GetPrinterW")
	procClosePrinter    = modWinspool.NewProc("ClosePrinter")
	modUser32           = syscall.NewLazyDLL("user32.dll")
	procGetThreadDesk   = modUser32.NewProc("GetThreadDesktop")
	procGetUserObjInfoW = modUser32.NewProc("GetUserObjectInformationW")
	modKernel32         = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentTID   = modKernel32.NewProc("GetCurrentThreadId")
)

type printerInfo2 struct {
	ServerName         *uint16
	PrinterName        *uint16
	ShareName          *uint16
	PortName           *uint16
	DriverName         *uint16
	Comment            *uint16
	Location           *uint16
	DevMode            uintptr
	SepFile            *uint16
	PrintProcessor     *uint16
	Datatype           *uint16
	Parameters         *uint16
	SecurityDescriptor uintptr
	Attributes         uint32
	Priority           uint32
	DefaultPriority    uint32
	StartTime          uint32
	UntilTime          uint32
	Status             uint32
	Jobs               uint32
	AveragePPM         uint32
}

// Run executes Windows COM, printer, desktop, and optional live Visio startup checks.
func Run(opts Options) Report {
	rep := Report{
		OS:    runtime.GOOS,
		Arch:  runtime.GOARCH,
		Quick: opts.Quick,
		Ready: true,
	}

	add := func(item CheckItem) {
		if item.Required && item.Status == StatusMissing {
			rep.Ready = false
		}
		rep.Checks = append(rep.Checks, item)
	}

	add(CheckItem{
		Name:     "Platform",
		Status:   StatusOK,
		Required: true,
		Detail:   fmt.Sprintf("%s/%s (native Go COM, no Python required)", runtime.GOOS, runtime.GOARCH),
	})

	for _, spec := range progIDs {
		found := hasCLSID(spec.ID)
		st := StatusOK
		if !found {
			if spec.Required {
				st = StatusMissing
			} else {
				st = StatusInfo
			}
		}
		add(CheckItem{
			Name:     spec.ID,
			Status:   st,
			Required: spec.Required,
			Detail:   spec.Purpose,
		})
	}

	deskName := currentDesktopName()
	if deskName == "" || !strings.EqualFold(deskName, "Default") {
		detail := "unable to verify interactive desktop; COM may fail in Session 0 or isolated desktop"
		if deskName != "" {
			detail = fmt.Sprintf("desktop=%q (non-default desktop; Visio COM may require an interactive user desktop)", deskName)
		}
		add(CheckItem{
			Name:     "Desktop Session",
			Status:   StatusWarn,
			Required: false,
			Detail:   detail,
		})
	} else {
		add(CheckItem{
			Name:     "Desktop Session",
			Status:   StatusOK,
			Required: false,
			Detail:   deskName,
		})
	}

	printerName, portName, workOffline, isNetwork := inspectDefaultPrinter()
	if hint := PrinterRiskHint(printerName, portName, workOffline, isNetwork); hint != "" {
		add(CheckItem{
			Name:     "Default Printer",
			Status:   StatusWarn,
			Required: false,
			Detail:   hint,
		})
	} else {
		detail := printerName
		if portName != "" {
			detail = fmt.Sprintf("%s (%s)", printerName, portName)
		}
		add(CheckItem{
			Name:     "Default Printer",
			Status:   StatusOK,
			Required: false,
			Detail:   detail,
		})
	}

	if !opts.Quick && rep.Ready {
		ver, err := visio.LaunchVersion()
		if err != nil {
			add(CheckItem{
				Name:     "Launch Visio COM",
				Status:   StatusMissing,
				Required: true,
				Detail:   fmt.Sprintf("%v (if running inside Session 0 / isolated desktop, retry in an interactive desktop terminal)", err),
			})
		} else {
			add(CheckItem{
				Name:     "Launch Visio COM",
				Status:   StatusOK,
				Required: true,
				Detail:   fmt.Sprintf("Visio %s", ver),
			})
		}
	}

	if rep.Ready {
		rep.Summary = "Environment ready for Visio conversion and inspection."
	} else {
		rep.Summary = "Environment incomplete: resolve items marked [MISS] before running Visio COM commands."
	}
	return rep
}

func hasCLSID(progID string) bool {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, progID+`\CLSID`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	_ = k.Close()
	return true
}

func currentDesktopName() string {
	tid, _, _ := procGetCurrentTID.Call()
	hDesk, _, _ := procGetThreadDesk.Call(tid)
	if hDesk == 0 {
		return ""
	}
	var buf [128]uint16
	var needed uint32
	r, _, _ := procGetUserObjInfoW.Call(
		hDesk,
		uintptr(uoiName),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&needed)),
	)
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func inspectDefaultPrinter() (name, portName string, workOffline, isNetwork bool) {
	var size uint32
	_, _, _ = procGetDefPrinterW.Call(0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return "", "", false, false
	}
	buf := make([]uint16, size)
	r, _, _ := procGetDefPrinterW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return "", "", false, false
	}
	name = syscall.UTF16ToString(buf)
	if name == "" {
		return "", "", false, false
	}

	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return name, "", false, false
	}
	var hPrinter uintptr
	r, _, _ = procOpenPrinterW.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(unsafe.Pointer(&hPrinter)), 0)
	if r == 0 || hPrinter == 0 {
		return name, "", false, false
	}
	defer procClosePrinter.Call(hPrinter)

	var needed uint32
	_, _, _ = procGetPrinterW.Call(hPrinter, 2, 0, 0, uintptr(unsafe.Pointer(&needed)))
	if needed == 0 {
		return name, "", false, false
	}
	raw := make([]byte, needed)
	r, _, _ = procGetPrinterW.Call(
		hPrinter,
		2,
		uintptr(unsafe.Pointer(&raw[0])),
		uintptr(needed),
		uintptr(unsafe.Pointer(&needed)),
	)
	if r == 0 || len(raw) < int(unsafe.Sizeof(printerInfo2{})) {
		return name, "", false, false
	}
	info := (*printerInfo2)(unsafe.Pointer(&raw[0]))
	if info.PortName != nil {
		portName = utf16PtrToString(info.PortName)
	}
	workOffline = (info.Attributes & printerAttributeWorkOffline) != 0
	isNetwork = (info.Attributes & printerAttributeNetwork) != 0
	return name, portName, workOffline, isNetwork
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	const maxLen = 1024
	s := unsafe.Slice(p, maxLen)
	for i, v := range s {
		if v == 0 {
			return syscall.UTF16ToString(s[:i])
		}
	}
	return syscall.UTF16ToString(s)
}
