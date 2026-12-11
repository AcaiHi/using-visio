"""check_env.py — 確認執行 using-visio 的環境：Python、comtypes、Visio 的 COM 註冊、預設印表機風險、能否啟動 Visio，以及 Office 能否插入 Visio 物件。

用法：python check_env.py [--quick]     （--quick 只查登錄檔與印表機，不實際啟動 Visio）
結果：每項印 OK／警告／缺少；必要項目都 OK 時結束碼為 0，否則為 1。
"""
import csv
import ctypes
import io
import json
import re
import subprocess
import sys
import time

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
if hasattr(sys.stderr, "reconfigure"):
    sys.stderr.reconfigure(encoding="utf-8", errors="replace")

PROGIDS = [                     # (ProgID, 是否必要, 用途)
    ("Visio.InvisibleApp", True, "不顯示視窗開 Visio"),
    ("Visio.Application", True, "Visio 主程式"),
    ("Visio.Drawing.15", False, "Office 插入 vsdx 時的物件類型"),
    ("Visio.Drawing.11", False, "Office 插入 vsd 時的物件類型"),
    ("PowerPoint.Application", False, "插入目標"),
    ("Word.Application", False, "插入目標"),
]
ok_all = True


def report(name, ok, detail="", required=True, warn=False):
    global ok_all
    if not ok and required and not warn:
        ok_all = False
    if warn:
        tag = "警告"
    else:
        tag = "OK  " if ok else ("缺少" if required else "沒有")
    print(f"[{tag}] {name}" + (f"：{detail}" if detail else ""))


def _default_printer_name() -> str:
    """透過 Win32 GetDefaultPrinterW 取得 Windows 預設印表機名稱。"""
    if sys.platform != "win32":
        return ""
    try:
        winspool = ctypes.WinDLL("winspool.drv", use_last_error=True)
        size = ctypes.c_uint(0)
        winspool.GetDefaultPrinterW(None, ctypes.byref(size))
        if size.value <= 0:
            return ""
        buf = ctypes.create_unicode_buffer(size.value)
        if winspool.GetDefaultPrinterW(buf, ctypes.byref(size)):
            return buf.value
    except Exception:
        pass
    return ""


_RE_NET_PORT = re.compile(
    r"^(?:wsd-|ip_|tcp_|lpr|http://|https://|ipp://|\\\\|\d{1,3}(?:\.\d{1,3}){3})",
    re.IGNORECASE,
)


def _printer_risk_hint(name: str, port_name: str = "", work_offline: bool = False) -> str:
    """判斷預設印表機是否為離線／網路印表機，若是則回傳警示說明。"""
    if not name:
        return "尚未設定預設印表機；Visio 排版可能異常，建議設為 Microsoft Print to PDF"
    if work_offline:
        return (
            f"{name}（離線狀態；會造成 Visio 轉檔閃退或卡死，"
            "建議暫切為 Microsoft Print to PDF）"
        )
    low = name.lower()
    if name.startswith("\\\\") or "http://" in low or "https://" in low or "ipp://" in low:
        return (
            f"{name}（網路印表機；若離線會造成 Visio 轉檔閃退或卡死，"
            "建議暫切為 Microsoft Print to PDF）"
        )
    if port_name and _RE_NET_PORT.match(port_name.strip()):
        return (
            f"{name}（網路連接埠 {port_name}；若印表機離線會造成 Visio 轉檔閃退或卡死，"
            "建議暫切為 Microsoft Print to PDF）"
        )
    return ""


def _query_default_printer_meta():
    """在 Windows 嘗試查詢預設印表機的 PortName 與 WorkOffline（非致命，失敗回傳空值）。"""
    if sys.platform != "win32":
        return "", False
    try:
        out = subprocess.check_output(
            [
                "powershell",
                "-NoProfile",
                "-Command",
                (
                    "Get-CimInstance Win32_Printer -Filter 'Default=True' "
                    "| Select-Object -First 1 PortName, WorkOffline | ConvertTo-Json -Compress"
                ),
            ],
            text=True,
            encoding="utf-8",
            errors="replace",
            stderr=subprocess.DEVNULL,
            timeout=5,
        ).strip()
        if out:
            data = json.loads(out)
            return str(data.get("PortName") or ""), bool(data.get("WorkOffline"))
    except Exception:
        pass
    return "", False


def _visio_pids() -> set:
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
    if sys.platform != "win32":
        return
    deadline = time.monotonic() + grace_sec
    while time.monotonic() < deadline:
        if not (_visio_pids() - before_pids):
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


def main():
    if sys.platform != "win32":
        report("Windows", False, f"目前是 {sys.platform}，COM 只能在 Windows 上用")
        sys.exit(1)
    report("Python", sys.version_info >= (3, 8), sys.version.split()[0])
    try:
        import comtypes
        import comtypes.client
        report("comtypes", True, comtypes.__version__)
    except ImportError:
        report("comtypes", False, "pip install comtypes")
        comtypes = None

    import winreg
    for pid, req, use in PROGIDS:
        try:
            winreg.CloseKey(winreg.OpenKey(winreg.HKEY_CLASSES_ROOT, pid + r"\CLSID"))
            found = True
        except OSError:
            found = False
        report(pid, found, use, req)

    printer = _default_printer_name()
    port_name, work_offline = _query_default_printer_meta()
    risk = _printer_risk_hint(printer, port_name=port_name, work_offline=work_offline)
    if risk:
        report("預設印表機", False, risk, required=False, warn=True)
    else:
        report("預設印表機", True, printer, required=False)

    if comtypes and "--quick" not in sys.argv:
        before_pids = _visio_pids()
        vis = None
        try:
            vis = comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)
            vis.AlertResponse = 7
            report("啟動 Visio", True, f"版本 {vis.Version}")
        except Exception as e:
            report(
                "啟動 Visio",
                False,
                f"{e}（若處於非互動桌面 / Session 0，請改在互動式桌面終端執行）",
            )
        finally:
            if vis is not None:
                try:
                    vis.Quit()
                except Exception:
                    pass
            _cleanup_new_visio(before_pids)

    print("環境可用" if ok_all else "環境不完整，請先補上「缺少」的項目")
    sys.exit(0 if ok_all else 1)


if __name__ == "__main__":
    main()
