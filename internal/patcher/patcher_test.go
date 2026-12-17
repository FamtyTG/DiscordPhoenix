package patcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadAndPatchEndToEnd(t *testing.T) {
	if os.Getenv("RUN_E2E_PHOENIX_TEST") != "1" {
		t.Skip("set RUN_E2E_PHOENIX_TEST=1 to run live download & patch test")
	}

	ctx := context.Background()
	pkg, err := GetLatestPackage(ctx)
	if err != nil {
		t.Fatalf("GetLatestPackage failed: %v", err)
	}
	t.Logf("Latest package: version=%s size=%d sha256=%s", pkg.Version, pkg.Size, pkg.SHA256)

	tmp := t.TempDir()
	tarPath := filepath.Join(tmp, "full.tar")
	if err := DownloadAndDecompress(ctx, pkg, tarPath, nil); err != nil {
		t.Fatalf("DownloadAndDecompress failed: %v", err)
	}

	outDir := filepath.Join(tmp, "app")
	exeName, err := extractAndPatchTar(ctx, tarPath, outDir, true, nil, func(format string, args ...any) {
		t.Logf(format, args...)
	})
	if err != nil {
		t.Fatalf("extractAndPatchTar failed: %v", err)
	}

	builtExe := filepath.Join(outDir, exeName)
	builtBytes, err := os.ReadFile(builtExe)
	if err != nil {
		t.Fatalf("ReadFile(%s) failed: %v", builtExe, err)
	}
	builtHash := sha256.Sum256(builtBytes)
	builtHex := hex.EncodeToString(builtHash[:])
	t.Logf("Patched %s SHA-256: %s", exeName, builtHex)

	// If reference build from official TS patcher exists, verify byte-for-byte parity.
	refPath := filepath.Join(DefaultInstallDir(), exeName)
	if refBytes, err := os.ReadFile(refPath); err == nil {
		refHash := sha256.Sum256(refBytes)
		refHex := hex.EncodeToString(refHash[:])
		t.Logf("Reference %s SHA-256: %s", refPath, refHex)
		if builtHex != refHex {
			t.Fatalf("SHA-256 mismatch vs official TS patcher: got %s, want %s", builtHex, refHex)
		}
		t.Logf("EXACT BYTE-FOR-BYTE MATCH with official Vendicated/DiscordPhoenixPatcher!")
	}
}

func TestLocalExe(t *testing.T) {
	p := os.Getenv("TEST_LOCAL_EXE")
	if p == "" {
		t.Skip("set TEST_LOCAL_EXE to test patching a local DiscordDevelopment.exe")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	off, err := PatchPhoenixHost(data)
	if err != nil {
		t.Fatalf("PatchPhoenixHost failed: %v", err)
	}
	t.Logf("PatchPhoenixHost succeeded at file offset 0x%X", off)
	if expOff, err := PatchBuildExpiry(data); err != nil {
		t.Fatalf("PatchBuildExpiry failed: %v", err)
	} else {
		t.Logf("PatchBuildExpiry succeeded at file offset 0x%X", expOff)
	}
	if err := PatchExperimentSettings(data); err != nil {
		t.Logf("PatchExperimentSettings warning: %v", err)
	} else {
		t.Logf("PatchExperimentSettings succeeded!")
	}
}
