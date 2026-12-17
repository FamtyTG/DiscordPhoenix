package patcher

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const phoenixAccessExperiment = "2026-11-phoenix-app-access"

// x64: mov al, 1; ret
var x64ReturnTrue = []byte{0xb0, 0x01, 0xc3}

// PatchPhoenixHost patches the Windows x64 Phoenix executable in place to unlock the account access gate.
func PatchPhoenixHost(data []byte) (int, error) {
	img, err := ReadPE64(data)
	if err != nil {
		return 0, err
	}
	if img.Machine != peMachineAMD64 {
		return 0, fmt.Errorf("Phoenix host PE architecture 0x%x does not match x86_64", img.Machine)
	}

	code, err := img.Section(".text", true)
	if err != nil {
		return 0, err
	}
	rodata, err := img.Section(".rdata", false)
	if err != nil {
		return 0, err
	}

	needle := []byte(phoenixAccessExperiment)
	stringAddrs := make(map[uint64]struct{})
	for _, off := range ByteSequenceOffsets(rodata.Bytes, needle) {
		stringAddrs[rodata.Address+uint64(off)] = struct{}{}
	}
	if len(stringAddrs) == 0 {
		return 0, fmt.Errorf("missing Phoenix host experiment %s", phoenixAccessExperiment)
	}

	const width = 8
	slots := make(map[uint64]struct{})
	expectedLen := uint64(len(needle))
	for _, seg := range img.DataSegments() {
		alignment := int((width - (seg.Address % width)) % width)
		for off := alignment; off <= len(seg.Bytes)-2*width; off += width {
			strLen := binary.LittleEndian.Uint64(seg.Bytes[off+width : off+2*width])
			if strLen != expectedLen {
				continue
			}
			ptr := binary.LittleEndian.Uint64(seg.Bytes[off : off+width])
			if _, ok := stringAddrs[ptr]; ok {
				slots[seg.Address+uint64(off)] = struct{}{}
			}
		}
	}
	if len(slots) == 0 {
		return 0, fmt.Errorf("missing Phoenix host table for experiment %s", phoenixAccessExperiment)
	}

	refs := FindX64References(code, slots)
	hasEvaluator := false
	var evaluator uint64
	for _, ref := range refs {
		fnRange, err := img.FindFunctionX64(code, ref, uint64(len(x64ReturnTrue)))
		if err != nil {
			if errors.Is(err, errNoFunctionBoundary) {
				// Skip non-.pdata leaf thunks (e.g. vtable/closure wrappers introduced in 2.0.101024+).
				continue
			}
			return 0, err
		}
		fnOffset := fnRange.Start - code.Address
		if hasEvaluator && evaluator != fnOffset {
			return 0, fmt.Errorf("multiple Phoenix host functions reference %s", phoenixAccessExperiment)
		}
		evaluator = fnOffset
		hasEvaluator = true
	}

	// Fallback for newer Phoenix builds (2.0.101024+ inlined string slices, and 2.0.101686+
	// Experiment structs with leading header fields before the (ptr, len) name slice).
	// Identify the unique .pdata function referencing the experiment string or enclosing descriptor
	// whose direct caller checks Option<bool> == Some(true) via `cmp al, 1; sete al` (3c 01 0f 94 c0).
	if !hasEvaluator {
		fallbackTargets := make(map[uint64]struct{}, len(stringAddrs)+len(slots)*4)
		for addr := range stringAddrs {
			fallbackTargets[addr] = struct{}{}
		}
		for slot := range slots {
			for _, delta := range []uint64{8, 16, 24, 32} {
				if slot >= delta {
					fallbackTargets[slot-delta] = struct{}{}
				}
			}
		}

		seen := make(map[uint64]struct{})
		for _, ref := range FindX64References(code, fallbackTargets) {
			fnRange, err := img.FindFunctionX64(code, ref, uint64(len(x64ReturnTrue)))
			if err != nil {
				continue
			}
			if _, dup := seen[fnRange.Start]; dup {
				continue
			}
			seen[fnRange.Start] = struct{}{}
			if hasSomeTrueCallerX64(code, fnRange.Start) {
				fnOffset := fnRange.Start - code.Address
				if hasEvaluator && evaluator != fnOffset {
					return 0, fmt.Errorf("multiple Phoenix host evaluator functions found for %s", phoenixAccessExperiment)
				}
				evaluator = fnOffset
				hasEvaluator = true
			}
		}
	}

	if !hasEvaluator {
		return 0, fmt.Errorf("no Phoenix host function references %s", phoenixAccessExperiment)
	}

	copy(code.Bytes[evaluator:], x64ReturnTrue)
	return int(code.FileOffset) + int(evaluator), nil
}

// hasSomeTrueCallerX64 reports whether any direct `call rel32` to targetAddr in .text
// is immediately followed by `cmp al, 1; sete al` (3c 01 0f 94 c0).
func hasSomeTrueCallerX64(code *Section, targetAddr uint64) bool {
	b := code.Bytes
	for i := 0; i <= len(b)-10; i++ {
		if b[i] != 0xe8 {
			continue
		}
		disp := int32(binary.LittleEndian.Uint32(b[i+1 : i+5]))
		dst := uint64(int64(code.Address) + int64(i) + 5 + int64(disp))
		if dst != targetAddr {
			continue
		}
		if b[i+5] == 0x3c && b[i+6] == 0x01 && b[i+7] == 0x0f && b[i+8] == 0x94 && b[i+9] == 0xc0 {
			return true
		}
	}
	return false
}

// IsPE64 checks quickly whether data starts with MZ header.
func IsPE64(data []byte) bool {
	if len(data) < 2 {
		return false
	}
	return data[0] == 'M' && data[1] == 'Z'
}

var errExperimentsUnsupported = errors.New("this build puts Experiments inside Dev Tools")
