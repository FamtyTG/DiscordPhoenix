package patcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
)

const (
	manifestEndpoint = "https://updates.discord.com/distributions/phoenix/manifests/latest"
	expectedOrigin   = "https://development.dl2.discordapp.net"
)

var sha256HexRe = regexp.MustCompile(`^[a-f0-9]{64}$`)

// PackageInfo describes the latest Discord Phoenix desktop package for Windows x64.
type PackageInfo struct {
	Version  string
	URL      string
	SHA256   string
	Size     int64
	Filename string
}

type manifestResponse struct {
	Full *struct {
		HostVersion   []int  `json:"host_version"`
		PackageSHA256 string `json:"package_sha256"`
		PackageSize   int64  `json:"package_size"`
		URL           string `json:"url"`
	} `json:"full"`
}

// GetLatestPackage queries Discord's official manifest for the latest Windows x64 Phoenix build.
func GetLatestPackage(ctx context.Context) (*PackageInfo, error) {
	u, err := url.Parse(manifestEndpoint)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("platform", "win")
	q.Set("arch", "x64")
	q.Set("channel", "development")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "DiscordPhoenixInstaller/1.0")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("не удалось получить манифест Discord: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("манифест Discord вернул HTTP %d", resp.StatusCode)
	}

	var m manifestResponse
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("ошибка разбора манифеста Discord: %w", err)
	}

	if m.Full == nil || len(m.Full.HostVersion) == 0 || m.Full.PackageSize <= 0 || !sha256HexRe.MatchString(m.Full.PackageSHA256) {
		return nil, errors.New("в манифесте Discord отсутствует корректный full-пакет")
	}

	parts := make([]string, len(m.Full.HostVersion))
	for i, v := range m.Full.HostVersion {
		if v < 0 {
			return nil, errors.New("некорректная версия в манифесте Discord")
		}
		parts[i] = strconv.Itoa(v)
	}
	version := strings.Join(parts, ".")

	parsedURL, err := url.Parse(m.Full.URL)
	if err != nil {
		return nil, fmt.Errorf("некорректный URL пакета в манифесте: %w", err)
	}
	origin := parsedURL.Scheme + "://" + parsedURL.Host
	expectedPath := fmt.Sprintf("/distro/phoenix/development/win/x64/%s/full.distro", version)
	if origin != expectedOrigin || parsedURL.Path != expectedPath {
		return nil, fmt.Errorf("неожиданный URL пакета в манифесте: %s", m.Full.URL)
	}

	return &PackageInfo{
		Version:  version,
		URL:      m.Full.URL,
		SHA256:   m.Full.PackageSHA256,
		Size:     m.Full.PackageSize,
		Filename: fmt.Sprintf("discord-phoenix-%s-win-x64.zip", version),
	}, nil
}

type progressReader struct {
	r          io.Reader
	total      int64
	completed  int64
	onProgress func(completed, total int64)
	lastReport time.Time
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.completed += int64(n)
		if p.onProgress != nil {
			now := time.Now()
			if now.Sub(p.lastReport) >= 50*time.Millisecond || p.completed >= p.total {
				p.lastReport = now
				p.onProgress(p.completed, p.total)
			}
		}
	}
	return n, err
}

// DownloadAndDecompress downloads the Brotli-compressed full.distro archive,
// verifies its SHA-256 hash against the manifest, and writes the decompressed TAR to tarPath.
func DownloadAndDecompress(ctx context.Context, pkg *PackageInfo, tarPath string, onProgress func(completed, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pkg.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "DiscordPhoenixInstaller/1.0")

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ошибка скачивания пакета Discord Phoenix: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("сервер Discord вернул HTTP %d при скачивании пакета", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != pkg.Size {
		return fmt.Errorf("размер пакета (%d) не совпадает с манифестом (%d)", resp.ContentLength, pkg.Size)
	}

	outFile, err := os.Create(tarPath)
	if err != nil {
		return fmt.Errorf("не удалось создать временный TAR-файл: %w", err)
	}
	defer outFile.Close()

	hasher := sha256.New()
	pr := &progressReader{
		r:          io.TeeReader(resp.Body, hasher),
		total:      pkg.Size,
		onProgress: onProgress,
	}

	br := brotli.NewReader(pr)
	if _, err := io.Copy(outFile, br); err != nil {
		return fmt.Errorf("ошибка скачивания или распаковки Brotli: %w", err)
	}
	// Drain any remaining trailing bytes from the HTTP stream so SHA-256 is complete.
	if _, err := io.Copy(io.Discard, pr); err != nil {
		return fmt.Errorf("ошибка чтения окончания потока загрузки: %w", err)
	}
	if onProgress != nil {
		onProgress(pkg.Size, pkg.Size)
	}

	digest := hex.EncodeToString(hasher.Sum(nil))
	if digest != pkg.SHA256 {
		return fmt.Errorf("контрольная сумма SHA-256 не совпадает (получено %s, ожидалось %s)", digest, pkg.SHA256)
	}

	return outFile.Sync()
}
