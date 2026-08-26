package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// --- ParseGiteaOwnerRepo ---

func TestParseGiteaOwnerRepo(t *testing.T) {
	tests := []struct {
		name        string
		remoteURL   string
		wantBase    string
		wantOwner   string
		wantRepo    string
		wantErr     bool
		errContains string
	}{
		{
			name:      "full URL with .git suffix",
			remoteURL: "https://gitea.example/homelab/agent-skill-installer.git",
			wantBase:  "https://gitea.example",
			wantOwner: "homelab",
			wantRepo:  "agent-skill-installer",
			wantErr:   false,
		},
		{
			name:      "full URL without .git suffix",
			remoteURL: "https://gitea.example/homelab/agent-skill-installer",
			wantBase:  "https://gitea.example",
			wantOwner: "homelab",
			wantRepo:  "agent-skill-installer",
			wantErr:   false,
		},
		{
			name:      "empty string returns error",
			remoteURL: "",
			wantErr:   true,
		},
		{
			name:      "malformed URL returns error",
			remoteURL: "://not-a-url",
			wantErr:   true,
		},
		{
			name:      "path with only one segment returns error",
			remoteURL: "https://gitea.example/homelab",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, owner, repo, err := ParseGiteaOwnerRepo(tt.remoteURL)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q should contain %q", err.Error(), tt.errContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if base != tt.wantBase {
				t.Errorf("baseURL = %q, want %q", base, tt.wantBase)
			}
			if owner != tt.wantOwner {
				t.Errorf("owner = %q, want %q", owner, tt.wantOwner)
			}
			if repo != tt.wantRepo {
				t.Errorf("repo = %q, want %q", repo, tt.wantRepo)
			}
		})
	}
}

// --- LatestRelease ---

func TestLatestRelease(t *testing.T) {
	t.Run("success with token", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/repos/o/r/releases/latest" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			if r.Method != http.MethodGet {
				t.Errorf("unexpected method: %s", r.Method)
			}
			auth := r.Header.Get("Authorization")
			if auth != "token test-token-123" {
				t.Errorf("expected 'token test-token-123', got %q", auth)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `{"tag_name":"v2.0.0","assets":[{"name":"asi-windows.tar.gz","browser_download_url":"https://example.com/asi-windows.tar.gz"}]}`)
		}))
		defer server.Close()

		rel, err := LatestRelease(server.URL, "o", "r", "test-token-123")
		if err != nil {
			t.Fatalf("LatestRelease failed: %v", err)
		}
		if rel.TagName != "v2.0.0" {
			t.Errorf("TagName = %q, want %q", rel.TagName, "v2.0.0")
		}
		if len(rel.Assets) != 1 {
			t.Fatalf("expected 1 asset, got %d", len(rel.Assets))
		}
	})

	t.Run("success without token", func(t *testing.T) {
		tokenSent := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				tokenSent = true
			}
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `{"tag_name":"v1.0.0","assets":[]}`)
		}))
		defer server.Close()

		_, err := LatestRelease(server.URL, "o", "r", "")
		if err != nil {
			t.Fatalf("LatestRelease failed: %v", err)
		}
		if tokenSent {
			t.Error("Authorization header should not be sent when token is empty")
		}
	})

	t.Run("non-2xx response returns error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"message":"not found"}`)
		}))
		defer server.Close()

		_, err := LatestRelease(server.URL, "o", "r", "some-token")
		if err == nil {
			t.Fatal("expected error for 404 response, got nil")
		}
		if !strings.Contains(err.Error(), "404") {
			t.Errorf("error should contain status code 404, got: %v", err)
		}
	})
}

// --- AssetForPlatform ---

func TestAssetForPlatform(t *testing.T) {
	rel := Release{
		TagName: "v1.0.0",
		Assets: []Asset{
			{Name: "asi-windows.tar.gz", BrowserDownloadURL: "https://example.com/asi-windows.tar.gz"},
			{Name: "asi-linux.tar.gz", BrowserDownloadURL: "https://example.com/asi-linux.tar.gz"},
		},
	}

	t.Run("windows match", func(t *testing.T) {
		a, err := AssetForPlatform(rel, "windows")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.Name != "asi-windows.tar.gz" {
			t.Errorf("got %q, want %q", a.Name, "asi-windows.tar.gz")
		}
	})

	t.Run("linux match", func(t *testing.T) {
		a, err := AssetForPlatform(rel, "linux")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a.Name != "asi-linux.tar.gz" {
			t.Errorf("got %q, want %q", a.Name, "asi-linux.tar.gz")
		}
	})

	t.Run("unsupported platform errors", func(t *testing.T) {
		_, err := AssetForPlatform(rel, "darwin")
		if err == nil {
			t.Fatal("expected error for darwin, got nil")
		}
		if !strings.Contains(err.Error(), "unsupported platform") {
			t.Errorf("error should mention unsupported platform, got: %v", err)
		}
	})

	t.Run("asset not found in list", func(t *testing.T) {
		emptyRel := Release{TagName: "v1.0.0", Assets: []Asset{}}
		_, err := AssetForPlatform(emptyRel, "windows")
		if err == nil {
			t.Fatal("expected error when asset not found, got nil")
		}
		if !strings.Contains(err.Error(), "asi-windows.tar.gz") {
			t.Errorf("error should name the expected asset, got: %v", err)
		}
	})
}

// --- DownloadAsset ---

func TestDownloadAsset(t *testing.T) {
	expectedContent := []byte("fake binary content for testing")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token test-token" {
			t.Error("expected auth token header")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(expectedContent)
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "downloaded.tar.gz")
	err := DownloadAsset(server.URL, "test-token", dest)
	if err != nil {
		t.Fatalf("DownloadAsset failed: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(data) != string(expectedContent) {
		t.Errorf("downloaded content mismatch: got %d bytes, want %d", len(data), len(expectedContent))
	}
}

func TestDownloadAsset_Non2xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, "server error")
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "fail.tar.gz")
	err := DownloadAsset(server.URL, "", dest)
	if err == nil {
		t.Fatal("expected error for 500 response, got nil")
	}
}

// --- ExtractTarGz ---

func buildTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf strings.Builder
	// Use a bytes.Buffer via io.Writer
	var bufWriter strings.Builder
	// Actually we need bytes.Buffer — let's use a different approach
	var bufBytes []byte

	// We'll write to a temporary file and read it back
	tmpFile := filepath.Join(t.TempDir(), "fixture.tar.gz")
	f, err := os.Create(tmpFile)
	if err != nil {
		t.Fatalf("create temp tar: %v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	for _, e := range entries {
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: byte(e.typeflag),
			Mode:     int64(e.mode),
			Size:     int64(len(e.content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header: %v", err)
		}
		if e.content != nil {
			if _, err := tw.Write(e.content); err != nil {
				t.Fatalf("write content: %v", err)
			}
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}

	data, err := os.ReadFile(tmpFile)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	bufBytes = data
	_ = bufWriter // suppress unused warning from earlier draft
	_ = buf       // suppress unused warning

	return bufBytes
}

type tarEntry struct {
	name    string
	typeflag byte
	mode    os.FileMode
	content []byte
}

func TestExtractTarGz(t *testing.T) {
	fixture := buildTarGz(t, []tarEntry{
		{name: "asi/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "asi/binary", typeflag: tar.TypeReg, mode: 0o755, content: []byte("fake binary")},
		{name: "catalog/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "catalog/agents.json", typeflag: tar.TypeReg, mode: 0o644, content: []byte(`{}`)},
	})

	// Write fixture to a temp file
	tmpDir := t.TempDir()
	archivePath := filepath.Join(tmpDir, "test.tar.gz")
	if err := os.WriteFile(archivePath, fixture, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	destDir := filepath.Join(tmpDir, "extracted")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatalf("create dest dir: %v", err)
	}

	err := ExtractTarGz(archivePath, destDir)
	if err != nil {
		t.Fatalf("ExtractTarGz failed: %v", err)
	}

	// Verify binary exists with correct content
	binaryPath := filepath.Join(destDir, "asi", "binary")
	data, err := os.ReadFile(binaryPath)
	if err != nil {
		t.Fatalf("read extracted binary: %v", err)
	}
	if string(data) != "fake binary" {
		t.Errorf("binary content = %q, want %q", string(data), "fake binary")
	}

	// Verify catalog/agents.json exists
	catalogPath := filepath.Join(destDir, "catalog", "agents.json")
	data, err = os.ReadFile(catalogPath)
	if err != nil {
		t.Fatalf("read extracted agents.json: %v", err)
	}
	if string(data) != `{}` {
		t.Errorf("agents.json content = %q, want %q", string(data), `{}`)
	}

	// Verify permissions on non-Windows
	if runtime.GOOS != "windows" {
		info, err := os.Stat(binaryPath)
		if err != nil {
			t.Fatalf("stat extracted binary: %v", err)
		}
		if info.Mode().Perm()&0o755 != 0o755 {
			t.Errorf("binary perms = %o, want at least 0o755", info.Mode().Perm())
		}
	}
}

func TestExtractTarGz_ZipSlip(t *testing.T) {
	// Build a tar with a path-escaping entry
	tmpFile := filepath.Join(t.TempDir(), "evil.tar.gz")
	f, err := os.Create(tmpFile)
	if err != nil {
		t.Fatalf("create temp tar: %v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	// Write a malicious entry that tries to escape the dest directory
	hdr := &tar.Header{
		Name:     "../../evil.txt",
		Typeflag: byte(tar.TypeReg),
		Mode:     0o644,
		Size:     int64(len("malicious content")),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("write header: %v", err)
	}
	if _, err := tw.Write([]byte("malicious content")); err != nil {
		t.Fatalf("write content: %v", err)
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}

	destDir := filepath.Join(t.TempDir(), "safe-extract")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatalf("create dest dir: %v", err)
	}

	err = ExtractTarGz(tmpFile, destDir)
	if err == nil {
		t.Fatal("ExtractTarGz should have returned an error for zip-slip entry, got nil")
	}

	// Verify no file was created outside destDir
	evilPath := filepath.Join(filepath.Dir(filepath.Dir(destDir)), "evil.txt")
	if _, statErr := os.Stat(evilPath); statErr == nil {
		t.Fatalf("zip-slip succeeded: evil.txt was created at %s — security failure", evilPath)
	}
	// Also check one level up
	evilPath2 := filepath.Join(filepath.Dir(destDir), "evil.txt")
	if _, statErr := os.Stat(evilPath2); statErr == nil {
		t.Fatalf("zip-slip succeeded: evil.txt was created at %s — security failure", evilPath2)
	}
}

// --- SwapInPlace ---

func TestSwapInPlace(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create target binary and catalog
		targetBinary := filepath.Join(tmpDir, "target.exe")
		targetCatalog := filepath.Join(tmpDir, "target-catalog")
		_ = os.WriteFile(targetBinary, []byte("old binary"), 0o755)
		_ = os.MkdirAll(targetCatalog, 0o755)
		_ = os.WriteFile(filepath.Join(targetCatalog, "agents.json"), []byte(`{"old":true}`), 0o644)

		// Create new binary and catalog
		newBinary := filepath.Join(tmpDir, "new.exe")
		newCatalog := filepath.Join(tmpDir, "new-catalog")
		_ = os.WriteFile(newBinary, []byte("new binary"), 0o755)
		_ = os.MkdirAll(newCatalog, 0o755)
		_ = os.WriteFile(filepath.Join(newCatalog, "agents.json"), []byte(`{"new":true}`), 0o644)

		err := SwapInPlace(newBinary, newCatalog, targetBinary, targetCatalog)
		if err != nil {
			t.Fatalf("SwapInPlace failed: %v", err)
		}

		// Verify target binary now has new content
		data, err := os.ReadFile(targetBinary)
		if err != nil {
			t.Fatalf("read target binary: %v", err)
		}
		if string(data) != "new binary" {
			t.Errorf("target binary = %q, want %q", string(data), "new binary")
		}

		// Verify target catalog now has new content
		catalogData, err := os.ReadFile(filepath.Join(targetCatalog, "agents.json"))
		if err != nil {
			t.Fatalf("read target catalog: %v", err)
		}
		if string(catalogData) != `{"new":true}` {
			t.Errorf("catalog agents.json = %q, want %q", string(catalogData), `{"new":true}`)
		}

		// Verify .old backups are cleaned up
		oldBinary := targetBinary + ".old"
		if _, statErr := os.Stat(oldBinary); statErr == nil {
			t.Error(".old binary backup should have been removed")
		}
		oldCatalog := targetCatalog + ".old"
		if _, statErr := os.Stat(oldCatalog); statErr == nil {
			t.Error(".old catalog backup should have been removed")
		}
	})

	t.Run("rollback on step 3 failure (new binary rename fails)", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create target binary and catalog
		targetBinary := filepath.Join(tmpDir, "target.exe")
		targetCatalog := filepath.Join(tmpDir, "target-catalog")
		originalBinaryContent := []byte("original binary content")
		originalCatalogContent := []byte(`{"original":true}`)
		_ = os.WriteFile(targetBinary, originalBinaryContent, 0o755)
		_ = os.MkdirAll(targetCatalog, 0o755)
		_ = os.WriteFile(filepath.Join(targetCatalog, "agents.json"), originalCatalogContent, 0o644)

		// Create new catalog (this will succeed in step 5-6)
		newCatalog := filepath.Join(tmpDir, "new-catalog")
		_ = os.MkdirAll(newCatalog, 0o755)
		_ = os.WriteFile(filepath.Join(newCatalog, "agents.json"), []byte(`{"new":true}`), 0o644)

		// Use a non-existent path as newBinary so step 3 (rename newBinary -> targetBinary) fails
		nonExistentNewBinary := filepath.Join(tmpDir, "does-not-exist.exe")

		err := SwapInPlace(nonExistentNewBinary, newCatalog, targetBinary, targetCatalog)
		if err == nil {
			t.Fatal("expected SwapInPlace to fail when new binary doesn't exist, got nil")
		}

		// CRITICAL: Verify that targetBinary still contains the ORIGINAL content (rollback worked)
		data, err := os.ReadFile(targetBinary)
		if err != nil {
			t.Fatalf("read target binary after rollback: %v", err)
		}
		if string(data) != string(originalBinaryContent) {
			t.Errorf("ROLLBACK FAILED: target binary = %q, want original %q", string(data), string(originalBinaryContent))
		}

		// CRITICAL: Verify that targetCatalog still contains the ORIGINAL content (catalog was not touched)
		catalogData, err := os.ReadFile(filepath.Join(targetCatalog, "agents.json"))
		if err != nil {
			t.Fatalf("read target catalog after rollback: %v", err)
		}
		if string(catalogData) != string(originalCatalogContent) {
			t.Errorf("ROLLBACK FAILED: catalog = %q, want original %q", string(catalogData), string(originalCatalogContent))
		}
	})

	t.Run("rollback on step 6 failure (new catalog rename fails)", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create target binary and catalog
		targetBinary := filepath.Join(tmpDir, "target.exe")
		targetCatalog := filepath.Join(tmpDir, "target-catalog")
		originalBinaryContent := []byte("original binary content")
		originalCatalogContent := []byte(`{"original":true}`)
		_ = os.WriteFile(targetBinary, originalBinaryContent, 0o755)
		_ = os.MkdirAll(targetCatalog, 0o755)
		_ = os.WriteFile(filepath.Join(targetCatalog, "agents.json"), originalCatalogContent, 0o644)

		// Create new binary (this will succeed in step 1-3)
		newBinary := filepath.Join(tmpDir, "new.exe")
		_ = os.WriteFile(newBinary, []byte("new binary"), 0o755)

		// Use a non-existent path as newCatalog so step 6 (rename newCatalog -> targetCatalog) fails
		nonExistentNewCatalog := filepath.Join(tmpDir, "does-not-exist-catalog")

		err := SwapInPlace(newBinary, nonExistentNewCatalog, targetBinary, targetCatalog)
		if err == nil {
			t.Fatal("expected SwapInPlace to fail when new catalog doesn't exist, got nil")
		}

		// CRITICAL: Verify that targetBinary still contains the ORIGINAL content (binary was rolled back)
		data, err := os.ReadFile(targetBinary)
		if err != nil {
			t.Fatalf("read target binary after rollback: %v", err)
		}
		if string(data) != string(originalBinaryContent) {
			t.Errorf("ROLLBACK FAILED: target binary = %q, want original %q", string(data), string(originalBinaryContent))
		}

		// CRITICAL: Verify that targetCatalog still contains the ORIGINAL content (catalog was rolled back)
		catalogData, err := os.ReadFile(filepath.Join(targetCatalog, "agents.json"))
		if err != nil {
			t.Fatalf("read target catalog after rollback: %v", err)
		}
		if string(catalogData) != string(originalCatalogContent) {
			t.Errorf("ROLLBACK FAILED: catalog = %q, want original %q", string(catalogData), string(originalCatalogContent))
		}
	})
}

// --- VerifySHA256Checksum ---

func TestVerifySHA256Checksum(t *testing.T) {
	content := []byte("hello world\n")
	expected := "a948904f2f0f479b8f8197694b30184b0d2ed1c1cd2a1ec0fb85d299a192a447"

	tmpFile := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(tmpFile, content, 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	t.Run("matching hash succeeds", func(t *testing.T) {
		err := VerifySHA256Checksum(tmpFile, expected)
		if err != nil {
			t.Fatalf("expected checksum verification to pass, got: %v", err)
		}
	})

	t.Run("case insensitive match succeeds", func(t *testing.T) {
		err := VerifySHA256Checksum(tmpFile, strings.ToUpper(expected))
		if err != nil {
			t.Fatalf("expected uppercase hash to pass, got: %v", err)
		}
	})

	t.Run("mismatched hash fails", func(t *testing.T) {
		err := VerifySHA256Checksum(tmpFile, "0000000000000000000000000000000000000000000000000000000000000000")
		if err == nil {
			t.Fatal("expected error for mismatched hash, got nil")
		}
		if !strings.Contains(err.Error(), "checksum mismatch") {
			t.Errorf("expected checksum mismatch error, got: %v", err)
		}
	})

	t.Run("non-existent file fails", func(t *testing.T) {
		err := VerifySHA256Checksum(filepath.Join(t.TempDir(), "nonexistent.txt"), expected)
		if err == nil {
			t.Fatal("expected error for missing file, got nil")
		}
	})
}

// --- ParseChecksumFile ---

func TestParseChecksumFile(t *testing.T) {
	manifest := `
# SHA256 checksums
abc123hash123456789012345678901234567890123456789012345678901234  asi-windows.tar.gz
def456hash123456789012345678901234567890123456789012345678901234 *asi-linux.tar.gz
`

	t.Run("extract plain filename", func(t *testing.T) {
		hash, err := ParseChecksumFile(manifest, "asi-windows.tar.gz")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hash != "abc123hash123456789012345678901234567890123456789012345678901234" {
			t.Errorf("got hash %q, want %q", hash, "abc123hash123456789012345678901234567890123456789012345678901234")
		}
	})

	t.Run("extract binary prefixed filename", func(t *testing.T) {
		hash, err := ParseChecksumFile(manifest, "asi-linux.tar.gz")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hash != "def456hash123456789012345678901234567890123456789012345678901234" {
			t.Errorf("got hash %q, want %q", hash, "def456hash123456789012345678901234567890123456789012345678901234")
		}
	})

	t.Run("missing asset returns error", func(t *testing.T) {
		_, err := ParseChecksumFile(manifest, "asi-darwin.tar.gz")
		if err == nil {
			t.Fatal("expected error for missing asset in manifest, got nil")
		}
	})
}

// --- FindChecksumAsset ---

func TestFindChecksumAsset(t *testing.T) {
	rel := Release{
		TagName: "v1.0.0",
		Assets: []Asset{
			{Name: "asi-windows.tar.gz"},
			{Name: "checksums.txt"},
		},
	}

	asset, found := FindChecksumAsset(rel)
	if !found {
		t.Fatal("expected checksums.txt asset to be found")
	}
	if asset.Name != "checksums.txt" {
		t.Errorf("got asset %q, want checksums.txt", asset.Name)
	}

	noChecksumRel := Release{
		TagName: "v1.0.0",
		Assets: []Asset{
			{Name: "asi-windows.tar.gz"},
		},
	}

	_, found = FindChecksumAsset(noChecksumRel)
	if found {
		t.Error("expected FindChecksumAsset to return false when no checksum asset exists")
	}
}

// --- CheckUpdateAvailable ---

func TestCheckUpdateAvailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `{"tag_name":"v1.2.0","assets":[]}`)
	}))
	defer server.Close()

	t.Run("update available", func(t *testing.T) {
		hasUpdate, latest, _, err := CheckUpdateAvailable(server.URL, "owner", "repo", "", "1.0.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !hasUpdate {
			t.Error("expected hasUpdate to be true")
		}
		if latest != "1.2.0" {
			t.Errorf("latest = %q, want %q", latest, "1.2.0")
		}
	})

	t.Run("already up to date", func(t *testing.T) {
		hasUpdate, latest, _, err := CheckUpdateAvailable(server.URL, "owner", "repo", "", "1.2.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hasUpdate {
			t.Error("expected hasUpdate to be false")
		}
		if latest != "1.2.0" {
			t.Errorf("latest = %q, want %q", latest, "1.2.0")
		}
	})
}

// --- Helper to suppress unused import warnings ---

var _ = io.Copy  // ensure io is used transitively through the package under test
var _ = time.Second // ensure time is available for timeout testing

