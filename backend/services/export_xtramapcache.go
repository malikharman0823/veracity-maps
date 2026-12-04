package services

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
)

const (
	xtraMapCacheFormatName = "xtramapcache"
	xtraMapIndexFilename   = "dxcache.map"
	dotNetUnixEpochTicks   = int64(621355968000000000)
)

type xtraMapIndexEntry struct {
	Filename  string
	Timestamp int64
	SizeBytes int64
}

// DotNetDateTimeToBinary encodes a Go time.Time into a signed 64-bit .NET DateTime.ToBinary()
// integer using DateTimeKind.Local (top 2 bits = 10, lower 62 bits = 100ns ticks since 0001-01-01).
func DotNetDateTimeToBinary(t time.Time) int64 {
	if t.IsZero() {
		t = time.Now()
	}
	localT := t.Local()
	_, offsetSec := localT.Zone()
	ticks := (localT.UnixNano() / 100) + int64(offsetSec)*10_000_000 + dotNetUnixEpochTicks
	const kindMask = uint64(2) << 62
	const tickMask = (uint64(1) << 62) - 1
	return int64(kindMask | (uint64(ticks) & tickMask))
}

// XtraMapLayerPrefix returns the tile filename prefix for a base layer.
func XtraMapLayerPrefix(bl *models.BaseLayer) string {
	if bl == nil {
		return "custom_base_layer"
	}
	switch strings.TrimSpace(bl.ID) {
	case models.BaseLayerIDMapplsUjjainCCTV:
		return models.BaseLayerIDMapplsUjjainCCTV
	case models.BaseLayerIDUSCLKumbhMela:
		return models.BaseLayerIDUSCLKumbhMela
	default:
		clean := strings.NewReplacer("/", "_", "\\", "_", " ", "_", "..", "_").Replace(strings.TrimSpace(bl.ID))
		if clean == "" {
			return "custom_base_layer"
		}
		return clean
	}
}

// XtraMapTileFilename formats a tile filename following `<prefix>_<x>_<y>_<z>.xtramapcache`.
func XtraMapTileFilename(prefix string, x, y, z int) string {
	return fmt.Sprintf("%s_%d_%d_%d.xtramapcache", prefix, x, y, z)
}

// EncodeXtraMapTilePayload adapts validated PNG bytes into the .xtramapcache tile payload.
// Isolated in its own adapter so any future container header can be updated in one place.
func EncodeXtraMapTilePayload(pngBytes []byte) ([]byte, error) {
	if !isValidPNGSignature(pngBytes) {
		return nil, fmt.Errorf("invalid PNG tile payload for .xtramapcache (bytes=%d)", len(pngBytes))
	}
	return pngBytes, nil
}

// BuildDXCacheIndex generates the dxcache.map index contents from validated written tile entries,
// deduplicating any repeated filename and preserving deterministic CRLF line endings.
func BuildDXCacheIndex(entries []xtraMapIndexEntry, writtenSizes map[string]int64) ([]byte, error) {
	var buf bytes.Buffer
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		if _, dup := seen[e.Filename]; dup {
			continue
		}
		actualSize, ok := writtenSizes[e.Filename]
		if !ok || actualSize <= 0 || actualSize != e.SizeBytes {
			return nil, fmt.Errorf("dxcache.map validation failed for %s: written=%v actual=%d expected=%d", e.Filename, ok, actualSize, e.SizeBytes)
		}
		seen[e.Filename] = struct{}{}
		fmt.Fprintf(&buf, "%s:%d:%d\r\n", e.Filename, e.Timestamp, e.SizeBytes)
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("dxcache.map contains zero valid tile entries")
	}
	return buf.Bytes(), nil
}

// ValidateXtraMapCacheZIP verifies that an exported .xtramapcache ZIP contains `<prefix>/dxcache.map`
// and that every index entry references an existing `<prefix>/<filename>` with matching byte size.
func ValidateXtraMapCacheZIP(zipPath, prefix string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()

	files := make(map[string]uint64, len(zr.File))
	var indexFile *zip.File
	expectedIndexPath := prefix + "/" + xtraMapIndexFilename
	for _, f := range zr.File {
		files[f.Name] = f.UncompressedSize64
		if f.Name == expectedIndexPath {
			indexFile = f
		}
	}
	if indexFile == nil {
		return 0, fmt.Errorf("missing %s in xtramapcache archive", expectedIndexPath)
	}
	rc, err := indexFile.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	scanner := bufio.NewScanner(rc)
	count := 0
	seen := make(map[string]struct{})
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) != 3 {
			return 0, fmt.Errorf("invalid dxcache.map line %q", line)
		}
		name := parts[0]
		if !strings.HasSuffix(name, ".xtramapcache") {
			return 0, fmt.Errorf("invalid tile extension in dxcache.map: %q", name)
		}
		if _, dup := seen[name]; dup {
			return 0, fmt.Errorf("duplicate dxcache.map entry: %q", name)
		}
		seen[name] = struct{}{}

		if _, tsErr := strconv.ParseInt(parts[1], 10, 64); tsErr != nil {
			return 0, fmt.Errorf("invalid int64 timestamp in dxcache.map: %q", parts[1])
		}
		sz, szErr := strconv.ParseUint(parts[2], 10, 64)
		if szErr != nil || sz == 0 {
			return 0, fmt.Errorf("invalid size in dxcache.map: %q", parts[2])
		}
		zipEntrySize, exists := files[prefix+"/"+name]
		if !exists {
			return 0, fmt.Errorf("dxcache.map references missing tile %s/%s", prefix, name)
		}
		if zipEntrySize != sz {
			return 0, fmt.Errorf("size mismatch for %s: index=%d actual=%d", name, sz, zipEntrySize)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, fmt.Errorf("dxcache.map has no tile entries")
	}
	return count, nil
}
