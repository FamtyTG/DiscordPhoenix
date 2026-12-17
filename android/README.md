# Android (ARM64 APK)

Download `DiscordPhoenix.apk` from [Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest).

## What is patched

- Package ID changed to `com.discord.phoenix` so it installs next to regular Discord without conflict.
- `lib/arm64-v8a/libapp.so`: the `2026-11-phoenix-app-access` check is patched to `mov w0, #1; ret` (`20008052c0035fd6`).
- `lib/arm64-v8a/libapp.so`: the 14-day build expiry timer is disabled (`BuildExpiryConfig::state()` returns `Active` via `str wzr, [x8, #0]; ret`, and `BuildExpiryConfig::next_transition_ms()` returns `None` via `mov x0, xzr; ret`). See `patch_apk_expiry.mjs`.
- `classes*.dex`: `PhoenixLaunch` defaults to `"phoenix"`, with updated DEX SHA-1 and Adler32 checksums.
- Native `.so` libraries are stored uncompressed (method 0) and 4KB page-aligned for Android 11+ compatibility.
- All 12 launcher icon PNGs (`xhdpi`, `xxhdpi`, `xxxhdpi` adaptive foreground, square, and round) are replaced with `assets/discord-phoenix-icon.png`.
- Signed with APK Signature Scheme v2 + v3.

## 2FA note

Passkey / biometric 2FA fails on any re-signed Android APK with `RP ID cannot be validated` because Google Play Services checks the signing certificate against `discord.com/.well-known/assetlinks.json`. Use an authenticator app (TOTP), backup code, or SMS instead.

## Building from scratch

Requires Node.js 24+ and [Vendicated/DiscordPhoenixPatcher](https://github.com/Vendicated/DiscordPhoenixPatcher):

```sh
node scripts/patchAndroid.ts --architecture arm64_v8a --density xxhdpi --language en --package com.discord.phoenix --output DiscordPhoenix.apk
```
