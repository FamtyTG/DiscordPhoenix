package patcher

import (
	"encoding/binary"
	"errors"
)

var experimentPanelTitles = []string{"DESKTOP_EXPERIMENTS", "Build Overrides", "Developer Options"}

const maxSettingsPanels = 256

type x64JumpTable struct {
	address    uint64
	branchBase uint64
	entrySize  int
	scale      int
	end        int
	index      byte
	table      byte
	target     byte
}

type x64VisibilityDispatch struct {
	x64JumpTable
	start      int
	firstPanel int
	count      int
}

func matchesBytes(buf []byte, offset int, expected ...byte) bool {
	if offset < 0 || offset+len(expected) > len(buf) {
		return false
	}
	for i, b := range expected {
		if buf[offset+i] != b {
			return false
		}
	}
	return true
}

func readX64JumpTable(code *Section, offset int) *x64JumpTable {
	b := code.Bytes
	if offset < 0 || offset > len(b)-16 || (b[offset]&0xfb) != 0x48 || !matchesBytes(b, offset+1, 0x8d) {
		return nil
	}

	lea := b[offset+2]
	tableReg := ((b[offset] & 4) << 1) | ((lea >> 3) & 7)
	rex := b[offset+7]
	operand := b[offset+9]
	sib := b[offset+10]
	targetReg := ((rex & 4) << 1) | ((operand >> 3) & 7)
	indexReg := ((rex & 2) << 2) | ((sib >> 3) & 7)

	moveRex := byte(0x48) | ((targetReg >> 3) << 2) | ((indexReg >> 3) << 1) | (tableReg >> 3)
	moveOperand := byte(4) | ((targetReg & 7) << 3)
	moveSib := byte(0x80) | ((indexReg & 7) << 3) | (tableReg & 7)

	if (lea&0xc7) != 5 ||
		!matchesBytes(b, offset+7, moveRex, 0x63, moveOperand, moveSib) ||
		(tableReg&7) == 5 ||
		tableReg == 4 ||
		indexReg == 4 ||
		targetReg == 4 ||
		tableReg == indexReg ||
		targetReg == tableReg {
		return nil
	}

	add := offset + 11
	if add+5 > len(b) {
		return nil
	}
	opcode := b[add+1]
	if opcode != 0x01 && opcode != 0x03 {
		return nil
	}
	reg, rm := targetReg, tableReg
	if opcode == 0x01 {
		reg, rm = tableReg, targetReg
	}
	addRex := byte(0x48) | ((reg >> 3) << 2) | (rm >> 3)
	addOperand := byte(0xc0) | ((reg & 7) << 3) | (rm & 7)

	var jump []byte
	if targetReg < 8 {
		jump = []byte{0xff, 0xe0 | targetReg}
	} else {
		jump = []byte{0x41, 0xff, 0xe0 | (targetReg & 7)}
	}
	check := append([]byte{addRex, opcode, addOperand}, jump...)
	if !matchesBytes(b, add, check...) {
		return nil
	}

	disp := int32(binary.LittleEndian.Uint32(b[offset+3 : offset+7]))
	tableAddress := uint64(int64(code.Address)+int64(offset)+7+int64(disp))
	return &x64JumpTable{
		address:    tableAddress,
		branchBase: tableAddress,
		entrySize:  4,
		scale:      1,
		end:        add + 3 + len(jump),
		index:      indexReg,
		table:      tableReg,
		target:     targetReg,
	}
}

func readX64VisibilityDispatch(code *Section, offset int) *x64VisibilityDispatch {
	jt := readX64JumpTable(code, offset)
	if jt == nil || jt.index == 0 || jt.table == 0 || jt.target == 0 {
		return nil
	}

	b := code.Bytes
	compare := offset - 5
	index := jt.index & 7
	extendedIndex := 0
	if jt.index >= 8 {
		extendedIndex = 1
	}
	lea := compare - 3 - extendedIndex*2
	start := lea - 2
	if start < 0 || compare+4 > len(b) || lea+extendedIndex+3 > len(b) {
		return nil
	}
	operand := b[lea+extendedIndex+1]
	displacement := int8(b[lea+extendedIndex+2])
	firstPanel := -int(displacement)
	limit := int(b[compare+2])

	if !matchesBytes(b, start, 0xb0, 0x01) ||
		(extendedIndex == 1 && (b[lea] != 0x44 || b[compare-1] != 0x41)) ||
		!matchesBytes(b, lea+extendedIndex, 0x8d) ||
		(operand&0xf8) != (0x40|(index<<3)) ||
		(operand&7) == 4 ||
		firstPanel < 0 ||
		limit > 0x7f ||
		!matchesBytes(b, compare, 0x83, 0xf8|index, byte(limit), 0x77) {
		return nil
	}

	return &x64VisibilityDispatch{
		x64JumpTable: *jt,
		start:        start,
		firstPanel:   firstPanel,
		count:        limit + 1,
	}
}

func x64ReturnsTrue(code *Section, target, fnStart uint64) bool {
	if target < code.Address || fnStart < code.Address {
		return false
	}
	off := int(target - code.Address)
	fnOff := int(fnStart - code.Address)
	if off < 0 || off >= len(code.Bytes) {
		return false
	}
	if code.Bytes[off] == 0xc3 {
		return true
	}
	return matchesBytes(code.Bytes, fnOff, 0x55, 0x48, 0x89, 0xe5) && matchesBytes(code.Bytes, off, 0x5d, 0xc3)
}

type readTargetsResult struct {
	bytes   []byte
	offset  int
	targets []uint64
}

func readJumpTargets(sections []*Section, table *x64JumpTable, start, end uint64, count int) *readTargetsResult {
	var sec *Section
	for _, s := range sections {
		if table.address >= s.Address && table.address < s.Address+uint64(len(s.Bytes)) {
			sec = s
			break
		}
	}
	if sec == nil {
		return nil
	}

	b := sec.Bytes
	baseOff := int(table.address - sec.Address)
	limit := baseOff + count*table.entrySize
	if limit > len(b) {
		limit = len(b)
	}
	var targets []uint64
	for entry := baseOff; entry+table.entrySize <= limit; entry += table.entrySize {
		var disp int64
		switch table.entrySize {
		case 1:
			disp = int64(b[entry])
		case 2:
			disp = int64(binary.LittleEndian.Uint16(b[entry : entry+2]))
		default:
			disp = int64(int32(binary.LittleEndian.Uint32(b[entry : entry+4])))
		}
		target := uint64(int64(table.branchBase) + disp*int64(table.scale))
		if target < start || target >= end {
			break
		}
		targets = append(targets, target)
	}
	return &readTargetsResult{bytes: b, offset: baseOff, targets: targets}
}

func stringAddresses(sections []*Section, str string) map[uint64]struct{} {
	needle := []byte(str)
	out := make(map[uint64]struct{})
	for _, s := range sections {
		for _, off := range ByteSequenceOffsets(s.Bytes, needle) {
			out[s.Address+uint64(off)] = struct{}{}
		}
	}
	return out
}

// PatchExperimentSettings enables the Experiments settings panel in a Windows x64 Phoenix executable.
func PatchExperimentSettings(data []byte) error {
	img, err := ReadPE64(data)
	if err != nil {
		return err
	}
	if img.Machine != peMachineAMD64 {
		return errors.New("Experiments settings patching requires an x64 Phoenix executable")
	}

	code, err := img.Section(".text", true)
	if err != nil {
		return err
	}
	rodata, err := img.Section(".rdata", false)
	if err != nil {
		return err
	}
	sections := []*Section{rodata}

	// Find title jump table.
	labels := make([]map[uint64]struct{}, len(experimentPanelTitles))
	allLabels := make(map[uint64]struct{})
	for i, title := range experimentPanelTitles {
		labels[i] = stringAddresses(sections, title)
		for addr := range labels[i] {
			allLabels[addr] = struct{}{}
		}
	}

	references := FindX64References(code, allLabels)
	type titleCandidate struct {
		table  *x64JumpTable
		panels []int
	}
	var titleCandidates []titleCandidate
	checkedFunctions := make(map[uint64]struct{})

	for _, ref := range references {
		if _, ok := labels[0][ref.Target]; !ok {
			continue
		}
		fnRange, err := img.FindFunctionX64(code, ref, 0)
		if err != nil {
			continue
		}
		if _, seen := checkedFunctions[fnRange.Start]; seen {
			continue
		}
		checkedFunctions[fnRange.Start] = struct{}{}

		var within []CodeRange
		for _, r := range references {
			if r.Start >= fnRange.Start && r.End <= fnRange.End {
				within = append(within, r)
			}
		}

		branches := make([][]CodeRange, len(labels))
		missingBranch := false
		for i, addrSet := range labels {
			for _, r := range within {
				if _, ok := addrSet[r.Target]; ok {
					branches[i] = append(branches[i], r)
				}
			}
			if len(branches[i]) == 0 {
				missingBranch = true
				break
			}
		}
		if missingBranch {
			continue
		}

		firstTitleAddr := within[0].Start
		for _, r := range within[1:] {
			if r.Start < firstTitleAddr {
				firstTitleAddr = r.Start
			}
		}
		firstTitle := int(firstTitleAddr - code.Address)
		fnStartOff := int(fnRange.Start - code.Address)

		for off := fnStartOff; off < firstTitle; off++ {
			jt := readX64JumpTable(code, off)
			if jt == nil || jt.end > firstTitle {
				continue
			}
			res := readJumpTargets(sections, jt, code.Address+uint64(jt.end), fnRange.End, maxSettingsPanels)
			if res == nil || len(res.targets) == 0 {
				continue
			}
			entries := res.targets
			panels := make([]int, len(branches))
			valid := true
			uniquePanels := make(map[int]struct{})
			for i, matches := range branches {
				indices := make(map[int]struct{})
				for _, m := range matches {
					var best uint64
					foundBest := false
					for _, e := range entries {
						if e <= m.Start && (!foundBest || e > best) {
							best = e
							foundBest = true
						}
					}
					if !foundBest {
						indices[-1] = struct{}{}
						continue
					}
					firstIdx, lastIdx := -1, -1
					for idx, e := range entries {
						if e == best {
							if firstIdx < 0 {
								firstIdx = idx
							}
							lastIdx = idx
						}
					}
					if firstIdx >= 0 && firstIdx == lastIdx {
						indices[firstIdx] = struct{}{}
					} else {
						indices[-1] = struct{}{}
					}
				}
				if len(indices) == 1 {
					for p := range indices {
						panels[i] = p
					}
				} else {
					panels[i] = -1
				}
				if panels[i] < 0 {
					valid = false
					break
				}
				uniquePanels[panels[i]] = struct{}{}
			}
			if valid && len(uniquePanels) == len(experimentPanelTitles) {
				titleCandidates = append(titleCandidates, titleCandidate{table: jt, panels: panels})
			}
		}
	}

	if len(titleCandidates) != 1 {
		if len(titleCandidates) == 0 &&
			len(stringAddresses(sections, "devtools-experiments")) > 0 &&
			len(stringAddresses(sections, "settings-show-dev-tools")) > 0 {
			return errExperimentsUnsupported
		}
		return errors.New("could not uniquely identify the Phoenix settings panel titles")
	}

	titleMatch := titleCandidates[0]
	maxPanel := titleMatch.panels[0]
	for _, p := range titleMatch.panels[1:] {
		if p > maxPanel {
			maxPanel = p
		}
	}

	nearby := make(map[uint64]struct{})
	for count := maxPanel + 1; count <= maxSettingsPanels; count++ {
		nearby[titleMatch.table.address+uint64(count*titleMatch.table.entrySize)] = struct{}{}
	}

	type visCandidate struct {
		bytes     []byte
		entrySize int
		offset    int
		source    int
	}
	var visCandidates []visCandidate

	for _, ref := range FindX64References(code, nearby) {
		dispatch := readX64VisibilityDispatch(code, int(ref.Start-code.Address))
		if dispatch == nil || dispatch.address != ref.Target || dispatch.count > maxSettingsPanels {
			continue
		}

		indices := make([]int, len(titleMatch.panels))
		outOfRange := false
		for i, p := range titleMatch.panels {
			idx := p - dispatch.firstPanel
			if idx < 0 || idx >= dispatch.count {
				outOfRange = true
				break
			}
			indices[i] = idx
		}
		if outOfRange {
			continue
		}

		dispRef := CodeRange{
			Start: code.Address + uint64(dispatch.start),
			End:   code.Address + uint64(dispatch.end),
		}
		fnRange, err := img.FindFunctionX64(code, dispRef, 0)
		if err != nil {
			if errors.Is(err, errNoFunctionBoundary) {
				// PE leaf functions may lack an unwind record.
				start := dispRef.Start
				if start > code.Address+128 {
					start -= 128
				} else {
					start = code.Address
				}
				end := dispRef.End + 128
				codeEnd := code.Address + uint64(len(code.Bytes))
				if end > codeEnd {
					end = codeEnd
				}
				fnRange = CodeRange{Start: start, End: end}
			} else {
				continue
			}
		}

		rangeEnd := fnRange.End
		if dispatch.address >= code.Address && dispatch.address < code.Address+uint64(len(code.Bytes)) {
			if dispatch.address < rangeEnd {
				rangeEnd = dispatch.address
			}
		}

		entries := readJumpTargets(sections, &dispatch.x64JumpTable, fnRange.Start, rangeEnd, dispatch.count)
		if entries == nil || len(entries.targets) != dispatch.count {
			continue
		}

		expIdx, buildOverridesIdx, devOptsIdx := indices[0], indices[1], indices[2]
		targets := entries.targets
		restricted := targets[buildOverridesIdx]
		if restricted != targets[devOptsIdx] || x64ReturnsTrue(code, restricted, fnRange.Start) {
			continue
		}

		visibleSet := make(map[uint64]int)
		for i, t := range targets {
			if i != expIdx && x64ReturnsTrue(code, t, fnRange.Start) {
				if _, exists := visibleSet[t]; !exists {
					visibleSet[t] = i
				}
			}
		}
		if len(visibleSet) == 1 {
			var visTarget uint64
			var visIdx int
			for t, i := range visibleSet {
				visTarget = t
				visIdx = i
			}
			if targets[expIdx] == restricted || targets[expIdx] == visTarget {
				off := entries.offset + expIdx*dispatch.entrySize
				src := entries.offset + visIdx*dispatch.entrySize
				visCandidates = append(visCandidates, visCandidate{
					bytes:     entries.bytes,
					entrySize: dispatch.entrySize,
					offset:    off,
					source:    src,
				})
			}
		}
	}

	if len(visCandidates) != 1 {
		return errors.New("could not uniquely identify the Phoenix Experiments settings visibility entry")
	}

	c := visCandidates[0]
	copy(c.bytes[c.offset:c.offset+c.entrySize], c.bytes[c.source:c.source+c.entrySize])
	return nil
}
