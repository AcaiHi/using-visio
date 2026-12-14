package doctor

import (
	"runtime"
	"strings"
	"testing"
)

func TestPrinterRiskHint(t *testing.T) {
	cases := []struct {
		name        string
		printer     string
		port        string
		workOffline bool
		isNetwork   bool
		wantSubstr  string
	}{
		{
			name:       "empty printer name",
			printer:    "",
			wantSubstr: "no default printer",
		},
		{
			name:        "offline local printer",
			printer:     "Office Printer",
			port:        "USB001",
			workOffline: true,
			wantSubstr:  "offline",
		},
		{
			name:       "network flag set",
			printer:    "Shared Printer",
			isNetwork:  true,
			wantSubstr: "network printer",
		},
		{
			name:       "UNC printer path",
			printer:    `\\print-srv\HP-M607`,
			wantSubstr: "Microsoft Print to PDF",
		},
		{
			name:       "IPP URL printer",
			printer:    "ipp://192.0.2.5/printers/laser",
			wantSubstr: "network printer",
		},
		{
			name:       "WSD network port",
			printer:    "HP LaserJet M607",
			port:       "WSD-72e761a9-3ede-492b-aacc-2ea1610752c4",
			wantSubstr: "network port",
		},
		{
			name:       "IPv4 port",
			printer:    "Lab Laser",
			port:       "198.51.100.50",
			wantSubstr: "network port",
		},
		{
			name:       "IP_ prefix port",
			printer:    "Lab Laser",
			port:       "IP_198.51.100.50",
			wantSubstr: "network port",
		},
		{
			name:       "safe local PDF printer",
			printer:    "Microsoft Print to PDF",
			port:       "PORTPROMPT:",
			wantSubstr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := PrinterRiskHint(tc.printer, tc.port, tc.workOffline, tc.isNetwork)
			if tc.wantSubstr == "" {
				if got != "" {
					t.Fatalf("expected no hint, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.wantSubstr) {
				t.Fatalf("expected hint containing %q, got %q", tc.wantSubstr, got)
			}
		})
	}
}

func TestReportFormatText(t *testing.T) {
	rep := Report{
		OS:      "windows",
		Arch:    "amd64",
		Ready:   false,
		Summary: "Environment incomplete.",
		Checks: []CheckItem{
			{Name: "Platform", Status: StatusOK, Required: true, Detail: "windows/amd64"},
			{Name: "Default Printer", Status: StatusWarn, Detail: "WSD port"},
			{Name: "Visio.InvisibleApp", Status: StatusMissing, Required: true, Detail: "not registered"},
			{Name: "Word.Application", Status: StatusInfo},
		},
	}

	out := rep.FormatText()
	for _, expected := range []string{
		"[OK  ] Platform: windows/amd64",
		"[WARN] Default Printer: WSD port",
		"[MISS] Visio.InvisibleApp: not registered",
		"[INFO] Word.Application\n",
		"Environment incomplete.\n",
	} {
		if !strings.Contains(out, expected) {
			t.Fatalf("FormatText missing %q in:\n%s", expected, out)
		}
	}
}

func TestRunQuickCrossPlatform(t *testing.T) {
	rep := Run(Options{Quick: true})
	if rep.OS != runtime.GOOS || rep.Arch != runtime.GOARCH {
		t.Fatalf("unexpected OS/Arch: %s/%s", rep.OS, rep.Arch)
	}
	if !rep.Quick {
		t.Fatalf("expected Quick=true")
	}
	if len(rep.Checks) == 0 || rep.Summary == "" {
		t.Fatalf("expected non-empty checks and summary: %+v", rep)
	}
	if runtime.GOOS != "windows" {
		if rep.Ready {
			t.Fatalf("non-Windows doctor should report Ready=false")
		}
		if !strings.Contains(rep.Summary, "sanitize-svg") {
			t.Fatalf("non-Windows summary should mention sanitize-svg: %q", rep.Summary)
		}
	}
}
