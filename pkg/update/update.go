package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	repository       = "Trytonottry/CheckRKNTools"
	maxReleaseJSON   = 2 << 20
	maxArchiveSize   = 256 << 20
	maxBinarySize    = 128 << 20
	updateLockPath   = "/run/lock/checkrkntools-update.lock"
	defaultBackupDir = "/var/backups/checkrkntools"
)

type Binary struct{ AssetName, Path string }
type Options struct {
	Component, Installed, Service, ConfigPath, DatabaseURL, HealthURL, BackupDir string
	Binaries                                                                     []Binary
	Preserve                                                                     []string
	RequireHeartbeat                                                             bool
}
type release struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}
type backupManifest struct {
	CreatedAt        time.Time         `json:"created_at"`
	Component        string            `json:"component"`
	From             string            `json:"from_version"`
	To               string            `json:"to_version"`
	ReleaseURL       string            `json:"release_url"`
	Files            []string          `json:"files"`
	Database         string            `json:"database_backup,omitempty"`
	DatabaseEndpoint string            `json:"database_endpoint,omitempty"`
	SchemaVersion    string            `json:"schema_version,omitempty"`
	ReleaseAsset     string            `json:"release_asset,omitempty"`
	ReleaseSHA256    string            `json:"release_sha256,omitempty"`
	FileHashes       map[string]string `json:"file_hashes,omitempty"`
	Warnings         []string          `json:"warnings,omitempty"`
}

func Run(ctx context.Context, opts Options) error {
	if opts.Component != "server" && opts.Component != "agent" {
		return errors.New("unsupported update component")
	}
	if opts.Service == "" || len(opts.Binaries) == 0 {
		return errors.New("service and binary destinations are required")
	}
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return fmt.Errorf("self-update is supported only on Linux amd64/arm64 (current: %s/%s)", runtime.GOOS, runtime.GOARCH)
	}
	if os.Geteuid() != 0 {
		return errors.New("self-update must be run as root")
	}
	lock, err := acquireLock(updateLockPath)
	if err != nil {
		return err
	}
	defer lock.Close()

	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("release download redirected away from HTTPS")
		}
		if len(via) >= 10 {
			return errors.New("too many release download redirects")
		}
		return nil
	}}
	rel, releaseURL, err := latestRelease(ctx, client)
	if err != nil {
		return err
	}
	version := strings.TrimPrefix(rel.TagName, "v")
	if version == "" {
		return errors.New("GitHub returned an invalid release tag")
	}
	if opts.Installed != "" && opts.Installed != "dev" {
		comparison, compareErr := compareVersions(strings.TrimPrefix(opts.Installed, "v"), version)
		if compareErr != nil {
			return fmt.Errorf("compare installed and latest versions: %w", compareErr)
		}
		if comparison > 0 {
			return fmt.Errorf("installed version %s is newer than latest stable release %s; refusing downgrade", opts.Installed, rel.TagName)
		}
		if comparison == 0 {
			fmt.Printf("%s is already up to date (%s)\n", opts.Component, rel.TagName)
			return nil
		}
	}
	archiveName := fmt.Sprintf("checkrntools_%s_%s_linux_%s.tar.gz", version, opts.Component, runtime.GOARCH)
	assetURL, checksumsURL := "", ""
	for _, asset := range rel.Assets {
		if asset.Name == archiveName {
			assetURL = asset.BrowserDownloadURL
		}
		if asset.Name == "SHA256SUMS" {
			checksumsURL = asset.BrowserDownloadURL
		}
	}
	if assetURL == "" || checksumsURL == "" {
		return fmt.Errorf("release %s is missing %q or SHA256SUMS", rel.TagName, archiveName)
	}

	backupRoot := opts.BackupDir
	if backupRoot == "" {
		backupRoot = defaultBackupDir
	}
	if err := os.MkdirAll(backupRoot, 0700); err != nil {
		return fmt.Errorf("create backup root: %w", err)
	}
	backupDir, err := os.MkdirTemp(backupRoot, "update-"+opts.Component+"-"+time.Now().UTC().Format("20060102T150405Z")+"-")
	if err != nil {
		return fmt.Errorf("create update backup: %w", err)
	}
	if err := os.Chmod(backupDir, 0700); err != nil {
		return err
	}
	manifest := backupManifest{CreatedAt: time.Now().UTC(), Component: opts.Component, From: opts.Installed, To: rel.TagName, ReleaseURL: releaseURL, FileHashes: map[string]string{}}
	writeManifest := func() error {
		data, e := json.MarshalIndent(manifest, "", "  ")
		if e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(backupDir, "manifest.json"), data, 0600)
	}

	paths := append([]string(nil), opts.Preserve...)
	if opts.ConfigPath != "" {
		paths = append(paths, opts.ConfigPath)
	}
	for _, path := range unique(paths) {
		if err := copyFile(path, filepath.Join(backupDir, "preserved", filepath.Base(path))); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("backup protected file %q: %w", path, err)
			}
			continue
		}
		manifest.Files = append(manifest.Files, path)
		hash, err := hashFile(filepath.Join(backupDir, "preserved", filepath.Base(path)))
		if err != nil {
			return fmt.Errorf("hash protected backup %q: %w", path, err)
		}
		manifest.FileHashes[path] = hash
	}
	unit, err := exec.CommandContext(ctx, "systemctl", "cat", opts.Service).Output()
	if err != nil {
		return fmt.Errorf("cannot capture systemd unit %q; update aborted", opts.Service)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "systemd-unit.txt"), unit, 0600); err != nil {
		return fmt.Errorf("backup systemd unit: %w", err)
	}
	manifest.Files = append(manifest.Files, "systemd:"+opts.Service)
	hash, err := hashFile(filepath.Join(backupDir, "systemd-unit.txt"))
	if err != nil {
		return fmt.Errorf("hash systemd unit backup: %w", err)
	}
	manifest.FileHashes["systemd:"+opts.Service] = hash
	if err := backupEnvironmentFiles(unit, backupDir, &manifest); err != nil {
		return fmt.Errorf("backup systemd environment files: %w", err)
	}

	if opts.Component == "server" {
		if opts.DatabaseURL == "" {
			return errors.New("server update requires database.url or DB_URL for a pre-update database backup")
		}
		dumpPath := filepath.Join(backupDir, "database.dump")
		safeURL, password, parseErr := sanitizeDatabaseURL(opts.DatabaseURL)
		if parseErr != nil {
			return fmt.Errorf("prepare database backup connection: %w", parseErr)
		}
		cmd := exec.CommandContext(ctx, "pg_dump", "--no-password", "--format=custom", "--no-owner", "--file", dumpPath, safeURL)
		manifest.DatabaseEndpoint = redactDatabaseIdentity(safeURL)
		cmd.Env = os.Environ()
		if password != "" {
			cmd.Env = append(cmd.Env, "PGPASSWORD="+password)
		}
		if output, dumpErr := cmd.CombinedOutput(); dumpErr != nil {
			_ = os.Remove(dumpPath)
			_ = output
			return errors.New("pg_dump failed; server update aborted before service stop or binary replacement")
		}
		info, statErr := os.Stat(dumpPath)
		if statErr != nil || info.Size() == 0 {
			return errors.New("database backup is empty or unavailable; update aborted")
		}
		if err := os.Chmod(dumpPath, 0600); err != nil {
			return fmt.Errorf("protect database backup: %w", err)
		}
		if output, verifyErr := exec.CommandContext(ctx, "pg_restore", "--list", dumpPath).CombinedOutput(); verifyErr != nil {
			_ = output
			return errors.New("pg_restore could not validate the database backup; update aborted")
		}
		manifest.Database = "database.dump"
		hash, err := hashFile(dumpPath)
		if err != nil {
			return fmt.Errorf("hash database backup: %w", err)
		}
		manifest.FileHashes["database.dump"] = hash
		psql := exec.CommandContext(ctx, "psql", "-At", "--no-password", "--dbname", safeURL, "-c", "SELECT version FROM app_schema_migrations ORDER BY applied_at DESC LIMIT 1")
		psql.Env = cmd.Env
		if output, schemaErr := psql.Output(); schemaErr == nil {
			manifest.SchemaVersion = strings.TrimSpace(string(output))
		} else {
			manifest.Warnings = append(manifest.Warnings, "Could not read app_schema_migrations before update")
		}
		globalsPath := filepath.Join(backupDir, "database-globals.sql")
		globals := exec.CommandContext(ctx, "pg_dumpall", "--no-password", "--globals-only", "--no-role-passwords", "--dbname", safeURL, "--file", globalsPath)
		globals.Env = cmd.Env
		if output, globalsErr := globals.CombinedOutput(); globalsErr != nil {
			_ = os.Remove(globalsPath)
			_ = output
			manifest.Warnings = append(manifest.Warnings, "PostgreSQL global roles were not exported; ensure the database role exists before restore")
		} else if info, statErr := os.Stat(globalsPath); statErr == nil && info.Size() > 0 {
			if err := os.Chmod(globalsPath, 0600); err != nil {
				return fmt.Errorf("protect PostgreSQL globals backup: %w", err)
			}
			manifest.Database += ",database-globals.sql"
			hash, err := hashFile(globalsPath)
			if err != nil {
				return fmt.Errorf("hash PostgreSQL globals backup: %w", err)
			}
			manifest.FileHashes["database-globals.sql"] = hash
		}
	}
	if err := writeManifest(); err != nil {
		return fmt.Errorf("write backup manifest: %w", err)
	}

	archive, err := downloadToTemp(ctx, client, assetURL, maxArchiveSize)
	if err != nil {
		return fmt.Errorf("download release archive: %w", err)
	}
	defer os.Remove(archive)
	checksums, err := downloadToTemp(ctx, client, checksumsURL, 1<<20)
	if err != nil {
		return fmt.Errorf("download release checksums: %w", err)
	}
	defer os.Remove(checksums)
	if err := verifyChecksum(checksums, archiveName, archive); err != nil {
		return fmt.Errorf("release integrity check: %w", err)
	}
	manifest.ReleaseAsset = archiveName
	manifest.ReleaseSHA256, err = hashFile(archive)
	if err != nil {
		return fmt.Errorf("hash downloaded release archive: %w", err)
	}
	staged, err := stageArchive(archive, opts.Binaries)
	if err != nil {
		return err
	}
	defer func() {
		for _, p := range staged {
			_ = os.Remove(p)
		}
	}()

	old := make(map[string]string, len(opts.Binaries))
	for _, b := range opts.Binaries {
		backupPath := filepath.Join(backupDir, "binaries", filepath.Base(b.Path))
		if err := copyFile(b.Path, backupPath); err != nil {
			return fmt.Errorf("backup current binary %q: %w", b.Path, err)
		}
		old[b.Path] = backupPath
		manifest.Files = append(manifest.Files, b.Path)
		hash, err := hashFile(backupPath)
		if err != nil {
			return fmt.Errorf("hash previous binary backup %q: %w", b.Path, err)
		}
		manifest.FileHashes[b.Path] = hash
	}
	if err := writeManifest(); err != nil {
		return err
	}
	if err := systemctl(ctx, "stop", opts.Service); err != nil {
		restartErr := systemctl(context.Background(), "start", opts.Service)
		if restartErr != nil {
			return fmt.Errorf("stop service %s failed: %v; service restart also failed: %w", opts.Service, err, restartErr)
		}
		return fmt.Errorf("stop service %s failed: %w; start was requested to preserve availability", opts.Service, err)
	}
	replaced := make([]string, 0, len(opts.Binaries))
	rollback := func(cause error) error {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if stopErr := systemctl(rollbackCtx, "stop", opts.Service); stopErr != nil {
			return fmt.Errorf("%v; rollback incomplete (backup %s): could not stop service before restoring binaries: %w", cause, backupDir, stopErr)
		}
		var restoreErr error
		for i := len(replaced) - 1; i >= 0; i-- {
			target := replaced[i]
			if err := atomicCopyFile(old[target], target); err != nil && restoreErr == nil {
				restoreErr = err
			}
		}
		if restoreErr != nil {
			return fmt.Errorf("%v; rollback incomplete (backup %s): binary restore failed: %w", cause, backupDir, restoreErr)
		}
		rollbackStartedAt := time.Now()
		if startErr := systemctl(rollbackCtx, "start", opts.Service); startErr != nil {
			return fmt.Errorf("%v; previous binaries restored, but service restart failed (backup %s): %w", cause, backupDir, startErr)
		}
		if err := waitActive(rollbackCtx, opts.Service, 30*time.Second); err != nil {
			return fmt.Errorf("%v; previous binaries restored, but service did not become active (backup %s): %w", cause, backupDir, err)
		}
		if opts.HealthURL != "" {
			if err := waitHealth(rollbackCtx, client, opts.HealthURL, 30*time.Second); err != nil {
				return fmt.Errorf("%v; previous binaries restored, but rollback health check failed (backup %s): %w", cause, backupDir, err)
			}
		}
		if opts.RequireHeartbeat {
			if err := waitAgentHeartbeat(rollbackCtx, opts.Service, rollbackStartedAt, 45*time.Second); err != nil {
				return fmt.Errorf("%v; previous binaries restored, but rollback heartbeat failed (backup %s): %w", cause, backupDir, err)
			}
		}
		return fmt.Errorf("%v; previous binaries restored and passed rollback health checks (backup %s)", cause, backupDir)
	}
	for _, b := range opts.Binaries {
		if err := os.Rename(staged[b.Path], b.Path); err != nil {
			return rollback(fmt.Errorf("replace %s: %w", b.Path, err))
		}
		replaced = append(replaced, b.Path)
	}
	serviceStartedAt := time.Now()
	if err := systemctl(ctx, "start", opts.Service); err != nil {
		return rollback(fmt.Errorf("start updated service: %w", err))
	}
	if err := waitActive(ctx, opts.Service, 30*time.Second); err != nil {
		_ = systemctl(context.Background(), "stop", opts.Service)
		return rollback(fmt.Errorf("updated service did not become active: %w", err))
	}
	if opts.RequireHeartbeat {
		if err := waitAgentHeartbeat(ctx, opts.Service, serviceStartedAt, 90*time.Second); err != nil {
			_ = systemctl(context.Background(), "stop", opts.Service)
			return rollback(fmt.Errorf("updated agent did not acknowledge a heartbeat: %w", err))
		}
	}
	if opts.HealthURL != "" {
		if err := waitHealth(ctx, client, opts.HealthURL, 60*time.Second); err != nil {
			_ = systemctl(context.Background(), "stop", opts.Service)
			return rollback(fmt.Errorf("updated service health check failed: %w", err))
		}
	}
	if err := writeManifest(); err != nil {
		return fmt.Errorf("update succeeded but manifest finalization failed (backup %s): %w", backupDir, err)
	}
	fmt.Printf("Updated %s: %s -> %s\nBackup: %s\n", opts.Component, opts.Installed, rel.TagName, backupDir)
	if err := pruneBackups(backupRoot, opts.Component, 3); err != nil {
		fmt.Fprintf(os.Stderr, "warning: backup retention cleanup failed: %v\n", err)
	}
	return nil
}

func latestRelease(ctx context.Context, client *http.Client) (release, string, error) {
	var rel release
	endpoint := "https://api.github.com/repos/" + repository + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return rel, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		return rel, "", fmt.Errorf("query latest GitHub release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return rel, "", fmt.Errorf("GitHub release API returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseJSON)).Decode(&rel); err != nil {
		return rel, "", fmt.Errorf("decode GitHub release: %w", err)
	}
	if rel.Draft || rel.Prerelease || rel.TagName == "" {
		return rel, "", errors.New("GitHub latest endpoint returned a draft, prerelease or invalid release")
	}
	return rel, "https://github.com/" + repository + "/releases/tag/" + rel.TagName, nil
}

func downloadToTemp(ctx context.Context, client *http.Client, rawURL string, limit int64) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("release asset URL must be HTTPS")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("asset download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return "", errors.New("release asset exceeds size limit")
	}
	f, err := os.CreateTemp("", "checkrkntools-update-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	if copyErr == nil && n > limit {
		copyErr = errors.New("release asset exceeds size limit")
	}
	if copyErr == nil {
		copyErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(name)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(name)
		return "", closeErr
	}
	return name, nil
}

func verifyChecksum(checksumPath, name, archivePath string) error {
	file, err := os.Open(checksumPath)
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	found := ""
	count := 0
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			count++
			found = fields[0]
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if count != 1 || len(found) != 64 {
		return errors.New("checksum entry is missing, duplicated or malformed")
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if !strings.EqualFold(found, hex.EncodeToString(h.Sum(nil))) {
		return errors.New("SHA256 mismatch")
	}
	return nil
}

func stageArchive(archivePath string, binaries []Binary) (map[string]string, error) {
	expected := make(map[string]Binary, len(binaries))
	for _, b := range binaries {
		if b.AssetName == "" || b.Path == "" {
			return nil, errors.New("invalid binary mapping")
		}
		expected[b.AssetName] = b
	}
	archive, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	staged := make(map[string]string, len(binaries))
	seen := make(map[string]bool, len(expected))
	supportFiles := map[string]bool{
		"README.md":                 true,
		"LICENSE":                   true,
		"config.example.yaml":       true,
		"checkrkn-server.service":   true,
		"agent-config.example.yaml": true,
		"checkrkn-agent.service":    true,
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanup(staged)
			return nil, fmt.Errorf("read release archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeDir {
			if hdr.Name == "" || strings.HasPrefix(hdr.Name, "/") || strings.Contains(hdr.Name, "..") {
				cleanup(staged)
				return nil, errors.New("unsafe archive directory")
			}
			continue
		}
		if (hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA) || hdr.Size <= 0 || hdr.Size > maxBinarySize {
			cleanup(staged)
			return nil, fmt.Errorf("unsupported archive member %q", hdr.Name)
		}
		if strings.HasPrefix(hdr.Name, "/") || strings.Contains(hdr.Name, string(rune(92))) || strings.Contains(hdr.Name, "../") {
			cleanup(staged)
			return nil, fmt.Errorf("unsafe archive path %q", hdr.Name)
		}
		base := filepath.Base(hdr.Name)
		if filepath.Dir(hdr.Name) == "." || strings.Count(filepath.ToSlash(hdr.Name), "/") != 1 {
			cleanup(staged)
			return nil, fmt.Errorf("unexpected archive member path %q", hdr.Name)
		}
		if seen[base] {
			cleanup(staged)
			return nil, fmt.Errorf("duplicate archive member %q", base)
		}
		seen[base] = true
		b, isBinary := expected[base]
		if !isBinary {
			if supportFiles[base] {
				continue
			}
			cleanup(staged)
			return nil, fmt.Errorf("unexpected archive member %q", hdr.Name)
		}
		if _, exists := staged[b.Path]; exists {
			cleanup(staged)
			return nil, fmt.Errorf("duplicate binary destination %q", b.Path)
		}
		if err := os.MkdirAll(filepath.Dir(b.Path), 0755); err != nil {
			cleanup(staged)
			return nil, err
		}
		f, err := os.CreateTemp(filepath.Dir(b.Path), ".checkrkntools-update-*")
		if err != nil {
			cleanup(staged)
			return nil, err
		}
		tmp := f.Name()
		n, copyErr := io.Copy(f, io.LimitReader(tr, maxBinarySize+1))
		if copyErr == nil && n != hdr.Size {
			copyErr = errors.New("archive member size mismatch")
		}
		if copyErr == nil {
			copyErr = f.Chmod(0755)
		}
		if copyErr == nil {
			copyErr = f.Sync()
		}
		closeErr := f.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmp)
			cleanup(staged)
			if copyErr != nil {
				return nil, copyErr
			}
			return nil, closeErr
		}
		staged[b.Path] = tmp
	}
	if len(staged) != len(expected) {
		cleanup(staged)
		return nil, errors.New("release archive does not contain the complete expected binary set")
	}
	return staged, nil
}

func cleanup(paths map[string]string) {
	for _, p := range paths {
		_ = os.Remove(p)
	}
}
func unique(paths []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
func copyFile(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", source)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Chmod(destination, info.Mode().Perm())
}
func systemctl(ctx context.Context, action, service string) error {
	cmd := exec.CommandContext(ctx, "systemctl", action, service)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl %s failed: %s", action, strings.TrimSpace(string(output)))
	}
	return nil
}
func waitActive(ctx context.Context, service string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", service).Run() == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errors.New("systemd service did not become active before timeout")
}

func sanitizeDatabaseURL(raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", "", errors.New("database URL must use postgres:// or postgresql:// so credentials can be passed without exposing them in process arguments")
	}
	password := ""
	if u.User != nil {
		if value, ok := u.User.Password(); ok {
			password = value
			u.User = url.User(u.User.Username())
		}
	}
	query := u.Query()
	if value := query.Get("password"); value != "" {
		if password != "" {
			return "", "", errors.New("database URL contains multiple password fields")
		}
		password = value
		query.Del("password")
	}
	u.RawQuery = query.Encode()
	return u.String(), password, nil
}

func waitHealth(ctx context.Context, client *http.Client, endpoint string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err == nil {
			resp, e := client.Do(req)
			if e == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return errors.New("health endpoint did not become ready before timeout")
}
func LocalHealthURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/health"
}

func waitAgentHeartbeat(ctx context.Context, service string, startedAt time.Time, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	since := startedAt.Format(time.RFC3339Nano)
	for time.Now().Before(deadline) {
		cmd := exec.CommandContext(ctx, "journalctl", "-u", service, "--since", since, "--no-pager", "-o", "cat")
		if output, err := cmd.Output(); err == nil && strings.Contains(string(output), "heartbeat acknowledged by server") {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	return errors.New("no successful heartbeat was recorded before timeout")
}

func compareVersions(current, latest string) (int, error) {
	parse := func(value string) ([3]int, error) {
		var parts [3]int
		items := strings.Split(value, ".")
		if len(items) != 3 {
			return parts, fmt.Errorf("version %q is not numeric major.minor.patch", value)
		}
		for i, item := range items {
			n, err := strconv.Atoi(item)
			if err != nil || n < 0 {
				return parts, fmt.Errorf("version %q is not numeric major.minor.patch", value)
			}
			parts[i] = n
		}
		return parts, nil
	}
	a, err := parse(current)
	if err != nil {
		return 0, err
	}
	b, err := parse(latest)
	if err != nil {
		return 0, err
	}
	for i := range a {
		if a[i] < b[i] {
			return -1, nil
		}
		if a[i] > b[i] {
			return 1, nil
		}
	}
	return 0, nil
}

func atomicCopyFile(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", source)
	}
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(dir, ".checkrkntools-restore-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, destination); err != nil {
		return err
	}
	return nil
}

func pruneBackups(root, component string, keep int) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	prefix := "update-" + component + "-"
	type candidate struct {
		path string
		mod  time.Time
	}
	var backups []candidate
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		path := filepath.Join(root, entry.Name())
		info, err := entry.Info()
		if err != nil {
			return err
		}
		backups = append(backups, candidate{path: path, mod: info.ModTime()})
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].mod.After(backups[j].mod) })
	for i := keep; i < len(backups); i++ {
		if err := os.RemoveAll(backups[i].path); err != nil {
			return fmt.Errorf("remove old backup %s: %w", backups[i].path, err)
		}
	}
	return nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func redactDatabaseIdentity(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "redacted"
	}
	return u.Host + u.EscapedPath()
}

func backupEnvironmentFiles(unit []byte, backupDir string, manifest *backupManifest) error {
	scanner := bufio.NewScanner(bytes.NewReader(unit))
	index := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "EnvironmentFile=") {
			continue
		}
		for _, rawPath := range strings.Fields(strings.TrimPrefix(line, "EnvironmentFile=")) {
			optional := strings.HasPrefix(rawPath, "-")
			path := strings.Trim(strings.TrimPrefix(rawPath, "-"), "\"'")
			if !filepath.IsAbs(path) {
				return fmt.Errorf("EnvironmentFile path %q is not absolute", path)
			}
			destination := filepath.Join(backupDir, "environment", fmt.Sprintf("%02d-%s", index, filepath.Base(path)))
			if err := copyFile(path, destination); err != nil {
				if optional && errors.Is(err, os.ErrNotExist) {
					continue
				}
				return fmt.Errorf("copy EnvironmentFile %q: %w", path, err)
			}
			hash, err := hashFile(destination)
			if err != nil {
				return fmt.Errorf("hash EnvironmentFile %q: %w", path, err)
			}
			manifest.Files = append(manifest.Files, "environment:"+path)
			manifest.FileHashes["environment:"+path] = hash
			index++
		}
	}
	return scanner.Err()
}
