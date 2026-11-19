package base

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const fingerprintHeader = "#ORTG-CRC32: 1\npath\tcrc32\tmtime\n"
const fingerprintGroup = "#table-sha256: "

type observedFingerprint struct {
	Path  string
	CRC   uint32
	Mtime int64
}

// Readers select a snapshot by the exact TSV they opened. The old snapshot
// stays available if the main table's rename fails after staging a new one.
type fingerprintSnapshot struct {
	Table [sha256.Size]byte
	Rows  []observedFingerprint
}

type fingerprintSnapshots []fingerprintSnapshot

func (s fingerprintSnapshots) forTable(data []byte) *fingerprintSnapshot {
	sum := sha256.Sum256(data)
	for i := range s {
		if s[i].Table == sum {
			return &s[i]
		}
	}
	return nil
}

func readFingerprints(tablePath string) (fingerprintSnapshots, string, error) {
	name := filepath.Join(filepath.Dir(tablePath), FingerprintTableName)
	source := name
	raw, err := os.ReadFile(source)
	if errors.Is(err, os.ErrNotExist) {
		source = filepath.Join(filepath.Dir(tablePath), "."+FingerprintTableName)
		raw, err = os.ReadFile(source)
		if errors.Is(err, os.ErrNotExist) {
			// A writer may have renamed the legacy file between the reads.
			source = name
			raw, err = os.ReadFile(source)
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	snapshots, err := parseFingerprints(raw)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %s", err, filepath.Base(source))
	}
	return snapshots, source, nil
}

func parseFingerprints(raw []byte) (fingerprintSnapshots, error) {
	body, ok := strings.CutPrefix(strings.ReplaceAll(string(raw), "\r\n", "\n"), fingerprintHeader)
	if !ok {
		return nil, ErrCorrupt
	}
	var snapshots fingerprintSnapshots
	for line := range strings.SplitSeq(body, "\n") {
		if line == "" {
			continue
		}
		if text, group := strings.CutPrefix(line, fingerprintGroup); group && !strings.ContainsRune(line, '\t') {
			var sum [sha256.Size]byte
			if len(text) != hex.EncodedLen(len(sum)) || len(snapshots) == 2 {
				return nil, ErrCorrupt
			}
			if _, err := hex.Decode(sum[:], []byte(text)); err != nil || len(snapshots) == 1 && snapshots[0].Table == sum {
				return nil, ErrCorrupt
			}
			snapshots = append(snapshots, fingerprintSnapshot{Table: sum})
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || len(snapshots) == 0 {
			return nil, ErrCorrupt
		}
		p := fields[0]
		local := filepath.FromSlash(p)
		if p == "" || filepath.ToSlash(filepath.Clean(local)) != p || p == "." || p == ".." ||
			strings.HasPrefix(p, "../") || strings.ContainsAny(p, "\x00\r\n") ||
			filepath.IsAbs(local) || filepath.VolumeName(local) != "" {
			return nil, ErrCorrupt
		}
		snap := &snapshots[len(snapshots)-1]
		if rows := snap.Rows; len(rows) > 0 && rows[len(rows)-1].Path >= p {
			return nil, ErrCorrupt
		}
		crc, err := strconv.ParseUint(fields[1], 16, 32)
		if err != nil {
			return nil, ErrCorrupt
		}
		mtime := zeroTime
		if fields[2] != "" {
			mtime, err = time.Parse(time.RFC3339, fields[2])
			if err != nil {
				return nil, ErrCorrupt
			}
		}
		snap.Rows = append(snap.Rows, observedFingerprint{Path: p, CRC: uint32(crc), Mtime: mtime.Unix()})
	}
	if len(snapshots) == 0 {
		return nil, ErrCorrupt
	}
	return snapshots, nil
}

func publishFingerprints(tablePath string, old, next []byte, rows []observedFingerprint) error {
	snapshots, source, err := readFingerprints(tablePath)
	if err != nil {
		return err
	}
	if len(rows) == 0 && len(snapshots) == 0 {
		return nil
	}
	root := filepath.Dir(tablePath)
	name := filepath.Join(root, FingerprintTableName)
	legacy := source != "" && source != name
	existing := snapshots.forTable(next)
	unchanged := existing != nil && slices.Equal(existing.Rows, rows)
	if unchanged && !legacy {
		return nil
	}
	if err := ExcludeLocal(root, []string{"/" + FingerprintTableName, "/" + FingerprintTableName + ".tmp*"}); err != nil {
		return err
	}
	if legacy {
		if err := os.Rename(source, name); err != nil {
			return err
		}
		if unchanged {
			return nil
		}
	}

	out := fingerprintSnapshots{{Table: sha256.Sum256(next), Rows: rows}}
	if !bytes.Equal(old, next) {
		if previous := snapshots.forTable(old); previous != nil {
			out = append(out, *previous)
		}
	} else {
		// Align can change only the fingerprints. Keep the snapshot that
		// accompanies the main table's existing backup.
		for _, snap := range snapshots {
			if snap.Table != out[0].Table {
				out = append(out, snap)
				break
			}
		}
	}
	var b strings.Builder
	b.WriteString(fingerprintHeader)
	for _, snap := range out {
		fmt.Fprintf(&b, "%s%x\n", fingerprintGroup, snap.Table)
		for _, r := range snap.Rows {
			fmt.Fprintf(&b, "%s\t%08x\t%s\n", r.Path, r.CRC, fmtTime(time.Unix(r.Mtime, 0)))
		}
	}
	return AtomicWrite(name, []byte(b.String()))
}
