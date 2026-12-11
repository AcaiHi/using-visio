//go:build windows

package visio

import (
	"math"
	"strings"
	"testing"

	"github.com/go-ole/go-ole"
)

func TestUniqueUserRowName(t *testing.T) {
	a := uniqueUserRowName()
	b := uniqueUserRowName()
	if !strings.HasPrefix(a, "tw_tmp_") || !strings.HasPrefix(b, "tw_tmp_") {
		t.Fatalf("unexpected row names: %q, %q", a, b)
	}
	if a == b {
		t.Fatalf("expected unique names, got identical %q", a)
	}
}

func TestDiffPIDs(t *testing.T) {
	before := map[uint32]struct{}{100: {}, 200: {}}
	after := map[uint32]struct{}{100: {}, 200: {}, 350: {}, 450: {}}
	leaked := diffPIDs(after, before)
	if len(leaked) != 2 {
		t.Fatalf("expected 2 leaked PIDs, got %v", leaked)
	}
	none := diffPIDs(before, before)
	if len(none) != 0 {
		t.Fatalf("expected 0 leaked PIDs, got %v", none)
	}
}

func TestVariantNumericHelpers(t *testing.T) {
	if variantInt(nil) != 0 || variantFloat(nil) != 0 {
		t.Fatalf("nil variant should return 0")
	}

	vI4 := &ole.VARIANT{VT: ole.VT_I4, Val: 42}
	if got := variantInt(vI4); got != 42 {
		t.Fatalf("variantInt(VT_I4) = %d, want 42", got)
	}
	if got := variantFloat(vI4); got != 42.0 {
		t.Fatalf("variantFloat(VT_I4) = %v, want 42.0", got)
	}

	f64 := 3.46
	vR8 := &ole.VARIANT{VT: ole.VT_R8, Val: int64(math.Float64bits(f64))}
	if got := variantFloat(vR8); math.Abs(got-f64) > 1e-9 {
		t.Fatalf("variantFloat(VT_R8) = %v, want %v", got, f64)
	}
	if got := variantInt(vR8); got != 3 {
		t.Fatalf("variantInt(VT_R8) = %d, want 3", got)
	}

	f32 := float32(2.5)
	vR4 := &ole.VARIANT{VT: ole.VT_R4, Val: int64(math.Float32bits(f32))}
	if got := variantFloat(vR4); math.Abs(got-2.5) > 1e-6 {
		t.Fatalf("variantFloat(VT_R4) = %v, want 2.5", got)
	}

	vI2 := &ole.VARIANT{VT: ole.VT_I2, Val: int64(uint16(0xffff))} // -1
	if got := variantInt(vI2); got != -1 {
		t.Fatalf("variantInt(VT_I2 -1) = %d, want -1", got)
	}
}

func TestListVisioPIDsDoesNotCrash(t *testing.T) {
	pids := listVisioPIDs()
	if pids == nil {
		t.Fatal("expected non-nil map")
	}
}
