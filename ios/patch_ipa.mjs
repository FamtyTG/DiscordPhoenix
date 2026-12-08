#!/usr/bin/env node
/**
 * Discord Phoenix iOS IPA Patcher (ARM64 Mach-O)
 * Copyright (c) 2026 FamtyTG — MIT License
 *
 * Patches a decrypted Discord iOS IPA (v357.0+ containing PhoenixFatClient.framework):
 *  1. Unlocks the Phoenix account access gate ("2026-11-phoenix-app-access") in PhoenixFatClient
 *     by locating the ARM64 Mach-O evaluator dynamically via __RODATA/__DATA_CONST/__unwind_info
 *     and patching it to `mov w0, #1; ret`.
 *  2. Patches `NSUserDefaults.phoenixLaunchClient.getter` in DiscordExtensionShared.framework
 *     (located dynamically via LC_SYMTAB) to return Swift small-string `Optional("phoenix")`,
 *     ensuring Phoenix launches cleanly even when sideloaded without App Group entitlements.
 *
 * Zero external npm dependencies (requires Node.js 22+ and `unzip`/`zip` or PowerShell on Windows).
 *
 * Usage:
 *   node ios/patch_ipa.mjs --input Discord-357.0-Decrypted.ipa --output DiscordPhoenix-357.0.ipa
 */

import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { parseArgs } from "node:util";

const EXPERIMENT_STRING = "2026-11-phoenix-app-access";
const LAUNCH_CLIENT_SYMBOL = "_$sSo14NSUserDefaultsC20ExtensionCommonSwiftE19phoenixLaunchClientSSSgvgZ";

const td = new TextDecoder("utf-8");
const te = new TextEncoder();

function view(bytes) {
    return new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
}

function byteSequenceOffsets(haystack, needle) {
    const out = [];
    const buf = Buffer.from(haystack.buffer, haystack.byteOffset, haystack.byteLength);
    const pat = Buffer.from(needle.buffer, needle.byteOffset, needle.byteLength);
    let pos = 0;
    while (pos <= buf.length - pat.length) {
        const idx = buf.indexOf(pat, pos);
        if (idx < 0) break;
        out.push(idx);
        pos = idx + 1;
    }
    return out;
}

function parseMachO64(bytes) {
    const dv = view(bytes);
    if (bytes.length < 32 || dv.getUint32(0, true) !== 0xfeedfacf) {
        throw new Error("Expected a 64-bit little-endian Mach-O binary.");
    }
    const ncmds = dv.getUint32(16, true);
    let off = 32;
    const sections = [];
    let textVmAddr = 0;
    let symoff = 0;
    let nsyms = 0;
    let stroff = 0;
    let cryptid = 0;
    let functionStarts = null;

    for (let i = 0; i < ncmds; i++) {
        const cmd = dv.getUint32(off, true);
        const cmdsize = dv.getUint32(off + 4, true);
        if (cmd === 0x19) {
            // LC_SEGMENT_64
            const segname = td.decode(bytes.subarray(off + 8, off + 24)).replace(/\0+$/, "");
            if (segname === "__TEXT") {
                textVmAddr = Number(dv.getBigUint64(off + 24, true));
            }
            const nsects = dv.getUint32(off + 64, true);
            let sOff = off + 72;
            for (let j = 0; j < nsects; j++) {
                const sect = td.decode(bytes.subarray(sOff, sOff + 16)).replace(/\0+$/, "");
                const seg = td.decode(bytes.subarray(sOff + 16, sOff + 32)).replace(/\0+$/, "");
                const addr = Number(dv.getBigUint64(sOff + 32, true));
                const size = Number(dv.getBigUint64(sOff + 40, true));
                const fileoff = dv.getUint32(sOff + 48, true);
                const slice =
                    fileoff > 0 && fileoff + size <= bytes.length
                        ? bytes.subarray(fileoff, fileoff + size)
                        : new Uint8Array(0);
                sections.push({ seg, sect, addr, size, fileoff, bytes: slice });
                sOff += 80;
            }
        } else if (cmd === 0x02) {
            // LC_SYMTAB
            symoff = dv.getUint32(off + 8, true);
            nsyms = dv.getUint32(off + 12, true);
            stroff = dv.getUint32(off + 16, true);
        } else if (cmd === 0x26) {
            // LC_FUNCTION_STARTS
            const dataoff = dv.getUint32(off + 8, true);
            const datasize = dv.getUint32(off + 12, true);
            functionStarts = bytes.subarray(dataoff, dataoff + datasize);
        } else if (cmd === 0x2c) {
            // LC_ENCRYPTION_INFO_64
            cryptid = dv.getUint32(off + 16, true);
        }
        off += cmdsize;
    }

    function vmToFileOffset(vmAddr) {
        for (const s of sections) {
            if (vmAddr >= s.addr && vmAddr < s.addr + s.size && s.fileoff > 0) {
                return s.fileoff + (vmAddr - s.addr);
            }
        }
        throw new Error(`Could not map VM address 0x${vmAddr.toString(16)} to file offset.`);
    }

    function findSymbolVm(targetName) {
        for (let i = 0; i < nsyms; i++) {
            const nOff = symoff + i * 16;
            const strx = dv.getUint32(nOff, true);
            if (strx === 0 || stroff + strx >= bytes.length) continue;
            const end = bytes.indexOf(0, stroff + strx);
            const name = td.decode(bytes.subarray(stroff + strx, end));
            if (name === targetName) {
                return Number(dv.getBigUint64(nOff + 8, true));
            }
        }
        return -1;
    }

    return { sections, textVmAddr, cryptid, functionStarts, vmToFileOffset, findSymbolVm };
}

function findFunctionStartFromTable(functionStarts, textVmAddr, targetVm) {
    if (!functionStarts) {
        throw new Error("Mach-O binary is missing LC_FUNCTION_STARTS.");
    }
    const starts = [];
    let address = textVmAddr;
    for (let offset = 0; offset < functionStarts.length && functionStarts[offset]; ) {
        let delta = 0;
        let shift = 0;
        let byte;
        do {
            byte = functionStarts[offset++];
            delta += (byte & 0x7f) * 2 ** shift;
            shift += 7;
        } while (byte & 0x80);
        address += delta;
        starts.push(address);
    }

    let low = 0;
    let high = starts.length;
    while (low < high) {
        const mid = (low + high) >> 1;
        if (starts[mid] <= targetVm) low = mid + 1;
        else high = mid;
    }
    const idx = low - 1;
    if (idx < 0) throw new Error("Reference has no containing function in LC_FUNCTION_STARTS.");
    return starts[idx];
}

function findArm64References(codeSec, targets) {
    const dv = view(codeSec.bytes);
    const refs = [];
    for (let o = 0; o <= dv.byteLength - 8; o += 4) {
        const insn = dv.getUint32(o, true);
        if (((insn & 0x9f000000) >>> 0) !== 0x90000000) continue; // ADRP
        const pc = codeSec.addr + o;
        const imm = ((insn >>> 5) & 0x7ffff) * 4 + ((insn >>> 29) & 3);
        const disp = (imm << 11) >> 11;
        const page = pc - (pc % 4096) + disp * 4096;
        const reg = insn & 31;
        const end = Math.min(o + 16, dv.byteLength - 4);
        for (let next = o + 4; next <= end; next += 4) {
            const partner = dv.getUint32(next, true);
            if (((partner >>> 5) & 31) !== reg) continue;
            const opcode = (partner & 0xffc00000) >>> 0;
            const off12 = (partner >>> 10) & 0xfff;
            const target = page + (opcode === 0xf9400000 ? off12 * 8 : off12);
            if ((opcode === 0x91000000 || opcode === 0xf9400000) && targets.has(target)) {
                refs.push({ start: pc, end: codeSec.addr + next + 4, target });
                break;
            }
        }
    }
    return refs;
}

function patchPhoenixFatClient(bytes) {
    const macho = parseMachO64(bytes);
    if (macho.cryptid !== 0) {
        throw new Error(`PhoenixFatClient is encrypted (cryptid=${macho.cryptid}). Provide a decrypted IPA.`);
    }
    const codeSec = macho.sections.find(s => s.seg === "__TEXT" && s.sect === "__text");
    if (!codeSec || !macho.functionStarts) {
        throw new Error("Missing __TEXT,__text or LC_FUNCTION_STARTS in PhoenixFatClient.");
    }

    const needle = te.encode(EXPERIMENT_STRING);
    const strAddrs = new Set();
    for (const s of macho.sections) {
        if (s.seg === "__TEXT" && s.sect === "__text") continue;
        for (const o of byteSequenceOffsets(s.bytes, needle)) {
            strAddrs.add(s.addr + o);
        }
    }
    if (!strAddrs.size) {
        throw new Error(`Experiment string "${EXPERIMENT_STRING}" not found in PhoenixFatClient.`);
    }

    const slots = new Set();
    for (const s of macho.sections) {
        if (s.seg === "__TEXT" && s.sect === "__text") continue;
        if (s.bytes.length < 16) continue;
        const dv = view(s.bytes);
        const align = (8 - (s.addr % 8)) % 8;
        for (let o = align; o <= dv.byteLength - 16; o += 8) {
            if (dv.getUint32(o + 8, true) !== needle.length || dv.getUint32(o + 12, true) !== 0) continue;
            const raw = dv.getBigUint64(o, true);
            const candidates = [Number(raw), Number(raw & 0xfffffffffn), Number(raw & 0x7ffffffffffn)];
            if (candidates.some(c => strAddrs.has(c))) {
                slots.add(s.addr + o);
            }
        }
    }
    if (!slots.size) {
        throw new Error(`Experiment table slot not found for "${EXPERIMENT_STRING}".`);
    }

    const refs = findArm64References(codeSec, slots);
    if (!refs.length) {
        throw new Error(`No ARM64 function references experiment "${EXPERIMENT_STRING}".`);
    }

    let fnStart;
    for (const ref of refs) {
        const start = findFunctionStartFromTable(macho.functionStarts, macho.textVmAddr, ref.start);
        if (fnStart !== undefined && fnStart !== start) {
            throw new Error(`Multiple functions reference "${EXPERIMENT_STRING}".`);
        }
        fnStart = start;
    }

    const fo = macho.vmToFileOffset(fnStart);
    const dv = view(bytes);
    dv.setUint32(fo, 0x52800020, true); // mov w0, #1
    dv.setUint32(fo + 4, 0xd65f03c0, true); // ret
    return { vm: fnStart, fileOffset: fo };
}

function patchDiscordExtensionShared(bytes) {
    const macho = parseMachO64(bytes);
    if (macho.cryptid !== 0) {
        throw new Error(`DiscordExtensionShared is encrypted (cryptid=${macho.cryptid}).`);
    }
    const symVm = macho.findSymbolVm(LAUNCH_CLIENT_SYMBOL);
    if (symVm <= 0) {
        throw new Error(`Symbol ${LAUNCH_CLIENT_SYMBOL} not found in DiscordExtensionShared.`);
    }
    const fo = macho.vmToFileOffset(symVm);
    const dv = view(bytes);
    // Return Swift Optional<String>.some("phoenix") in x0/x1:
    // x0 = 0x0078696e656f6870 ("phoenix\0"), x1 = 0xe700000000000000 (small UTF-8 string len 7)
    const insns = [
        0xd28d0e00, // movz x0, #0x6870
        0xf2acade0, // movk x0, #0x656f, lsl #16
        0xf2cd2dc0, // movk x0, #0x696e, lsl #32
        0xf2e00f00, // movk x0, #0x0078, lsl #48
        0xd2fce001, // movz x1, #0xe700, lsl #48
        0xd65f03c0  // ret
    ];
    for (let i = 0; i < insns.length; i++) {
        dv.setUint32(fo + i * 4, insns[i], true);
    }
    return { vm: symVm, fileOffset: fo };
}

function unzipIpa(ipaPath, destDir) {
    if (process.platform === "win32") {
        execFileSync("powershell.exe", [
            "-NoProfile",
            "-Command",
            `Add-Type -AssemblyName System.IO.Compression.FileSystem; [System.IO.Compression.ZipFile]::ExtractToDirectory('${ipaPath.replace(/'/g, "''")}', '${destDir.replace(/'/g, "''")}')`
        ]);
    } else {
        execFileSync("unzip", ["-q", ipaPath, "-d", destDir]);
    }
}

function zipIpa(srcDir, outPath) {
    if (process.platform === "win32") {
        execFileSync("powershell.exe", [
            "-NoProfile",
            "-Command",
            `if (Test-Path '${outPath.replace(/'/g, "''")}') { Remove-Item -Force '${outPath.replace(/'/g, "''")}' }; Add-Type -AssemblyName System.IO.Compression.FileSystem; [System.IO.Compression.ZipFile]::CreateFromDirectory('${srcDir.replace(/'/g, "''")}', '${outPath.replace(/'/g, "''")}', [System.IO.Compression.CompressionLevel]::Optimal, $false)`
        ]);
    } else {
        execFileSync("zip", ["-qr", outPath, "Payload"], { cwd: srcDir });
    }
}

function main() {
    const { values } = parseArgs({
        options: {
            input: { type: "string", short: "i" },
            output: { type: "string", short: "o" },
            help: { type: "boolean", short: "h" }
        }
    });
    if (values.help || !values.input) {
        console.log("Usage: node ios/patch_ipa.mjs --input Discord-357.0-Decrypted.ipa [--output DiscordPhoenix.ipa]");
        process.exit(values.help ? 0 : 1);
    }

    const inputPath = resolve(values.input);
    const outputPath = resolve(values.output ?? "DiscordPhoenix.ipa");
    const workDir = mkdtempSync(join(tmpdir(), "discord-phoenix-ios-"));

    try {
        console.log("Extracting IPA…");
        unzipIpa(inputPath, workDir);

        const fatClientPath = join(workDir, "Payload", "Discord.app", "Frameworks", "PhoenixFatClient.framework", "PhoenixFatClient");
        const extSharedPath = join(workDir, "Payload", "Discord.app", "Frameworks", "DiscordExtensionShared.framework", "DiscordExtensionShared");

        const fatBytes = new Uint8Array(readFileSync(fatClientPath));
        const fatRes = patchPhoenixFatClient(fatBytes);
        writeFileSync(fatClientPath, fatBytes);
        console.log(`Patched PhoenixFatClient access gate at VM 0x${fatRes.vm.toString(16)} (offset 0x${fatRes.fileOffset.toString(16)})`);

        const extBytes = new Uint8Array(readFileSync(extSharedPath));
        const extRes = patchDiscordExtensionShared(extBytes);
        writeFileSync(extSharedPath, extBytes);
        console.log(`Patched DiscordExtensionShared phoenixLaunchClient at VM 0x${extRes.vm.toString(16)} (offset 0x${extRes.fileOffset.toString(16)})`);

        console.log("Repacking IPA…");
        zipIpa(workDir, outputPath);
        console.log(`Done: ${outputPath}`);
    } finally {
        rmSync(workDir, { recursive: true, force: true });
    }
}

main();
