"""svg_to_vsd.py — 把 SVG（或既有 vsd 的某一頁）做成「無邊界」的 vsd，給 Office 用「插入 → 物件 → 由檔案建立」。

用法：python svg_to_vsd.py <圖.svg|圖.vsd|圖.vsdx> [out.vsd|out.vsdx] [--page 1] [--group]
  輸出    省略時：svg 存成同名 .vsd；vsd 存成「原名-tight.vsd」。給 .vsdx 就存新格式
  --page  輸入是 vsd 時取第幾頁（預設 1）
  --group 輸入是 svg 時保留匯入後的整個群組（預設拆開一層，每個圖形可單獨移動）

無邊界的做法：只留一頁、拿掉背景頁、純文字圖形的文字框縮到剛好包住字、
頁面邊界設 0、頁面縮到剛好包住圖形（含線寬）。
插進 Office 後的大小，等於在 Visio 全選複製再貼上。輸入檔不會被修改。
依賴：Windows、Visio、comtypes。
"""
import sys
from pathlib import Path

MARGINS = ("PageLeftMargin", "PageRightMargin", "PageTopMargin", "PageBottomMargin")
TEXT_SLACK = 1.03       # 文字框寬度 = 字寬 × 這個倍數；剛好等於字寬時算繪會折行


def text_width(sh):
    """不折行時文字需要的寬度（吋），用暫時的 User 列算 TEXTWIDTH。"""
    row = sh.AddNamedRow(242, "tw_tmp", 0)                       # visSectionUser
    try:
        sh.CellsU("User.tw_tmp").FormulaU = "TEXTWIDTH(TheText)"
        return sh.CellsU("User.tw_tmp").ResultIU
    finally:
        sh.DeleteRow(242, row)


def fit_text(sh, grow):
    """純文字圖形（無框線、無填色）的文字框縮放到剛好包住字，依水平對齊固定左、中或右邊。

    插入 Office 時的範圍算的是文字框，不是看得到的字；SVG 匯入的文字框又剛好等於字寬會折行。
    grow=False 時（輸入是 vsd），字寬大於文字框的（本來就折行的段落）不動；
    SVG 的文字一定是單行，所以 grow=True 一律調整。
    """
    if sh.Shapes.Count:
        for sub in sh.Shapes: fit_text(sub, grow)
        return
    try:
        if not sh.Text.strip() or sh.CellsU("Angle").ResultIU: return
        if sh.CellsU("LinePattern").ResultIU or sh.CellsU("FillPattern").ResultIU: return
        w, tw = sh.CellsU("Width").ResultIU, text_width(sh)
        if tw <= 0 or (not grow and tw > w * 1.001): return
        left = sh.CellsU("PinX").ResultIU - sh.CellsU("LocPinX").ResultIU
        align = int(sh.CellsU("Para.HorzAlign").ResultIU)       # 0 左、1 中、2 右
        nw = tw * TEXT_SLACK
        sh.CellsU("Width").ResultIU = nw
        shift = {0: 0, 2: w - nw}.get(align, (w - nw) / 2)
        sh.CellsU("PinX").ResultIU = left + shift + sh.CellsU("LocPinX").ResultIU
    except Exception:
        pass                                                     # 受保護或特殊圖形就不動


def from_svg(vis, src, keep_group):
    doc = vis.Documents.Add("")
    pg = doc.Pages.Item(1)
    g = pg.Import(str(src))                                      # 匯入成一個群組
    if not keep_group and g.Shapes.Count: g.Ungroup()
    return doc, pg


def from_vsd(vis, src, page):
    doc = vis.Documents.OpenEx(str(src), 1)                      # visOpenCopy：改的是副本
    fg = [p for p in doc.Pages if not p.Background]
    if not 1 <= page <= len(fg): raise SystemExit(f"沒有第 {page} 頁；前景頁共 {len(fg)} 頁")
    keep = fg[page - 1]
    keep.BackPage = ""                                           # 背景頁的圖形會撐大插入範圍
    for i in range(doc.Pages.Count, 0, -1):
        p = doc.Pages.Item(i)
        if p.Name != keep.Name: p.Delete(0)
    return doc, keep


def main():
    a = sys.argv[1:]
    pos = [x for i, x in enumerate(a) if not x.startswith("--") and (i == 0 or a[i - 1] != "--page")]
    if len(pos) not in (1, 2): sys.exit(__doc__)
    src = Path(pos[0]).resolve()
    if not src.exists(): sys.exit(f"找不到檔案：{src}")
    kind = src.suffix.lower()
    if kind not in (".svg", ".vsd", ".vsdx"): sys.exit("輸入要是 .svg、.vsd 或 .vsdx")
    if len(pos) == 2: out = Path(pos[1]).resolve()
    else: out = src.with_suffix(".vsd") if kind == ".svg" else src.with_name(f"{src.stem}-tight.vsd")
    if out.suffix.lower() not in (".vsd", ".vsdx"): sys.exit("輸出副檔名要是 .vsd 或 .vsdx")
    if out == src: sys.exit("輸出不能覆蓋輸入檔")
    page = int(a[a.index("--page") + 1]) if "--page" in a else 1
    try:
        import comtypes.client
    except ImportError:
        sys.exit("需要 comtypes：pip install comtypes")
    vis = comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)
    vis.AlertResponse = 7
    try:
        doc, pg = from_svg(vis, src, "--group" in a) if kind == ".svg" else from_vsd(vis, src, page)
        for sh in pg.Shapes: fit_text(sh, kind == ".svg")
        ps = pg.PageSheet
        for c in MARGINS: ps.CellsU(c).FormulaU = "0 in"
        pg.ResizeToFitContents()
        doc.SaveAsEx(str(out), 0)
        print(f"圖形={pg.Shapes.Count} 頁面={ps.CellsU('PageWidth').ResultIU:.2f}×{ps.CellsU('PageHeight').ResultIU:.2f} 吋")
        doc.Saved = True; doc.Close()
    finally:
        vis.Quit()
    print(f"→ {out}")


if __name__ == "__main__":
    main()
