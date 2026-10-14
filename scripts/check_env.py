"""check_env.py — 確認執行 using-visio 的環境：Python、comtypes、Visio 的 COM 註冊、能否啟動 Visio，以及 Office 能否插入 Visio 物件。

用法：python check_env.py [--quick]     （--quick 只查登錄檔，不實際啟動 Visio）
結果：每項印 OK／缺少；必要項目都 OK 時結束碼為 0，否則為 1。
"""
import sys

PROGIDS = [                     # (ProgID, 是否必要, 用途)
    ("Visio.InvisibleApp", True, "不顯示視窗開 Visio"),
    ("Visio.Application", True, "Visio 主程式"),
    ("Visio.Drawing.15", False, "Office 插入 vsdx 時的物件類型"),
    ("Visio.Drawing.11", False, "Office 插入 vsd 時的物件類型"),
    ("PowerPoint.Application", False, "插入目標"),
    ("Word.Application", False, "插入目標"),
]
ok_all = True


def report(name, ok, detail="", required=True):
    global ok_all
    if not ok and required: ok_all = False
    tag = "OK  " if ok else ("缺少" if required else "沒有")
    print(f"[{tag}] {name}" + (f"：{detail}" if detail else ""))


def main():
    if sys.platform != "win32":
        report("Windows", False, f"目前是 {sys.platform}，COM 只能在 Windows 上用"); sys.exit(1)
    report("Python", sys.version_info >= (3, 8), sys.version.split()[0])
    try:
        import comtypes, comtypes.client
        report("comtypes", True, comtypes.__version__)
    except ImportError:
        report("comtypes", False, "pip install comtypes"); comtypes = None

    import winreg
    for pid, req, use in PROGIDS:
        try:
            winreg.CloseKey(winreg.OpenKey(winreg.HKEY_CLASSES_ROOT, pid + r"\CLSID")); found = True
        except OSError:
            found = False
        report(pid, found, use, req)

    if comtypes and "--quick" not in sys.argv:
        vis = None
        try:
            vis = comtypes.client.CreateObject("Visio.InvisibleApp", dynamic=True)
            report("啟動 Visio", True, f"版本 {vis.Version}")
        except Exception as e:
            report("啟動 Visio", False, str(e))
        finally:
            if vis is not None:
                try: vis.Quit()
                except Exception: pass

    print("環境可用" if ok_all else "環境不完整，請先補上「缺少」的項目")
    sys.exit(0 if ok_all else 1)


if __name__ == "__main__":
    main()
