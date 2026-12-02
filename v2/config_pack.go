// Copyright IBM Corp. 2018, 2026
// SPDX-License-Identifier: MPL-2.0

package tfe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hashicorp/go-slug"
)

// PackConfigOption configures PackConfig.
type PackConfigOption func(*packConfigOptions)

type packConfigOptions struct {
	terraformIgnore     bool
	externalDereference bool
}

// Serialize ignore-enabled packing because go-slug can mutate shared ignore rules.
var configIgnorePackSlot = make(chan struct{}, 1)

// WithTerraformIgnore controls whether [PackConfig] applies .terraformignore
// rules and the default exclusions. Passing false disables both.
func WithTerraformIgnore(enabled bool) PackConfigOption {
	return func(o *packConfigOptions) { o.terraformIgnore = enabled }
}

// WithExternalSymlinkDereference lets PackConfig copy external symlink targets
// into the archive instead of rejecting those links. This can include files
// outside the selected directory. Use it only with trusted source trees.
func WithExternalSymlinkDereference() PackConfigOption {
	return func(o *packConfigOptions) { o.externalDereference = true }
}

// PackConfig writes a tar.gz archive of the contents of configDir to dst
// without making an API request. It returns the number of compressed bytes
// written on success. It does not close dst. If packing fails, discard any
// partial archive in dst.
// The directory itself must not be a symlink. By default, .terraformignore
// rules and default exclusions apply, and external symlinks are rejected.
//
// To pass the archive directly to [Client.UploadConfig], use an empty buffer
// or a new file so the archive starts at offset zero.
//
// Pack a stable, trusted source tree. If dst is a file, keep it outside that
// tree. Cancellation does not interrupt packing once traversal has started.
// Ignore-enabled calls are serialized, so a blocked dst can delay other calls
// that apply ignore rules.
func PackConfig(ctx context.Context, configDir string, dst io.Writer, opts ...PackConfigOption) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if dst == nil {
		return 0, errors.New("pack config: an archive writer is required")
	}
	if configDir == "" {
		return 0, errors.New("pack config: config directory is required")
	}
	dir := filepath.Clean(configDir)
	info, err := os.Lstat(dir)
	if err != nil {
		return 0, fmt.Errorf("pack config: inspect config directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, errors.New("pack config: config directory must not be a symbolic link")
	}
	if !info.IsDir() {
		return 0, errors.New("pack config: config path must be a directory")
	}

	options := packConfigOptions{terraformIgnore: true}
	for _, option := range opts {
		if option == nil {
			return 0, errors.New("pack config: invalid nil option")
		}
		option(&options)
	}
	var slugOptions []slug.PackerOption
	if options.terraformIgnore {
		slugOptions = append(slugOptions, slug.ApplyTerraformIgnore())
	}
	if options.externalDereference {
		slugOptions = append(slugOptions, slug.DereferenceSymlinks())
	}
	packer, err := slug.NewPacker(slugOptions...)
	if err != nil {
		return 0, fmt.Errorf("pack config: %w", err)
	}

	if options.terraformIgnore {
		select {
		case configIgnorePackSlot <- struct{}{}:
			defer func() { <-configIgnorePackSlot }()
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	archive := &configArchiveWriter{dst: dst}
	_, err = packer.Pack(dir, archive)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, ctxErr
	}
	if err != nil {
		return 0, fmt.Errorf("pack config: %w", err)
	}
	return archive.size, nil
}

type configArchiveWriter struct {
	dst  io.Writer
	size int64
}

func (w *configArchiveWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.size += int64(n)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}
