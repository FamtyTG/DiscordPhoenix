# Android (ARM64 APK)

Готовый пропатченный **`DiscordPhoenix.apk`** (`arm64-v8a`, пакет `com.discord.phoenix`) с кастомной иконкой в стиле Discord можно скачать напрямую в [GitHub Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest).

## Особенности сборки
- **Пакет `com.discord.phoenix`** — устанавливается рядом с обычным Discord без удаления и конфликтов.
- **Пропатчен нативный ARM64 ELF (`lib/arm64-v8a/libapp.so`)** — функция проверки флага `2026-11-phoenix-app-access` возвращает `Some(true)` (`mov w0, #1; ret`).
- **Патч `classes.dex` (`PhoenixLaunch`)** — по умолчанию запускается режим `"phoenix"`, контрольные суммы DEX (`SHA-1` и `Adler32`) пересчитаны.
- **Все `.so` сохранены без сжатия** — совместимо с Android 11–16.
- **Кастомная иконка** — заменены все 12 слоёв (`xhdpi` / `xxhdpi` / `xxxhdpi`: adaptive foreground, square, round) из [assets/discord-phoenix-icon.png](../assets/discord-phoenix-icon.png).
- **Подпись** — APK Signature Scheme v2 (`APK Sig Block 42`).

## Важно про 2FA (Passkey)
При входе по **Passkey / отпечатку** Google Play Services проверяет криптографическую подпись APK по `discord.com/.well-known/assetlinks.json` и выдаст `RP ID cannot be validated`.
На экране 2FA нажмите **«Другой способ»** и войдите через **6-значный код из приложения-аутентификатора (TOTP)**, **резервный код** или **SMS** — после входа сессия сохраняется.

## Сборка с нуля
Для самостоятельной сборки Android APK из свежих сплитов Discord Alpha используется Node.js 24+ и [Vendicated/DiscordPhoenixPatcher](https://github.com/Vendicated/DiscordPhoenixPatcher):

```sh
node scripts/patchAndroid.ts --architecture arm64_v8a --density xxhdpi --language en --package com.discord.phoenix --output DiscordPhoenix.apk
```
