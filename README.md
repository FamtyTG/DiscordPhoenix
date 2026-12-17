# DiscordPhoenix

<img src="assets/discord-phoenix-icon.png" alt="Discord Phoenix icon" width="72" align="right" />

Installer and binary patchers for Discord's native Phoenix client on Windows (x64), Android (ARM64), and iOS (ARM64).

Discord ships Phoenix behind the `2026-11-phoenix-app-access` flag. This repo gives you a standalone Windows installer (written in Go, no Node.js required), a standalone iOS Mach-O patcher for decrypted IPAs, and prebuilt release files so you do not have to run scripts by hand.

## Downloads

Prebuilt binaries are in [Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest):

- `DiscordPhoenixInstaller.exe`: Windows x64 GUI/CLI installer
- `DiscordPhoenix.apk`: Android `arm64-v8a` APK (`com.discord.phoenix`, installs alongside stock Discord)
- `DiscordPhoenix-357.0.ipa`: patched iOS 357.0 IPA for Sideloadly, SideStore, Feather, or TrollStore
- `DiscordPhoenixIcon.png`: 1024x1024 icon if you want to override `Assets.car` in Sideloadly

## Windows

Run `DiscordPhoenixInstaller.exe`. It queries Discord's manifest at `updates.discord.com`, downloads the official `full.distro` archive from `development.dl2.discordapp.net`, checks the SHA-256 hash, decompresses Brotli/TAR, and patches `DiscordDevelopment.exe` in place.

What gets patched in `DiscordDevelopment.exe`:
- The `2026-11-phoenix-app-access` evaluator is replaced with `mov al, 1; ret` (`b0 01 c3`). Supports older `.rdata` slot builds, `2.0.101024+` inlined builds, and `2.0.101686+` header-prefixed descriptor structs.
- The 14-day build expiry timer is disabled by replacing the embedded `.rdata` `commit_time` timestamp with `4102444800` (2100-01-01 UTC).
- Optional: enables the Experiments panel in Settings (can be unchecked in the GUI or skipped with `--no-experiments`).

The installer can also remove stock Discord, create Desktop/Start Menu shortcuts, and add the client to Windows startup.

### Build from source

Requires Go 1.22+:

```powershell
.\build.ps1
```

Or manually:

```powershell
go build -trimpath -ldflags="-H windowsgui -s -w" -o DiscordPhoenixInstaller.exe .
```

CLI mode is supported too:

```powershell
.\DiscordPhoenixInstaller.exe --cli --output "$env:LOCALAPPDATA\DiscordPhoenix" --shortcuts --startup --launch
```

## Android

Install `DiscordPhoenix.apk` from [Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest). Because the package name is changed to `com.discord.phoenix`, it installs side by side with regular Discord.

See [android/README.md](android/README.md) for patch details and build notes.

## iOS

### Installing the prebuilt IPA

1. Grab `DiscordPhoenix-357.0.ipa` and `DiscordPhoenixIcon.png` from [Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest).
2. Sideload with Sideloadly, SideStore, Feather, or TrollStore.
3. In Sideloadly, open Advanced Options, set App Name to `Discord Phoenix`, drop in `DiscordPhoenixIcon.png`, and leave automatic Bundle ID enabled so it does not overwrite regular Discord.

### Patching your own decrypted IPA

`ios/patch_ipa.mjs` has no npm dependencies and runs on Node.js 22+:

```sh
node ios/patch_ipa.mjs --input Discord-357.0-Decrypted.ipa --output DiscordPhoenix.ipa
```

It modifies two ARM64 Mach-O binaries inside the IPA without hardcoded offsets:
1. `Frameworks/PhoenixFatClient.framework/PhoenixFatClient`: finds the `2026-11-phoenix-app-access` evaluator via `__RODATA`/`__DATA_CONST`/`LC_FUNCTION_STARTS` and writes `mov w0, #1; ret` (`52800020 d65f03c0`).
2. `Frameworks/DiscordExtensionShared.framework/DiscordExtensionShared`: locates `NSUserDefaults.phoenixLaunchClient.getter` in `LC_SYMTAB` and returns Swift small-string `Optional("phoenix")` directly in `x0`/`x1`. That lets Phoenix boot even when sideloaded with a free Apple ID where App Group `UserDefaults` returns `nil`.

## Notes and known quirks

**2FA Passkey error (`RP ID cannot be validated`) on Android and iOS.**
Google Play Services and iOS validate Passkeys against the app's official store signature (`assetlinks.json` / Associated Domains). Any re-signed APK or sideloaded IPA will fail Passkey login. Tap "Use another method" on the 2FA screen and log in with a 6-digit authenticator code (TOTP), backup code, or SMS. Your session stays logged in afterwards.

**Antivirus false positives on Windows.**
`DiscordPhoenixInstaller.exe` is an unsigned Go binary that downloads files and optionally writes a startup registry key. Heuristic engines like Bkav Pro on VirusTotal often flag unsigned Go binaries (`W32.Malware.*`). All source code is in this repo, so you can read it and compile your own `.exe` with `.\build.ps1`.

**Security.**
The Windows installer pulls directly from Discord's official CDN and verifies SHA-256 before extracting. The Android and iOS builds are patched from clean dumps with no third-party `.dylib` or client mods injected.

## License

MIT License. Copyright (c) 2026 FamtyTG. See [LICENSE](LICENSE).

Original Phoenix binary patching research by [Vendicated/DiscordPhoenixPatcher](https://github.com/Vendicated/DiscordPhoenixPatcher).
