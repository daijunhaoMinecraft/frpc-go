package frpc

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const (
	maxDownloadSize = 128 << 20
	maxBinarySize   = 256 << 20
)

type runtimeManifest struct {
	Version     string    `json:"version"`
	FileName    string    `json:"fileName"`
	Source      string    `json:"source,omitempty"`
	OS          string    `json:"os"`
	Arch        string    `json:"arch"`
	InstalledAt time.Time `json:"installedAt"`
}

type Release struct {
	Version  string
	FileName string
	URLs     []string
	MD5      string
	SHA256   string
	Size     int64
}

type ReleaseResolver func(context.Context, string, string) (Release, error)

// WithDownloadSettings 仅替换发布包地址，版本查询和服务商返回的校验值保持原样。
func WithDownloadSettings(resolve ReleaseResolver, settings func() model.Settings) ReleaseResolver {
	return func(ctx context.Context, goos, goarch string) (Release, error) {
		release, err := resolve(ctx, goos, goarch)
		if err != nil {
			return release, err
		}
		config := settings()
		if config.GitHubDownloadMode != "mirror" || config.GitHubDownloadSource == "" {
			return release, nil
		}
		release.URLs = append([]string(nil), release.URLs...)
		for i, source := range release.URLs {
			u, err := url.Parse(source)
			if err != nil || u.Scheme != "https" || u.User != nil {
				continue
			}
			host := strings.ToLower(u.Hostname())
			if host == "github.com" || strings.HasSuffix(host, ".github.com") ||
				host == "githubusercontent.com" || strings.HasSuffix(host, ".githubusercontent.com") {
				release.URLs[i] = strings.TrimRight(config.GitHubDownloadSource, "/") + "/" + source
			}
		}
		return release, nil
	}
}

type Runtime struct {
	dataDir      string
	binaryName   string
	binaryPath   string
	manifestPath string
	userAgent    string
	supported    bool
	resolve      ReleaseResolver
	logger       *log.Logger

	mu       sync.RWMutex
	manifest *runtimeManifest

	progressMu sync.RWMutex
	progress   *provider.ClientProgress

	installMu sync.Mutex
}

func NewRuntime(dataDir, userAgent string, supported bool, resolve ReleaseResolver, logger *log.Logger) *Runtime {
	binaryName := "frpc"
	if runtime.GOOS == "windows" {
		binaryName = "frpc.exe"
	}
	manager := &Runtime{
		dataDir:      dataDir,
		binaryName:   binaryName,
		binaryPath:   filepath.Join(dataDir, binaryName),
		manifestPath: filepath.Join(dataDir, "manifest.json"),
		userAgent:    userAgent,
		supported:    supported,
		resolve:      resolve,
		logger:       logger,
	}
	manager.loadManifest()
	return manager
}

func (m *Runtime) loadManifest() {
	payload, err := os.ReadFile(m.manifestPath)
	if err != nil {
		return
	}
	var manifest runtimeManifest
	if err := json.Unmarshal(payload, &manifest); err != nil {
		m.logger.Printf("忽略损坏的 frpc 清单: %v", err)
		return
	}
	m.manifest = &manifest
}

func (m *Runtime) setProgress(progress *provider.ClientProgress) {
	m.progressMu.Lock()
	m.progress = progress
	m.progressMu.Unlock()
}

func (m *Runtime) updateProgress(update func(*provider.ClientProgress)) {
	m.progressMu.Lock()
	if m.progress != nil {
		update(m.progress)
	}
	m.progressMu.Unlock()
}

func (m *Runtime) currentProgress() *provider.ClientProgress {
	m.progressMu.RLock()
	defer m.progressMu.RUnlock()
	if m.progress == nil {
		return nil
	}
	copied := *m.progress
	return &copied
}

func (m *Runtime) Status() provider.ClientRuntime {
	info := provider.ClientRuntime{
		Supported:  m.supported,
		BinaryName: m.binaryName,
		Progress:   m.currentProgress(),
	}
	if !m.supported {
		return info
	}
	stat, err := os.Lstat(m.binaryPath)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 {
		return info
	}
	info.Installed = true

	m.mu.RLock()
	manifest := m.manifest
	m.mu.RUnlock()
	if manifest == nil || manifest.OS != runtime.GOOS || manifest.Arch != runtime.GOARCH {
		// 允许用户手动准备客户端文件；没有清单时只显示已安装，不显示版本。
		return info
	}
	info.Version = manifest.Version
	info.DownloadURL = manifest.Source
	return info
}

func (m *Runtime) BinaryPath() string { return m.binaryPath }

// CheckRelease 查询服务商当前发布的版本，并与已安装版本比较。
func (m *Runtime) CheckRelease(ctx context.Context) (provider.ClientRelease, error) {
	current := m.Status()
	if !current.Supported {
		return provider.ClientRelease{}, &provider.ValidationError{Message: fmt.Sprintf("服务商没有适用于 %s/%s 的 frpc", runtime.GOOS, runtime.GOARCH)}
	}
	release, err := m.resolve(ctx, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return provider.ClientRelease{}, err
	}
	return provider.ClientRelease{
		Installed:       current.Installed,
		CurrentVersion:  current.Version,
		LatestVersion:   release.Version,
		FileName:        release.FileName,
		URLs:            release.URLs,
		Size:            release.Size,
		UpdateAvailable: current.Installed && release.Version != "" && current.Version != release.Version,
		CheckedAt:       time.Now().UTC(),
	}, nil
}

func (m *Runtime) Remove() error {
	m.installMu.Lock()
	defer m.installMu.Unlock()
	if err := removeFile(m.binaryPath); err != nil {
		return err
	}
	m.mu.Lock()
	m.manifest = nil
	m.mu.Unlock()
	return removeFile(m.manifestPath)
}

func removeFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &provider.ConflictError{Message: "frpc 路径不是普通文件"}
	}
	return os.Remove(path)
}

// Install 在缺少 frpc 时下载；已安装则直接返回。
func (m *Runtime) Install(ctx context.Context) (provider.ClientRuntime, error) {
	return m.install(ctx, false)
}

// Update 下载最新版本并替换已安装的 frpc；版本相同时不做任何事。调用方需确保 frpc 未运行。
func (m *Runtime) Update(ctx context.Context) (provider.ClientRuntime, error) {
	return m.install(ctx, true)
}

func (m *Runtime) install(ctx context.Context, force bool) (provider.ClientRuntime, error) {
	m.installMu.Lock()
	defer m.installMu.Unlock()

	current := m.Status()
	if current.Installed && !force {
		return current, nil
	}
	if !current.Supported {
		return current, &provider.ValidationError{Message: fmt.Sprintf("服务商没有适用于 %s/%s 的 frpc", runtime.GOOS, runtime.GOARCH)}
	}
	m.setProgress(&provider.ClientProgress{Phase: "resolving"})
	defer m.setProgress(nil)

	release, err := m.resolve(ctx, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return current, err
	}
	if force && current.Installed && current.Version != "" && current.Version == release.Version {
		return current, nil
	}
	binaryTemp, source, err := m.download(ctx, release)
	if err != nil {
		return current, err
	}
	defer os.Remove(binaryTemp)
	if err := ctx.Err(); err != nil {
		return current, err
	}
	if err := os.Chmod(binaryTemp, 0o755); err != nil {
		return current, err
	}
	if file, err := os.Lstat(m.binaryPath); err == nil {
		if !file.Mode().IsRegular() || (!force && file.Size() != 0) {
			return current, &provider.ConflictError{Message: "frpc 路径已有其他文件"}
		}
		if err := os.Remove(m.binaryPath); err != nil {
			return current, fmt.Errorf("替换旧版 frpc 失败: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return current, err
	}
	if err := os.Rename(binaryTemp, m.binaryPath); err != nil {
		return current, fmt.Errorf("安装 frpc 失败: %w", err)
	}

	manifest := runtimeManifest{
		Version:     release.Version,
		FileName:    release.FileName,
		Source:      source,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		InstalledAt: time.Now().UTC(),
	}
	m.mu.Lock()
	m.manifest = &manifest
	m.mu.Unlock()
	if err := m.writeManifest(manifest); err != nil {
		m.logger.Printf("保存 frpc 安装信息失败: %v", err)
	}
	m.setProgress(nil)
	return m.Status(), nil
}

func (m *Runtime) download(ctx context.Context, release Release) (string, string, error) {
	lowerName := strings.ToLower(release.FileName)
	archive := strings.HasSuffix(lowerName, ".zip") || strings.HasSuffix(lowerName, ".tar.gz") || strings.HasSuffix(lowerName, ".tgz")
	var failures []string
	for _, source := range release.URLs {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		m.setProgress(&provider.ClientProgress{Phase: "downloading", Total: release.Size, Source: source})
		path, err := m.downloadOne(ctx, source, release)
		if err == nil && archive {
			m.updateProgress(func(p *provider.ClientProgress) { p.Phase = "extracting" })
			archivePath := path
			path, err = extractFrpcBinary(archivePath, release.FileName, m.dataDir, m.binaryName)
			_ = os.Remove(archivePath)
		}
		if err == nil {
			return path, source, nil
		}
		failures = append(failures, err.Error())
	}
	if len(failures) == 0 {
		return "", "", &provider.UpstreamError{Message: "没有可用的 frpc 下载源"}
	}
	return "", "", &provider.UpstreamError{Message: "frpc 下载失败：" + strings.Join(failures, "、")}
}

// progressWriter 统计已写入字节数并同步到下载进度。
type progressWriter struct {
	runtime *Runtime
	written int64
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.written += int64(len(p))
	written := w.written
	w.runtime.updateProgress(func(progress *provider.ClientProgress) { progress.Downloaded = written })
	return len(p), nil
}

func (m *Runtime) downloadOne(ctx context.Context, fileURL string, release Release) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil || request.URL.Scheme != "https" || request.URL.User != nil {
		return "", &provider.UpstreamError{Message: "无效的 frpc 下载地址"}
	}
	request.Header.Set("User-Agent", m.userAgent)
	request.Header.Set("Accept", "application/octet-stream")

	client := &http.Client{
		Timeout: time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 10 {
				return errors.New("无效的 frpc 下载重定向")
			}
			return nil
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return "", &provider.UpstreamError{Message: "连接 frpc 下载源失败"}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", &provider.UpstreamError{Message: fmt.Sprintf("下载源返回 HTTP %d", response.StatusCode)}
	}
	if response.ContentLength > maxDownloadSize {
		return "", &provider.UpstreamError{Message: "frpc 下载文件超过大小限制"}
	}
	if release.Size <= 0 && response.ContentLength > 0 {
		total := response.ContentLength
		m.updateProgress(func(p *provider.ClientProgress) { p.Total = total })
	}

	temp, err := os.CreateTemp(m.dataDir, "frpc-download-*")
	if err != nil {
		return "", fmt.Errorf("创建 frpc 临时文件失败: %w", err)
	}
	tempPath := temp.Name()
	success := false
	defer func() {
		temp.Close()
		if !success {
			os.Remove(tempPath)
		}
	}()

	md5Hash := md5.New() // SakuraFrp 的下载清单使用 MD5。
	sha256Hash := sha256.New()
	counter := &progressWriter{runtime: m}
	written, err := io.Copy(io.MultiWriter(temp, md5Hash, sha256Hash, counter), io.LimitReader(response.Body, maxDownloadSize+1))
	if err != nil {
		return "", &provider.UpstreamError{Message: "写入 frpc 下载文件失败"}
	}
	if written == 0 || written > maxDownloadSize || release.Size > 0 && written != release.Size {
		return "", &provider.UpstreamError{Message: "frpc 下载文件长度不符"}
	}
	if release.MD5 != "" && !strings.EqualFold(release.MD5, hex.EncodeToString(md5Hash.Sum(nil))) {
		return "", &provider.UpstreamError{Message: "frpc 下载文件校验失败"}
	}
	expectedSHA256 := strings.TrimSpace(release.SHA256)
	if prefix, rest, ok := strings.Cut(expectedSHA256, ":"); ok && strings.EqualFold(strings.TrimSpace(prefix), "sha256") {
		expectedSHA256 = strings.TrimSpace(rest)
	}
	if expectedSHA256 != "" && !strings.EqualFold(expectedSHA256, hex.EncodeToString(sha256Hash.Sum(nil))) {
		return "", &provider.UpstreamError{Message: "frpc 下载文件校验失败"}
	}
	if err := temp.Close(); err != nil {
		return "", fmt.Errorf("关闭 frpc 临时文件失败: %w", err)
	}
	success = true
	return tempPath, nil
}

func (m *Runtime) writeManifest(manifest runtimeManifest) error {
	payload, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 frpc 清单失败: %w", err)
	}
	payload = append(payload, '\n')
	temp, err := os.CreateTemp(m.dataDir, "manifest-*.json")
	if err != nil {
		return fmt.Errorf("创建 frpc 清单失败: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(payload); err != nil {
		temp.Close()
		return fmt.Errorf("写入 frpc 清单失败: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("关闭 frpc 清单失败: %w", err)
	}
	if err := os.Rename(tempPath, m.manifestPath); err != nil {
		return fmt.Errorf("保存 frpc 清单失败: %w", err)
	}
	return nil
}

func extractFrpcBinary(archivePath, archiveName, destDir, binaryName string) (string, error) {
	lowerName := strings.ToLower(archiveName)
	switch {
	case strings.HasSuffix(lowerName, ".zip"):
		return extractZipBinary(archivePath, destDir, binaryName)
	case strings.HasSuffix(lowerName, ".tar.gz"), strings.HasSuffix(lowerName, ".tgz"):
		return extractTarBinary(archivePath, destDir, binaryName)
	default:
		return "", &provider.UpstreamError{Message: "不支持的 frpc 压缩格式"}
	}
}

func extractZipBinary(archivePath, destDir, binaryName string) (string, error) {
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", &provider.UpstreamError{Message: "打开 frpc ZIP 压缩包失败"}
	}
	defer archive.Close()

	for _, file := range archive.File {
		if !file.Mode().IsRegular() || !isFrpcMember(file.Name, binaryName) {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return "", &provider.UpstreamError{Message: "读取 frpc 压缩包失败"}
		}
		output, err := writeExtractedBinary(reader, destDir, binaryName)
		reader.Close()
		return output, err
	}
	return "", &provider.UpstreamError{Message: "frpc 压缩包中没有找到可执行文件"}
}

func extractTarBinary(archivePath, destDir, binaryName string) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", &provider.UpstreamError{Message: "打开 frpc 压缩包失败"}
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return "", &provider.UpstreamError{Message: "解压 frpc tar.gz 失败"}
	}
	defer gzipReader.Close()

	reader := tar.NewReader(gzipReader)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", &provider.UpstreamError{Message: "读取 frpc tar.gz 失败"}
		}
		if header.Typeflag != tar.TypeReg || !isFrpcMember(header.Name, binaryName) {
			continue
		}
		return writeExtractedBinary(reader, destDir, binaryName)
	}
	return "", &provider.UpstreamError{Message: "frpc 压缩包中没有找到可执行文件"}
}

func writeExtractedBinary(reader io.Reader, destDir, binaryName string) (string, error) {
	suffix := filepath.Ext(binaryName)
	temp, err := os.CreateTemp(destDir, "frpc-bin-*"+suffix)
	if err != nil {
		return "", fmt.Errorf("创建 frpc 可执行文件失败: %w", err)
	}
	tempPath := temp.Name()
	success := false
	defer func() {
		temp.Close()
		if !success {
			os.Remove(tempPath)
		}
	}()

	written, err := io.Copy(temp, io.LimitReader(reader, maxBinarySize+1))
	if err != nil {
		return "", &provider.UpstreamError{Message: "写入 frpc 可执行文件失败"}
	}
	if written == 0 {
		return "", &provider.UpstreamError{Message: "frpc 可执行文件为空"}
	}
	if written > maxBinarySize {
		return "", &provider.UpstreamError{Message: "frpc 可执行文件超过大小限制"}
	}
	if err := temp.Close(); err != nil {
		return "", fmt.Errorf("关闭 frpc 可执行文件失败: %w", err)
	}
	if err := os.Chmod(tempPath, 0o755); err != nil {
		return "", fmt.Errorf("设置 frpc 可执行权限失败: %w", err)
	}
	success = true
	return tempPath, nil
}

func isFrpcMember(name, binaryName string) bool {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if base == strings.ToLower(binaryName) {
		return true
	}
	if base == "frpc" || base == "frpc.exe" {
		return true
	}
	return strings.HasPrefix(base, "frpc_") && (strings.HasSuffix(base, ".exe") || !strings.Contains(base, "."))
}
