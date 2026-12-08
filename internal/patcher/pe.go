package patcher

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	peMachineAMD64 = 0x8664
)

// Section represents a mapped PE section backed directly by the PE file's byte slice.
type Section struct {
	Name       string
	RVA        uint32
	Address    uint64
	Executable bool
	FileOffset uint32
	Bytes      []byte
}

// CodeRange represents an address interval [Start, End) in virtual memory.
type CodeRange struct {
	Start  uint64
	End    uint64
	Target uint64
}

// PEImage is a minimal 64-bit PE parser matching Vendicated/DiscordPhoenixPatcher's pe.ts.
type PEImage struct {
	ImageBase     uint64
	Machine       uint16
	Sections      []*Section
	ExceptionRVA  uint32
	ExceptionSize uint32
}

var errNoFunctionBoundary = errors.New("Phoenix host experiment reference has no function boundary")

// ReadPE64 parses a 64-bit PE image in place (sections slice directly into data).
func ReadPE64(data []byte) (*PEImage, error) {
	if len(data) < 64 || binary.LittleEndian.Uint16(data[0:2]) != 0x5a4d {
		return nil, errors.New("expected a PE image")
	}
	header := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
	optional := header + 24
	if header < 0 || optional+112+16*8 > len(data) ||
		binary.LittleEndian.Uint32(data[header:header+4]) != 0x4550 ||
		binary.LittleEndian.Uint16(data[optional:optional+2]) != 0x20b {
		return nil, errors.New("expected a 64-bit PE image")
	}

	imageBase := binary.LittleEndian.Uint64(data[optional+24 : optional+32])
	sectionCount := int(binary.LittleEndian.Uint16(data[header+6 : header+8]))
	sizeOfOptional := int(binary.LittleEndian.Uint16(data[header+20 : header+22]))
	sectionTable := optional + sizeOfOptional
	if sectionTable+sectionCount*40 > len(data) {
		return nil, errors.New("invalid PE section table")
	}

	sections := make([]*Section, 0, sectionCount)
	for i := 0; i < sectionCount; i++ {
		entry := sectionTable + i*40
		rawName := data[entry : entry+8]
		if idx := bytes.IndexByte(rawName, 0); idx >= 0 {
			rawName = rawName[:idx]
		}
		virtualSize := binary.LittleEndian.Uint32(data[entry+8 : entry+12])
		rva := binary.LittleEndian.Uint32(data[entry+12 : entry+16])
		rawSize := binary.LittleEndian.Uint32(data[entry+16 : entry+20])
		fileOffset := binary.LittleEndian.Uint32(data[entry+20 : entry+24])
		chars := binary.LittleEndian.Uint32(data[entry+36 : entry+40])

		size := virtualSize
		if rawSize < size {
			size = rawSize
		}
		if uint64(fileOffset)+uint64(size) > uint64(len(data)) {
			return nil, errors.New("PE section is outside the file")
		}

		sections = append(sections, &Section{
			Name:       string(rawName),
			RVA:        rva,
			Address:    imageBase + uint64(rva),
			Executable: (chars & 0x20000000) != 0,
			FileOffset: fileOffset,
			Bytes:      data[fileOffset : fileOffset+size],
		})
	}

	machine := binary.LittleEndian.Uint16(data[header+4 : header+6])
	exceptionRVA := binary.LittleEndian.Uint32(data[optional+112+3*8 : optional+112+3*8+4])
	exceptionSize := binary.LittleEndian.Uint32(data[optional+112+3*8+4 : optional+112+3*8+8])

	return &PEImage{
		ImageBase:     imageBase,
		Machine:       machine,
		Sections:      sections,
		ExceptionRVA:  exceptionRVA,
		ExceptionSize: exceptionSize,
	}, nil
}

// Section returns the named PE section.
func (img *PEImage) Section(name string, executable bool) (*Section, error) {
	for _, s := range img.Sections {
		if s.Name == name {
			if len(s.Bytes) == 0 || (executable && !s.Executable) {
				break
			}
			return s, nil
		}
	}
	return nil, fmt.Errorf("missing PE section %s", name)
}

// DataSegments returns all non-executable non-empty sections.
func (img *PEImage) DataSegments() []*Section {
	out := make([]*Section, 0, len(img.Sections))
	for _, s := range img.Sections {
		if !s.Executable && len(s.Bytes) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// Mapped returns a slice of bytes mapped at the given RVA and size.
func (img *PEImage) Mapped(rva, size uint32) ([]byte, error) {
	for _, s := range img.Sections {
		if rva >= s.RVA && uint64(rva)+uint64(size) <= uint64(s.RVA)+uint64(len(s.Bytes)) {
			off := rva - s.RVA
			return s.Bytes[off : off+size], nil
		}
	}
	return nil, errors.New("PE data is outside its section")
}

// FindFunctionX64 resolves the containing function [Start, End) in .pdata for an x64 code reference.
func (img *PEImage) FindFunctionX64(code *Section, ref CodeRange, patchSize uint64) (CodeRange, error) {
	const entrySize = 12
	table, err := img.Mapped(img.ExceptionRVA, img.ExceptionSize)
	if err != nil {
		return CodeRange{}, err
	}
	count := int(img.ExceptionSize / entrySize)
	codeEnd := code.Address + uint64(len(code.Bytes))

	beginAt := func(index int) uint32 {
		return binary.LittleEndian.Uint32(table[index*entrySize : index*entrySize+4])
	}

	if ref.Start < img.ImageBase {
		return CodeRange{}, errNoFunctionBoundary
	}
	rva := uint32(ref.Start - img.ImageBase)

	low, high := 0, count
	for low < high {
		mid := (low + high) / 2
		if beginAt(mid) <= rva {
			low = mid + 1
		} else {
			high = mid
		}
	}

	index := low - 1
	if index < 0 {
		return CodeRange{}, errNoFunctionBoundary
	}

	begin := beginAt(index)
	end := binary.LittleEndian.Uint32(table[index*entrySize+4 : index*entrySize+8])
	unwind := binary.LittleEndian.Uint32(table[index*entrySize+8 : index*entrySize+12])

	if ref.End-img.ImageBase > uint64(end) {
		return CodeRange{}, errNoFunctionBoundary
	}

	// Follow x64 chained unwind info back to the primary function prologue.
	visited := make(map[uint32]struct{})
	for {
		if _, seen := visited[unwind]; seen {
			return CodeRange{}, errors.New("cyclic x64 unwind chain")
		}
		visited[unwind] = struct{}{}
		info, err := img.Mapped(unwind, 4)
		if err != nil {
			return CodeRange{}, err
		}
		if (info[0] >> 3) != 4 {
			break
		}
		codeCount := uint32(info[2])
		chainedOffset := unwind + 4 + ((codeCount+1)&^uint32(1))*2
		chained, err := img.Mapped(chainedOffset, 12)
		if err != nil {
			return CodeRange{}, err
		}
		begin = binary.LittleEndian.Uint32(chained[0:4])
		end = binary.LittleEndian.Uint32(chained[4:8])
		unwind = binary.LittleEndian.Uint32(chained[8:12])
	}

	startAddr := img.ImageBase + uint64(begin)
	endAddr := img.ImageBase + uint64(end)
	if startAddr < code.Address || endAddr > codeEnd || uint64(begin)+patchSize > uint64(end) {
		return CodeRange{}, errors.New("Phoenix host experiment reference is outside a patchable function")
	}

	return CodeRange{Start: startAddr, End: endAddr}, nil
}

// FindX64References scans .text for RIP-relative MOV (0x8B) or LEA (0x8D) instructions targeting slots.
func FindX64References(code *Section, slots map[uint64]struct{}) []CodeRange {
	data := code.Bytes
	var refs []CodeRange
	opcodes := [2]byte{0x8b, 0x8d}
	for _, op := range opcodes {
		for idx := 1; idx <= len(data)-6; {
			pos := bytes.IndexByte(data[idx:], op)
			if pos < 0 {
				break
			}
			i := idx + pos
			idx = i + 1
			if i > len(data)-6 {
				break
			}
			prefix := data[i-1]
			if (prefix != 0x48 && prefix != 0x4c) || (data[i+1]&0xc7) != 5 {
				continue
			}
			pc := code.Address + uint64(i-1)
			disp := int32(binary.LittleEndian.Uint32(data[i+2 : i+6]))
			target := uint64(int64(pc+7) + int64(disp))
			if _, ok := slots[target]; ok {
				refs = append(refs, CodeRange{Start: pc, End: pc + 7, Target: target})
			}
		}
	}
	return refs
}

// ByteSequenceOffsets returns all offsets of needle within haystack.
func ByteSequenceOffsets(haystack, needle []byte) []int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return nil
	}
	var offsets []int
	start := 0
	for {
		idx := bytes.Index(haystack[start:], needle)
		if idx < 0 {
			break
		}
		pos := start + idx
		offsets = append(offsets, pos)
		start = pos + 1
	}
	return offsets
}
