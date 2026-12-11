"""svg_to_vsd.py — 把 SVG（或既有 vsd 的某一頁）做成「無邊界」的 vsd，給 Office 用「插入 → 物件 → 由檔案建立」。

用法：python svg_to_vsd.py <圖.svg|圖.vsd|圖.vsdx> [out.vsd|out.vsdx] [--page 1] [--group]
  輸出    省略時：svg 存成同名 .vsd；vsd 存成「原名-tight.vsd」。給 .vsdx 就存新格式
  --page  輸入是 vsd 時取第幾頁（預設 1）
  --group 輸入是 svg 時保留匯入後的整個群組（預設拆開一層，每個圖形可單獨移動）

無邊界的做法：先在暫存複本自動改寫 Visio 不相容的 SVG 寫法（auto-start-reverse、百分比寬高），
再只留一頁、拿掉背景頁、純文字圖形的文字框縮到剛好包住字、頁面邊界設 0、頁面縮到剛好包住圖形（含線寬）。
插進 Office 後的大小，等於在 Visio 全選複製再貼上。輸入檔不會被修改。
依賴：Windows、Visio、comtypes。
"""
import csv
import io
import os
import re
import subprocess
import sys
import tempfile
import time
import uuid
from pathlib import Path

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
if hasattr(sys.stderr, "reconfigure"):
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

MARGINS = ("PageLeftMargin", "PageRightMargin", "PageTopMargin", "PageBottomMargin")
TEXT_SLACK = 1.03       # 文字框寬度 = 字寬 × 這個倍數；剛好等於字寬時算繪會折行

_RE_MARKER_REV = re.compile(
    r"<marker\b([^>]*?)orient\s*=\s*[\"']auto-start-reverse[\"']([^>]*)>(.*?)</marker>",
    re.DOTALL,
)
_RE_ATTR_ID = re.compile(r"\bid\s*=\s*[\"']([^\"']+)[\"']")
_RE_ATTR_REFX = re.compile(r"\brefX\s*=\s*[\"']([^\"']+)[\"']")
_RE_ATTR_REFY = re.compile(r"\brefY\s*=\s*[\"']([^\"']+)[\"']")
_RE_SVG_ROOT = re.compile(r"<svg\b[^>]*>", re.DOTALL)
_RE_SIZE_PCT = re.compile(r"\s(width|height)\s*=\s*[\"'][^\"']*%[\"']")
_RE_VIEWBOX = re.compile(
    r"\bviewBox\s*=\s*[\"']\s*[-\d.]+[\s,]+[-\d.]+[\s,]+([\d.]+)[\s,]+([\d.]+)\s*[\"']"
)
_RE_FOREIGN_OBJECT = re.compile(r"<foreignObject\b", re.IGNORECASE)


def visio_safe_svg(svg: str):
    """改寫 Visio 匯入不支援的 SVG 寫法，回傳 (fixed_svg, changed, warnings)。

    - marker 的 orient="auto-start-reverse" 會讓 Visio 匯入直接取消：
      改成 orient="auto"，另複製一份旋轉 180° 的 id__rev marker 給 marker-start 使用。
    - 根節點 width/height 為百分比（如 100%）時 Visio 會把頁面放大成數十吋：
      改用 viewBox 的寬高（px）。
    - 偵測 <foreignObject> 並回傳警告（Visio SVG 匯入不支援 HTML foreignObject）。
    """
    changed = False
    warnings = []
    rev_ids = []

    def _replace_marker(match: re.Match) -> str:
        nonlocal changed
        attrs = match.group(1) + 'orient="auto"' + match.group(2)
        inner = match.group(3)
        id_match = _RE_ATTR_ID.search(attrs)
        if not id_match:
            changed = True
            return f"<marker{attrs}>{inner}</marker>"
        marker_id = id_match.group(1)
        rx_m = _RE_ATTR_REFX.search(attrs)
        ry_m = _RE_ATTR_REFY.search(attrs)
        rx = rx_m.group(1) if rx_m else "0"
        ry = ry_m.group(1) if ry_m else "0"
        changed = True
        rev_ids.append(marker_id)
        rev_attrs = _RE_ATTR_ID.sub(f'id="{marker_id}__rev"', attrs, count=1)
        return (
            f"<marker{attrs}>{inner}</marker>"
            f'<marker{rev_attrs}><g transform="rotate(180 {rx} {ry})">{inner}</g></marker>'
        )

    svg = _RE_MARKER_REV.sub(_replace_marker, svg)

    for marker_id in rev_ids:
        escaped = re.escape(marker_id)
        re_start = re.compile(
            rf"(marker-start\s*[:=]\s*[\"']?\s*url\(\s*[\"']?#){escaped}([\"']?\s*\))"
        )
        svg = re_start.sub(rf"\g<1>{marker_id}__rev\g<2>", svg)

    root_match = _RE_SVG_ROOT.search(svg)
    if root_match:
        root = root_match.group(0)
        if _RE_SIZE_PCT.search(root):
            vb = _RE_VIEWBOX.search(root)
            if vb:
                new_root = _RE_SIZE_PCT.sub("", root)
                new_root = new_root.replace(
                    "<svg", f'<svg width="{vb.group(1)}px" height="{vb.group(2)}px"', 1
                )
                svg = svg.replace(root, new_root, 1)
                changed = True
            else:
                warnings.append("SVG 根節點含百分比寬高但缺少 viewBox，匯入 Visio 後頁面尺寸可能異常。")

    if _RE_FOREIGN_OBJECT.search(svg):
        warnings.append("偵測到 <foreignObject> 元素，Visio 匯入可能遺失其中文字，建議改用標準 <text>。")

    return svg, changed, warnings


def _visio_pids() -> set:
    """取得目前所有執行中 VISIO.EXE 的 PID 集合（僅 Windows）。"""
    if sys.platform != "win32":
        return set()
    try:
        out = subprocess.check_output(
            ["tasklist", "/FI", "IMAGENAME eq VISIO.EXE", "/FO", "CSV", "/NH"],
            text=True,
            encoding="utf-8",
            errors="replace",
            stderr=subprocess.DEVNULL,
        )
    except Exception:
        return set()
    pids = set()
    for row in csv.reader(io.StringIO(out)):
        if len(row) >= 2 and row[0].lower() == "visio.exe":
            try:
                pids.add(int(row[1]))
            except ValueError:
                pass
    return pids


def _cleanup_new_visio(before_pids: set, grace_sec: float = 1.5) -> None:
    """僅結束本次執行期間新啟動且 Quit() 後仍殘留的 VISIO.EXE，不影響使用者既有視窗。"""
    if sys.platform != "win32":
        return
    deadline = time.monotonic() + grace_sec
    while time.monotonic() < deadline:
        leaked = _visio_pids() - before_pids
        if not leaked:
            return
        time.sleep(0.2)
    for pid in sorted(_visio_pids() - before_pids):
        try:
            subprocess.run(
                ["taskkill", "/F", "/PID", str(pid)],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                check=False,
            )
        except Exception:
            pass


def text_width(sh):
    """不折行時文字需要的寬度（吋），用唯一名稱的暫時 User 列算 TEXTWIDTH，避免撞名。"""
    uname = f"tw_tmp_{uuid.uuid4().hex[:8]}"
    row = sh.AddNamedRow(242, uname, 0)                          # visSectionUser
    try:
        sh.CellsU(f"User.{uname}").FormulaU = "TEXTWIDTH(TheText)"
        return sh.CellsU(f"User.{uname}").ResultIU
    finally:
        sh.DeleteRow(242, row)


def fit_text(sh, grow):
    """純文字圖形（無框線、無填色）的文字框縮放到剛好包住字，依水平對齊固定左、中或右邊。

    插入 Office 時的範圍算的是文字框，不是看得到的字；SVG 匯入的文字框又剛好等於字寬會折行。
    grow=False 時（輸入是 vsd），字寬大於文字框的（本來就折行的段落）不動；
    SVG 的文字一定是單行，所以 grow=True 一律調整。
    """
    if sh.Shapes.Count:
        for sub in sh.Shapes:
            fit_text(sub, grow)
        return
    try:
        if not sh.Text.strip() or sh.CellsU("Angle").ResultIU:
            return
        if sh.CellsU("LinePattern").ResultIU or sh.CellsU("FillPattern").ResultIU:
            return
        w, tw = sh.CellsU("Width").ResultIU, text_width(sh)
        if tw <= 0 or (not grow and tw > w * 1.001):
            return
        left = sh.CellsU("PinX").ResultIU - sh.CellsU("LocPinX").ResultIU
        align = int(sh.CellsU("Para.HorzAlign").ResultIU)       # 0 左、1 中、2 右
        nw = tw * TEXT_SLACK
        sh.CellsU("Width").ResultIU = nw
        shift = {0: 0, 2: w - nw}.get(align, (w - nw) / 2)
        sh.CellsU("PinX").ResultIU = left + shift + sh.CellsU("LocPinX").ResultIU
    except Exception:
        pass                                                     # 受保護或特殊圖形就不動


def from_svg(vis, src: Path, keep_group: bool):
    """將 SVG 經 visio_safe_svg 預處理後匯入新建文件，回傳 (doc, pg, tmp_path)。"""
    raw = src.read_text(encoding="utf-8")
    fixed, changed, warnings = visio_safe_svg(raw)
    for w in warnings:
        print(f"[警告] {w}", file=sys.stderr)

    import_path = src
    tmp_path = None
    if changed:
        fd, tmp_name = tempfile.mkstemp(prefix="visio-safe-", suffix=".svg")
        os.close(fd)
        tmp_path = Path(tmp_name)
        tmp_path.write_text(fixed, encoding="utf-8")
        import_path = tmp_path

    doc = vis.Documents.Add("")
    pg = doc.Pages.Item(1)
    try:
        g = pg.Import(str(import_path))                          # 匯入成一個群組
    except Exception as e:
        raise RuntimeError(
            f"Visio 匯入 SVG 失敗（{e}）。請確認檔案為有效 UTF-8 SVG，且預設印表機未指向離線網路印表機。"
        ) from e
    if not keep_group and g.Shapes.Count:
        g.Ungroup()
    return doc, pg, tmp_path


def from_vsd(vis, src: Path, page: int):
    doc = vis.Documents.OpenEx(str(src), 1)                      # visOpenCopy：改的是副本
    try:
        fg = [p for p in doc.Pages if not p.Background]
        if not 1 <= page <= len(fg):
            raise ValueError(f"沒有第 {page} 頁；前景頁共 {len(fg)} 頁")
        keep = fg[page - 1]
        # 先解除所有頁面的背景頁參照，並先刪其他前景頁再刪背景頁，避免 Visio 拒絕刪除仍被參照的背景頁
        for p in list(doc.Pages):
            try:
                p.BackPage = ""
            except Exception:
                pass
        to_delete = [p for p in list(doc.Pages) if p.Name != keep.Name and not p.Background] + [
            p for p in list(doc.Pages) if p.Name != keep.Name and p.Background
        ]
        for p in to_delete:
            p.Delete(0)
        return doc, keep
    except Exception:
        try:
            doc.Saved = True
            doc.Close()
        except Exception:
            pass
        raise


def main():
    a = sys.argv[1:]
    pos = [x for i, x in enumerate(a) if not x.startswith("--") and (i == 0 or a[i - 1] != "--page")]
    if len(pos) not in (1, 2):
        sys.exit(__doc__)
    src = Path(pos[0]).resolve()
    if not src.exists():
        sys.exit(f"找不到檔案：{src}")
    kind = src.suffix.lower()
    if kind not in (".svg", ".vsd", ".vsdx"):
        sys.exit("輸入要是 .svg、.vsd 或 .vsdx")
    if len(pos) == 2:
        out = Path(pos[1]).resolve()
    else:
        out = src.with_suffix(".vsd") if kind == ".svg" else src.with_name(f"{src.stem}-tight.vsd")
    if out.suffix.lower() not in (".vsd", ".vsdx"):
        sys.exit("輸出副檔名要是 .vsd 或 .vsdx")
    if out == src:
        sys.exit("輸出不能覆蓋輸入檔")
    page = int(a[a.index("--page") + 1]) if "--page" in a else 1
    try:
        import comtypes.client
    except ImportError:
        sys.exit("需要 comtypes：pip install comtypes")

    before_pids = _visio_pids()
    vis = None
    doc = None
    tmp_path = None
    try:
        vis = comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)
        vis.AlertResponse = 7
        if kind == ".svg":
            doc, pg, tmp_path = from_svg(vis, src, "--group" in a)
        else:
            doc, pg = from_vsd(vis, src, page)
        for sh in pg.Shapes:
            fit_text(sh, kind == ".svg")
        ps = pg.PageSheet
        for c in MARGINS:
            ps.CellsU(c).FormulaU = "0 in"
        pg.ResizeToFitContents()
        doc.SaveAsEx(str(out), 0)
        print(
            f"圖形={pg.Shapes.Count} 頁面={ps.CellsU('PageWidth').ResultIU:.2f}×"
            f"{ps.CellsU('PageHeight').ResultIU:.2f} 吋"
        )
    except (ValueError, RuntimeError) as e:
        sys.exit(str(e))
    finally:
        if doc is not None:
            try:
                doc.Saved = True
                doc.Close()
            except Exception:
                pass
        if vis is not None:
            try:
                vis.Quit()
            except Exception:
                pass
        if tmp_path is not None:
            try:
                tmp_path.unlink(missing_ok=True)
            except Exception:
                pass
        _cleanup_new_visio(before_pids)
    print(f"→ {out}")


if __name__ == "__main__":
    main()
