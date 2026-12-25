package embedcol

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/open-telemetry/opentelemetry-collector-contrib/extension/storage/filestorage"
	"go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/xextension/storage"
	"go.uber.org/zap"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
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
// file bbolt still holds open. So each file is checked before it is opened and
// put aside when it is damaged. A file that cannot be used now does not hold
// the receiver up: it reads from "now", and its position is saved as soon as
// the file can be used (lateClient).

// positionsConfig — no Validate on purpose: "collector validate" must not
// reject a config because of the state of a folder.
type positionsConfig struct {
	Directory string `mapstructure:"directory"`
	// The server the config was written for. Only the agent reads these, when
	// it writes the next config (collectorcfg.StalePositions).
	HostID  string `mapstructure:"host_id"`
	Machine string `mapstructure:"machine"`
}

const (
	// positionsStartWait — a Collector that was killed a moment ago may still
	// hold a lock, a virus scanner the file. For all channels together: up to
	// 32 of them start one after the other, and host metrics wait for them.
	positionsStartWait = 5 * time.Second
	// positionsLockWait — bbolt's part of one attempt; 0 would be for ever.
	positionsLockWait = 50 * time.Millisecond
	// positionsRetry — how often a file that could not be used is tried again.
	positionsRetry = time.Minute
)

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
			return &positions{Extension: inner.(storage.Extension), dir: dir, log: set.Logger, retry: positionsRetry}, nil
		}, component.StabilityLevelBeta)
}

type positions struct {
	storage.Extension
	dir   string
	log   *zap.Logger
	retry time.Duration
	until time.Time // end of positionsStartWait
}

func (p *positions) Start(ctx context.Context, host component.Host) error {
	p.until = time.Now().Add(positionsStartWait)
	return p.Extension.Start(ctx, host)
}

// GetClient never fails, see above.
func (p *positions) GetClient(ctx context.Context, kind component.Kind, id component.ID, name string) (storage.Client, error) {
	open := func() (storage.Client, error) { return p.open(ctx, kind, id, name) }
	for {
		c, err := open()
		if err == nil {
			return c, nil
		}
		if time.Now().After(p.until) {
			log := p.log.With(zap.String("receiver", id.String()), zap.String("directory", p.dir))
			log.Warn("event log position cannot be used: reading from now on; events written while the agent was stopped are missed", zap.Error(err))
			// ctx is the one of the start: not for the attempts after it.
			ctx = context.WithoutCancel(ctx)
			return newLateClient(open, p.retry, log), nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (p *positions) open(ctx context.Context, kind component.Kind, id component.ID, name string) (c storage.Client, err error) {
	defer func() {
		if r := recover(); r != nil {
			c, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	// Not 0o700: Go gives that its own ACL on Windows, and this folder is to
	// inherit the one of state_dir.
	if err := os.MkdirAll(p.dir, 0o750); err != nil {
		return nil, err
	}
	file := filepath.Join(p.dir, collectorcfg.PositionsFile(id.String()))
	err = checkPositions(file)
	if damage := (damagedError{}); errors.As(err, &damage) {
		if err = os.Rename(file, file+asideExt); err == nil { // replaces an earlier one
			p.log.Warn("event log position file was damaged and is put aside; this channel starts at now", zap.String("file", file), zap.Error(damage))
		}
	}
	if err != nil {
		return nil, err
	}
	return p.Extension.GetClient(ctx, kind, id, name)
}

// lateClient stands in for a file that could not be used at the start. It
// remembers what the receiver saves and hands it over once the file opens.
// Without that the position from before this run would stay in the file, and
// the next start would send everything since then a second time.
type lateClient struct {
	stop context.CancelFunc
	done chan struct{}

	mu    sync.Mutex
	saved map[string]*storage.Operation // the last Set or Delete per key
	file  storage.Client                // nil until it opens
}

func newLateClient(open func() (storage.Client, error), every time.Duration, log *zap.Logger) *lateClient {
	ctx, stop := context.WithCancel(context.Background())
	l := &lateClient{stop: stop, done: make(chan struct{}), saved: map[string]*storage.Operation{}}
	go func() {
		defer close(l.done)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			c, err := open()
			if err != nil {
				log.Debug("event log position still cannot be used", zap.Error(err))
				continue
			}
			if err := l.handOver(ctx, c); err != nil {
				log.Warn("event log position not saved", zap.Error(err))
				_ = c.Close(ctx)
				continue
			}
			log.Info("event log position is saved again")
			return
		}
	}()
	return l
}

// handOver — nothing read since the start leaves the file as it is: the next
// start goes on from there and sends what this one missed.
func (l *lateClient) handOver(ctx context.Context, c storage.Client) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.saved) > 0 {
		if err := c.Batch(ctx, slices.Collect(maps.Values(l.saved))...); err != nil {
			return err
		}
	}
	l.file, l.saved = c, nil
	return nil
}

func (l *lateClient) Batch(ctx context.Context, ops ...*storage.Operation) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		return l.file.Batch(ctx, ops...)
	}
	for _, op := range ops {
		if op.Type != storage.Get {
			l.saved[op.Key] = op
		} else if s := l.saved[op.Key]; s != nil {
			op.Value = s.Value
		}
	}
	return nil
}

func (l *lateClient) Get(ctx context.Context, key string) ([]byte, error) {
	op := storage.GetOperation(key)
	err := l.Batch(ctx, op)
	return op.Value, err
}

func (l *lateClient) Set(ctx context.Context, key string, value []byte) error {
	return l.Batch(ctx, storage.SetOperation(key, value))
}

func (l *lateClient) Delete(ctx context.Context, key string) error {
	return l.Batch(ctx, storage.DeleteOperation(key))
}

func (l *lateClient) Close(ctx context.Context) error {
	l.stop()
	<-l.done
	if l.file != nil {
		return l.file.Close(ctx)
	}
	return nil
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
	// Read once here, so that a file that is missing, held by another program
	// or on a failing disk is not taken for a damaged one: bbolt calls a
	// header it cannot read invalid.
	if b, err := os.ReadFile(file); errors.Is(err, os.ErrNotExist) || err == nil && len(b) == 0 { // bbolt sets it up
		return nil
	} else if err != nil {
		return err
	}
	db, err := bbolt.Open(file, 0, &bbolt.Options{ReadOnly: true, Timeout: positionsLockWait})
	if errors.Is(err, berrors.ErrTimeout) || errors.As(err, new(syscall.Errno)) {
		return err
	}
	if err != nil { // the content; not every such error of bbolt has a name
		return damagedError{err}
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
