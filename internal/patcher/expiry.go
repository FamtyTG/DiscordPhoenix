package patcher

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	phoenixReleaseMarker = "release/phoenix_desktop0.1.0-dev."
	// 2100-01-01 00:00:00 UTC — exact 10 ASCII digits, keeps .rdata layout identical.
	futureCommitTimestamp = "4102444800"
)

// PatchBuildExpiry replaces the embedded build commit_time Unix timestamp string in .rdata
// with 4102444800 (2100-01-01 UTC) so the 14-day Phoenix build expiry timer never triggers.
func PatchBuildExpiry(data []byte) (int, error) {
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

	marker := []byte(phoenixReleaseMarker)
	for _, mOff := range ByteSequenceOffsets(rodata.Bytes, marker) {
		tsStart := mOff + len(marker)
		if tsStart+14 > len(rodata.Bytes) {
			continue
		}
		stampStr := string(rodata.Bytes[tsStart : tsStart+14])
		buildTime, parseErr := time.Parse("20060102150405", stampStr)
		if parseErr != nil {
			continue
		}

		// Match the exact 10-digit Unix timestamp right before the release marker (or within +/- 2s).
		searchStart := mOff - 96
		if searchStart < 0 {
			searchStart = 0
		}
		window := rodata.Bytes[searchStart:mOff]

		baseUnix := buildTime.UTC().Unix()
		for _, delta := range []int64{0, -1, 1, -2, 2} {
			cand := []byte(strconv.FormatInt(baseUnix+delta, 10))
			if len(cand) != len(futureCommitTimestamp) {
				continue
			}
			relIdx := bytes.Index(window, cand)
			if relIdx < 0 {
				continue
			}
			roOff := searchStart + relIdx
			va := rodata.Address + uint64(roOff)
			refs := FindX64References(code, map[uint64]struct{}{va: {}})
			if len(refs) == 0 {
				continue
			}

			copy(rodata.Bytes[roOff:roOff+len(futureCommitTimestamp)], futureCommitTimestamp)
			return int(rodata.FileOffset) + roOff, nil
		}
	}

	return 0, errors.New("could not locate embedded Phoenix commit_time timestamp in .rdata")
}
