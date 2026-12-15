package yuv

import (
	"bytes"
	"fmt"
	"testing"
)

// Overrun regression: the x86 kernels stored each lane with MOVD Xn,(mem),
// which Go asm encodes as a 64-bit MOVQ (66 0F D6) — the last store wrote
// 4 bytes past len(dst). Inside a frame the next store overwrote the smear
// (output stayed byte-exact), but the last UV row of an Into writes past
// the NV12 buffer end, killing the process at 2560x1440 (plan.Size() =
// 5529600 B = exactly 675 Go heap pages of 8192 B, so the span ends on a
// page boundary and the spill reaches the next page). What spills past
// the lane differs per kernel: uvRowSSE's uvShuf zeroes bytes 4..15, so
// its overrun bytes are 0x00, while yRowSSE spills packed Y bytes in
// [16..235]. Legit Y/U/V
// output stays in [16..240], so neither sentinel value occurs in-band —
// and BOTH sentinels are required, because a 0x00 guard alone would miss
// the zero-spilling UV kernel. This file: shared helpers + the plan-level
// guard; kernel- and dispatch-level guards in nv12_overrun_x86_test.go.

// guardBacking returns a size+64 backing buffer whose guard zone behind
// the dst slice [0,size) is filled with sentinel.
func guardBacking(size int, sentinel byte) []byte {
	backing := make([]byte, size+64)
	for i := size; i < len(backing); i++ {
		backing[i] = sentinel
	}
	return backing
}

// checkGuard fails if the guard zone behind dst contains anything but
// sentinel, reporting the first clobbered offset relative to len(dst).
func checkGuard(t *testing.T, guard []byte, sentinel byte, label string) {
	t.Helper()
	first, n := -1, 0
	for i, b := range guard {
		if b != sentinel {
			n++
			if first < 0 {
				first = i
			}
		}
	}
	if n > 0 {
		t.Fatalf("%s: %d guard byte(s) past len(dst) clobbered, first at +%d: got %#02x, want %#02x",
			label, n, first, guard[first], sentinel)
	}
}

// requireWritten fails if the whole dst is still sentinel — the guard must
// not pass by the kernel doing nothing.
func requireWritten(t *testing.T, dst []byte, sentinel byte, label string) {
	t.Helper()
	if allSentinel(dst, sentinel) {
		t.Fatalf("%s: dst still all sentinel %#02x — nothing written", label, sentinel)
	}
}

func allSentinel(b []byte, s byte) bool {
	for _, v := range b {
		if v != s {
			return false
		}
	}
	return true
}

// Plan-level: Into must write exactly plan.Size() bytes and stay
// byte-identical to the scalar reference. Widths cover SIMD-block-aligned
// rows (568, 1920, 2560) and odd-tail rows (566: 141*4+2 px Y tail, odd
// chroma lane); 2560x1440 is the production geometry that crashed.
func TestPlanWritesNothingPastSize(t *testing.T) {
	geoms := []struct{ w, h int }{
		{2560, 1440}, {1920, 1080}, {568, 320}, {566, 320},
	}
	for _, g := range geoms {
		plan := NewNV12(g.w, g.h, 4*g.w)
		if plan == nil {
			t.Fatalf("NewNV12(%d,%d) rejected", g.w, g.h)
		}
		src := testBuf2(g.h * 4 * g.w)
		want := make([]byte, plan.Size())
		ScalarBGRAtoNV12(want, src, g.w, g.h, 4*g.w)
		for _, sentinel := range []byte{0x00, 0xFF} {
			label := fmt.Sprintf("Into %dx%d sentinel %#02x", g.w, g.h, sentinel)
			backing := guardBacking(plan.Size(), sentinel)
			plan.Into(backing[:plan.Size()], src)
			checkGuard(t, backing[plan.Size():], sentinel, label)
			if !bytes.Equal(backing[:plan.Size()], want) {
				t.Fatalf("%s: output differs from scalar reference", label)
			}
		}
	}
}
