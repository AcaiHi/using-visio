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
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/AcaiHi/using-visio/internal/svgsafe"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

const (
	visOpenCopy           = 1
	visOpenRO             = 2
	visSectionCharacter   = 3
	visSectionParagraph   = 4
	visSectionUser        = 242
	visCharacterFont      = 0
	visCharacterAsianFont = 51
	visHorzAlignCol       = 6
	visTypeGroup          = 2
	visObjTypeShape       = 4
	visObjTypePage        = 14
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
	var svgAnchors []svgsafe.TextAnchor
	var calibVX0, calibVW float64
	var hasCalibAnchors bool
	var autoAsian string

	if inExt == ".svg" {
		raw, err := os.ReadFile(srcAbs)
		if err != nil {
			return nil, fmt.Errorf("read SVG: %w", err)
		}
		rawStr := string(raw)
		_, autoAsian = svgsafe.ExtractSVGFonts(rawStr)
		svgText := rawStr

		if !opts.KeepRawSVG {
			san := svgsafe.SanitizeWithOptions(rawStr, svgsafe.Options{
				ExpandMarkers: !opts.KeepMarkers,
			})
			res.Warnings = append(res.Warnings, san.Warnings...)
			if san.Changed {
				svgText = san.SVG
				res.SanitizedSVG = true
				res.RewrittenMarkers = san.RewrittenMarkers
				res.ExpandedMarkers = san.ExpandedMarkers
				res.FixedPercentSize = san.FixedPercentSize
			}
		}

		if opts.CalibrateText {
			vx0, vy0, vw, vh, ok, anchors := svgsafe.ExtractSVGTextAnchors(svgText)
			if !ok {
				res.Warnings = append(res.Warnings, "calibrate-text skipped: SVG requires a valid viewBox")
			} else if len(anchors) > 0 {
				if injected, injOK := svgsafe.InjectCalibrationAnchors(svgText, vx0, vy0, vw, vh); injOK {
					svgText = injected
					svgAnchors = anchors
					calibVX0 = vx0
					calibVW = vw
					hasCalibAnchors = true
				}
			}
		}

		if svgText != rawStr {
			f, err := os.CreateTemp("", "visio-safe-*.svg")
			if err != nil {
				return nil, fmt.Errorf("create temp sanitized SVG: %w", err)
			}
			tmpSVG = f.Name()
			if _, err := f.WriteString(svgText); err != nil {
				_ = f.Close()
				_ = os.Remove(tmpSVG)
				return nil, fmt.Errorf("write temp sanitized SVG: %w", err)
			}
			_ = f.Close()
			defer os.Remove(tmpSVG)
			importPath = tmpSVG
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
	var ax1, ax2 float64
	var gotScale bool
	if inExt == ".svg" {
		doc, pg, ax1, ax2, gotScale, err = openFromSVG(vis, importPath, opts.KeepGroup, hasCalibAnchors, opts.CalibrateText)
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

	// Lock Char.Font / Char.AsianFont before TEXTWIDTH measurement and PinX calibration.
	wantLatin := strings.TrimSpace(opts.FontLatin)
	wantAsian := strings.TrimSpace(opts.FontAsian)
	if wantAsian == "" && inExt == ".svg" {
		wantAsian = autoAsian
	}
	if wantLatin != "" || wantAsian != "" {
		applyFonts(doc, pg, wantLatin, wantAsian, strings.TrimSpace(opts.FontLatin) != "", strings.TrimSpace(opts.FontAsian) != "", res)
	}

	if opts.CalibrateText && hasCalibAnchors && inExt == ".svg" {
		if !gotScale {
			res.Warnings = append(res.Warnings, "calibrate-text skipped: failed to read calibration anchors from Visio import")
		} else {
			calibratePageTexts(pg, svgAnchors, ax1, ax2, calibVX0, calibVW, res)
		}
	}

	// Fit pure-text shapes on the kept page using locked font metrics.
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

func openFromSVG(vis *ole.IDispatch, svgPath string, keepGroup, hasCalibAnchors, calibrateText bool) (*ole.IDispatch, *ole.IDispatch, float64, float64, bool, error) {
	docsV, err := oleutil.GetProperty(vis, "Documents")
	if err != nil {
		return nil, nil, 0, 0, false, fmt.Errorf("get Documents: %w", err)
	}
	defer docsV.Clear()
	docs := docsV.ToIDispatch()

	docV, err := oleutil.CallMethod(docs, "Add", "")
	if err != nil {
		return nil, nil, 0, 0, false, fmt.Errorf("Documents.Add: %w", err)
	}
	doc := docV.ToIDispatch()
	doc.AddRef()
	docV.Clear()

	pagesV, err := oleutil.GetProperty(doc, "Pages")
	if err != nil {
		closeDocQuietly(doc)
		return nil, nil, 0, 0, false, fmt.Errorf("get Pages: %w", err)
	}
	defer pagesV.Clear()
	pgV, err := oleutil.GetProperty(pagesV.ToIDispatch(), "Item", 1)
	if err != nil {
		closeDocQuietly(doc)
		return nil, nil, 0, 0, false, fmt.Errorf("Pages.Item(1): %w", err)
	}
	pg := pgV.ToIDispatch()
	pg.AddRef()
	pgV.Clear()

	grpV, err := oleutil.CallMethod(pg, "Import", svgPath)
	if err != nil {
		pg.Release()
		closeDocQuietly(doc)
		return nil, nil, 0, 0, false, fmt.Errorf("Visio Import(%s) failed (%w); verify valid UTF-8 SVG and check default printer is not an offline network printer", svgPath, err)
	}
	defer grpV.Clear()

	var ax1, ax2 float64
	var gotScale bool

	if grp := grpV.ToIDispatch(); grp != nil {
		if subV, err := oleutil.GetProperty(grp, "Shapes"); err == nil {
			if sub := subV.ToIDispatch(); sub != nil {
				cnt := int(mustIntProp(sub, "Count"))
				if hasCalibAnchors && cnt >= 2 {
					grpPinX := getCellResultIU(grp, "PinX")
					grpLocPinX := getCellResultIU(grp, "LocPinX")
					ax1, ax2, gotScale = readAndDeleteCalibrationAnchors(sub, cnt, grpPinX, grpLocPinX)
					cnt = int(mustIntProp(sub, "Count"))
					if cnt == 0 {
						_, _ = oleutil.CallMethod(grp, "Delete")
					}
				}
				if !keepGroup && cnt > 0 {
					_, _ = oleutil.CallMethod(grp, "Ungroup")
				}
			}
			subV.Clear()
		}
	}

	if calibrateText && !keepGroup {
		ungroupTextGroups(pg)
	}

	return doc, pg, ax1, ax2, gotScale, nil
}

func readAndDeleteCalibrationAnchors(shapes *ole.IDispatch, count int, grpPinX, grpLocPinX float64) (ax1, ax2 float64, ok bool) {
	if count < 2 {
		return 0, 0, false
	}
	sh1V, err1 := oleutil.GetProperty(shapes, "Item", count-1)
	sh2V, err2 := oleutil.GetProperty(shapes, "Item", count)
	if err1 == nil && err2 == nil {
		sh1 := sh1V.ToIDispatch()
		sh2 := sh2V.ToIDispatch()
		if sh1 != nil && sh2 != nil {
			// Child shapes inside the imported SVG group report group-local PinX;
			// translate to Page X before ungrouping so calibratePageTexts matches Page/group coordinates.
			ax1 = AnchorToPageX(getCellResultIU(sh1, "PinX"), grpPinX, grpLocPinX)
			ax2 = AnchorToPageX(getCellResultIU(sh2, "PinX"), grpPinX, grpLocPinX)
			ok = ax2 > ax1
		}
		if sh2 != nil {
			_, _ = oleutil.CallMethod(sh2, "Delete")
		}
		if sh1 != nil {
			_, _ = oleutil.CallMethod(sh1, "Delete")
		}
	}
	if err1 == nil {
		sh1V.Clear()
	}
	if err2 == nil {
		sh2V.Clear()
	}
	return ax1, ax2, ok
}

func ungroupTextGroups(pg *ole.IDispatch) {
	for iter := 0; iter < 500; iter++ {
		shapesV, err := oleutil.GetProperty(pg, "Shapes")
		if err != nil {
			return
		}
		shapes := shapesV.ToIDispatch()
		if shapes == nil {
			shapesV.Clear()
			return
		}
		cnt := int(mustIntProp(shapes, "Count"))
		ungrouped := false
		for idx := cnt; idx >= 1; idx-- {
			shV, err := oleutil.GetProperty(shapes, "Item", idx)
			if err != nil {
				continue
			}
			sh := shV.ToIDispatch()
			if sh != nil && mustIntProp(sh, "Type") == visTypeGroup && shapeContainsText(sh) {
				_, _ = oleutil.CallMethod(sh, "Ungroup")
				ungrouped = true
				shV.Clear()
				break
			}
			shV.Clear()
		}
		shapesV.Clear()
		if !ungrouped {
			return
		}
	}
}

func shapeContainsText(sh *ole.IDispatch) bool {
	if strings.TrimSpace(mustStringProp(sh, "Text")) != "" {
		return true
	}
	subV, err := oleutil.GetProperty(sh, "Shapes")
	if err != nil {
		return false
	}
	defer subV.Clear()
	sub := subV.ToIDispatch()
	if sub == nil {
		return false
	}
	cnt := int(mustIntProp(sub, "Count"))
	for i := 1; i <= cnt; i++ {
		itemV, err := oleutil.GetProperty(sub, "Item", i)
		if err != nil {
			continue
		}
		item := itemV.ToIDispatch()
		has := item != nil && shapeContainsText(item)
		itemV.Clear()
		if has {
			return true
		}
	}
	return false
}

func readDocFontMap(doc *ole.IDispatch) map[string]int32 {
	out := make(map[string]int32)
	fontsV, err := oleutil.GetProperty(doc, "Fonts")
	if err != nil {
		return out
	}
	defer fontsV.Clear()
	fonts := fontsV.ToIDispatch()
	if fonts == nil {
		return out
	}
	cnt := int(mustIntProp(fonts, "Count"))
	for i := 1; i <= cnt; i++ {
		fV, err := oleutil.GetProperty(fonts, "Item", i)
		if err != nil {
			continue
		}
		if f := fV.ToIDispatch(); f != nil {
			name := strings.TrimSpace(mustStringProp(f, "Name"))
			id := int32(mustIntProp(f, "ID"))
			if name != "" {
				out[name] = id
			}
		}
		fV.Clear()
	}
	return out
}

func applyFonts(doc, pg *ole.IDispatch, wantLatin, wantAsian string, explicitLatin, explicitAsian bool, res *ConvertResult) {
	fontMap := readDocFontMap(doc)
	if len(fontMap) == 0 {
		return
	}

	var latinID, asianID int32
	var okLatin, okAsian bool
	var matchedLatin, matchedAsian string

	if wantLatin != "" {
		matchedLatin, latinID, okLatin = ResolveFontID(fontMap, wantLatin)
		if !okLatin && explicitLatin {
			res.Warnings = append(res.Warnings, fmt.Sprintf("requested Latin font %q not found in Visio document fonts", wantLatin))
		}
	}
	if wantAsian != "" {
		matchedAsian, asianID, okAsian = ResolveFontID(fontMap, wantAsian)
		if !okAsian && explicitAsian {
			res.Warnings = append(res.Warnings, fmt.Sprintf("requested Asian font %q not found in Visio document fonts", wantAsian))
		}
	}
	if !okLatin && !okAsian {
		return
	}

	shapesV, err := oleutil.GetProperty(pg, "Shapes")
	if err != nil {
		return
	}
	defer shapesV.Clear()
	if shapes := shapesV.ToIDispatch(); shapes != nil {
		lockFontsRecursive(shapes, latinID, okLatin, asianID, okAsian)
	}
	if okLatin {
		res.LockedFontLatin = matchedLatin
	}
	if okAsian {
		res.LockedFontAsian = matchedAsian
	}
}

func lockFontsRecursive(shapes *ole.IDispatch, latinID int32, setLatin bool, asianID int32, setAsian bool) {
	cnt := int(mustIntProp(shapes, "Count"))
	latinFormula := strconv.Itoa(int(latinID))
	asianFormula := strconv.Itoa(int(asianID))

	for i := 1; i <= cnt; i++ {
		shV, err := oleutil.GetProperty(shapes, "Item", i)
		if err != nil {
			continue
		}
		if sh := shV.ToIDispatch(); sh != nil {
			if rows := mustSectionRowCount(sh, visSectionCharacter); rows > 0 {
				fCol := cellColumnOrDefault(sh, "Char.Font", visCharacterFont)
				afCol := cellColumnOrDefault(sh, "Char.AsianFont", visCharacterAsianFont)
				for r := 0; r < rows; r++ {
					if setLatin {
						_ = setCellSRCFormulaForce(sh, visSectionCharacter, r, fCol, latinFormula)
					}
					if setAsian {
						_ = setCellSRCFormulaForce(sh, visSectionCharacter, r, afCol, asianFormula)
					}
				}
			}
			if subV, err := oleutil.GetProperty(sh, "Shapes"); err == nil {
				if sub := subV.ToIDispatch(); sub != nil && mustIntProp(sub, "Count") > 0 {
					lockFontsRecursive(sub, latinID, setLatin, asianID, setAsian)
				}
				subV.Clear()
			}
		}
		shV.Clear()
	}
}

func calibratePageTexts(pg *ole.IDispatch, svgAnchors []svgsafe.TextAnchor, ax1, ax2, vx0, vw float64, res *ConvertResult) {
	aScale, bOff, ok := ComputeCalibrationScale(ax1, ax2, vx0, vw)
	if !ok {
		res.Warnings = append(res.Warnings, "calibrate-text skipped: invalid Visio anchor bounds")
		return
	}

	shapesV, err := oleutil.GetProperty(pg, "Shapes")
	if err != nil {
		return
	}
	defer shapesV.Clear()
	shapes := shapesV.ToIDispatch()
	if shapes == nil {
		return
	}

	var visTextShapes []*ole.IDispatch
	var visTextStrings []string
	defer func() {
		for _, sh := range visTextShapes {
			sh.Release()
		}
	}()
	collectLeafTextShapes(shapes, &visTextShapes, &visTextStrings)

	matched, exact := MatchSVGTexts(visTextStrings, svgAnchors)
	if !exact {
		res.Warnings = append(res.Warnings, fmt.Sprintf("calibrate-text partial match: %d Visio text shape(s) vs %d SVG <text> element(s)", len(visTextStrings), len(svgAnchors)))
	}

	for vi, si := range matched {
		if si < 0 || si >= len(svgAnchors) {
			continue
		}
		anc := svgAnchors[si]
		if anc.Skip || !anc.HasX {
			continue
		}
		vsh := visTextShapes[vi]
		parentLeft, okParent := ancestorGroupLeft(vsh)
		if !okParent {
			continue
		}
		targetLocalX := (aScale*anc.X + bOff) - parentLeft
		locFormula, alignFormula := AnchorCells(anc.Anchor)

		_ = setCellFormulaForce(vsh, "LocPinX", locFormula)
		if pRows := mustSectionRowCount(vsh, visSectionParagraph); pRows > 0 {
			alignCol := cellColumnOrDefault(vsh, "Para.HorzAlign", visHorzAlignCol)
			for r := 0; r < pRows; r++ {
				_ = setCellSRCFormulaForce(vsh, visSectionParagraph, r, alignCol, alignFormula)
			}
		}
		if err := setCellFormulaForce(vsh, "PinX", fmt.Sprintf("%.5f in", targetLocalX)); err == nil {
			res.CalibratedTexts++
		}
	}
}

func collectLeafTextShapes(shapes *ole.IDispatch, outShapes *[]*ole.IDispatch, outTexts *[]string) {
	cnt := int(mustIntProp(shapes, "Count"))
	for i := 1; i <= cnt; i++ {
		shV, err := oleutil.GetProperty(shapes, "Item", i)
		if err != nil {
			continue
		}
		sh := shV.ToIDispatch()
		if sh != nil {
			hasSub := false
			if subV, err := oleutil.GetProperty(sh, "Shapes"); err == nil {
				if sub := subV.ToIDispatch(); sub != nil && mustIntProp(sub, "Count") > 0 {
					hasSub = true
					collectLeafTextShapes(sub, outShapes, outTexts)
				}
				subV.Clear()
			}
			if !hasSub {
				txt := strings.TrimSpace(mustStringProp(sh, "Text"))
				if txt != "" {
					sh.AddRef()
					*outShapes = append(*outShapes, sh)
					*outTexts = append(*outTexts, txt)
				}
			}
		}
		shV.Clear()
	}
}

func ancestorGroupLeft(sh *ole.IDispatch) (float64, bool) {
	var offsetX float64
	cur := sh
	cur.AddRef()
	for depth := 0; depth < 32; depth++ {
		parentV, err := oleutil.GetProperty(cur, "Parent")
		cur.Release()
		if err != nil {
			return 0, false
		}
		parent := parentV.ToIDispatch()
		if parent == nil {
			parentV.Clear()
			return 0, false
		}
		objType := mustIntProp(parent, "ObjectType")
		if objType == visObjTypePage {
			parentV.Clear()
			return offsetX, true
		}
		if objType != visObjTypeShape {
			parentV.Clear()
			return 0, false
		}
		if math.Abs(getCellResultIU(parent, "Angle")) > 1e-6 {
			parentV.Clear()
			return 0, false
		}
		offsetX += getCellResultIU(parent, "PinX") - getCellResultIU(parent, "LocPinX")
		parent.AddRef()
		cur = parent
		parentV.Clear()
	}
	cur.Release()
	return 0, false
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
	locPinX := getCellResultIU(sh, "LocPinX")
	align := int(math.Round(getCellResultIU(sh, "Para.HorzAlign")))
	nw, _, changed := FitTextBox(w, tw, pinX, locPinX, align, grow)
	if !changed {
		return
	}
	if err := setCellResultIU(sh, "Width", nw); err != nil {
		return
	}
	// Re-read LocPinX after Width changes because formulas like Width*0.5 or Width
	// update LocPinX automatically when Width is modified.
	newLocPinX := getCellResultIU(sh, "LocPinX")
	newPinX := AdjustPinXForWidth(w, nw, pinX, locPinX, newLocPinX, align)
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

func setCellFormulaForce(obj *ole.IDispatch, cellName, formula string) error {
	cV, err := oleutil.GetProperty(obj, "CellsU", cellName)
	if err != nil {
		return err
	}
	defer cV.Clear()
	c := cV.ToIDispatch()
	if c == nil {
		return fmt.Errorf("cell %s is nil", cellName)
	}
	_, err = oleutil.PutProperty(c, "FormulaForceU", formula)
	return err
}

func setCellSRCFormulaForce(obj *ole.IDispatch, section, row, col int, formula string) error {
	cV, err := oleutil.GetProperty(obj, "CellsSRC", section, row, col)
	if err != nil {
		return err
	}
	defer cV.Clear()
	c := cV.ToIDispatch()
	if c == nil {
		return fmt.Errorf("CellsSRC(%d,%d,%d) is nil", section, row, col)
	}
	_, err = oleutil.PutProperty(c, "FormulaForceU", formula)
	return err
}

func cellColumnOrDefault(sh *ole.IDispatch, cellName string, fallback int) int {
	cV, err := oleutil.GetProperty(sh, "CellsU", cellName)
	if err != nil {
		return fallback
	}
	defer cV.Clear()
	c := cV.ToIDispatch()
	if c == nil {
		return fallback
	}
	col := int(mustIntProp(c, "Column"))
	if col < 0 {
		return fallback
	}
	return col
}

func mustSectionRowCount(sh *ole.IDispatch, section int) int {
	v, err := oleutil.GetProperty(sh, "RowCount", section)
	if err != nil {
		return 0
	}
	defer v.Clear()
	return int(variantInt(v))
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
