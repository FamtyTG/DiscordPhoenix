import fs from "node:fs";
import zlib from "node:zlib";

const inputApk = process.argv[2] || "C:/Users/User/Downloads/DiscordPhoenix.apk";
const outputUnsigned = process.argv[3] || "C:/Users/User/.gemini/antigravity/brain/867a163c-56e7-4547-98b8-787e384eb735/scratch/DiscordPhoenix-unsigned.apk";

console.log("Reading APK:", inputApk);
const src = fs.readFileSync(inputApk);

// 1. Find EOCD
let eocdOff = -1;
for (let i = src.length - 22; i >= Math.max(0, src.length - 66000); i--) {
  if (src.readUInt32LE(i) === 0x06054b50) {
    eocdOff = i;
    break;
  }
}
if (eocdOff < 0) throw new Error("ZIP EOCD not found");

const cdEntries = src.readUInt16LE(eocdOff + 10);
const cdSize = src.readUInt32LE(eocdOff + 12);
const cdOff = src.readUInt32LE(eocdOff + 16);
console.log(`ZIP: entries=${cdEntries}, cdOff=0x${cdOff.toString(16)}, cdSize=${cdSize}`);

// 2. Check for APK Signing Block right before Central Directory so we strip it cleanly
let entriesEnd = cdOff;
if (cdOff >= 24 && src.subarray(cdOff - 16, cdOff).toString("ascii") === "APK Sig Block 42") {
  const sigBlockSize = Number(src.readBigUInt64LE(cdOff - 24));
  const sigBlockStart = cdOff - (sigBlockSize + 8);
  const leadingSize = Number(src.readBigUInt64LE(sigBlockStart));
  if (leadingSize !== sigBlockSize) {
    throw new Error(`APK Signing Block size mismatch: ${leadingSize} vs ${sigBlockSize}`);
  }
  entriesEnd = sigBlockStart;
  console.log(`Stripping old APK Signing Block: 0x${sigBlockStart.toString(16)}..0x${cdOff.toString(16)} (${cdOff - sigBlockStart} bytes)`);
}

// 3. Reassemble clean ZIP buffer without old APK Signing Block
const entriesBuf = Buffer.from(src.subarray(0, entriesEnd));
const cdBuf = Buffer.from(src.subarray(cdOff, cdOff + cdSize));
const eocdBuf = Buffer.from(src.subarray(eocdOff));
eocdBuf.writeUInt32LE(entriesEnd, 16); // updated cdOffset

// 4. Find lib/arm64-v8a/libapp.so in Central Directory
let p = 0;
let libCdOff = -1;
let libLfhOff = -1;
let libUncompSize = 0;
let libMethod = -1;
let oldCrc = 0;

for (let i = 0; i < cdEntries; i++) {
  if (cdBuf.readUInt32LE(p) !== 0x02014b50) throw new Error("Invalid CD signature at " + p);
  const method = cdBuf.readUInt16LE(p + 10);
  const crc = cdBuf.readUInt32LE(p + 16);
  const compSize = cdBuf.readUInt32LE(p + 20);
  const uncompSize = cdBuf.readUInt32LE(p + 24);
  const nameLen = cdBuf.readUInt16LE(p + 28);
  const extraLen = cdBuf.readUInt16LE(p + 30);
  const commLen = cdBuf.readUInt16LE(p + 32);
  const lfhOff = cdBuf.readUInt32LE(p + 42);
  const name = cdBuf.subarray(p + 46, p + 46 + nameLen).toString("utf8");
  if (name === "lib/arm64-v8a/libapp.so") {
    libCdOff = p;
    libLfhOff = lfhOff;
    libUncompSize = uncompSize;
    libMethod = method;
    oldCrc = crc;
    if (compSize !== uncompSize || method !== 0) {
      throw new Error(`Expected uncompressed libapp.so, got method=${method} comp=${compSize} uncomp=${uncompSize}`);
    }
    break;
  }
  p += 46 + nameLen + extraLen + commLen;
}
if (libCdOff < 0) throw new Error("lib/arm64-v8a/libapp.so not found in APK");

if (entriesBuf.readUInt32LE(libLfhOff) !== 0x04034b50) throw new Error("Invalid LFH signature");
const lfhNameLen = entriesBuf.readUInt16LE(libLfhOff + 26);
const lfhExtraLen = entriesBuf.readUInt16LE(libLfhOff + 28);
const libDataOff = libLfhOff + 30 + lfhNameLen + lfhExtraLen;
const elf = entriesBuf.subarray(libDataOff, libDataOff + libUncompSize);

if (elf.subarray(0, 4).toString("hex") !== "7f454c46") {
  throw new Error("libapp.so is not a valid ELF file");
}
const curCrc = zlib.crc32(elf) >>> 0;
if (curCrc !== oldCrc) {
  throw new Error(`Initial CRC mismatch: computed 0x${curCrc.toString(16)} vs header 0x${oldCrc.toString(16)}`);
}
console.log(`Found libapp.so at 0x${libDataOff.toString(16)} (size=${libUncompSize}, pageAligned=${libDataOff % 4096 === 0}, crc=0x${oldCrc.toString(16)})`);

// 5. Verify existing Phoenix access patch is still present
const accessPatchBytes = Buffer.from("20008052c0035fd6", "hex"); // mov w0, #1; ret
const accessCheck = elf.subarray(0x1c30894, 0x1c30894 + 8);
console.log("Phoenix access evaluator at 0x1c30894:", accessCheck.toString("hex"), "patched?", accessCheck.equals(accessPatchBytes));

// 6. Verify & patch BuildExpiryConfig::state (0x1ee7820) and BuildExpiryConfig::next_transition_ms (0x1ee7738)
// Verify exact expected prologue bytes before patching:
// 0x1ee7820: ldrb w9, [x0, #0x44] (0x39404409) ; tbz w9, #0, +12 (0x36000069)
const stateOff = 0x1ee7820;
const nextOff = 0x1ee7738;
const expectedPrologue = Buffer.from("0944403969000036", "hex");

const stateCur = elf.subarray(stateOff, stateOff + 8);
const nextCur = elf.subarray(nextOff, nextOff + 8);
console.log("state() prologue before:         ", stateCur.toString("hex"));
console.log("next_transition_ms() before:     ", nextCur.toString("hex"));

if (!stateCur.equals(expectedPrologue)) {
  throw new Error(`Unexpected bytes at BuildExpiryConfig::state (0x${stateOff.toString(16)}): ${stateCur.toString("hex")}`);
}
if (!nextCur.equals(expectedPrologue)) {
  throw new Error(`Unexpected bytes at BuildExpiryConfig::next_transition_ms (0x${nextOff.toString(16)}): ${nextCur.toString("hex")}`);
}

// Also verify 14-day constant (0x48190800) is inside both functions for 100% certainty
const stateEnd = elf.readUInt32LE(0x1ee7934);
const stateRet = elf.readUInt32LE(0x1ee7938);
if ((stateEnd >>> 0) !== 0xb9000109 || (stateRet >>> 0) !== 0xd65f03c0) {
  throw new Error(`Unexpected epilogue at state(): 0x${stateEnd.toString(16)} 0x${stateRet.toString(16)}`);
}

// Patch BuildExpiryConfig::state -> str wzr, [x8, #0x0]; ret  (BuildExpiryState::Active = 0)
const patchState = Buffer.from("1f0100b9c0035fd6", "hex");
// Patch BuildExpiryConfig::next_transition_ms -> mov x0, xzr; ret  (Option::None = 0)
const patchNext = Buffer.from("e0031faac0035fd6", "hex");

patchState.copy(elf, stateOff);
patchNext.copy(elf, nextOff);

console.log("Patched BuildExpiryConfig::state()              -> str wzr, [x8, #0]; ret (Active)");
console.log("Patched BuildExpiryConfig::next_transition_ms() -> mov x0, xzr; ret       (None)");

// 7. Recompute CRC32 and update both LFH and CD
const newCrc = zlib.crc32(elf) >>> 0;
entriesBuf.writeUInt32LE(newCrc, libLfhOff + 14);
cdBuf.writeUInt32LE(newCrc, libCdOff + 16);
console.log(`Updated libapp.so CRC32: 0x${oldCrc.toString(16)} -> 0x${newCrc.toString(16)}`);

// 8. Write unsigned patched APK
const outBuf = Buffer.concat([entriesBuf, cdBuf, eocdBuf]);
fs.writeFileSync(outputUnsigned, outBuf);
console.log(`Wrote unsigned patched APK: ${outputUnsigned} (${outBuf.length} bytes)`);
