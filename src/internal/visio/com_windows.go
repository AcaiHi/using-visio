//go:build windows

package visio

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/AcaiHi/using-visio/internal/svgsafe"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

const (
	visOpenCopy    = 1
	visOpenRO      = 2
	visSectionUser = 242
)

var pageMargins = []string{
	"PageLeftMargin",
	"PageRightMargin",
	"PageTopMargin",
	"PageBottomMargin",
}

// LaunchVersion launches Visio.InvisibleApp, reads its Version string, quits cleanly,
// and cleans up any leaked VISIO.EXE spawned during the call.
func LaunchVersion() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	uninit, err := initCOM()
	if err != nil {
		return "", fmt.Errorf("CoInitializeEx failed: %w", err)
	}
	defer uninit()

	before := listVisioPIDs()
	defer cleanupNewVisioPIDs(before, 1500*time.Millisecond)

	vis, err := createVisioApp()
	if err != nil {
		return "", err
	}
	defer func() {
		_, _ = oleutil.CallMethod(vis, "Quit")
		vis.Release()
	}()

	_, _ = oleutil.PutProperty(vis, "AlertResponse", 7)
	verV, err := oleutil.GetProperty(vis, "Version")
	if err != nil {
		return "", fmt.Errorf("read Visio.Version: %w", err)
	}
	defer verV.Clear()
	return strings.TrimSpace(verV.ToString()), nil
}

// Convert turns an SVG or a selected foreground page of a VSD/VSDX file into a
// borderless VSD/VSDX ready for Office "Insert -> Object -> Create from File".
func Convert(opts ConvertOptions) (*ConvertResult, error) {
	if opts.InputPath == "" {
		return nil, fmt.Errorf("input path is required")
	}
	srcAbs, err := filepath.Abs(opts.InputPath)
	if err != nil {
		return nil, fmt.Errorf("resolve input path: %w", err)
	}
	if _, err := os.Stat(srcAbs); err != nil {
		return nil, fmt.Errorf("input file not found: %s", srcAbs)
	}
	inExt, err := ValidateInputExt(srcAbs)
	if err != nil {
		return nil, err
	}
	outAbs, err := ResolveOutputPath(srcAbs, opts.OutputPath)
	if err != nil {
		return nil, err
	}
	if opts.Page <= 0 {
		opts.Page = 1
	}

	res := &ConvertResult{
		InputPath:  srcAbs,
		OutputPath: outAbs,
	}

	importPath := srcAbs
	var tmpSVG string
	if inExt == ".svg" && !opts.KeepRawSVG {
		raw, err := os.ReadFile(srcAbs)
		if err != nil {
			return nil, fmt.Errorf("read SVG: %w", err)
		}
		san := svgsafe.Sanitize(string(raw))
		res.Warnings = append(res.Warnings, san.Warnings...)
		if san.Changed {
			f, err := os.CreateTemp("", "visio-safe-*.svg")
			if err != nil {
				return nil, fmt.Errorf("create temp sanitized SVG: %w", err)
			}
			tmpSVG = f.Name()
			if _, err := f.WriteString(san.SVG); err != nil {
				_ = f.Close()
				_ = os.Remove(tmpSVG)
				return nil, fmt.Errorf("write temp sanitized SVG: %w", err)
			}
			_ = f.Close()
			defer os.Remove(tmpSVG)
			importPath = tmpSVG
			res.SanitizedSVG = true
			res.RewrittenMarkers = san.RewrittenMarkers
			res.FixedPercentSize = san.FixedPercentSize
		}
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	uninit, err := initCOM()
	if err != nil {
		return nil, fmt.Errorf("CoInitializeEx failed: %w", err)
	}
	defer uninit()

	before := listVisioPIDs()
	defer cleanupNewVisioPIDs(before, 1500*time.Millisecond)

	vis, err := createVisioApp()
	if err != nil {
		return nil, fmt.Errorf("create Visio.InvisibleApp failed (%w); verify Visio is installed and you are running in an interactive Windows desktop", err)
	}
	defer func() {
		_, _ = oleutil.CallMethod(vis, "Quit")
		vis.Release()
	}()
	_, _ = oleutil.PutProperty(vis, "AlertResponse", 7)

	var doc, pg *ole.IDispatch
	if inExt == ".svg" {
		doc, pg, err = openFromSVG(vis, importPath, opts.KeepGroup)
	} else {
		doc, pg, err = openFromVSD(vis, srcAbs, opts.Page)
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if pg != nil {
			pg.Release()
		}
		if doc != nil {
			_, _ = oleutil.PutProperty(doc, "Saved", true)
			_, _ = oleutil.CallMethod(doc, "Close")
			doc.Release()
		}
	}()

	// Fit pure-text shapes on the kept page.
	if shapesV, err := oleutil.GetProperty(pg, "Shapes"); err == nil {
		shapes := shapesV.ToIDispatch()
		if shapes != nil {
			count := int(mustIntProp(shapes, "Count"))
			for i := 1; i <= count; i++ {
				if shV, err := oleutil.GetProperty(shapes, "Item", i); err == nil {
					if sh := shV.ToIDispatch(); sh != nil {
						fitText(sh, inExt == ".svg")
					}
					shV.Clear()
				}
			}
		}
		shapesV.Clear()
	}

	psV, err := oleutil.GetProperty(pg, "PageSheet")
	if err != nil {
		return nil, fmt.Errorf("get PageSheet: %w", err)
	}
	defer psV.Clear()
	ps := psV.ToIDispatch()

	for _, m := range pageMargins {
		if err := setCellFormula(ps, m, "0 in"); err != nil {
			return nil, fmt.Errorf("set %s: %w", m, err)
		}
	}

	if _, err := oleutil.CallMethod(pg, "ResizeToFitContents"); err != nil {
		return nil, fmt.Errorf("ResizeToFitContents: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(outAbs), 0o755); err != nil {
		return nil, fmt.Errorf("ensure output directory: %w", err)
	}
	if _, err := oleutil.CallMethod(doc, "SaveAsEx", outAbs, 0); err != nil {
		return nil, fmt.Errorf("SaveAsEx(%s): %w", outAbs, err)
	}

	if shapesV, err := oleutil.GetProperty(pg, "Shapes"); err == nil {
		if shapes := shapesV.ToIDispatch(); shapes != nil {
			res.ShapeCount = int(mustIntProp(shapes, "Count"))
		}
		shapesV.Clear()
	}
	res.PageWidthInches = getCellResultIU(ps, "PageWidth")
	res.PageHeightInches = getCellResultIU(ps, "PageHeight")

	return res, nil
}

// Inspect opens a VSD/VSDX file in read-only copy mode and reports all pages,
// layers, dimensions, and top-level shapes without modifying the source file.
func Inspect(path string, showAll bool) (*DocInfo, error) {
	if path == "" {
		return nil, fmt.Errorf("file path is required")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		return nil, fmt.Errorf("file not found: %s", absPath)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	uninit, err := initCOM()
	if err != nil {
		return nil, fmt.Errorf("CoInitializeEx failed: %w", err)
	}
	defer uninit()

	before := listVisioPIDs()
	defer cleanupNewVisioPIDs(before, 1500*time.Millisecond)

	vis, err := createVisioApp()
	if err != nil {
		return nil, fmt.Errorf("create Visio.InvisibleApp failed (%w); verify Visio is installed and you are running in an interactive Windows desktop", err)
	}
	defer func() {
		_, _ = oleutil.CallMethod(vis, "Quit")
		vis.Release()
	}()
	_, _ = oleutil.PutProperty(vis, "AlertResponse", 7)

	docsV, err := oleutil.GetProperty(vis, "Documents")
	if err != nil {
		return nil, fmt.Errorf("get Documents: %w", err)
	}
	defer docsV.Clear()
	docs := docsV.ToIDispatch()

	docV, err := oleutil.CallMethod(docs, "OpenEx", absPath, visOpenCopy+visOpenRO)
	if err != nil {
		return nil, fmt.Errorf("OpenEx(%s): %w", absPath, err)
	}
	defer docV.Clear()
	doc := docV.ToIDispatch()
	defer func() {
		_, _ = oleutil.PutProperty(doc, "Saved", true)
		_, _ = oleutil.CallMethod(doc, "Close")
	}()

	pagesV, err := oleutil.GetProperty(doc, "Pages")
	if err != nil {
		return nil, fmt.Errorf("get Pages: %w", err)
	}
	defer pagesV.Clear()
	pages := pagesV.ToIDispatch()
	pageCount := int(mustIntProp(pages, "Count"))

	info := &DocInfo{
		Path:  absPath,
		Pages: make([]PageInfo, 0, pageCount),
	}

	for i := 1; i <= pageCount; i++ {
		pgV, err := oleutil.GetProperty(pages, "Item", i)
		if err != nil {
			continue
		}
		pg := pgV.ToIDispatch()
		pinfo := PageInfo{
			Index:      int(mustIntProp(pg, "Index")),
			Name:       mustStringProp(pg, "Name"),
			Background: mustBoolProp(pg, "Background"),
			BackPage:   readBackPageName(pg),
			Layers:     readPageLayers(pg),
		}

		if psV, err := oleutil.GetProperty(pg, "PageSheet"); err == nil {
			if ps := psV.ToIDispatch(); ps != nil {
				pinfo.WidthInches = getCellResultIU(ps, "PageWidth")
				pinfo.HeightInches = getCellResultIU(ps, "PageHeight")
			}
			psV.Clear()
		}

		if shapesV, err := oleutil.GetProperty(pg, "Shapes"); err == nil {
			if shapes := shapesV.ToIDispatch(); shapes != nil {
				sc := int(mustIntProp(shapes, "Count"))
				pinfo.ShapeCount = sc
				limit := sc
				if !showAll && limit > DefaultPreviewLimit {
					limit = DefaultPreviewLimit
					pinfo.ShapesTruncated = true
				}
				pinfo.Shapes = make([]ShapeInfo, 0, limit)
				for j := 1; j <= limit; j++ {
					shV, err := oleutil.GetProperty(shapes, "Item", j)
					if err != nil {
						continue
					}
					if sh := shV.ToIDispatch(); sh != nil {
						pinfo.Shapes = append(pinfo.Shapes, ShapeInfo{
							Name:   mustStringProp(sh, "Name"),
							Text:   FlattenText(mustStringProp(sh, "Text")),
							Layers: readShapeLayers(sh),
						})
					}
					shV.Clear()
				}
			}
			shapesV.Clear()
		}
		info.Pages = append(info.Pages, pinfo)
		pgV.Clear()
	}

	return info, nil
}

func openFromSVG(vis *ole.IDispatch, svgPath string, keepGroup bool) (*ole.IDispatch, *ole.IDispatch, error) {
	docsV, err := oleutil.GetProperty(vis, "Documents")
	if err != nil {
		return nil, nil, fmt.Errorf("get Documents: %w", err)
	}
	defer docsV.Clear()
	docs := docsV.ToIDispatch()

	docV, err := oleutil.CallMethod(docs, "Add", "")
	if err != nil {
		return nil, nil, fmt.Errorf("Documents.Add: %w", err)
	}
	doc := docV.ToIDispatch()
	doc.AddRef()
	docV.Clear()

	pagesV, err := oleutil.GetProperty(doc, "Pages")
	if err != nil {
		closeDocQuietly(doc)
		return nil, nil, fmt.Errorf("get Pages: %w", err)
	}
	defer pagesV.Clear()
	pgV, err := oleutil.GetProperty(pagesV.ToIDispatch(), "Item", 1)
	if err != nil {
		closeDocQuietly(doc)
		return nil, nil, fmt.Errorf("Pages.Item(1): %w", err)
	}
	pg := pgV.ToIDispatch()
	pg.AddRef()
	pgV.Clear()

	grpV, err := oleutil.CallMethod(pg, "Import", svgPath)
	if err != nil {
		pg.Release()
		closeDocQuietly(doc)
		return nil, nil, fmt.Errorf("Visio Import(%s) failed (%w); verify valid UTF-8 SVG and check default printer is not an offline network printer", svgPath, err)
	}
	defer grpV.Clear()
	if !keepGroup {
		if grp := grpV.ToIDispatch(); grp != nil {
			if subV, err := oleutil.GetProperty(grp, "Shapes"); err == nil {
				if sub := subV.ToIDispatch(); sub != nil && mustIntProp(sub, "Count") > 0 {
					_, _ = oleutil.CallMethod(grp, "Ungroup")
				}
				subV.Clear()
			}
		}
	}
	return doc, pg, nil
}

func openFromVSD(vis *ole.IDispatch, vsdPath string, targetPage int) (*ole.IDispatch, *ole.IDispatch, error) {
	docsV, err := oleutil.GetProperty(vis, "Documents")
	if err != nil {
		return nil, nil, fmt.Errorf("get Documents: %w", err)
	}
	defer docsV.Clear()

	docV, err := oleutil.CallMethod(docsV.ToIDispatch(), "OpenEx", vsdPath, visOpenCopy)
	if err != nil {
		return nil, nil, fmt.Errorf("OpenEx(%s): %w", vsdPath, err)
	}
	doc := docV.ToIDispatch()
	doc.AddRef()
	docV.Clear()

	pagesV, err := oleutil.GetProperty(doc, "Pages")
	if err != nil {
		closeDocQuietly(doc)
		return nil, nil, fmt.Errorf("get Pages: %w", err)
	}
	defer pagesV.Clear()
	pages := pagesV.ToIDispatch()
	total := int(mustIntProp(pages, "Count"))

	var summaries []PageSummary
	for i := 1; i <= total; i++ {
		pV, err := oleutil.GetProperty(pages, "Item", i)
		if err != nil {
			continue
		}
		p := pV.ToIDispatch()
		summaries = append(summaries, PageSummary{
			Name:       mustStringProp(p, "Name"),
			Background: mustBoolProp(p, "Background"),
		})
		pV.Clear()
	}

	keepName, err := SelectForegroundPage(summaries, targetPage)
	if err != nil {
		closeDocQuietly(doc)
		return nil, nil, err
	}

	// Detach BackPage on every page first so Visio never blocks deleting a referenced background page.
	var keep *ole.IDispatch
	for i := 1; i <= total; i++ {
		pV, err := oleutil.GetProperty(pages, "Item", i)
		if err != nil {
			continue
		}
		p := pV.ToIDispatch()
		_, _ = oleutil.PutProperty(p, "BackPage", "")
		if mustStringProp(p, "Name") == keepName {
			p.AddRef()
			keep = p
		}
		pV.Clear()
	}

	// Delete non-target foreground pages first, then background pages.
	for _, delName := range PlanPageDeletions(summaries, keepName) {
		pV, err := oleutil.GetProperty(pages, "ItemU", delName)
		if err != nil {
			pV, err = oleutil.GetProperty(pages, "Item", delName)
		}
		if err != nil {
			continue
		}
		if p := pV.ToIDispatch(); p != nil {
			_, _ = oleutil.CallMethod(p, "Delete", 0)
		}
		pV.Clear()
	}

	if keep == nil {
		closeDocQuietly(doc)
		return nil, nil, fmt.Errorf("failed to locate foreground page %q", keepName)
	}
	return doc, keep, nil
}

func fitText(sh *ole.IDispatch, grow bool) {
	if shapesV, err := oleutil.GetProperty(sh, "Shapes"); err == nil {
		if shapes := shapesV.ToIDispatch(); shapes != nil {
			cnt := int(mustIntProp(shapes, "Count"))
			if cnt > 0 {
				for i := 1; i <= cnt; i++ {
					if subV, err := oleutil.GetProperty(shapes, "Item", i); err == nil {
						if sub := subV.ToIDispatch(); sub != nil {
							fitText(sub, grow)
						}
						subV.Clear()
					}
				}
				shapesV.Clear()
				return
			}
		}
		shapesV.Clear()
	}

	if strings.TrimSpace(mustStringProp(sh, "Text")) == "" {
		return
	}
	if getCellResultIU(sh, "Angle") != 0 {
		return
	}
	if getCellResultIU(sh, "LinePattern") != 0 || getCellResultIU(sh, "FillPattern") != 0 {
		return
	}
	w := getCellResultIU(sh, "Width")
	tw, ok := measureTextWidth(sh)
	if !ok {
		return
	}
	pinX := getCellResultIU(sh, "PinX")
	oldLocPinX := getCellResultIU(sh, "LocPinX")
	align := int(math.Round(getCellResultIU(sh, "Para.HorzAlign")))
	nw, changed := FitTextBoxWidth(w, tw, grow)
	if !changed {
		return
	}
	if err := setCellResultIU(sh, "Width", nw); err != nil {
		return
	}
	newLocPinX := getCellResultIU(sh, "LocPinX")
	newPinX := ReanchorPinX(w, nw, pinX, oldLocPinX, newLocPinX, align)
	_ = setCellResultIU(sh, "PinX", newPinX)
}

func measureTextWidth(sh *ole.IDispatch) (float64, bool) {
	uname := uniqueUserRowName()
	rowV, err := oleutil.CallMethod(sh, "AddNamedRow", visSectionUser, uname, 0)
	if err != nil {
		return 0, false
	}
	rowIdx := int(variantInt(rowV))
	rowV.Clear()
	defer func() {
		_, _ = oleutil.CallMethod(sh, "DeleteRow", visSectionUser, rowIdx)
	}()

	cellName := "User." + uname
	if err := setCellFormula(sh, cellName, "TEXTWIDTH(TheText)"); err != nil {
		return 0, false
	}
	return getCellResultIU(sh, cellName), true
}

func uniqueUserRowName() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("tw_tmp_%d", time.Now().UnixNano()&0xffffffff)
	}
	return "tw_tmp_" + hex.EncodeToString(b[:])
}

func initCOM() (func(), error) {
	err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	if err != nil {
		if oleErr, ok := err.(*ole.OleError); ok {
			code := oleErr.Code()
			// S_FALSE (1) means COM was already initialized on this thread (still balance with CoUninitialize).
			if code == 1 {
				return func() { ole.CoUninitialize() }, nil
			}
			// RPC_E_CHANGED_MODE (0x80010106): thread already initialized in another mode; do not uninitialize.
			if code == 0x80010106 {
				return func() {}, nil
			}
		}
		return nil, err
	}
	return func() { ole.CoUninitialize() }, nil
}

func createVisioApp() (*ole.IDispatch, error) {
	unk, err := oleutil.CreateObject("Visio.InvisibleApp")
	if err != nil {
		return nil, err
	}
	disp, err := unk.QueryInterface(ole.IID_IDispatch)
	unk.Release()
	if err != nil {
		return nil, err
	}
	return disp, nil
}

func closeDocQuietly(doc *ole.IDispatch) {
	if doc == nil {
		return
	}
	_, _ = oleutil.PutProperty(doc, "Saved", true)
	_, _ = oleutil.CallMethod(doc, "Close")
	doc.Release()
}

func getCellResultIU(obj *ole.IDispatch, cellName string) float64 {
	cV, err := oleutil.GetProperty(obj, "CellsU", cellName)
	if err != nil {
		return 0
	}
	defer cV.Clear()
	c := cV.ToIDispatch()
	if c == nil {
		return 0
	}
	rV, err := oleutil.GetProperty(c, "ResultIU")
	if err != nil {
		return 0
	}
	defer rV.Clear()
	return variantFloat(rV)
}

func setCellResultIU(obj *ole.IDispatch, cellName string, val float64) error {
	cV, err := oleutil.GetProperty(obj, "CellsU", cellName)
	if err != nil {
		return err
	}
	defer cV.Clear()
	c := cV.ToIDispatch()
	if c == nil {
		return fmt.Errorf("cell %s is nil", cellName)
	}
	_, err = oleutil.PutProperty(c, "ResultIU", val)
	return err
}

func setCellFormula(obj *ole.IDispatch, cellName, formula string) error {
	cV, err := oleutil.GetProperty(obj, "CellsU", cellName)
	if err != nil {
		return err
	}
	defer cV.Clear()
	c := cV.ToIDispatch()
	if c == nil {
		return fmt.Errorf("cell %s is nil", cellName)
	}
	_, err = oleutil.PutProperty(c, "FormulaU", formula)
	return err
}

func readBackPageName(pg *ole.IDispatch) string {
	v, err := oleutil.GetProperty(pg, "BackPage")
	if err != nil {
		return ""
	}
	defer v.Clear()
	if v.VT == ole.VT_BSTR {
		return strings.TrimSpace(v.ToString())
	}
	if v.VT == ole.VT_DISPATCH {
		if bp := v.ToIDispatch(); bp != nil {
			return strings.TrimSpace(mustStringProp(bp, "Name"))
		}
	}
	return ""
}

func readPageLayers(pg *ole.IDispatch) []string {
	layersV, err := oleutil.GetProperty(pg, "Layers")
	if err != nil {
		return []string{}
	}
	defer layersV.Clear()
	layers := layersV.ToIDispatch()
	if layers == nil {
		return []string{}
	}
	cnt := int(mustIntProp(layers, "Count"))
	out := make([]string, 0, cnt)
	for i := 1; i <= cnt; i++ {
		lV, err := oleutil.GetProperty(layers, "Item", i)
		if err != nil {
			continue
		}
		if l := lV.ToIDispatch(); l != nil {
			out = append(out, mustStringProp(l, "Name"))
		}
		lV.Clear()
	}
	return out
}

func readShapeLayers(sh *ole.IDispatch) []string {
	cnt := int(mustIntProp(sh, "LayerCount"))
	if cnt <= 0 {
		return []string{}
	}
	out := make([]string, 0, cnt)
	for i := 1; i <= cnt; i++ {
		lV, err := oleutil.GetProperty(sh, "Layer", i)
		if err != nil {
			continue
		}
		if l := lV.ToIDispatch(); l != nil {
			out = append(out, mustStringProp(l, "Name"))
		}
		lV.Clear()
	}
	return out
}

func mustStringProp(obj *ole.IDispatch, name string) string {
	v, err := oleutil.GetProperty(obj, name)
	if err != nil {
		return ""
	}
	defer v.Clear()
	return v.ToString()
}

func mustIntProp(obj *ole.IDispatch, name string) int64 {
	v, err := oleutil.GetProperty(obj, name)
	if err != nil {
		return 0
	}
	defer v.Clear()
	return variantInt(v)
}

func mustBoolProp(obj *ole.IDispatch, name string) bool {
	v, err := oleutil.GetProperty(obj, name)
	if err != nil {
		return false
	}
	defer v.Clear()
	return v.Val != 0
}

func variantInt(v *ole.VARIANT) int64 {
	if v == nil {
		return 0
	}
	switch v.VT {
	case ole.VT_I2:
		return int64(int16(v.Val))
	case ole.VT_I4, ole.VT_INT:
		return int64(int32(v.Val))
	case ole.VT_UI2:
		return int64(uint16(v.Val))
	case ole.VT_UI4, ole.VT_UINT:
		return int64(uint32(v.Val))
	case ole.VT_I8:
		return v.Val
	case ole.VT_R8:
		return int64(math.Float64frombits(uint64(v.Val)))
	case ole.VT_R4:
		return int64(math.Float32frombits(uint32(v.Val)))
	default:
		return v.Val
	}
}

func variantFloat(v *ole.VARIANT) float64 {
	if v == nil {
		return 0
	}
	switch v.VT {
	case ole.VT_R8:
		return math.Float64frombits(uint64(v.Val))
	case ole.VT_R4:
		return float64(math.Float32frombits(uint32(v.Val)))
	default:
		return float64(variantInt(v))
	}
}

// listVisioPIDs returns all running VISIO.EXE PIDs via Win32 Toolhelp32 snapshot.
func listVisioPIDs() map[uint32]struct{} {
	pids := make(map[uint32]struct{})
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return pids
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return pids
	}
	for {
		exe := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(exe, "VISIO.EXE") {
			pids[pe.ProcessID] = struct{}{}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return pids
}

// cleanupNewVisioPIDs waits up to grace for newly spawned VISIO.EXE instances to exit
// after Quit(), then terminates only the leaked PIDs that did not exist before the call.
func cleanupNewVisioPIDs(before map[uint32]struct{}, grace time.Duration) {
	deadline := time.Now().Add(grace)
	for {
		leaked := diffPIDs(listVisioPIDs(), before)
		if len(leaked) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, pid := range leaked {
				if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); err == nil {
					_ = windows.TerminateProcess(h, 1)
					_ = windows.CloseHandle(h)
				}
			}
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func diffPIDs(after, before map[uint32]struct{}) []uint32 {
	var leaked []uint32
	for pid := range after {
		if _, existed := before[pid]; !existed {
			leaked = append(leaked, pid)
		}
	}
	return leaked
}
