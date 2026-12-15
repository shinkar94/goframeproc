//go:build amd64 || 386

package yuv

import (
	"fmt"
	"testing"

	"github.com/shinkar94/goframeproc/pkg/simd"
)

// Kernel- and dispatch-level overrun guards; the unexported SSE kernels
// only exist on x86. See nv12_overrun_test.go for the bug story and the
// sentinel rationale.

// overrunLens are kernel-level dst lengths: block-boundary sizes up to the
// 2560 px row width of the crashing geometry. The kernel reads n*4 bytes
// per source row (n/4 lanes of 16 bytes), the guard zone sits at [n,n+64).
var overrunLens = []int{4, 8, 16, 64, 256, 1024, 2560}

// yRowSSE stores one 4-byte lane per 4 px; the last store starts at
// dstY[n-4] and must not touch dstY[n:].
func TestYRowSSENoOverrun(t *testing.T) {
	if !simd.HaveSSE41() {
		t.Skip("no SSE4.1 on this machine")
	}
	for _, n := range overrunLens {
		srcRow := testBuf2(n * 4)
		for _, sentinel := range []byte{0x00, 0xFF} {
			label := fmt.Sprintf("yRowSSE n=%d sentinel %#02x", n, sentinel)
			backing := guardBacking(n, sentinel)
			yRowSSE(backing[:n], srcRow)
			checkGuard(t, backing[n:], sentinel, label)
			requireWritten(t, backing[:n], sentinel, label)
		}
	}
}

// uvRowSSE stores one 4-byte lane per 4 px of each source row; the last
// store starts at dstUV[n-4] and must not touch dstUV[n:] — this is the
// store that lands past the whole NV12 buffer on the final UV row.
func TestUVRowSSENoOverrun(t *testing.T) {
	if !simd.HaveSSE41() {
		t.Skip("no SSE4.1 on this machine")
	}
	for _, n := range overrunLens {
		srcRow0 := testBuf2(n * 4)
		srcRow1 := testBuf2(n * 4)
		for _, sentinel := range []byte{0x00, 0xFF} {
			label := fmt.Sprintf("uvRowSSE n=%d sentinel %#02x", n, sentinel)
			backing := guardBacking(n, sentinel)
			uvRowSSE(backing[:n], srcRow0, srcRow1)
			checkGuard(t, backing[n:], sentinel, label)
			requireWritten(t, backing[:n], sentinel, label)
		}
	}
}

// Dispatch-level with tails: rows exactly one row wide, guard right behind.
// 566 has a scalar Y tail (141*4+2) and an odd chroma lane; 568, 1920 and
// 2560 are block-aligned.
func TestDispatchNoOverrun(t *testing.T) {
	if !simd.HaveSSE41() {
		t.Skip("no SSE4.1 on this machine")
	}
	for _, w := range []int{566, 568, 1920, 2560} {
		srcY := testBuf2(w * 4)
		srcU0 := testBuf2(w * 4)
		srcU1 := testBuf2(w * 4)
		for _, sentinel := range []byte{0x00, 0xFF} {
			yLabel := fmt.Sprintf("dispatchY w=%d sentinel %#02x", w, sentinel)
			yBacking := guardBacking(w, sentinel)
			dispatchY(yBacking[:w], srcY, w)
			checkGuard(t, yBacking[w:], sentinel, yLabel)
			requireWritten(t, yBacking[:w], sentinel, yLabel)

			uvLabel := fmt.Sprintf("dispatchUV w=%d sentinel %#02x", w, sentinel)
			uvBacking := guardBacking(w, sentinel)
			dispatchUV(uvBacking[:w], srcU0, srcU1, w/2)
			checkGuard(t, uvBacking[w:], sentinel, uvLabel)
			requireWritten(t, uvBacking[:w], sentinel, uvLabel)
		}
	}
}
