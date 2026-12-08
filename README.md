<div align="center">

<img src="assets/discord-phoenix-icon.png" alt="Discord Phoenix" width="128" height="128" />

# Discord Phoenix — Windows, Android & iOS

Открытый установщик и набор патчеров для нативного клиента **Discord Phoenix** под **Windows (x64)**, **Android (ARM64)** и **iOS (ARM64)**.

[![License: MIT](https://img.shields.io/badge/License-MIT-5865F2?style=for-the-badge)](LICENSE)
[![Release](https://img.shields.io/github/v/release/FamtyTG/DiscordPhoenix?style=for-the-badge&color=ff6b2b&label=Download)](https://github.com/FamtyTG/DiscordPhoenix/releases/latest)
[![Windows](https://img.shields.io/badge/Windows-x64-0078D6?style=for-the-badge)](#windows-x64)
[![Android](https://img.shields.io/badge/Android-ARM64-3DDC84?style=for-the-badge)](#android-arm64)
[![iOS](https://img.shields.io/badge/iOS-ARM64-000000?style=for-the-badge)](#ios-arm64)

</div>

---

## Что это за проект

Discord тестирует **Phoenix** — полностью переписанный нативный клиент, который работает ощутимо быстрее обычного, но по умолчанию закрыт заглушкой **«No Access»**.

В этом репозитории собраны инструменты и готовые сборки под все основные платформы — без возни с Node.js, консолью и ручными патчами:

| Платформа | Что в релизе | Особенности |
| :--- | :--- | :--- |
| **Windows (x64)** | [`DiscordPhoenixInstaller.exe`](https://github.com/FamtyTG/DiscordPhoenix/releases/latest) | Нативный тёмный GUI на Go (~7.3 МБ), сам качает свежую сборку с серверов Discord, патчит доступ + Experiments, ставит ярлыки и автозагрузку |
| **Android (ARM64)** | [`DiscordPhoenix.apk`](https://github.com/FamtyTG/DiscordPhoenix/releases/latest) | Готовый подписанный APK (v2) с пакетом `com.discord.phoenix` и фирменной иконкой — ставится рядом с обычным Discord |
| **iOS (ARM64)** | [`DiscordPhoenix-357.0.ipa`](https://github.com/FamtyTG/DiscordPhoenix/releases/latest) + [`ios/patch_ipa.mjs`](ios/patch_ipa.mjs) | Пропатченный Mach-O (`PhoenixFatClient` + `DiscordExtensionShared`) — запускается сразу в Phoenix даже при бесплатном сайдлоадинге |

---

## Скачать готовые файлы

Все готовые файлы доступны на странице **[GitHub Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest)**:

- **`DiscordPhoenixInstaller.exe`** — установщик для Windows x64
- **`DiscordPhoenix.apk`** — готовый APK для Android (`arm64-v8a`)
- **`DiscordPhoenix-357.0.ipa`** — пропатченный IPA для iPhone (установка через Sideloadly / SideStore / TrollStore / Feather)
- **`DiscordPhoenixIcon.png`** — иконка 1024×1024 для Sideloadly

---

## Windows (x64)

Нативный установщик на Go с тёмным Win32-интерфейсом в стиле Discord и поддержкой DPI:

- Запрашивает актуальный манифест напрямую с `updates.discord.com` и скачивает `full.distro` с официального CDN Discord (`development.dl2.discordapp.net`) с проверкой **SHA-256**.
- Патчит PE64-бинарник `DiscordDevelopment.exe`:
  - снимает заглушку доступа `2026-11-phoenix-app-access` (поддерживает и классические сборки, и свежие `2.0.101024+` с заинлайненной строкой);
  - опционально включает вкладку **Experiments** в настройках.
- По галочкам: удаляет старый Discord, создаёт ярлыки на рабочем столе и в меню «Пуск», добавляет в автозагрузку и запускает клиент.

### Сборка Windows-установщика из исходников

Нужен только [Go 1.22+](https://go.dev/dl/):

```powershell
.\build.ps1
```

Или вручную:

```powershell
go build -trimpath -ldflags="-H windowsgui -s -w" -o DiscordPhoenixInstaller.exe .
```

Поддерживается и CLI-режим:

```powershell
.\DiscordPhoenixInstaller.exe --cli --output "$env:LOCALAPPDATA\DiscordPhoenix" --shortcuts --startup --launch
```

---

## Android (ARM64)

1. Скачайте **`DiscordPhoenix.apk`** из [Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest) и установите на телефон.
2. Пакет переименован в `com.discord.phoenix`, поэтому ставится рядом с обычным Discord и не затирает его.
3. Подробнее о структуре сборки см. в [`android/README.md`](android/README.md).

---

## iOS (ARM64)

### Установка готового IPA
1. Скачайте **`DiscordPhoenix-357.0.ipa`** и **`DiscordPhoenixIcon.png`** из [Releases](https://github.com/FamtyTG/DiscordPhoenix/releases/latest).
2. Установите через **Sideloadly** (с Windows/macOS), **SideStore**, **Feather** или **TrollStore**.
   - В Sideloadly рекомендуется открыть **Advanced Options** → указать имя `Discord Phoenix`, выбрать `DiscordPhoenixIcon.png` и оставить **Use automatic bundle ID**, чтобы клиент встал рядом с обычным Discord.

### Патчинг своего расшифрованного `.ipa`
В репозитории лежит полностью автономный скрипт [`ios/patch_ipa.mjs`](ios/patch_ipa.mjs) (без внешних npm-зависимостей, нужен только Node.js 22+):

```sh
node ios/patch_ipa.mjs --input Discord-357.0-Decrypted.ipa --output DiscordPhoenix.ipa
```

Что делает скрипт:
1. В `PhoenixFatClient.framework/PhoenixFatClient` динамически находит функцию проверки `2026-11-phoenix-app-access` через `__RODATA,__const` / `__DATA_CONST,__const` / `__TEXT,__unwind_info` и патчит на `mov w0, #1; ret`.
2. В `DiscordExtensionShared.framework/DiscordExtensionShared` находит `NSUserDefaults.phoenixLaunchClient.getter` по таблице символов `LC_SYMTAB` и возвращает Swift small-строку `Optional("phoenix")` напрямую в регистрах `x0`/`x1` (запускается даже без App Group при бесплатном сайдлоадинге).

---

## Безопасность и частые вопросы

### Почему это безопасно
- **Только официальные бинарники Discord.** Windows-установщик скачивает пакет напрямую с серверов Discord и сверяет `SHA-256`. В iOS и Android пропатчены чистые дампы без сторонних `.dylib` и модов.
- **Минимальный патч.** Изменяются только байты проверки флага доступа (и опционально Experiments / переключатель запуска Phoenix).
- **100% Open Source.** Весь исходный код лежит прямо в этом репозитории под лицензией MIT — вы можете проверить каждую строку и собрать бинарник самостоятельно.

### Почему на VirusTotal может сработать Bkav Pro
`DiscordPhoenixInstaller.exe` собран на Go без платного сертификата цифровой подписи и выполняет штатные действия установщика (скачивание файла, запись ярлыка в автозагрузку). Мелкие эвристические антивирусы вроде **Bkav Pro** регулярно дают ложное срабатывание (`W32.Malware.*`) на неподписанные Go-программы. Крупные антивирусы (Defender, Kaspersky, ESET, Bitdefender, Malwarebytes) чистые, а сам `.exe` всегда можно пересобрать из исходников командой `.\build.ps1`.

### Ошибка `RP ID cannot be validated` при входе (2FA) на Android / iOS
Это системная проверка **Passkey / ключа безопасности** со стороны Google Play Services / Apple (сверяется официальная подпись приложения из магазина). На экране двухфакторки просто выберите **«Другой способ»** и войдите через **6-значный код из приложения-аутентификатора (TOTP)**, **резервный код** или **SMS** — после входа сессия сохранится.

---

## Лицензия и благодарности

Распространяется под лицензией **[MIT License](LICENSE)** — Copyright (c) 2026 **FamtyTG**.

Отдельная благодарность автору [Vendicated/DiscordPhoenixPatcher](https://github.com/Vendicated/DiscordPhoenixPatcher) за оригинальное исследование алгоритма патчинга Discord Phoenix.
