package patcher

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

const createNoWindow = 0x08000000

// InstallOptions configures the Discord Phoenix installation.
type InstallOptions struct {
	InstallDir        string
	EnableExperiments bool
	RemoveOldDiscord  bool
	CreateShortcuts   bool
	AddToStartup      bool
	LaunchAfter       bool

	OnStatus   func(status string)
	OnProgress func(percent int)
	OnLog      func(line string)
}

// InstallResult holds the outcome of a completed installation.
type InstallResult struct {
	Version        string
	InstallDir     string
	ExecutablePath string
}

// DefaultInstallDir returns %LOCALAPPDATA%\DiscordPhoenix.
func DefaultInstallDir() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		home, _ := os.UserHomeDir()
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	return filepath.Join(localAppData, "DiscordPhoenix")
}

// Install downloads, verifies, patches, and installs Discord Phoenix on Windows x64.
func Install(ctx context.Context, opts InstallOptions) (*InstallResult, error) {
	logf := func(format string, args ...any) {
		if opts.OnLog != nil {
			opts.OnLog(fmt.Sprintf(format, args...))
		}
	}
	setStatus := func(s string) {
		if opts.OnStatus != nil {
			opts.OnStatus(s)
		}
	}
	setProgress := func(pct int) {
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		if opts.OnProgress != nil {
			opts.OnProgress(pct)
		}
	}

	installDir := strings.TrimSpace(opts.InstallDir)
	if installDir == "" {
		installDir = DefaultInstallDir()
	}
	installDir, err := filepath.Abs(installDir)
	if err != nil {
		return nil, fmt.Errorf("некорректный путь установки: %w", err)
	}

	// 1. Fetch manifest (0-5%)
	setStatus("Поиск последней сборки Discord Phoenix…")
	setProgress(2)
	logf("Запрос манифеста Discord Phoenix (win/x64)...")
	pkg, err := GetLatestPackage(ctx)
	if err != nil {
		return nil, err
	}
	logf("Найдена версия %s (%.1f МБ)", pkg.Version, float64(pkg.Size)/(1024*1024))
	setProgress(5)

	// 2. Download & decompress Brotli -> temp TAR (5-60%)
	tempDir, err := os.MkdirTemp("", "discord-phoenix-installer-*")
	if err != nil {
		return nil, fmt.Errorf("не удалось создать временную папку: %w", err)
	}
	defer os.RemoveAll(tempDir)

	tarPath := filepath.Join(tempDir, "full.tar")
	setStatus(fmt.Sprintf("Скачивание Discord Phoenix %s…", pkg.Version))
	logf("Скачивание и распаковка Brotli-архива...")

	err = DownloadAndDecompress(ctx, pkg, tarPath, func(completed, total int64) {
		if total > 0 {
			pct := 5 + int((completed*55)/total)
			setProgress(pct)
			setStatus(fmt.Sprintf("Скачивание: %.1f / %.1f МБ", float64(completed)/(1024*1024), float64(total)/(1024*1024)))
		}
	})
	if err != nil {
		return nil, err
	}
	logf("SHA-256 контрольная сумма подтверждена.")
	setProgress(62)

	// 3. Extract TAR and patch executable in staging dir (62-85%)
	parentDir := filepath.Dir(installDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return nil, fmt.Errorf("не удалось создать родительскую папку %s: %w", parentDir, err)
	}
	stagingRoot, err := os.MkdirTemp(parentDir, ".discord-phoenix-staging-*")
	if err != nil {
		return nil, fmt.Errorf("не удалось создать временную папку установки: %w", err)
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			os.RemoveAll(stagingRoot)
		}
	}()

	stagingApp := filepath.Join(stagingRoot, "app")
	if err := os.MkdirAll(stagingApp, 0o755); err != nil {
		return nil, err
	}

	setStatus("Распаковка и патчинг Discord Phoenix…")
	exeName, err := extractAndPatchTar(ctx, tarPath, stagingApp, opts.EnableExperiments, func(pct int) {
		setProgress(62 + (pct*23)/100)
	}, logf)
	if err != nil {
		return nil, err
	}
	setProgress(86)

	// 4. Stop running Discord processes
	setStatus("Остановка запущенных процессов Discord…")
	stopDiscordProcesses(logf)

	// 5. Optional: Uninstall old Discord
	if opts.RemoveOldDiscord {
		setStatus("Удаление старого клиента Discord…")
		uninstallOldDiscord(logf)
	}
	setProgress(90)

	// 6. Swap staging directory into installDir
	setStatus("Завершение установки файлов…")
	backupDir := filepath.Join(stagingRoot, "previous")
	replacing := false
	if _, statErr := os.Stat(installDir); statErr == nil {
		replacing = true
		if err := os.Rename(installDir, backupDir); err != nil {
			return nil, fmt.Errorf("не удалось заменить существующую папку %s (убедитесь, что Discord закрыт): %w", installDir, err)
		}
	}
	if err := os.Rename(stagingApp, installDir); err != nil {
		if replacing {
			if restoreErr := os.Rename(backupDir, installDir); restoreErr != nil {
				keepBackup = true
				return nil, fmt.Errorf("ошибка установки (%v) и восстановления (%v); резервная копия в %s", err, restoreErr, backupDir)
			}
		}
		return nil, fmt.Errorf("не удалось переместить файлы в %s: %w", installDir, err)
	}
	logf("Файлы установлены в %s", installDir)
	setProgress(94)

	exePath := filepath.Join(installDir, exeName)

	// 7. Shortcuts
	if opts.CreateShortcuts {
		setStatus("Создание ярлыков…")
		if err := createWindowsShortcuts(exePath, installDir); err != nil {
			logf("Предупреждение: не удалось создать часть ярлыков: %v", err)
		} else {
			logf("Ярлыки созданы на рабочем столе и в меню «Пуск».")
		}
	}

	// 8. Startup
	if opts.AddToStartup {
		setStatus("Добавление в автозагрузку Windows…")
		if err := addToWindowsStartup(exePath); err != nil {
			logf("Предупреждение: не удалось добавить в автозагрузку: %v", err)
		} else {
			logf("Discord Phoenix добавлен в автозагрузку Windows.")
		}
	}
	setProgress(98)

	// 9. Launch
	if opts.LaunchAfter {
		setStatus("Запуск Discord Phoenix…")
		if err := LaunchExecutable(exePath); err != nil {
			logf("Предупреждение: не удалось автоматически запустить клиент: %v", err)
		} else {
			logf("Discord Phoenix запущен.")
		}
	}

	setProgress(100)
	setStatus(fmt.Sprintf("Готово! Discord Phoenix %s установлен.", pkg.Version))

	return &InstallResult{
		Version:        pkg.Version,
		InstallDir:     installDir,
		ExecutablePath: exePath,
	}, nil
}

func extractAndPatchTar(
	ctx context.Context,
	tarPath string,
	destDir string,
	enableExperiments bool,
	onPercent func(int),
	logf func(string, ...any),
) (string, error) {
	f, err := os.Open(tarPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	totalSize := st.Size()

	tr := tar.NewReader(f)
	seen := make(map[string]struct{})
	var foundExe string

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("ошибка чтения TAR-архива: %w", err)
		}

		if hdr.Name == "delta_manifest.json" {
			continue
		}
		if (hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA) || !strings.HasPrefix(hdr.Name, "files/") {
			continue
		}

		rel := strings.TrimPrefix(hdr.Name, "files/")
		parts := strings.Split(rel, "/")
		for _, p := range parts {
			if p == "" || p == "." || p == ".." || strings.HasSuffix(p, " ") || strings.HasSuffix(p, ".") {
				return "", fmt.Errorf("небезопасный путь в архиве: %s", rel)
			}
		}
		if strings.ContainsAny(rel, "\\:\x00") {
			return "", fmt.Errorf("некорректные символы в пути: %s", rel)
		}
		if _, dup := seen[rel]; dup {
			return "", fmt.Errorf("дублирующийся файл в архиве: %s", rel)
		}
		seen[rel] = struct{}{}

		outPath := filepath.Join(append([]string{destDir}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return "", err
		}

		if rel == "DiscordDevelopment.exe" || rel == "Discord.exe" {
			foundExe = rel
			logf("Чтение и патчинг %s...", rel)
			exeBytes, err := io.ReadAll(tr)
			if err != nil {
				return "", fmt.Errorf("ошибка чтения %s: %w", rel, err)
			}

			patchOff, err := PatchPhoenixHost(exeBytes)
			if err != nil {
				return "", fmt.Errorf("не удалось пропатчить %s: %w", rel, err)
			}
			logf("Доступ Phoenix разблокирован (offset 0x%X).", patchOff)

			if expOff, expErr := PatchBuildExpiry(exeBytes); expErr != nil {
				logf("Предупреждение: не удалось отключить таймер истечения сборки: %v", expErr)
			} else {
				logf("Таймер истечения сборки отключён (offset 0x%X).", expOff)
			}

			if enableExperiments {
				if expErr := PatchExperimentSettings(exeBytes); expErr != nil {
					logf("Предупреждение: не удалось включить Experiments: %v", expErr)
				} else {
					logf("Вкладка Experiments в настройках включена.")
				}
			}

			if err := os.WriteFile(outPath, exeBytes, 0o755); err != nil {
				return "", err
			}
		} else {
			out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return "", err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return "", err
			}
			if err := out.Close(); err != nil {
				return "", err
			}
		}

		if totalSize > 0 && onPercent != nil {
			pos, _ := f.Seek(0, io.SeekCurrent)
			onPercent(int((pos * 100) / totalSize))
		}
	}

	if foundExe == "" {
		return "", errors.New("в архиве не найден DiscordDevelopment.exe или Discord.exe")
	}
	return foundExe, nil
}

func runHidden(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd.Run()
}

func stopDiscordProcesses(logf func(string, ...any)) {
	for _, proc := range []string{"Discord.exe", "DiscordDevelopment.exe", "DiscordPTB.exe", "DiscordCanary.exe", "Update.exe"} {
		_ = runHidden("taskkill", "/F", "/IM", proc)
	}
	time.Sleep(800 * time.Millisecond)
	logf("Запущенные процессы Discord остановлены.")
}

func uninstallOldDiscord(logf func(string, ...any)) {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return
	}
	oldDir := filepath.Join(localAppData, "Discord")
	updateExe := filepath.Join(oldDir, "Update.exe")
	if _, err := os.Stat(updateExe); err == nil {
		logf("Запуск деинсталлятора старого Discord...")
		cmd := exec.Command(updateExe, "--uninstall", "-s")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: createNoWindow,
		}
		if err := cmd.Start(); err == nil {
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case <-done:
			case <-time.After(25 * time.Second):
				_ = cmd.Process.Kill()
			}
		}
		time.Sleep(1500 * time.Millisecond)
	}
	if _, err := os.Stat(oldDir); err == nil {
		_ = os.RemoveAll(oldDir)
	}
	logf("Старый клиент Discord удалён.")
}

func createWindowsShortcuts(exePath, workDir string) error {
	psSafe := func(s string) string {
		return strings.ReplaceAll(s, "'", "''")
	}
	script := fmt.Sprintf(`
$WshShell = New-Object -ComObject WScript.Shell
$targets = @(
    "$env:USERPROFILE\Desktop\Discord.lnk",
    "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Discord Inc\Discord.lnk",
    "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Discord.lnk"
)
foreach ($p in $targets) {
    $parent = Split-Path $p -Parent
    if (-not (Test-Path $parent)) { New-Item -ItemType Directory -Force -Path $parent | Out-Null }
    $sc = $WshShell.CreateShortcut($p)
    $sc.TargetPath = '%s'
    $sc.WorkingDirectory = '%s'
    $sc.IconLocation = '%s,0'
    $sc.Description = 'Discord Phoenix'
    $sc.Save()
}
`, psSafe(exePath), psSafe(workDir), psSafe(exePath))

	return runHidden("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
}

func addToWindowsStartup(exePath string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("Discord", fmt.Sprintf(`"%s"`, exePath))
}

// LaunchExecutable starts DiscordDevelopment.exe detached.
func LaunchExecutable(exePath string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}

// OpenFolder opens the specified folder in Windows Explorer.
func OpenFolder(dir string) error {
	return exec.Command("explorer.exe", dir).Start()
}
