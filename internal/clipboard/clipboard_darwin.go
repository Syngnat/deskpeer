//go:build darwin

package clipboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type darwinBackend struct{}

func newPlatformBackend() Backend { return darwinBackend{} }

func (darwinBackend) Read() (Kind, []byte, error) {
	// L-053: Image formats take strict precedence over file URLs so screenshot
	// tools that populate both PNG and a temp file URL never trigger file sync.
	if darwinHasPNG() {
		data, err := readDarwinPNG()
		if err != nil || len(data) == 0 {
			if err != nil {
				return 0, nil, err
			}
			return 0, nil, errors.New("clipboard image is empty")
		}
		return KindPNG, data, nil
	}
	if rawPaths, err := readDarwinFilePaths(); err == nil && len(rawPaths) > 0 {
		if files, ferr := filterClipboardPaths(rawPaths); ferr == nil && len(files) > 0 {
			if encoded, eerr := EncodeFiles(files); eerr == nil {
				return KindFiles, encoded, nil
			}
		}
	}
	data, err := runDarwinOutput("pbpaste")
	if err != nil {
		return 0, nil, err
	}
	if len(data) == 0 {
		return 0, nil, errors.New("clipboard has no supported content")
	}
	if len(data) > MaxBytes {
		return 0, nil, errors.New("clipboard content exceeds 8 MiB")
	}
	return KindText, data, nil
}

func (darwinBackend) Write(kind Kind, data []byte) error {
	if err := Validate(kind, data); err != nil {
		return err
	}
	switch kind {
	case KindText:
		return runDarwinInput("pbcopy", nil, data)
	case KindPNG:
		return writeDarwinPNG(data)
	case KindFiles:
		paths, err := DecodeFiles(data)
		if err != nil {
			return err
		}
		files, err := filterClipboardPaths(paths)
		if err != nil || len(files) != len(paths) {
			return errors.New("clipboard file must be an existing regular file or directory")
		}
		return writeDarwinFilePaths(files)
	default:
		return errors.New("unknown clipboard content kind")
	}
}

type darwinBuffer struct {
	bytes.Buffer
	max      int
	tooLarge bool
}

func (b *darwinBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		b.tooLarge = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

func runDarwinOutput(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = ensureUTF8Env(os.Environ())
	out := &darwinBuffer{max: MaxBytes}
	var stderr bytes.Buffer
	cmd.Stdout = out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	if out.tooLarge {
		return nil, errors.New("clipboard content exceeds 8 MiB")
	}
	return append([]byte(nil), out.Bytes()...), nil
}

func runDarwinInput(name string, args []string, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = ensureUTF8Env(os.Environ())
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
