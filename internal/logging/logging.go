// SPDX-License-Identifier: AGPL-3.0-only

// Package logging makes the log of hirerelay. A process writes JSON Lines to its log file and text to stderr. Each
// line names the session of the process and, inside a call, the number of the call.
package logging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
)

// RotateSize is the size above which Rotate starts a new log file.
const RotateSize int64 = 5 << 20

const (
	privateFolderMode = 0o700
	privateFileMode   = 0o600
)

// Rotate renames the file at path to path.1 if the file is larger than size. The rename replaces an older .1 file.
func Rotate(path string, size int64) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	if info.Size() <= size {
		return nil
	}

	return os.Rename(path, path+".1")
}

// OpenFile opens the log file at path for append. If the file or its folder does not exist, OpenFile creates it with
// access for the user only.
func OpenFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), privateFolderMode); err != nil {
		return nil, fmt.Errorf("create the log folder: %w", err)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, privateFileMode)
	if err != nil {
		return nil, fmt.Errorf("log file: %w", err)
	}

	return file, nil
}

// NewSessionID gives eight random hex characters that tell the lines of one process from the lines of the others.
func NewSessionID() string {
	var id [4]byte

	_, _ = rand.Read(id[:])

	return hex.EncodeToString(id[:])
}

// Calls numbers the calls of one process: the command is call 1, and each tool call of the MCP server gets the next
// number. It is safe for concurrent use.
type Calls struct {
	last atomic.Int64
}

type callKey struct{}

// Start gives a ctx with the next call number. Each line that is logged with that ctx carries the number.
func (c *Calls) Start(ctx context.Context) context.Context {
	return context.WithValue(ctx, callKey{}, c.last.Add(1))
}

// New gives the logger of a process without a log file. It writes text to stderr from level up.
func New(session string, level slog.Level, stderr io.Writer) *slog.Logger {
	return newLogger(session, textHandler(stderr, level))
}

// NewWithFile gives the logger of a process with a log file. It writes text to stderr from level up, and JSON Lines to
// file from Info up, or from level up if level is lower.
func NewWithFile(session string, level slog.Level, stderr, file io.Writer) *slog.Logger {
	fileHandler := slog.NewJSONHandler(file, &slog.HandlerOptions{Level: min(level, slog.LevelInfo)})

	return newLogger(session, slog.NewMultiHandler(textHandler(stderr, level), fileHandler))
}

func textHandler(stderr io.Writer, level slog.Level) slog.Handler {
	return slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})
}

func newLogger(session string, handler slog.Handler) *slog.Logger {
	return slog.New(callHandler{handler}).With("session", session)
}

// callHandler puts the call number from the ctx before the other attributes of each record.
type callHandler struct {
	slog.Handler
}

func (h callHandler) Handle(ctx context.Context, record slog.Record) error {
	if call, ok := ctx.Value(callKey{}).(int64); ok {
		record = numberedRecord(record, call)
	}

	return h.Handler.Handle(ctx, record)
}

func (h callHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return callHandler{h.Handler.WithAttrs(attrs)}
}

func (h callHandler) WithGroup(name string) slog.Handler {
	return callHandler{h.Handler.WithGroup(name)}
}

func numberedRecord(record slog.Record, call int64) slog.Record {
	numbered := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	numbered.AddAttrs(slog.Int64("call", call))
	record.Attrs(func(attr slog.Attr) bool {
		numbered.AddAttrs(attr)
		return true
	})

	return numbered
}
