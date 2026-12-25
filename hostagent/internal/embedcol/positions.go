package embedcol

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/open-telemetry/opentelemetry-collector-contrib/extension/storage/filestorage"
	"go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/xextension/storage"
	"go.uber.org/zap"
)

// The file_storage extension of the built-in Collector: upstream filestorage
// holding one small file per event log channel, the position up to which the
// channel was read.
//
// Upstream alone would let that file stop everything: a receiver that gets no
// storage client does not start, and then no Collector does, host metrics
// included. Its "recreate" option catches only a panic in the opening
// goroutine; an error (both headers damaged) and a panic in the goroutine
// bbolt scans pages with are not covered, and on Windows it cannot rename the
// file bbolt still holds open. So the file is checked first and put aside when
// it is damaged, and when there is no usable storage at all the receiver runs
// without one: it reads from "now", as before this extension existed.

// positionsConfig — no Validate on purpose: "collector validate" must not
// reject a config because of the state of a folder.
type positionsConfig struct {
	Directory string `mapstructure:"directory"`
}

// positionsLockWait — a Collector that was killed a moment ago may still hold
// the lock.
const positionsLockWait = 5 * time.Second

func newPositionsFactory() extension.Factory {
	up := filestorage.NewFactory()
	return extension.NewFactory(up.Type(), func() component.Config { return &positionsConfig{} },
		func(ctx context.Context, set extension.Settings, cfg component.Config) (extension.Extension, error) {
			dir := cfg.(*positionsConfig).Directory
			c := up.CreateDefaultConfig().(*filestorage.Config)
			c.Directory, c.Timeout = dir, positionsLockWait
			// Survives a power cut; one write per batch read, at most a few a
			// second. No compaction: with a single key the file never grows
			// past its first 32 KiB.
			c.FSync = true
			inner, err := up.Create(ctx, set, c)
			if err != nil {
				return nil, err
			}
			return &positions{Extension: inner.(storage.Extension), dir: dir, log: set.Logger}, nil
		}, component.StabilityLevelBeta)
}

type positions struct {
	storage.Extension
	dir    string
	log    *zap.Logger
	broken error // set by Start: the folder or a file in it cannot be used
}

// Start checks what is there before any receiver opens it. Never fails, see
// above; neither does GetClient.
func (p *positions) Start(ctx context.Context, host component.Host) error {
	p.broken = p.prepare()
	return p.Extension.Start(ctx, host)
}

func (p *positions) prepare() error {
	// Not 0o700: Go gives that its own ACL on Windows, and this folder is to
	// inherit the one of state_dir.
	if err := os.MkdirAll(p.dir, 0o750); err != nil {
		return err
	}
	files, err := os.ReadDir(p.dir)
	if err != nil {
		return err
	}
	for _, e := range files {
		f := filepath.Join(p.dir, e.Name())
		if !strings.HasPrefix(e.Name(), "receiver_") || strings.HasSuffix(f, asideExt) {
			continue
		}
		err := checkPositions(f)
		if errors.As(err, new(damagedError)) {
			p.log.Warn("event log position file is damaged and put aside; this channel starts at now", zap.String("file", f), zap.Error(err))
			err = os.Rename(f, f+asideExt) // replaces an earlier one
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *positions) GetClient(ctx context.Context, kind component.Kind, id component.ID, name string) (c storage.Client, _ error) {
	err := p.broken
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
		if err != nil {
			p.log.Warn("event log position cannot be kept: events written while the agent is stopped will be missed",
				zap.Stringer("receiver", id), zap.String("directory", p.dir), zap.Error(err))
			c = storage.NewNopClient()
		}
	}()
	if err == nil {
		c, err = p.Extension.GetClient(ctx, kind, id, name)
	}
	return c, nil
}

// asideExt — the last damaged file is kept under this name.
const asideExt = ".damaged"

type damagedError struct{ reason any }

func (e damagedError) Error() string { return fmt.Sprintf("damaged: %v", e.reason) }

// checkPositions decides whether bbolt can be let loose on the file. bbolt
// trusts every page it reads: a wrong number in one ends the process or keeps
// it looping, so what it is going to read is checked here first. Its own Check
// is no help, it scans the same way. Read-only, bbolt only picks the valid one
// of the two headers.
func checkPositions(file string) error {
	if st, err := os.Stat(file); err != nil || st.Size() == 0 { // empty: bbolt sets it up
		return err
	}
	db, err := bbolt.Open(file, 0, &bbolt.Options{ReadOnly: true, Timeout: positionsLockWait})
	if errors.Is(err, berrors.ErrInvalid) || errors.Is(err, berrors.ErrChecksum) || errors.Is(err, berrors.ErrVersionMismatch) {
		return damagedError{err}
	}
	if err != nil {
		return err
	}
	err = db.View(func(tx *bbolt.Tx) error {
		raw, err := os.ReadFile(file) // now that nobody writes to it
		if err != nil {
			return err
		}
		size, root := db.Info().PageSize, uint64(tx.Cursor().Bucket().Root())
		if int64(len(raw)) < tx.Size() {
			return damagedError{"cut off"}
		}
		page := func(n uint64) []byte {
			if n < 2 || n >= uint64(tx.Size())/uint64(size) {
				return nil
			}
			b := raw[int(n)*size:][:size]
			if binary.NativeEndian.Uint64(b) != n {
				return nil
			}
			return b
		}
		// The root page lists the buckets; a small one sits inside its entry.
		return walkLeaf(page(root), func(flags uint32, _, v []byte) error {
			if flags != 1 || len(v) < 16 {
				return damagedError{"not a bucket"}
			}
			content := v[16:]
			if n := binary.NativeEndian.Uint64(v); n == root {
				return damagedError{"bucket is the root"}
			} else if n != 0 {
				content = page(n)
			}
			return walkLeaf(content, func(flags uint32, k, v []byte) error {
				// Windows refuses a bookmark it cannot read, and the receiver
				// would then not start.
				var bm struct {
					XMLName  xml.Name `xml:"BookmarkList"`
					Bookmark []struct {
						Channel string `xml:"Channel,attr"`
						Record  uint64 `xml:"RecordId,attr"`
					}
				}
				if err := xml.Unmarshal(v, &bm); err != nil || flags != 0 {
					return damagedError{fmt.Sprintf("position of %q: flags %d, %v", k, flags, err)}
				}
				return nil
			})
		})
	})
	return errors.Join(err, db.Close())
}

// walkLeaf calls f for the entries of one leaf page (bbolt's file format 2:
// header id 8, flags 2, count 2, overflow 4 bytes; then per entry flags, offset
// from the entry, key and value length, 4 bytes each). Positions are a few
// hundred bytes, so a tree of more than one page is damage too.
func walkLeaf(b []byte, f func(flags uint32, k, v []byte) error) error {
	const header, entry, leaf = 16, 16, 2
	ne := binary.NativeEndian
	if len(b) < header || ne.Uint16(b[8:]) != leaf || ne.Uint32(b[12:]) != 0 || header+entry*int(ne.Uint16(b[10:])) > len(b) {
		return damagedError{"bad page"}
	}
	var last []byte
	for i := range int(ne.Uint16(b[10:])) {
		at := header + entry*i
		e := b[at:]
		pos, klen, vlen := uint64(ne.Uint32(e[4:])), uint64(ne.Uint32(e[8:])), uint64(ne.Uint32(e[12:]))
		if klen == 0 || pos+klen+vlen > uint64(len(e)) {
			return damagedError{"entry outside its page"}
		}
		k := e[pos:][:klen]
		if bytes.Compare(last, k) >= 0 {
			return damagedError{"entries out of order"}
		}
		last = k
		if err := f(ne.Uint32(e), k, e[pos+klen:][:vlen]); err != nil {
			return err
		}
	}
	return nil
}
