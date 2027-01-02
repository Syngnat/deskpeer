package agentcli

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	agyImportMaxSingleFileBytes = 20 * 1024 * 1024
	agyImportMaxBrainBytes      = 50 * 1024 * 1024
	agyImportMaxBrainFiles      = 500
)

var (
	agyImportMu    sync.Mutex
	sqliteFileHead = []byte("SQLite format 3\x00")
)

func validateSafeConversationFilename(convID string) (string, error) {
	clean, err := validateSafeToken("conversation_id", convID, 128)
	if err != nil {
		return "", err
	}
	if clean == "" {
		return "", errors.New("conversation_id is required")
	}
	if clean == "." || clean == ".." || strings.Contains(clean, "..") {
		return "", errors.New("conversation_id must not contain path traversal")
	}
	if strings.ContainsAny(clean, `/\:*?"<>|`) {
		return "", errors.New("conversation_id contains invalid path character")
	}
	return clean, nil
}

// ensureAgyConversationImportedForActiveUser resolves the active user's home
// directory (before entering Windows LocalSystem impersonation) and safely
// clones an Antigravity Desktop/IDE Client conversation into the CLI store
// (~/.gemini/antigravity-cli/) when it is not yet present there.
func ensureAgyConversationImportedForActiveUser(homeOverride, convID string) error {
	if strings.TrimSpace(convID) == "" {
		return nil
	}
	home := strings.TrimSpace(homeOverride)
	if home == "" {
		home = effectiveUserHomeDir()
	}
	if home == "" {
		return nil
	}
	return withConsoleUserImpersonation(func() error {
		return EnsureAgyConversationImported(home, convID)
	})
}

func ensureSafeAgyDirChainUnderHome(home string, create bool, segments ...string) (string, bool, error) {
	base := stripWindowsVerbatimPrefix(strings.TrimSpace(home))
	if base == "" || isWindowsUNCPath(base) {
		return "", false, errors.New("unsafe user home directory")
	}
	cur := filepath.Clean(base)
	if winlock.IsReparsePoint(cur) {
		return "", false, errors.New("refusing to traverse reparse-point home directory")
	}
	if info, err := os.Lstat(cur); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", false, errors.New("user home directory does not exist or is a symlink")
	}
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`) {
			return "", false, errors.New("invalid directory segment")
		}
		cur = filepath.Join(cur, seg)
		if winlock.IsReparsePoint(cur) {
			return "", false, fmt.Errorf("refusing to traverse reparse point: %s", cur)
		}
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				if !create {
					return "", false, nil
				}
				if mErr := os.Mkdir(cur, 0o700); mErr != nil && !os.IsExist(mErr) {
					return "", false, mErr
				}
				if winlock.IsReparsePoint(cur) {
					return "", false, fmt.Errorf("refusing to traverse reparse point after mkdir: %s", cur)
				}
				info, err = os.Lstat(cur)
				if err != nil {
					return "", false, err
				}
			} else {
				return "", false, err
			}
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", false, fmt.Errorf("refusing to traverse symlink or non-directory: %s", cur)
		}
	}
	return cur, true, nil
}

// EnsureAgyConversationImported ensures an Antigravity Desktop/IDE Client
// conversation under <home>/.gemini/antigravity/ is cloned into the isolated
// Antigravity CLI store (<home>/.gemini/antigravity-cli/) before launching
// `agy --conversation <id>`.
//
// Invariants:
//   - Never modifies or locks the source Client database in place.
//   - Never overwrites an existing CLI conversation (.db or .pb).
//   - Folds source WAL frames via an isolated temp copy so live Client sessions
//     import cleanly with their latest turns intact.
func EnsureAgyConversationImported(home, convID string) error {
	home = strings.TrimSpace(home)
	if home == "" {
		return nil
	}
	safeID, err := validateSafeConversationFilename(convID)
	if err != nil {
		return err
	}

	agyImportMu.Lock()
	defer agyImportMu.Unlock()

	if existingCLIConvDir, exists, cErr := ensureSafeAgyDirChainUnderHome(home, false, ".gemini", "antigravity-cli", "conversations"); cErr != nil {
		return cErr
	} else if exists {
		dstDB := filepath.Join(existingCLIConvDir, safeID+".db")
		dstPB := filepath.Join(existingCLIConvDir, safeID+".pb")
		if fileExistsNonDir(dstDB) || fileExistsNonDir(dstPB) {
			return nil
		}
	}

	clientConvDir, clientExists, err := ensureSafeAgyDirChainUnderHome(home, false, ".gemini", "antigravity", "conversations")
	if err != nil {
		return err
	}
	if !clientExists {
		return nil
	}

	srcDB := filepath.Join(clientConvDir, safeID+".db")
	srcPB := filepath.Join(clientConvDir, safeID+".pb")
	_, hasSrcDB := lstatRegularNoReparse(srcDB)
	_, hasSrcPB := lstatRegularNoReparse(srcPB)
	if !hasSrcDB && !hasSrcPB {
		return nil
	}

	cliConvDir, _, err := ensureSafeAgyDirChainUnderHome(home, true, ".gemini", "antigravity-cli", "conversations")
	if err != nil {
		return err
	}
	dstDB := filepath.Join(cliConvDir, safeID+".db")
	dstPB := filepath.Join(cliConvDir, safeID+".pb")
	if fileExistsNonDir(dstDB) || fileExistsNonDir(dstPB) {
		return nil
	}

	imported := false
	switch {
	case hasSrcDB:
		if pathExistsLstat(srcDB + "-wal") {
			if _, ok := lstatRegularNoReparse(srcDB + "-wal"); !ok {
				return errors.New("refusing to read symlink/reparse source WAL file")
			}
		}
		if err := importAgySQLiteConversation(srcDB, dstDB); err != nil {
			return err
		}
		imported = true
	case hasSrcPB:
		if err := copyFileAtomic(srcPB, dstPB, 0o600); err != nil {
			return err
		}
		imported = true
	default:
		return nil
	}

	if imported {
		if srcBrain, brainOK, bErr := ensureSafeAgyDirChainUnderHome(home, false, ".gemini", "antigravity", "brain", safeID); bErr == nil && brainOK {
			if dstBrainRoot, _, dErr := ensureSafeAgyDirChainUnderHome(home, true, ".gemini", "antigravity-cli", "brain"); dErr == nil {
				dstBrain := filepath.Join(dstBrainRoot, safeID)
				if !pathExistsLstat(dstBrain) {
					_ = copyDirAtomicSafe(srcBrain, dstBrain, agyImportMaxBrainBytes, agyImportMaxBrainFiles)
				}
			}
		}

		if srcAnnDir, ok := verifySafeDirChainUnderHome(home, ".gemini", "antigravity", "annotations"); ok {
			srcAnn := filepath.Join(srcAnnDir, safeID+".pbtxt")
			if srcInfo, ok := lstatRegularNoReparse(srcAnn); ok {
				if dstAnnDir, _, aErr := ensureSafeAgyDirChainUnderHome(home, true, ".gemini", "antigravity-cli", "annotations"); aErr == nil {
					dstAnn := filepath.Join(dstAnnDir, safeID+".pbtxt")
					if !pathExistsLstat(dstAnn) {
						if err := copyFileAtomic(srcAnn, dstAnn, 0o600); err == nil {
							// Preserve source mtime so the one-time CLI snapshot never spuriously
							// outranks subsequent Desktop Client edits or unarchives.
							_ = os.Chtimes(dstAnn, srcInfo.ModTime(), srcInfo.ModTime())
						}
					}
				}
			}
		}
	}
	return nil
}

func importAgySQLiteConversation(srcDB, dstDB string) error {
	dstDir := filepath.Dir(dstDB)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return fmt.Errorf("create agy cli conversations dir: %w", err)
	}
	tmpDir, err := os.MkdirTemp(dstDir, ".deskpeer-import-*")
	if err != nil {
		return fmt.Errorf("create temp import dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tmpDB := filepath.Join(tmpDir, filepath.Base(dstDB))
	if looksLikeSQLiteFile(srcDB) {
		if err := sqliteVacuumInto(srcDB, tmpDB); err != nil {
			_ = os.Remove(tmpDB)
			if copyErr := copyAgySQLiteWithWALFallback(srcDB, tmpDB); copyErr != nil {
				return copyErr
			}
		}
	} else {
		if err := copyRegularFile(srcDB, tmpDB, 0o600, 0); err != nil {
			return fmt.Errorf("copy source conversation db: %w", err)
		}
	}

	_ = os.Chmod(tmpDB, 0o600)
	if fileExistsNonDir(dstDB) {
		return nil
	}
	if err := os.Rename(tmpDB, dstDB); err != nil {
		if fileExistsNonDir(dstDB) {
			return nil
		}
		return fmt.Errorf("publish imported conversation db: %w", err)
	}
	return nil
}

func sqliteVacuumInto(srcDB, dstDB string) error {
	slashed := filepath.ToSlash(filepath.Clean(srcDB))
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := &url.URL{
		Scheme: "file",
		Path:   slashed,
	}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(2000)")
	q.Add("_pragma", "query_only(ON)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`VACUUM INTO ?`, dstDB); err != nil {
		return err
	}
	return db.Close()
}

func copyAgySQLiteWithWALFallback(srcDB, tmpDB string) error {
	if err := copyRegularFile(srcDB, tmpDB, 0o600, 0); err != nil {
		return fmt.Errorf("copy source conversation db: %w", err)
	}
	// Copy only -wal (never -shm) so SQLite validates frame checksums and
	// rebuilds a consistent -shm when folding WAL into the temp copy.
	if isRegularFileNoSymlink(srcDB + "-wal") {
		_ = copyRegularFile(srcDB+"-wal", tmpDB+"-wal", 0o600, 0)
	}
	if err := foldSQLiteWALInPlace(tmpDB); err != nil {
		return fmt.Errorf("checkpoint imported conversation db: %w", err)
	}
	_ = os.Remove(tmpDB + "-wal")
	_ = os.Remove(tmpDB + "-shm")
	return nil
}

func foldSQLiteWALInPlace(dbPath string) error {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout(2000)`); err != nil {
		return err
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return err
	}
	if _, err := db.Exec(`PRAGMA journal_mode=DELETE`); err != nil {
		return err
	}
	return db.Close()
}

func looksLikeSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [16]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil || n < len(sqliteFileHead) {
		return false
	}
	return bytes.Equal(head[:], sqliteFileHead)
}

func fileExistsNonDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func pathExistsLstat(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func isRegularFileNoSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDirNoSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

func copyRegularFile(src, dst string, mode os.FileMode, maxBytes int64) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("source is not a regular file")
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return errors.New("source file exceeds size limit")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	var reader io.Reader = in
	if maxBytes > 0 {
		reader = io.LimitReader(in, maxBytes+1)
	}
	n, copyErr := io.Copy(out, reader)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if maxBytes > 0 && n > maxBytes {
		_ = os.Remove(dst)
		return errors.New("source file exceeded size limit during copy")
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return nil
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	dstDir := filepath.Dir(dst)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dstDir, ".deskpeer-copy-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	if err := copyRegularFile(src, tmpPath, mode, 0); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		if fileExistsNonDir(dst) {
			return nil
		}
		return err
	}
	return nil
}

func copyDirAtomicSafe(srcDir, dstDir string, maxTotalBytes int64, maxFiles int) error {
	parent := filepath.Dir(dstDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(parent, ".deskpeer-brain-*")
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	var totalBytes int64
	fileCount := 0

	// Prioritize transcript logs first so they are never crowded out by large artifacts.
	transcriptRel := filepath.Join(".system_generated", "logs", "transcript.jsonl")
	transcriptSrc := filepath.Join(srcDir, transcriptRel)
	copiedRel := make(map[string]struct{})
	if isRegularFileNoSymlink(transcriptSrc) {
		if info, err := os.Lstat(transcriptSrc); err == nil && info.Size() <= agyImportMaxSingleFileBytes {
			dstFile := filepath.Join(tmpDir, transcriptRel)
			if err := os.MkdirAll(filepath.Dir(dstFile), 0o700); err == nil {
				if err := copyRegularFile(transcriptSrc, dstFile, 0o600, agyImportMaxSingleFileBytes); err == nil {
					totalBytes += info.Size()
					fileCount++
					copiedRel[transcriptRel] = struct{}{}
				}
			}
		}
	}

	_ = filepath.WalkDir(srcDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == srcDir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil || !isSafeRelSubpath(rel) {
			return nil
		}
		if _, done := copiedRel[rel]; done {
			return nil
		}
		target := filepath.Join(tmpDir, rel)
		if d.IsDir() {
			_ = os.MkdirAll(target, 0o700)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if fileCount >= maxFiles {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > agyImportMaxSingleFileBytes || totalBytes+info.Size() > maxTotalBytes {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil
		}
		if err := copyRegularFile(p, target, 0o600, agyImportMaxSingleFileBytes); err == nil {
			totalBytes += info.Size()
			fileCount++
		}
		return nil
	})

	if pathExistsLstat(dstDir) {
		return nil
	}
	if err := os.Rename(tmpDir, dstDir); err != nil {
		if pathExistsLstat(dstDir) {
			return nil
		}
		return err
	}
	success = true
	return nil
}
