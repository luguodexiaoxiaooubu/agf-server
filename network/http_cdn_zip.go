package network

import (
	"archive/zip"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxArchivedHotVersionBytes = 64 * 1024

var cdnArchiveRecheckInterval = 3 * time.Second

type cdnArchiveEntry struct {
	file    *os.File
	offset  int64
	size    int64
	modTime time.Time
	name    string
}

type cdnArchivePartInfo struct {
	Index   int       `json:"index"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Entries int       `json:"entries"`
	file    *os.File  `json:"-"`
	modTime time.Time `json:"-"`
}

type cdnArchiveIndex struct {
	mu            sync.Mutex
	refs          int
	files         []*os.File
	parts         []cdnArchivePartInfo
	entries       map[string]cdnArchiveEntry
	sharedBundles map[string]string
	archiveCount  int
}

func (idx *cdnArchiveIndex) retain() bool {
	if idx == nil {
		return false
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.refs <= 0 {
		return false
	}
	idx.refs++
	return true
}

func (idx *cdnArchiveIndex) release() {
	if idx == nil {
		return
	}
	idx.mu.Lock()
	if idx.refs <= 0 {
		idx.mu.Unlock()
		return
	}
	idx.refs--
	var files []*os.File
	if idx.refs == 0 {
		files = idx.files
		idx.files = nil
	}
	idx.mu.Unlock()
	for _, f := range files {
		if f != nil {
			_ = f.Close()
		}
	}
}

func (idx *cdnArchiveIndex) close() {
	idx.release()
}

func (idx *cdnArchiveIndex) lookup(cleanPath string) (cdnArchiveEntry, bool) {
	if idx == nil || len(idx.entries) == 0 {
		return cdnArchiveEntry{}, false
	}
	e, ok := idx.entries[cleanPath]
	return e, ok
}

func (idx *cdnArchiveIndex) readSmallFile(cleanPath string) ([]byte, bool) {
	e, ok := idx.lookup(cleanPath)
	if !ok || e.file == nil || e.size < 0 || e.size > maxArchivedHotVersionBytes {
		return nil, false
	}
	buf := make([]byte, e.size)
	if e.size == 0 {
		return buf, true
	}
	sr := io.NewSectionReader(e.file, e.offset, e.size)
	if _, err := io.ReadFull(sr, buf); err != nil {
		return nil, false
	}
	return buf, true
}

func splitEnvPathList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == os.PathListSeparator || r == ';' || r == ','
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		key := strings.ToLower(abs)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, abs)
	}
	return out
}

// normalizeZipCDNPath maps a zip entry name onto the canonical /files/... CDN path.
// Rejects traversal segments, null bytes, and entries outside files/.
func normalizeZipCDNPath(raw string) (string, bool) {
	if raw == "" || strings.ContainsRune(raw, '\x00') {
		return "", false
	}
	s := strings.ReplaceAll(raw, "\\", "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return "", false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return "", false
		}
	}
	for _, prefix := range []string{
		"cdn/go.OtakuGames.ArteryGear.bilibili/",
		"go.OtakuGames.ArteryGear.bilibili/",
	} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
			break
		}
	}
	if strings.HasPrefix(s, "ag_game/") || strings.HasPrefix(s, "UnityCache/") {
		s = "files/" + s
	}
	if !strings.HasPrefix(s, "files/") {
		return "", false
	}
	cleaned := path.Clean("/" + s)
	if !strings.HasPrefix(cleaned, "/files/") {
		return "", false
	}
	return cleaned, true
}

func isIgnoredNonCDNZipName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" || strings.HasPrefix(low, ".") || !strings.HasSuffix(low, ".zip") {
		return true
	}
	for _, prefix := range []string{
		"03_电脑服务端_",
		"02_双端通用_",
		"agf_patch_",
		"agf_server_",
		"backup_",
	} {
		if strings.HasPrefix(low, prefix) {
			return true
		}
	}
	return false
}

func archiveLoadOrderKey(zipPath string) (int, string) {
	base := strings.ToLower(filepath.Base(zipPath))
	// Base/part archives load first; patch archives load last so patch entries override base.
	if strings.Contains(base, "patch") {
		return 1, base
	}
	return 0, base
}

func compareNaturalString(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		da := ca >= '0' && ca <= '9'
		db := cb >= '0' && cb <= '9'
		if da && db {
			ja := ia
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			jb := ib
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na := strings.TrimLeft(a[ia:ja], "0")
			nb := strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				if len(na) < len(nb) {
					return -1
				}
				return 1
			}
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			if ja-ia != jb-ib {
				if ja-ia < jb-ib {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if len(a)-ia != len(b)-ib {
		if len(a)-ia < len(b)-ib {
			return -1
		}
		return 1
	}
	return 0
}

func compareCDNZipPaths(a, b string) bool {
	pa, ba := archiveLoadOrderKey(a)
	pb, bb := archiveLoadOrderKey(b)
	if pa != pb {
		return pa < pb
	}
	if cmp := compareNaturalString(ba, bb); cmp != 0 {
		return cmp < 0
	}
	return strings.ToLower(a) < strings.ToLower(b)
}

func discoverCDNZipPaths(primaryRoot string, fallbackDirs, archiveDirs []string) []string {
	candidates := make([]string, 0, 2+len(fallbackDirs)+len(archiveDirs))
	seenDirs := make(map[string]struct{})
	seenFiles := make(map[string]struct{})
	var found []string

	addCandidate := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		candidates = append(candidates, abs)
	}

	addCandidate(primaryRoot)
	for _, d := range fallbackDirs {
		addCandidate(d)
	}
	for _, d := range archiveDirs {
		addCandidate(d)
	}

	for _, c := range candidates {
		fi, err := os.Stat(c)
		if err != nil {
			continue
		}
		if !fi.IsDir() {
			if !isIgnoredNonCDNZipName(filepath.Base(c)) {
				key := strings.ToLower(c)
				if _, dup := seenFiles[key]; !dup {
					seenFiles[key] = struct{}{}
					found = append(found, c)
				}
			}
			continue
		}
		dkey := strings.ToLower(c)
		if _, dup := seenDirs[dkey]; dup {
			continue
		}
		seenDirs[dkey] = struct{}{}

		entries, err := os.ReadDir(c)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if isIgnoredNonCDNZipName(name) {
				continue
			}
			fp := filepath.Join(c, name)
			fkey := strings.ToLower(fp)
			if _, dup := seenFiles[fkey]; !dup {
				seenFiles[fkey] = struct{}{}
				found = append(found, fp)
			}
		}
	}

	sort.Slice(found, func(i, j int) bool {
		return compareCDNZipPaths(found[i], found[j])
	})
	return found
}

func openCDNArchiveIndex(zipPaths []string) *cdnArchiveIndex {
	if len(zipPaths) == 0 {
		return &cdnArchiveIndex{refs: 1}
	}
	idx := &cdnArchiveIndex{
		refs:          1,
		entries:       make(map[string]cdnArchiveEntry, 1024),
		sharedBundles: make(map[string]string, 32),
	}
	for _, zp := range zipPaths {
		f, err := os.Open(zp)
		if err != nil {
			log.Printf("[HTTP-CDN] WARN open archive %s failed: %v", zp, err)
			continue
		}
		fi, err := f.Stat()
		if err != nil || fi.Size() <= 0 {
			_ = f.Close()
			continue
		}
		zr, err := zip.NewReader(f, fi.Size())
		if err != nil {
			log.Printf("[HTTP-CDN] WARN parse zip %s failed: %v", zp, err)
			_ = f.Close()
			continue
		}
		keptFile := false
		warnedCompressed := false
		addedEntries := 0
		for _, zf := range zr.File {
			if zf.FileInfo().IsDir() {
				continue
			}
			cleanPath, ok := normalizeZipCDNPath(zf.Name)
			if !ok {
				continue
			}
			if zf.Method != zip.Store {
				if !warnedCompressed {
					log.Printf("[HTTP-CDN] WARN archive %s entry %s uses method=%d (must be STORE=0 for zero-copy streaming); skipping compressed entries",
						zp, zf.Name, zf.Method)
					warnedCompressed = true
				}
				continue
			}
			off, err := zf.DataOffset()
			if err != nil {
				continue
			}
			size := int64(zf.UncompressedSize64)
			if size < 0 {
				continue
			}
			idx.entries[cleanPath] = cdnArchiveEntry{
				file:    f,
				offset:  off,
				size:    size,
				modTime: zf.Modified,
				name:    path.Base(cleanPath),
			}
			if dirName, ok := parseSharedBundlePayloadDir(cleanPath); ok && size > 0 {
				idx.sharedBundles[dirName] = cleanPath
			}
			keptFile = true
			addedEntries++
		}
		if keptFile {
			idx.files = append(idx.files, f)
			idx.parts = append(idx.parts, cdnArchivePartInfo{
				Index:   len(idx.parts),
				Name:    filepath.Base(zp),
				Size:    fi.Size(),
				Entries: addedEntries,
				file:    f,
				modTime: fi.ModTime(),
			})
			idx.archiveCount++
			log.Printf("[HTTP-CDN] Mounted STORE archive %s (%d entries, %d MB)", zp, addedEntries, fi.Size()/(1024*1024))
		} else {
			_ = f.Close()
		}
	}
	return idx
}

func (g *HTTPGateway) handleCDNPartsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	idx, release := g.acquireCDNArchiveIndex()
	defer release()
	parts := make([]cdnArchivePartInfo, 0)
	totalFiles := 0
	var totalBytes int64
	if idx != nil && len(idx.parts) > 0 {
		parts = idx.parts
		for _, p := range idx.parts {
			totalFiles += p.Entries
			totalBytes += p.Size
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Version    string               `json:"version"`
		TotalFiles int                  `json:"total_files"`
		TotalBytes int64                `json:"total_bytes"`
		Parts      []cdnArchivePartInfo `json:"parts"`
	}{
		Version:    g.currentHotVersion(),
		TotalFiles: totalFiles,
		TotalBytes: totalBytes,
		Parts:      parts,
	})
}

func (g *HTTPGateway) handleCDNPartDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	rawIdx := strings.TrimPrefix(r.URL.Path, "/__agf_cdn_part/")
	rawIdx = strings.Trim(rawIdx, "/")
	partIdx, err := strconv.Atoi(rawIdx)
	if err != nil || partIdx < 0 {
		http.NotFound(w, r)
		return
	}
	idx, release := g.acquireCDNArchiveIndex()
	defer release()
	if idx == nil || partIdx >= len(idx.parts) {
		http.NotFound(w, r)
		return
	}
	p := idx.parts[partIdx]
	if p.file == nil {
		http.NotFound(w, r)
		return
	}
	log.Printf("[HTTP-CDN] Streaming STORE part[%d] %s (%d MB) to %s", partIdx, p.Name, p.Size/(1024*1024), r.RemoteAddr)
	w.Header().Set("Content-Type", "application/zip")
	sr := io.NewSectionReader(p.file, 0, p.sizeOrZero())
	http.ServeContent(w, r, p.Name, p.modTime, sr)
}

func (p cdnArchivePartInfo) sizeOrZero() int64 {
	if p.Size < 0 {
		return 0
	}
	return p.Size
}

func parseSharedBundlePayloadDir(cleanPath string) (string, bool) {
	const prefix = "/files/UnityCache/Shared/"
	if !strings.HasPrefix(cleanPath, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(cleanPath, prefix)
	parts := strings.Split(rest, "/")
	// Expected: {bundleDirName}/{hash}/__data
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] != "__data" {
		return "", false
	}
	return parts[0], true
}
