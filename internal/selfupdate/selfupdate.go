// Package selfupdate provides binary self-update functionality for asi,
// fetching release assets from Gitea and performing atomic in-place swaps.
package selfupdate

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// formatBytes converts bytes to a human-readable string (KiB, MiB, GiB).
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n >= unit {
		n /= unit
		div *= unit
		exp++
	}
	switch exp {
	case 1:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(div))
	case 2:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(div))
	case 3:
		return fmt.Sprintf("%.1f GiB", float64(n)/float64(div))
	default:
		return fmt.Sprintf("%.1f TiB", float64(n)/float64(div))
	}
}

// Asset represents a single release asset from the Gitea API.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Release represents a Gitea release response.
type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

// ParseGiteaOwnerRepo extracts the base URL, owner, and repository name
// from a Gitea remote URL.
//
// The path is expected to be /owner/repo or /owner/repo.git.
// Returns an error if remoteURL is empty, unparseable, or has fewer than
// two path segments.
func ParseGiteaOwnerRepo(remoteURL string) (baseURL, owner, repo string, err error) {
	if remoteURL == "" {
		return "", "", "", fmt.Errorf("remote URL is empty")
	}

	parsed, err := url.Parse(remoteURL)
	if err != nil {
		return "", "", "", fmt.Errorf("parse remote URL: %w", err)
	}

	baseURL = parsed.Scheme + "://" + parsed.Host

	// Split path into segments, filtering empty ones.
	pathParts := strings.Split(parsed.Path, "/")
	segments := make([]string, 0, len(pathParts))
	for _, p := range pathParts {
		if p != "" {
			segments = append(segments, p)
		}
	}

	if len(segments) < 2 {
		return "", "", "", fmt.Errorf("remote URL path %q does not contain owner/repo (need at least 2 segments, got %d)", parsed.Path, len(segments))
	}

	owner = segments[len(segments)-2]
	repo = segments[len(segments)-1]

	// Strip trailing .git suffix if present.
	repo = strings.TrimSuffix(repo, ".git")

	return baseURL, owner, repo, nil
}

// LatestRelease fetches the latest release from a Gitea repository.
//
// If token is non-empty, it is sent as an Authorization: token <token> header.
func LatestRelease(baseURL, owner, repo, token string) (Release, error) {
	apiURL := fmt.Sprintf("%s/api/v1/repos/%s/%s/releases/latest", baseURL, owner, repo)

	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return Release{}, fmt.Errorf("create request: %w", err)
	}

	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("fetch latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Release{}, fmt.Errorf("read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyStr := string(body)
		if len(bodyStr) > 500 {
			bodyStr = bodyStr[:500] + "..."
		}
		return Release{}, fmt.Errorf("release API returned status %d: %s", resp.StatusCode, bodyStr)
	}

	var rel Release
	if err := json.Unmarshal(body, &rel); err != nil {
		return Release{}, fmt.Errorf("decode release JSON: %w", err)
	}

	return rel, nil
}

// AssetForPlatform selects the release asset matching the given OS.
//
// Supported platforms: "windows" -> asi-windows.tar.gz, "linux" -> asi-linux.tar.gz.
// Any other value returns an error.
func AssetForPlatform(rel Release, goos string) (Asset, error) {
	var wantName string
	switch goos {
	case "windows":
		wantName = "asi-windows.tar.gz"
	case "linux":
		wantName = "asi-linux.tar.gz"
	default:
		return Asset{}, fmt.Errorf("unsupported platform %q: asi update only supports windows and linux release assets", goos)
	}

	for _, a := range rel.Assets {
		if a.Name == wantName {
			return a, nil
		}
	}

	// List what was found for debuggability.
	found := make([]string, len(rel.Assets))
	for i, a := range rel.Assets {
		found[i] = a.Name
	}
	return Asset{}, fmt.Errorf("asset %q not found in release; available assets: %v", wantName, found)
}

// progressWriter wraps an io.Writer and calls a callback with bytes written.
// It is safe for concurrent use with the caller (the caller's io.Copy drives it).
type progressWriter struct {
	target     io.Writer
	written    int64
	mu         sync.Mutex
	size       int64 // total size from Content-Length, 0 if unknown
	closed     bool
	closeTime  time.Time
}

// Write implements io.Writer, tracking bytes and printing progress.
func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.target.Write(p)
	w.mu.Lock()
	w.written += int64(n)
	if w.size > 0 {
		printProgress(w.written, w.size)
	}
	w.mu.Unlock()
	return n, err
}

func (w *progressWriter) done() {
	w.mu.Lock()
	w.closed = true
	w.closeTime = time.Now()
	w.mu.Unlock()
}

// printProgress writes a spinner line to stderr.
// It prints only when at least 200ms has elapsed since the last update.
var lastPrint time.Time

func printProgress(downloaded, total int64) {
	now := time.Now()
	if now.Sub(lastPrint) < 200*time.Millisecond {
		return
	}
	lastPrint = now

	// Move to beginning of line, print spinner + progress, then newline.
	// \r = carriage return (rewind line), \033[2K = clear rest of line.
	var frameIdx int
	if lastPrint.Second()%10 < 5 {
		frameIdx = 0
	} else {
		frameIdx = 4
	}
	// Use a simple rotating hyphen since we can't guarantee unicode support.
	var bar string
	if frameIdx%2 == 0 {
		bar = "╸"
	} else {
		bar = "━"
	}

	ratio := 0.0
	if total > 0 {
		ratio = float64(downloaded) / float64(total) * 100
	}
	fmt.Fprintf(os.Stderr, "\r%s downloading %s / %s (%.0f%%)  ", bar, formatBytes(downloaded), formatBytes(total), ratio)
}

func downloadDone(downloaded, total int64) {
	fmt.Fprintf(os.Stderr, "\rdownloaded %s in %s\n", formatBytes(downloaded), time.Since(lastPrint).Truncate(time.Millisecond))
}

// DownloadAsset fetches the asset at url and writes it to destPath.
//
// If token is non-empty, it is sent as an Authorization: token <token> header.
func DownloadAsset(urlStr, token, destPath string) error {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return fmt.Errorf("create download request: %w", err)
	}

	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return fmt.Errorf("create destination file: %w", err)
	}

	pw := &progressWriter{target: out, size: resp.ContentLength}
	_, err = io.Copy(pw, resp.Body)
	pw.done()
	if pw.size > 0 {
		downloadDone(pw.written, pw.size)
	} else {
		fmt.Fprintf(os.Stderr, "\rdownloaded %s (no Content-Length to show percentage)\n", formatBytes(pw.written))
	}
	closeErr := out.Close()
	if err != nil {
		return fmt.Errorf("write download to %s: %w", destPath, err)
	}
	if closeErr != nil {
		return fmt.Errorf("close downloaded file: %w", closeErr)
	}

	return nil
}

// ExtractTarGz extracts a .tar.gz archive into destDir.
//
// Zip-slip protection is enforced: any entry whose resolved path falls
// outside destDir is rejected and the extraction is aborted.
func ExtractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer func() { _ = f.Close() }()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("create gzip reader: %w", err)
	}
	defer func() { _ = gzr.Close() }()

	tarReader := tar.NewReader(gzr)
	cleanDest := filepath.Clean(destDir)

	for {
		hdr, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}

		targetPath := filepath.Join(cleanDest, hdr.Name)

		// Zip-slip guard: ensure resolved path stays within destDir.
		cleanTarget := filepath.Clean(targetPath)
		if !strings.HasPrefix(cleanTarget, cleanDest+string(os.PathSeparator)) && cleanTarget != cleanDest {
			return fmt.Errorf("rejecting entry %q: path escapes destination directory (zip-slip)", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return fmt.Errorf("create directory %s: %w", targetPath, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return fmt.Errorf("create parent dir for %s: %w", targetPath, err)
			}
			outFile, err := os.Create(targetPath)
			if err != nil {
				return fmt.Errorf("create file %s: %w", targetPath, err)
			}
			if _, err := io.Copy(outFile, tarReader); err != nil {
				_ = outFile.Close()
				return fmt.Errorf("write file %s: %w", targetPath, err)
			}
			_ = outFile.Close()
			if err := os.Chmod(targetPath, 0o755); err != nil {
				return fmt.Errorf("chmod %s: %w", targetPath, err)
			}
		default:
			// Skip symlinks, hardlinks, and other entry types.
			continue
		}
	}

	return nil
}

// SwapInPlace atomically replaces the running binary and its sibling catalog
// directory with new versions, using same-directory renames for atomicity.
//
// On failure, it rolls back to the original state. The .old backups are
// cleaned up on success; on Windows, a locked .old binary may persist
// harmlessly.
func SwapInPlace(newBinaryPath, newCatalogDir, targetBinaryPath, targetCatalogDir string) error {
	oldBinaryBackup := targetBinaryPath + ".old"
	oldCatalogBackup := targetCatalogDir + ".old"

	// Step 1: Remove any leftover .old from a prior update.
	fmt.Fprintf(os.Stderr, "\rRemoving leftover .old backups...\n")
	_ = os.RemoveAll(oldBinaryBackup)
	_ = os.RemoveAll(oldCatalogBackup)

	// Step 2: Rename current binary to .old backup.
	fmt.Fprintf(os.Stderr, "Backing up current binary to %s...\n", oldBinaryBackup)
	if err := os.Rename(targetBinaryPath, oldBinaryBackup); err != nil {
		return fmt.Errorf("backup current binary: %w", err)
	}

	// Step 3: Rename new binary into place.
	fmt.Fprintf(os.Stderr, "Installing new binary to %s...\n", targetBinaryPath)
	if err := os.Rename(newBinaryPath, targetBinaryPath); err != nil {
		fmt.Fprintf(os.Stderr, "Rolling back original binary from %s...\n", oldBinaryBackup)
		_ = os.Rename(oldBinaryBackup, targetBinaryPath)
		return fmt.Errorf("install new binary: %w", err)
	}

	// Step 4: Remove any leftover catalog .old.
	fmt.Fprintf(os.Stderr, "Backing up current catalog directory...\n")
	_ = os.RemoveAll(oldCatalogBackup)

	// Step 5: Rename current catalog to .old backup.
	if err := os.Rename(targetCatalogDir, oldCatalogBackup); err != nil {
		fmt.Fprintf(os.Stderr, "Rolling back original binary from %s (catalog not swapped)...\n", oldBinaryBackup)
		_ = os.Rename(oldBinaryBackup, targetBinaryPath)
		return fmt.Errorf("backup current catalog: %w", err)
	}

	// Step 6: Rename new catalog into place.
	fmt.Fprintf(os.Stderr, "Installing new catalog to %s...\n", targetCatalogDir)
	if err := os.Rename(newCatalogDir, targetCatalogDir); err != nil {
		fmt.Fprintf(os.Stderr, "Rolling back catalog and binary...\n")
		_ = os.Rename(oldCatalogBackup, targetCatalogDir)
		_ = os.Rename(oldBinaryBackup, targetBinaryPath)
		return fmt.Errorf("install new catalog: %w", err)
	}

	// Step 7: Clean up .old backups (best-effort; errors ignored).
	fmt.Fprintf(os.Stderr, "Cleaning up backup files...\n")
	_ = os.RemoveAll(oldBinaryBackup)
	_ = os.RemoveAll(oldCatalogBackup)

	return nil
}

// VerifySHA256Checksum computes the SHA256 digest of targetFile and compares it
// against expectedHash (case-insensitive).
func VerifySHA256Checksum(targetFile, expectedHash string) error {
	f, err := os.Open(targetFile)
	if err != nil {
		return fmt.Errorf("open file for checksum verification: %w", err)
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("read file for checksum verification: %w", err)
	}

	gotHash := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotHash, strings.TrimSpace(expectedHash)) {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", targetFile, gotHash, strings.TrimSpace(expectedHash))
	}

	return nil
}

// ParseChecksumFile parses a standard sha256sum formatted manifest content and extracts
// the hash corresponding to assetFilename.
// Format lines look like: "<hash>  <filename>" or "<hash> *<filename>"
func ParseChecksumFile(content, assetFilename string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	targetName := filepath.Base(assetFilename)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) >= 2 {
			hash := parts[0]
			name := strings.TrimPrefix(parts[1], "*")
			if strings.EqualFold(filepath.Base(name), targetName) {
				return hash, nil
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan checksum file: %w", err)
	}

	return "", fmt.Errorf("checksum for asset %q not found in checksum manifest", assetFilename)
}

// FindChecksumAsset searches release assets for a known checksum manifest file.
func FindChecksumAsset(rel Release) (Asset, bool) {
	candidates := []string{
		"checksums.txt",
		"sha256sums.txt",
		"asi-checksums.txt",
		"checksums.sha256",
		"SHA256SUMS",
	}

	for _, want := range candidates {
		for _, a := range rel.Assets {
			if strings.EqualFold(a.Name, want) {
				return a, true
			}
		}
	}

	return Asset{}, false
}

// CheckUpdateAvailable checks Gitea for the latest release and determines if an
// update is available relative to currentVersion.
func CheckUpdateAvailable(baseURL, owner, repo, token, currentVersion string) (hasUpdate bool, latestVersion string, rel Release, err error) {
	rel, err = LatestRelease(baseURL, owner, repo, token)
	if err != nil {
		return false, "", Release{}, err
	}

	latestVersion = strings.TrimPrefix(rel.TagName, "v")
	currentClean := strings.TrimPrefix(currentVersion, "v")
	hasUpdate = latestVersion != currentClean

	return hasUpdate, latestVersion, rel, nil
}

