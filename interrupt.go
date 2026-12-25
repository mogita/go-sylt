package main

import (
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// unfinished holds the files that a signal removes, and its lock protects the steps that a signal must not cut short.
var unfinished = struct {
	sync.Mutex
	files map[*os.File]bool
}{files: map[*os.File]bool{}}

var interrupted atomic.Bool

// handleSignals removes the unfinished files after Ctrl-C, a termination signal or a closed pipe, then exits with 141 after a closed pipe and lets any other signal end the program, because an exit code would not stop a shell loop.
func handleSignals() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGPIPE)
	// Go can only tell for these two whether the parent process ignores them, as nohup does.
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			signal.Notify(signals, s)
		}
	}
	go func() {
		s := <-signals
		interrupted.Store(true)
		unfinished.Lock() // it is never unlocked, so nothing new starts
		for f := range unfinished.files {
			_ = f.Close() // Windows cannot remove an open file
			_ = os.Remove(f.Name())
		}
		// Go ignores SIGPIPE from a process, Linux ignores any signal for process 1, as in a container, and Windows cannot send them.
		if p, err := os.FindProcess(os.Getpid()); err == nil && s != syscall.SIGPIPE && p.Pid != 1 && runtime.GOOS != "windows" {
			signal.Reset(s) // not for SIGPIPE, or another failed write would end the program without the exit code
			if p.Signal(s) == nil {
				time.Sleep(time.Second)
			}
		}
		os.Exit(128 + int(s.(syscall.Signal)))
	}()
}

// pipeWriter is a file that can be a pipe, where handleSignals ends the program after the reader has closed it.
type pipeWriter struct{ file *os.File }

func (w pipeWriter) Write(data []byte) (int, error) {
	n, err := w.file.Write(data)
	if errors.Is(err, syscall.EPIPE) {
		select {}
	}
	return n, err
}

// exit ends the program, unless a signal is already doing that.
func exit(code int) {
	if interrupted.Load() {
		select {}
	}
	os.Exit(code)
}

// uninterrupted runs a step that a signal must not cut short.
func uninterrupted(step func() error) error {
	unfinished.Lock()
	defer unfinished.Unlock()
	return step()
}

// createUnfinished creates a new file that a signal removes until it is discarded or taken out of unfinished.files.
func createUnfinished(path string, flag int, mode os.FileMode) (f *os.File, err error) {
	err = uninterrupted(func() error {
		// On Windows, older Go versions follow a broken link and create its target.
		if _, err := os.Lstat(path); err == nil {
			return &fs.PathError{Op: "open", Path: path, Err: fs.ErrExist}
		}
		if f, err = os.OpenFile(path, flag|os.O_CREATE|os.O_EXCL, mode); err == nil {
			unfinished.files[f] = true
		}
		return err
	})
	return f, err
}

// discard closes and removes a file from createUnfinished.
func discard(f *os.File) {
	_ = uninterrupted(func() error {
		_ = f.Close()
		delete(unfinished.files, f)
		return os.Remove(f.Name())
	})
}
