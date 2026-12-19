// Package nativepush carries advisory BranchPush notifications from the local
// stock Lore child to its supervising SourceLab process. Notifications are
// never credentials, branch updates or evidence of a particular revision.
package nativepush

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Open-VCS/SourceLab/internal/uuidutil"
)

// Command is an internal mode of the same executable that started the daemon.
// There is no shell, PATH lookup or administrator-configurable command.
const Command = "internal-lore-post-push"

const (
	keyBytes   = 32
	frameSize  = keyBytes * 2
	maxPending = 128
	coalesce   = 150 * time.Millisecond
)

type hint struct{ repository, branch string }

func validID(s string) bool {
	return len(s) == keyBytes && uuidutil.Valid(s) && strings.ToLower(s) == s && s != "00000000000000000000000000000000"
}

// Send takes the private, per-run FIFO and stock's native repository and
// branch IDs. Never open a DB, invoke Lore or wait for downstream work here.
func Send(args []string) error {
	if len(args) != 3 || !filepath.IsAbs(args[0]) || !validID(args[1]) || !validID(args[2]) {
		return errors.New("invalid native push notification")
	}
	if err := writeFrame(args[0], []byte(args[1]+args[2]+"\n")); err != nil {
		return errors.New("native push notification not delivered")
	}
	return nil
}

// ErrUnsupported indicates that this platform does not provide this private
// IPC implementation. Existing polling remains available.
var ErrUnsupported = errors.New("native push IPC unsupported on this platform")

type Receiver struct {
	Path      string
	available atomic.Bool
	pipe      *os.File
	directory string
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	mu        sync.Mutex
	pending   map[hint]struct{}
	wake      chan struct{}
}

// Listen creates a private local FIFO in a fresh mode-0700 directory. It
// never binds TCP, accepts browser requests or puts credentials in hook args.
// On platforms without a supported FIFO callers retain the existing polling path.
func Listen(parent context.Context, consume func(context.Context, string, string)) (*Receiver, error) {
	if consume == nil {
		return nil, errors.New("native push receiver needs a consumer")
	}
	dir, err := os.MkdirTemp("", "sl-hook-")
	if err != nil {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(dir, "notify"))
	if err != nil || strings.ContainsAny(path, "{}") {
		os.RemoveAll(dir)
		return nil, errors.New("unsupported native push IPC path")
	}
	pipe, err := openPipe(path)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	r := &Receiver{Path: path, pipe: pipe, directory: dir, cancel: cancel, wake: make(chan struct{}, 1), pending: make(map[hint]struct{})}
	r.available.Store(true)
	r.wg.Add(2)
	go func() { defer r.wg.Done(); r.read() }()
	go func() { defer r.wg.Done(); r.dispatch(ctx, consume) }()
	return r, nil
}

// Available reports whether the process-local reader still accepts hints.
// A healthy reader does not guarantee delivery: all consumers retain polling.
func (r *Receiver) Available() bool { return r != nil && r.available.Load() }

func (r *Receiver) Close() {
	r.available.Store(false)
	r.cancel()
	r.pipe.Close()
	r.wg.Wait()
	os.RemoveAll(r.directory)
}

func (r *Receiver) read() {
	defer r.available.Store(false)
	reader := bufio.NewReaderSize(r.pipe, frameSize+1)
	oversize := false
	for {
		frame, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			oversize = true
			continue
		}
		if err != nil {
			return
		}
		if oversize || len(frame) != frameSize+1 {
			oversize = false
			continue
		}
		b := frame[:frameSize]
		e := hint{string(b[:keyBytes]), string(b[keyBytes:])}
		if !validID(e.repository) || !validID(e.branch) {
			continue
		}
		r.mu.Lock()
		if len(r.pending) < maxPending {
			r.pending[e] = struct{}{}
			select {
			case r.wake <- struct{}{}:
			default:
			}
		}
		r.mu.Unlock()
	}
}

func (r *Receiver) dispatch(ctx context.Context, consume func(context.Context, string, string)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		}
		timer := time.NewTimer(coalesce)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		r.mu.Lock()
		batch := r.pending
		r.pending = make(map[hint]struct{})
		r.mu.Unlock()
		for e := range batch {
			if ctx.Err() != nil {
				return
			}
			op, cancel := context.WithTimeout(ctx, 2*time.Second)
			consume(op, e.repository, e.branch)
			cancel()
		}
	}
}
